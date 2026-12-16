package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestKnowledgeBaseSyncAndSearch(t *testing.T) {
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatalf("initSettingsDBAt failed: %v", err)
	}
	defer closeSettingsDB()

	bundle := initAIKnowledgeBase()
	if bundle.EntryCount < 20 || bundle.ContentHash == "" {
		t.Fatalf("expected rich embedded knowledge bundle, got count=%d hash=%q", bundle.EntryCount, bundle.ContentHash)
	}

	if hash, ok := settingsDBGetRaw(bucketSystemMeta, "kb_hash"); !ok || string(hash) != bundle.ContentHash {
		t.Fatalf("expected bbolt kb_hash=%q, got ok=%v val=%q", bundle.ContentHash, ok, string(hash))
	}

	hits := searchKnowledgeBase("r3p.db buckets", "", 5)
	if len(hits) == 0 {
		t.Fatal("expected hits for 'r3p.db buckets'")
	}
	foundDB := false
	for _, h := range hits {
		if h.Entry.ID == "database-r3p-bbolt" || strings.Contains(h.Entry.Details, "knowledge_base") {
			foundDB = true
			break
		}
	}
	if !foundDB {
		t.Fatalf("expected database schema entry in top hits, got %+v", hits)
	}

	// Vietnamese diacritic-insensitive search
	vnHits := searchKnowledgeBase("gui anh video telegram", "", 5)
	if len(vnHits) == 0 {
		t.Fatal("expected Vietnamese folded query to match telegram/AI knowledge")
	}

	// Tool execution via <kb_search>
	evts, _, outs, cleaned := executeAIToolBlocks(`<kb_search query="telegram_media" limit="3" />`, true)
	if len(evts) != 1 || !evts[0].Success || len(outs) != 1 || !strings.Contains(outs[0], "telegram_media.go") {
		t.Fatalf("unexpected <kb_search> execution result: evts=%+v outs=%+v", evts, outs)
	}
	if cleaned != "" {
		t.Fatalf("expected tool tag stripped, got %q", cleaned)
	}
}

func TestDynamicStorageIndexAndTools(t *testing.T) {
	tmp := t.TempDir()
	origRoot := aiStorageIndexRoot
	aiStorageIndexRoot = tmp
	invalidateStorageIndexCache()
	defer func() {
		aiStorageIndexRoot = origRoot
		invalidateStorageIndexCache()
	}()

	// Create realistic /mnt/sda1 tree with Vietnamese names, spaces, empty folder, ignored files.
	dirs := []string{
		"Share/Downloads",
		"Share/Photos",
		"Share/Gallery/Summer",
		"Share/Gallery/Đà Lạt",
		"Share/Backups",
		".tg_tmp",
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(tmp, filepath.FromSlash(d)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string][]byte{
		"Share/Downloads/clip1.mp4":             []byte("mp4-1"),
		"Share/Downloads/clip2.MP4":             []byte("mp4-2-longer"),
		"Share/Gallery/Summer/img1.jpg":         []byte("jpg-1"),
		"Share/Gallery/Summer/img2.PNG":         []byte("png-2"),
		"Share/Gallery/Summer/img3.jpg":         []byte("jpg-3"),
		"Share/Gallery/Summer/desktop.ini":      []byte("ignored"),
		"Share/Gallery/Đà Lạt/pic_a.jpg":        []byte("jpg-a"),
		"Share/Backups/r3p-backup-2026.r3pbak":  []byte("encrypted-backup"),
		".tg_tmp/last_response.json":            []byte("{}"),
	}
	for rel, data := range files {
		if err := os.WriteFile(filepath.Join(tmp, filepath.FromSlash(rel)), data, 0644); err != nil {
			t.Fatal(err)
		}
	}

	snap := getStorageIndexSnapshot(true)
	if !snap.Mounted {
		t.Fatal("expected storage snapshot to report Mounted=true")
	}
	// desktop.ini and .tg_tmp must be ignored -> 7 real files total (4 images, 2 videos, 1 archive)
	if snap.TotalFiles != 7 || snap.CategoryCounts["image"] != 4 || snap.CategoryCounts["video"] != 2 || snap.CategoryCounts["archive"] != 1 {
		t.Fatalf("unexpected index counts: total=%d cats=%+v", snap.TotalFiles, snap.CategoryCounts)
	}

	summary := formatStorageSummaryForPrompt(snap)
	if !strings.Contains(summary, "Share/Photos (TRỐNG: 0 tệp)") {
		t.Fatalf("expected empty Photos folder explicitly marked TRỐNG, got:\n%s", summary)
	}
	if !strings.Contains(summary, "Share/Gallery/Summer (3 ảnh)") {
		t.Fatalf("expected Summer top image count in summary, got:\n%s", summary)
	}

	// Fuzzy folder name resolution (case + Vietnamese diacritics)
	resPath, isDir, err := resolveStorageTarget("da lat", snap)
	if err != nil || !isDir || !strings.HasSuffix(resPath, "/Share/Gallery/Đà Lạt") {
		t.Fatalf("expected fuzzy resolution for 'da lat', got path=%q isDir=%v err=%v", resPath, isDir, err)
	}

	// Dynamic queryMentionsStorage must detect real folder names like "Summer"
	if !queryMentionsStorage("xem thu muc summer") {
		t.Fatal("expected queryMentionsStorage to detect dynamic folder name 'summer'")
	}

	// Execute <storage_list> and <storage_search>
	evts, _, outs, _ := executeAIToolBlocks(`<storage_list path="Summer" type="image" sort="random" limit="2" />`, true)
	if len(evts) != 1 || !evts[0].Success || len(outs) != 1 || !strings.Contains(outs[0], "Tổng tệp khớp: 3 (hiển thị 2)") {
		t.Fatalf("unexpected <storage_list> output: evts=%+v outs=%+v", evts, outs)
	}

	evts2, _, outs2, _ := executeAIToolBlocks(`<storage_search query="clip" type="video" />`, true)
	if len(evts2) != 1 || !evts2[0].Success || len(outs2) != 1 || !strings.Contains(outs2[0], "clip2.MP4") {
		t.Fatalf("unexpected <storage_search> output: evts=%+v outs=%+v", evts2, outs2)
	}
}

func TestTelegramMediaAlbumArchiveSplitAndSecurity(t *testing.T) {
	tmp := t.TempDir()
	origRoot := aiStorageIndexRoot
	aiStorageIndexRoot = tmp
	invalidateStorageIndexCache()
	defer func() {
		aiStorageIndexRoot = origRoot
		invalidateStorageIndexCache()
	}()

	// Mock Telegram Bot API server capturing every multipart upload
	type recordedCall struct {
		Path     string
		ChatID   string
		Caption  string
		Media    string
		Files    map[string][]byte
		FileKeys map[string]string
	}
	var mu sync.Mutex
	var calls []recordedCall
	failFirstPhoto400 := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendChatAction") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
			return
		}
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			http.Error(w, `{"ok":false,"error_code":400,"description":"bad multipart"}`, http.StatusBadRequest)
			return
		}
		rec := recordedCall{
			Path:     r.URL.Path,
			ChatID:   r.FormValue("chat_id"),
			Caption:  r.FormValue("caption"),
			Media:    r.FormValue("media"),
			Files:    map[string][]byte{},
			FileKeys: map[string]string{},
		}
		for field, fhs := range r.MultipartForm.File {
			for _, fh := range fhs {
				f, err := fh.Open()
				if err == nil {
					b, _ := io.ReadAll(f)
					f.Close()
					rec.Files[fh.Filename] = b
					rec.FileKeys[field] = fh.Filename
				}
			}
		}
		mu.Lock()
		shouldFail := failFirstPhoto400 && strings.HasSuffix(r.URL.Path, "/sendPhoto")
		if shouldFail {
			failFirstPhoto400 = false
		}
		calls = append(calls, rec)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if shouldFail {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: PHOTO_INVALID_DIMENSIONS"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":101}}`))
	}))
	defer srv.Close()

	origBase := telegramAPIBaseURL
	telegramAPIBaseURL = srv.URL
	defer func() { telegramAPIBaseURL = origBase }()

	dlMu.Lock()
	origToken := dlConfig.TelegramBotToken
	origChat := dlConfig.TelegramAllowedChatId
	dlConfig.TelegramBotToken = "123456789:TEST_UNIT_TOKEN_ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	dlConfig.TelegramAllowedChatId = "99887766"
	dlMu.Unlock()
	defer func() {
		dlMu.Lock()
		dlConfig.TelegramBotToken = origToken
		dlConfig.TelegramAllowedChatId = origChat
		dlMu.Unlock()
	}()

	// Prepare sample files in temp storage root
	albumDir := filepath.Join(tmp, "Share", "Gallery", "Summer")
	if err := os.MkdirAll(albumDir, 0755); err != nil {
		t.Fatal(err)
	}
	img1 := filepath.Join(albumDir, "a.jpg")
	img2 := filepath.Join(albumDir, "b.png")
	img3 := filepath.Join(albumDir, "c.jpg")
	vid1 := filepath.Join(tmp, "Share", "Downloads", "sample.mp4")
	if err := os.MkdirAll(filepath.Dir(vid1), 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(img1, []byte("JPEG-A"), 0644)
	_ = os.WriteFile(img2, []byte("PNG-B"), 0644)
	_ = os.WriteFile(img3, []byte("JPEG-C"), 0644)
	_ = os.WriteFile(vid1, []byte("MP4-DATA"), 0644)
	invalidateStorageIndexCache()

	// 1. Send single photo with automatic fallback when sendPhoto returns 400
	failFirstPhoto400 = true
	evts, _, outs, _ := executeAIToolBlocksForChat(`<telegram_send path="`+filepath.ToSlash(img1)+`" caption="Anh test" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "sendDocument fallback") {
		t.Fatalf("expected sendPhoto 400 fallback to sendDocument, got evts=%+v outs=%+v", evts, outs)
	}

	// 2. Send single video -> sendVideo
	evts, _, outs, _ = executeAIToolBlocksForChat(`<telegram_send path="`+filepath.ToSlash(vid1)+`" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "sendVideo") {
		t.Fatalf("expected sendVideo success, got evts=%+v outs=%+v", evts, outs)
	}

	// 3. Random 3 images from folder "Summer" -> sendMediaGroup album
	mu.Lock()
	callsBefore := len(calls)
	mu.Unlock()
	evts, _, outs, _ = executeAIToolBlocksForChat(`<telegram_send path="Summer" type="image" random="3" caption="3 anh" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "Đã gửi 3 tệp") {
		t.Fatalf("expected album upload of 3 random photos, got evts=%+v outs=%+v", evts, outs)
	}
	mu.Lock()
	lastCall := calls[len(calls)-1]
	if len(calls) <= callsBefore || !strings.HasSuffix(lastCall.Path, "/sendMediaGroup") || len(lastCall.Files) != 3 {
		mu.Unlock()
		t.Fatalf("expected sendMediaGroup with 3 attached files, got %+v", lastCall)
	}
	var mediaArr []map[string]interface{}
	if err := json.Unmarshal([]byte(lastCall.Media), &mediaArr); err != nil || len(mediaArr) != 3 {
		mu.Unlock()
		t.Fatalf("expected 3 media descriptors in sendMediaGroup, got %q (err=%v)", lastCall.Media, err)
	}
	mu.Unlock()

	// 4. Archive folder as ZIP and TAR.GZ using Go stdlib
	evts, _, outs, _ = executeAIToolBlocksForChat(`<telegram_send_archive path="Summer" format="zip" name="summer_pack" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "summer_pack.zip") {
		t.Fatalf("expected zip archive upload success, got evts=%+v outs=%+v", evts, outs)
	}
	mu.Lock()
	zipBytes := calls[len(calls)-1].Files["summer_pack.zip"]
	mu.Unlock()
	zr, zErr := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if zErr != nil || len(zr.File) != 3 {
		t.Fatalf("expected valid zip containing 3 files, got len=%d err=%v", len(zr.File), zErr)
	}

	evts, _, outs, _ = executeAIToolBlocksForChat(`<telegram_send_archive path="Summer" format="tar.gz" name="summer_tgz" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "summer_tgz.tar.gz") {
		t.Fatalf("expected tar.gz archive upload success, got evts=%+v outs=%+v", evts, outs)
	}
	mu.Lock()
	tgzBytes := calls[len(calls)-1].Files["summer_tgz.tar.gz"]
	mu.Unlock()
	gr, gErr := gzip.NewReader(bytes.NewReader(tgzBytes))
	if gErr != nil {
		t.Fatalf("expected valid gzip archive, got err=%v", gErr)
	}
	tr := tar.NewReader(gr)
	tarCount := 0
	for {
		_, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar read error: %v", err)
		}
		tarCount++
	}
	gr.Close()
	if tarCount != 3 {
		t.Fatalf("expected 3 files in tar.gz, got %d", tarCount)
	}

	// 5. Oversize (>50MB) file: without explicit split returns OVERSIZE + R3P link;
	// with explicit <telegram_split_send> streams exact reassemblable parts!
	bigPath := filepath.Join(tmp, "Share", "Downloads", "big_video.mp4")
	const bigSize = 51*1024*1024 + 123
	bigFile, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := bigFile.Truncate(bigSize); err != nil {
		bigFile.Close()
		t.Fatal(err)
	}
	// Write sentinel bytes at start and end to verify exact SectionReader splitting
	_, _ = bigFile.WriteAt([]byte("HEAD-SENTINEL"), 0)
	_, _ = bigFile.WriteAt([]byte("TAIL-SENTINEL"), bigSize-13)
	bigFile.Close()
	invalidateStorageIndexCache()

	evts, _, outs, _ = executeAIToolBlocksForChat(`<telegram_send path="`+filepath.ToSlash(bigPath)+`" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "OVERSIZE:") || !strings.Contains(outs[0], "/api/v1/explorer/raw?path=") {
		t.Fatalf("expected OVERSIZE notice with R3P explorer raw link, got evts=%+v outs=%+v", evts, outs)
	}

	mu.Lock()
	callsBeforeSplit := len(calls)
	mu.Unlock()
	evts, _, outs, _ = executeAIToolBlocksForChat(`<telegram_split_send path="`+filepath.ToSlash(bigPath)+`" part_mb="26" />`, true, "99887766")
	if len(evts) != 1 || !evts[0].Success || !strings.Contains(outs[0], "2/2 phần") {
		t.Fatalf("expected 2-part split upload, got evts=%+v outs=%+v", evts, outs)
	}
	mu.Lock()
	splitCalls := calls[callsBeforeSplit:]
	mu.Unlock()
	if len(splitCalls) != 2 {
		t.Fatalf("expected 2 HTTP upload calls for split, got %d", len(splitCalls))
	}
	p1 := splitCalls[0].Files["big_video.mp4.part001"]
	p2 := splitCalls[1].Files["big_video.mp4.part002"]
	if int64(len(p1)+len(p2)) != bigSize || !bytes.HasPrefix(p1, []byte("HEAD-SENTINEL")) || !bytes.HasSuffix(p2, []byte("TAIL-SENTINEL")) {
		t.Fatalf("split parts did not preserve exact bytes: len1=%d len2=%d total=%d", len(p1), len(p2), len(p1)+len(p2))
	}

	// 6. Security path guards: reject /etc/shadow, r3p.db, and symlinks outside allowed root
	for _, blocked := range []string{"/etc/shadow", "/etc/r3p/r3p.db", filepath.Join(tmp, "r3p.db"), "/mnt/sda1/../etc/shadow"} {
		if _, _, vErr := validateTelegramSendPath(blocked); vErr == nil {
			t.Errorf("expected validateTelegramSendPath(%q) to block sensitive/unsafe path", blocked)
		}
	}
}

func TestCleanTelegramPromptContextAndSecretRedaction(t *testing.T) {
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatal(err)
	}
	defer closeSettingsDB()
	resetAIMemoryCaches()

	origBlueprint := aiBlueprintFile
	aiBlueprintFile = filepath.Join(tmp, "SYSTEM_BLUEPRINT.md")
	defer func() { aiBlueprintFile = origBlueprint }()

	origRoot := aiStorageIndexRoot
	aiStorageIndexRoot = tmp
	invalidateStorageIndexCache()
	defer func() {
		aiStorageIndexRoot = origRoot
		invalidateStorageIndexCache()
	}()
	_ = os.MkdirAll(filepath.Join(tmp, "Share", "Gallery", "Summer"), 0755)
	_ = os.WriteFile(filepath.Join(tmp, "Share", "Gallery", "Summer", "1.jpg"), []byte("x"), 0644)

	// Store a synthetic bot token in memory to verify prompt redaction
	syntheticToken := "100000001:TEST_DUMMY_BOT_TOKEN_0123456789"
	addAIMemoryEntry("fact", "[telegram_config]\nbot_token="+syntheticToken)

	mediaPrompt := buildSystemArchitecturePromptForQuery("", "Gửi tôi random 5 ảnh từ thư mục Summer")
	if strings.Contains(mediaPrompt, syntheticToken) {
		t.Fatal("expected bot token in ai_memory to be redacted from LLM prompt")
	}
	if strings.Contains(mediaPrompt, "=== TELEMETRY HIỆN TẠI") || strings.Contains(mediaPrompt, "Tóm tắt Wi-Fi") || strings.Contains(mediaPrompt, "AdBlock Runtime:") {
		t.Fatalf("expected media/file query NOT to include unrelated Wi-Fi/AdBlock/system telemetry")
	}
	if !strings.Contains(mediaPrompt, "CHỈ MỤC THỰC TẾ Ổ LƯU TRỮ /mnt/sda1") || !strings.Contains(mediaPrompt, "Summer (1 ảnh)") {
		t.Fatalf("expected live /mnt/sda1 directory index in media query prompt")
	}

	followup := buildToolFollowupPrompt([]string{"[TELEGRAM_SEND]\nOK: Đã gửi 5 tệp"}, []AIToolAction{{Tool: "telegram_send", Success: true}}, false)
	if strings.Contains(followup, "radio bị disabled") {
		t.Fatalf("expected non-wireless tool followup NOT to mention radio disabled warning, got:\n%s", followup)
	}
	if !strings.Contains(followup, "TUYỆT ĐỐI KHÔNG chèn thêm cảnh báo hệ thống ngoài lề") {
		t.Fatalf("expected explicit anti-junk-warning instruction in tool followup")
	}

	// Gate check: all new XML tags must be blocked & stripped when allowExec=false
	blockedPayload := `Hello <kb_search query="api" /> <storage_list path="Summer" /> <telegram_send path="Summer" random="2" /> <telegram_send_archive path="Summer" /> <telegram_split_send path="a.mp4" /> world`
	evts, logs, outs, cleaned := executeAIToolBlocks(blockedPayload, false)
	if len(evts) != 0 || len(logs) != 0 || len(outs) != 0 {
		t.Fatalf("expected all new tools gated when allowExec=false, got evts=%d logs=%d outs=%d", len(evts), len(logs), len(outs))
	}
	if strings.Contains(cleaned, "<kb_search") || strings.Contains(cleaned, "<telegram_") || strings.Contains(cleaned, "<storage_") {
		t.Fatalf("expected all new tool XML tags stripped, got %q", cleaned)
	}
}
