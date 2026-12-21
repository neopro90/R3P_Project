package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIFallbackAutoFailoverAndKeyRedaction(t *testing.T) {
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatalf("initSettingsDBAt failed: %v", err)
	}
	defer closeSettingsDB()

	// Reset runtime status & cooldowns for deterministic assertion
	aiRuntimeMu.Lock()
	aiRuntimeStatus = AIRuntimeStatus{}
	aiRuntimeMu.Unlock()
	aiModelCooldownMu.Lock()
	aiModelCooldownUntil = map[string]time.Time{}
	aiModelCooldownMu.Unlock()

	primaryKey := "FAKE_PRIMARY_TEST_KEY_ALPHA_999"
	fallbackKey := "FAKE_SECONDARY_TEST_KEY_BETA_888"

	primaryCalls := 0
	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Quota exceeded for key ` + primaryKey + `"}}`))
	}))
	defer primarySrv.Close()

	fallbackCalls := 0
	fallbackShouldFail := false
	fallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls++
		if fallbackShouldFail {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"upstream overloaded for ` + fallbackKey + `"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"DeepSeek backup reply OK"}}]}`))
	}))
	defer fallbackSrv.Close()

	cfg := AIConfig{
		Provider:         "openai",
		APIKey:           primaryKey,
		BaseURL:          primarySrv.URL + "/v1",
		Model:            "primary-test-model",
		FallbackEnabled:  true,
		FallbackProvider: "deepseek",
		FallbackAPIKey:   fallbackKey,
		FallbackBaseURL:  fallbackSrv.URL + "/v1",
		FallbackModel:    "deepseek-chat",
	}
	// Persist config so redactAPIKey() can look up both primary & fallback keys if needed
	saveAIConfig(cfg)

	reply, err := callLLMAPI(cfg, []map[string]string{{"role": "user", "content": "ping"}})
	if err != nil {
		t.Fatalf("expected seamless DeepSeek failover, got error: %v", err)
	}
	if reply != "DeepSeek backup reply OK" {
		t.Fatalf("unexpected failover reply: %q", reply)
	}
	if primaryCalls == 0 || fallbackCalls == 0 {
		t.Fatalf("expected both primary (%d) and fallback (%d) to be invoked", primaryCalls, fallbackCalls)
	}

	rt := getAIRuntimeStatus()
	if !rt.UsedFallback || rt.LastProvider != "deepseek" || rt.LastModel != "deepseek-chat" || rt.FailoverCount < 1 {
		t.Fatalf("unexpected AI runtime failover status: %+v", rt)
	}

	// Both fail -> error must redact BOTH primary and fallback keys
	fallbackShouldFail = true
	aiModelCooldownMu.Lock()
	aiModelCooldownUntil = map[string]time.Time{}
	aiModelCooldownMu.Unlock()
	_, dualErr := callLLMAPI(cfg, []map[string]string{{"role": "user", "content": "ping"}})
	if dualErr == nil {
		t.Fatalf("expected error when both primary and fallback fail")
	}
	errStr := dualErr.Error()
	if strings.Contains(errStr, primaryKey) || strings.Contains(errStr, fallbackKey) {
		t.Fatalf("API key leaked in dual-failover error string: %s", errStr)
	}

	// Persist + reload fallback config via BoltDB and verify masking & key clearing
	saved := AIConfig{
		Provider:         "gemini",
		APIKey:           "FAKE_GEMINI_KEY_XYZ12345",
		BaseURL:          "https://generativelanguage.googleapis.com/v1beta/openai",
		Model:            "gemini-3.1-flash-lite",
		FallbackEnabled:  true,
		FallbackProvider: "deepseek",
		FallbackAPIKey:   "FAKE_DEEPSEEK_KEY_ABC98765",
		FallbackBaseURL:  "https://api.deepseek.com/v1",
		FallbackModel:    "deepseek-chat",
	}
	saveAIConfig(saved)
	reloaded := loadAIConfig()
	if !reloaded.FallbackEnabled || reloaded.FallbackProvider != "deepseek" || reloaded.FallbackModel != "deepseek-chat" {
		t.Fatalf("expected persisted DeepSeek fallback config, got %+v", reloaded)
	}
	if !reloaded.HasFallbackAPIKey || strings.Contains(reloaded.FallbackAPIKeyMasked, "ABC98765") {
		t.Fatalf("expected masked fallback API key, got has=%v masked=%q", reloaded.HasFallbackAPIKey, reloaded.FallbackAPIKeyMasked)
	}
	if !hasUsableFallbackAI(reloaded) {
		t.Fatalf("expected hasUsableFallbackAI=true")
	}
	reloaded.FallbackAPIKey = ""
	saveAIConfig(reloaded)
	cleared := loadAIConfig()
	if cleared.HasFallbackAPIKey || hasUsableFallbackAI(cleared) {
		t.Fatalf("expected cleared fallback key to disable failover, got %+v", cleared)
	}
}

func TestAIDynamicPrimarySlotDesignationAndBidirectionalFailover(t *testing.T) {
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatalf("initSettingsDBAt failed: %v", err)
	}
	defer closeSettingsDB()

	aiRuntimeMu.Lock()
	aiRuntimeStatus = AIRuntimeStatus{}
	aiRuntimeMu.Unlock()
	aiModelCooldownMu.Lock()
	aiModelCooldownUntil = map[string]time.Time{}
	aiModelCooldownMu.Unlock()

	slot1Fail := false
	slot1Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slot1Fail {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slot1 quota exceeded"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Slot1 reply OK"}}]}`))
	}))
	defer slot1Srv.Close()

	slot2Fail := false
	slot2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slot2Fail {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slot2 quota exceeded"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Slot2 reply OK"}}]}`))
	}))
	defer slot2Srv.Close()

	cfg := AIConfig{
		Provider:         "gemini",
		APIKey:           "FAKE_SLOT1_GEMINI_KEY",
		BaseURL:          slot1Srv.URL + "/v1",
		Model:            "gemini-3.1-flash-lite",
		FallbackEnabled:  true,
		FallbackProvider: "deepseek",
		FallbackAPIKey:   "FAKE_SLOT2_DEEPSEEK_KEY",
		FallbackBaseURL:  slot2Srv.URL + "/v1",
		FallbackModel:    "deepseek-chat",
		PrimarySlot:      "slot2",
	}
	saveAIConfig(cfg)

	reloaded := loadAIConfig()
	if reloaded.PrimarySlot != "slot2" {
		t.Fatalf("expected persisted PrimarySlot=slot2, got %q", reloaded.PrimarySlot)
	}

	// 1. When PrimarySlot=slot2, DeepSeek (slot2) runs as Primary (usedFallback=false)
	reply, prov, mod, usedFB, err := callLLMAPIWithMeta(reloaded, []map[string]string{{"role": "user", "content": "hi"}})
	if err != nil || reply != "Slot2 reply OK" || prov != "deepseek" || mod != "deepseek-chat" || usedFB {
		t.Fatalf("expected slot2 as primary, got reply=%q prov=%q mod=%q usedFB=%v err=%v", reply, prov, mod, usedFB, err)
	}

	// 2. When slot2 hits quota, it fails over in reverse to slot1 (Gemini) with usedFallback=true
	slot2Fail = true
	reply, prov, mod, usedFB, err = callLLMAPIWithMeta(reloaded, []map[string]string{{"role": "user", "content": "hi"}})
	if err != nil || reply != "Slot1 reply OK" || prov != "gemini" || !usedFB {
		t.Fatalf("expected reverse failover slot2->slot1, got reply=%q prov=%q mod=%q usedFB=%v err=%v", reply, prov, mod, usedFB, err)
	}

	// 3. Switch primary via <r3p_set> using provider name ("gemini" -> slot1, "deepseek" -> slot2)
	out1, err1 := applyR3PSettingsForTool("ai.primary_slot=gemini")
	if err1 != nil || !strings.Contains(out1, "slot1") {
		t.Fatalf("ai.primary_slot=gemini failed: out=%q err=%v", out1, err1)
	}
	if got := loadAIConfig().PrimarySlot; got != "slot1" {
		t.Fatalf("expected PrimarySlot=slot1 after r3p_set, got %q", got)
	}
	slot2Fail = false
	out2, err2 := applyR3PSettingsForTool("ai.primary_slot=deepseek")
	if err2 != nil || !strings.Contains(out2, "slot2") {
		t.Fatalf("ai.primary_slot=deepseek failed: out=%q err=%v", out2, err2)
	}
	if got := loadAIConfig().PrimarySlot; got != "slot2" {
		t.Fatalf("expected PrimarySlot=slot2 after r3p_set, got %q", got)
	}

	// 4. Deterministic natural-language switch intent (anti-hallucination)
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"gọi gemini ra đây", "gemini"},
		{"goi gemini ra day", "gemini"},
		{"gọi deepseek ra đây", "deepseek"},
		{"chuyển sang gemini làm chính", "gemini"},
		{"/agent deepseek", "deepseek"},
		{"sao gọi gemini lại hiện deepseek?", ""},
		{"bạn có thể dùng gemini để chỉnh ảnh không?", ""},
		{"tại sao gọi gemini không được", ""},
	} {
		if got := detectDirectAgentSwitchTarget(tc.in); got != tc.want {
			t.Fatalf("detectDirectAgentSwitchTarget(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	switched, newP, newB, swErr := applyDirectAgentSwitchIfRequested("gọi gemini ra đây")
	if !switched || swErr != "" || newP.Provider != "gemini" || newB.Provider != "deepseek" {
		t.Fatalf("applyDirectAgentSwitchIfRequested failed: switched=%v p=%+v b=%+v err=%q", switched, newP, newB, swErr)
	}
	if got := loadAIConfig().PrimarySlot; got != "slot1" {
		t.Fatalf("expected PrimarySlot=slot1 after 'gọi gemini ra đây', got %q", got)
	}
}

func TestMultimodalTagsHTMLAndDuplicateFinder(t *testing.T) {
	tmpUSB := t.TempDir()
	origRoot := aiStorageIndexRoot
	aiStorageIndexRoot = tmpUSB
	defer func() {
		aiStorageIndexRoot = origRoot
		invalidateStorageIndexCache()
		mediaTagsMu.Lock()
		mediaTagsReady = false
		mediaTagsCache = nil
		mediaTagsMu.Unlock()
	}()
	mediaTagsMu.Lock()
	mediaTagsReady = false
	mediaTagsCache = nil
	mediaTagsMu.Unlock()

	// 1. Media tags index saved on USB root (zero NAND writes) + Vietnamese diacritic-insensitive search
	err := upsertMediaTagEntry(MediaTagEntry{
		RelPath:  "Share/Inbox/Photos/receipt_01.jpg",
		FullPath: filepath.ToSlash(filepath.Join(tmpUSB, "Share/Inbox/Photos/receipt_01.jpg")),
		Category: "photo",
		Title:    "Hóa đơn tiền điện tháng 12",
		Summary:  "Biên lai thanh toán điện lực 450k",
		Tags:     []string{"hoa-don", "tien-dien", "thang-12"},
		Source:   "telegram",
	})
	if err != nil {
		t.Fatalf("upsertMediaTagEntry failed: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(tmpUSB, ".r3p-media-tags.json")); statErr != nil {
		t.Fatalf("expected .r3p-media-tags.json on USB dir, got: %v", statErr)
	}
	hits := searchMediaTagEntries("hoa don dien", 10)
	if len(hits) != 1 || hits[0].RelPath != "Share/Inbox/Photos/receipt_01.jpg" {
		t.Fatalf("expected 1 Vietnamese diacritic-insensitive tag match, got: %+v", hits)
	}

	// 2. Pure-Go HTML text extractor strips script/style/svg and keeps title & paragraphs
	rawHTML := `<html><head><title>OpenWrt &amp; R3P Guide</title><style>body{color:red}</style></head>` +
		`<body><script>alert("xss")</script><svg><path d="M0 0"/></svg>` +
		`<p>First clean paragraph for summary.</p><p>Second useful line &mdash; tested.</p></body></html>`
	title, clean := extractReadableTextFromHTML(rawHTML)
	if title != "OpenWrt & R3P Guide" {
		t.Fatalf("unexpected extracted HTML title: %q", title)
	}
	if strings.Contains(clean, "alert") || strings.Contains(clean, "color:red") || !strings.Contains(clean, "First clean paragraph") {
		t.Fatalf("HTML sanitization failed: %q", clean)
	}

	// 3. 2-phase Size -> SHA-256 read-only duplicate finder
	dirA := filepath.Join(tmpUSB, "Share", "Docs")
	dirB := filepath.Join(tmpUSB, "Share", "Backup")
	_ = os.MkdirAll(dirA, 0755)
	_ = os.MkdirAll(dirB, 0755)

	dupPayload := bytes.Repeat([]byte("R3P-DUPLICATE-BLOCK-"), 700) // ~14 KB
	diffPayload := bytes.Repeat([]byte("R3P-DIFFERENT-BLOCK-"), 700)
	file1 := filepath.Join(dirA, "manual.pdf")
	file2 := filepath.Join(dirB, "manual_copy.pdf")
	file3 := filepath.Join(dirA, "other_same_size.pdf")
	fileTiny := filepath.Join(dirA, "tiny.txt")

	_ = os.WriteFile(file1, dupPayload, 0644)
	_ = os.WriteFile(file2, dupPayload, 0644)
	_ = os.WriteFile(file3, diffPayload, 0644)
	_ = os.WriteFile(fileTiny, []byte("small"), 0644)
	invalidateStorageIndexCache()

	dupRes := findStorageDuplicates("", 10*1024, 10)
	if dupRes.ScannedFiles != 3 {
		t.Fatalf("expected 3 scanned files >= 10KB, got %d", dupRes.ScannedFiles)
	}
	if len(dupRes.DuplicateGroups) != 1 {
		t.Fatalf("expected exactly 1 duplicate group (same-size different content excluded), got %+v", dupRes.DuplicateGroups)
	}
	if dupRes.TotalDuplicateCopy != 1 || dupRes.TotalWastedBytes != int64(len(dupPayload)) {
		t.Fatalf("unexpected duplicate stats: copies=%d wasted=%d", dupRes.TotalDuplicateCopy, dupRes.TotalWastedBytes)
	}
	// Verify read-only guarantee: both original files still exist
	if _, err1 := os.Stat(file1); err1 != nil {
		t.Fatalf("file1 should not be modified/deleted: %v", err1)
	}
	if _, err2 := os.Stat(file2); err2 != nil {
		t.Fatalf("file2 should not be modified/deleted: %v", err2)
	}

	topOut := formatTopStorageDirsForTool(5)
	if !strings.Contains(topOut, "Share") {
		t.Fatalf("expected top dirs output to include Share, got: %s", topOut)
	}

	// 4. Tool gating: allowExec=false blocks and strips all 4 new v1.3.0 XML tool tags
	blockedPrompt := `<media_tag_search>dien</media_tag_search><summarize_url>https://example.com</summarize_url><storage_duplicates></storage_duplicates><storage_top_dirs>5</storage_top_dirs>Hello user`
	toolEvents, _, cmdOutputs, cleanReply := executeAIToolBlocks(blockedPrompt, false)
	if len(toolEvents) != 0 || len(cmdOutputs) != 0 {
		t.Fatalf("expected 0 executed tools when allowExec=false, got events=%d outputs=%d", len(toolEvents), len(cmdOutputs))
	}
	if strings.Contains(cleanReply, "<media_tag_search>") || strings.Contains(cleanReply, "<summarize_url>") ||
		strings.Contains(cleanReply, "<storage_duplicates>") || strings.Contains(cleanReply, "<storage_top_dirs>") {
		t.Fatalf("expected blocked v1.3.0 tool tags to be stripped, got: %q", cleanReply)
	}
}

func TestPureGoWebDAVServerSecurityAndRangeStreaming(t *testing.T) {
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatalf("initSettingsDBAt failed: %v", err)
	}
	defer closeSettingsDB()

	davRoot := filepath.Join(tmp, "davroot")
	_ = os.MkdirAll(davRoot, 0755)
	_ = os.WriteFile(filepath.Join(davRoot, "movie.mp4"), []byte("HELLO_WEBDAV_STREAM_DATA"), 0644)
	_ = os.WriteFile(filepath.Join(davRoot, ".r3p-storage-index.json"), []byte(`{"internal":true}`), 0644)

	// 1. Disabled by default -> 503
	saveWebDAVConfig(WebDAVConfig{Enabled: false, ReadOnly: true, Username: "r3p", Password: "secret-dav-pass", RootDir: davRoot})
	rrDisabled := httptest.NewRecorder()
	handleWebDAV(rrDisabled, httptest.NewRequest(http.MethodGet, "/dav/", nil))
	if rrDisabled.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled WebDAV = %d, want 503", rrDisabled.Code)
	}

	// 2. Enabled Read-Only -> missing/wrong Basic Auth returns 401
	saveWebDAVConfig(WebDAVConfig{Enabled: true, ReadOnly: true, Username: "r3p", Password: "secret-dav-pass", RootDir: davRoot})
	rrNoAuth := httptest.NewRecorder()
	handleWebDAV(rrNoAuth, httptest.NewRequest(http.MethodGet, "/dav/", nil))
	if rrNoAuth.Code != http.StatusUnauthorized || !strings.Contains(rrNoAuth.Header().Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("missing auth = %d (%s), want 401 Basic", rrNoAuth.Code, rrNoAuth.Header().Get("WWW-Authenticate"))
	}

	reqWrong := httptest.NewRequest(http.MethodGet, "/dav/", nil)
	reqWrong.SetBasicAuth("r3p", "wrong-pass")
	rrWrong := httptest.NewRecorder()
	handleWebDAV(rrWrong, reqWrong)
	if rrWrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong auth = %d, want 401", rrWrong.Code)
	}

	// 3. Valid Basic Auth OPTIONS -> DAV: 1, no PUT in Read-Only mode
	reqOpt := httptest.NewRequest(http.MethodOptions, "/dav/", nil)
	reqOpt.SetBasicAuth("r3p", "secret-dav-pass")
	rrOpt := httptest.NewRecorder()
	handleWebDAV(rrOpt, reqOpt)
	if rrOpt.Code != http.StatusOK || rrOpt.Header().Get("DAV") != "1" || strings.Contains(rrOpt.Header().Get("Allow"), "PUT") {
		t.Fatalf("OPTIONS unexpected: code=%d DAV=%q Allow=%q", rrOpt.Code, rrOpt.Header().Get("DAV"), rrOpt.Header().Get("Allow"))
	}

	// 4. PROPFIND Depth 1 -> 207 Multi-Status, includes movie.mp4, hides .r3p-storage-index.json
	reqProp := httptest.NewRequest("PROPFIND", "/dav/", nil)
	reqProp.Header.Set("Depth", "1")
	reqProp.SetBasicAuth("r3p", "secret-dav-pass")
	rrProp := httptest.NewRecorder()
	handleWebDAV(rrProp, reqProp)
	if rrProp.Code != http.StatusMultiStatus {
		t.Fatalf("PROPFIND = %d, want 207", rrProp.Code)
	}
	propBody := rrProp.Body.String()
	if !strings.Contains(propBody, "movie.mp4") || strings.Contains(propBody, ".r3p-storage-index.json") {
		t.Fatalf("PROPFIND body unexpected: %s", propBody)
	}

	// 5. HTTP Range seeking (206 Partial Content) for smooth video playback
	reqRange := httptest.NewRequest(http.MethodGet, "/dav/movie.mp4", nil)
	reqRange.Header.Set("Range", "bytes=0-4")
	reqRange.SetBasicAuth("r3p", "secret-dav-pass")
	rrRange := httptest.NewRecorder()
	handleWebDAV(rrRange, reqRange)
	if rrRange.Code != http.StatusPartialContent || rrRange.Body.String() != "HELLO" {
		t.Fatalf("Range GET = %d body=%q, want 206 'HELLO'", rrRange.Code, rrRange.Body.String())
	}

	// 6. Traversal & internal metadata file -> 403 Forbidden
	for _, badPath := range []string{"/dav/../etc/passwd", "/dav/.r3p-storage-index.json"} {
		reqBad := httptest.NewRequest(http.MethodGet, badPath, nil)
		reqBad.SetBasicAuth("r3p", "secret-dav-pass")
		rrBad := httptest.NewRecorder()
		handleWebDAV(rrBad, reqBad)
		if rrBad.Code != http.StatusForbidden {
			t.Fatalf("GET %s = %d, want 403", badPath, rrBad.Code)
		}
	}

	// 7. Read-Only PUT/DELETE -> 403 Forbidden
	reqROPut := httptest.NewRequest(http.MethodPut, "/dav/new.txt", strings.NewReader("data"))
	reqROPut.SetBasicAuth("r3p", "secret-dav-pass")
	rrROPut := httptest.NewRecorder()
	handleWebDAV(rrROPut, reqROPut)
	if rrROPut.Code != http.StatusForbidden {
		t.Fatalf("RO PUT = %d, want 403", rrROPut.Code)
	}

	// 8. Read-Write MKCOL, PUT, MOVE, DELETE + root delete protection
	saveWebDAVConfig(WebDAVConfig{Enabled: true, ReadOnly: false, Username: "r3p", Password: "secret-dav-pass", RootDir: davRoot})
	reqMk := httptest.NewRequest("MKCOL", "/dav/sub", nil)
	reqMk.SetBasicAuth("r3p", "secret-dav-pass")
	rrMk := httptest.NewRecorder()
	handleWebDAV(rrMk, reqMk)
	if rrMk.Code != http.StatusCreated {
		t.Fatalf("RW MKCOL = %d, want 201", rrMk.Code)
	}

	reqPut := httptest.NewRequest(http.MethodPut, "/dav/sub/note.txt", strings.NewReader("hello-rw"))
	reqPut.SetBasicAuth("r3p", "secret-dav-pass")
	rrPut := httptest.NewRecorder()
	handleWebDAV(rrPut, reqPut)
	if rrPut.Code != http.StatusCreated {
		t.Fatalf("RW PUT = %d, want 201", rrPut.Code)
	}

	reqMv := httptest.NewRequest("MOVE", "/dav/sub/note.txt", nil)
	reqMv.Header.Set("Destination", "https://192.168.1.7:8443/dav/sub/moved.txt")
	reqMv.SetBasicAuth("r3p", "secret-dav-pass")
	rrMv := httptest.NewRecorder()
	handleWebDAV(rrMv, reqMv)
	if rrMv.Code != http.StatusCreated {
		t.Fatalf("RW MOVE = %d, want 201", rrMv.Code)
	}

	reqDel := httptest.NewRequest(http.MethodDelete, "/dav/sub/moved.txt", nil)
	reqDel.SetBasicAuth("r3p", "secret-dav-pass")
	rrDel := httptest.NewRecorder()
	handleWebDAV(rrDel, reqDel)
	if rrDel.Code != http.StatusNoContent {
		t.Fatalf("RW DELETE = %d, want 204", rrDel.Code)
	}

	reqDelRoot := httptest.NewRequest(http.MethodDelete, "/dav/", nil)
	reqDelRoot.SetBasicAuth("r3p", "secret-dav-pass")
	rrDelRoot := httptest.NewRecorder()
	handleWebDAV(rrDelRoot, reqDelRoot)
	if rrDelRoot.Code != http.StatusForbidden {
		t.Fatalf("DELETE root = %d, want 403", rrDelRoot.Code)
	}
}

func TestMiniLabMonitorUBIHealthAndDebounce(t *testing.T) {
	// 1. Mock UBI sysfs health checks (healthy & warning thresholds)
	origUBI := ubiSysClassDir
	defer func() { ubiSysClassDir = origUBI }()

	ubiDir := t.TempDir()
	ubiSysClassDir = ubiDir
	_ = os.WriteFile(filepath.Join(ubiDir, "bad_peb_count"), []byte("0\n"), 0644)
	_ = os.WriteFile(filepath.Join(ubiDir, "max_ec"), []byte("14\n"), 0644)
	_ = os.WriteFile(filepath.Join(ubiDir, "avail_eraseblocks"), []byte("1200\n"), 0644)
	_ = os.WriteFile(filepath.Join(ubiDir, "total_eraseblocks"), []byte("1800\n"), 0644)
	_ = os.WriteFile(filepath.Join(ubiDir, "reserved_for_bad"), []byte("40\n"), 0644)

	h := readUBINandHealth()
	if !h.Available || h.Status != "healthy" || h.BadPEBCount != 0 || h.MaxEraseCount != 14 {
		t.Fatalf("unexpected healthy UBI result: %+v", h)
	}
	_ = os.WriteFile(filepath.Join(ubiDir, "bad_peb_count"), []byte("12\n"), 0644)
	hWarn := readUBINandHealth()
	if hWarn.Status != "warning" {
		t.Fatalf("expected warning when bad_peb_count=12, got %+v", hWarn)
	}

	// 2. Target validation
	if err := validateLabTarget(LabMonitorTarget{Name: "GW", Type: "tcp", Address: "192.168.1.1:80"}); err != nil {
		t.Fatalf("expected valid tcp target, got: %v", err)
	}
	if err := validateLabTarget(LabMonitorTarget{Name: "Web", Type: "http", Address: "https://example.com"}); err != nil {
		t.Fatalf("expected valid http target, got: %v", err)
	}
	for _, bad := range []LabMonitorTarget{
		{Name: "BadPort", Type: "tcp", Address: "192.168.1.1:99999"},
		{Name: "BadScheme", Type: "http", Address: "ftp://example.com"},
		{Name: "LinkLocal", Type: "http", Address: "http://169.254.169.254/latest/meta-data"},
	} {
		if err := validateLabTarget(bad); err == nil {
			t.Fatalf("expected validation failure for %+v", bad)
		}
	}

	// 3. Debounced monitor pass against local httptest.Server (0 Telegram tokens -> no network calls)
	labMonMu.Lock()
	labMonState = map[string]*LabMonitorTarget{}
	labMonAlertLastMap = map[string]time.Time{}
	labMonAlertedDown = map[string]bool{}
	labMonMu.Unlock()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	cfg := LabMonitorConfig{
		Enabled:       true,
		IntervalSec:   60,
		CooldownMin:   30,
		AlertTelegram: true,
		Targets: []LabMonitorTarget{
			{ID: "t-local", Name: "Local Service", Type: "http", Address: srv.URL, Enabled: true},
		},
	}

	pass1 := runLabMonitorPass(cfg)
	if pass1[0].Status != "up" || pass1[0].ConsecutiveFails != 0 {
		t.Fatalf("pass 1 expected UP, got %+v", pass1[0])
	}

	// Stop server -> 1st failure must be debounced (no alert yet)
	srv.Close()
	pass2 := runLabMonitorPass(cfg)
	if pass2[0].Status != "down" || pass2[0].ConsecutiveFails != 1 || pass2[0].LastAlertAt != "" {
		t.Fatalf("pass 2 expected debounced fail #1 without alert, got %+v", pass2[0])
	}

	// 2nd consecutive failure triggers alert threshold
	pass3 := runLabMonitorPass(cfg)
	if pass3[0].Status != "down" || pass3[0].ConsecutiveFails != 2 || pass3[0].LastAlertAt == "" {
		t.Fatalf("pass 3 expected fail #2 with LastAlertAt populated, got %+v", pass3[0])
	}
	firstAlertTs := pass3[0].LastAlertAt

	// 3rd failure within cooldown must NOT overwrite LastAlertAt
	pass4 := runLabMonitorPass(cfg)
	if pass4[0].ConsecutiveFails != 3 || pass4[0].LastAlertAt != firstAlertTs {
		t.Fatalf("pass 4 expected cooldown suppression, got %+v", pass4[0])
	}
}

func TestDownloadMediaClassificationAndDirectImage(t *testing.T) {
	// 1. Default normalization -> media_type
	if got := normalizeDownloadOutputStructure(""); got != "media_type" {
		t.Fatalf("empty structure = %q, want media_type", got)
	}
	if got := normalizeDownloadOutputStructure("unknown_mode"); got != "media_type" {
		t.Fatalf("unknown structure = %q, want media_type", got)
	}
	if got := normalizeDownloadOutputStructure("media_type_extractor"); got != "media_type_extractor" {
		t.Fatalf("media_type_extractor = %q", got)
	}

	// 2. Extension classification & direct image URL detection
	cases := map[string]string{
		"clip.mp4":   "Videos",
		"movie.MKV":  "Videos",
		"photo.jpg":  "Images",
		"shot.webp":  "Images",
		"pic.heic":   "Images",
		"song.mp3":   "Audio",
		"track.flac": "Audio",
		"doc.zip":    "Files",
	}
	for name, want := range cases {
		if got := classifyMediaDownloadFolder(name); got != want {
			t.Fatalf("classifyMediaDownloadFolder(%q) = %q, want %q", name, got, want)
		}
	}
	if !isDirectImageURLLikely("https://cdn.example.com/gallery/photo_01.jpg?width=1920") {
		t.Fatalf("expected direct .jpg URL to be detected")
	}
	if isDirectImageURLLikely("https://www.youtube.com/watch?v=dQw4w9WgXcQ") {
		t.Fatalf("expected YouTube video URL not to be treated as direct image")
	}

	// 3. media_type classification moves video -> Videos/, image -> Images/, audio -> Audio/ + collision dedup
	outDir := t.TempDir()
	tmpDir := filepath.Join(outDir, ".tmp-job1")
	_ = os.MkdirAll(tmpDir, 0755)

	vidSrc := filepath.Join(tmpDir, "demo.mp4")
	imgSrc := filepath.Join(tmpDir, "poster.png")
	audSrc := filepath.Join(tmpDir, "music.mp3")
	_ = os.WriteFile(vidSrc, []byte("MP4DATA"), 0644)
	_ = os.WriteFile(imgSrc, []byte("PNGDATA"), 0644)
	_ = os.WriteFile(audSrc, []byte("MP3DATA"), 0644)

	mainOut, allOut := classifyAndOrganizeDownloadOutputs(outDir, "media_type", "skip", "https://example.com/post", []string{vidSrc, imgSrc, audSrc})
	if len(allOut) != 3 {
		t.Fatalf("expected 3 organized outputs, got %v", allOut)
	}
	wantVid := filepath.Join(outDir, "Videos", "demo.mp4")
	wantImg := filepath.Join(outDir, "Images", "poster.png")
	wantAud := filepath.Join(outDir, "Audio", "music.mp3")
	if mainOut != wantVid || allOut[1] != wantImg || allOut[2] != wantAud {
		t.Fatalf("unexpected media_type layout: main=%q all=%v", mainOut, allOut)
	}
	// Collision dedup when overwrite is false
	dupVidSrc := filepath.Join(tmpDir, "demo.mp4")
	_ = os.WriteFile(dupVidSrc, []byte("MP4DATA_V2"), 0644)
	dedupMain, _ := classifyAndOrganizeDownloadOutputs(outDir, "media_type", "skip", "https://example.com/post", []string{dupVidSrc})
	if filepath.Base(dedupMain) != "demo (2).mp4" {
		t.Fatalf("expected collision dedup 'demo (2).mp4', got %q", dedupMain)
	}

	// 4. media_type_extractor preserves yt-dlp extractor subfolder & infers Facebook for social photos
	extStage := filepath.Join(outDir, ".tmp-job2", "TikTok")
	_ = os.MkdirAll(extStage, 0755)
	ttVid := filepath.Join(extStage, "dance.mp4")
	_ = os.WriteFile(ttVid, []byte("TIKTOK"), 0644)
	ttOut, _ := classifyAndOrganizeDownloadOutputs(outDir, "media_type_extractor", "skip", "https://www.tiktok.com/@u/video/123", []string{ttVid})
	if ttOut != filepath.Join(outDir, "Videos", "TikTok", "dance.mp4") {
		t.Fatalf("expected Videos/TikTok/dance.mp4, got %q", ttOut)
	}
	fbStage := filepath.Join(outDir, ".tmp-job3")
	_ = os.MkdirAll(fbStage, 0755)
	fbImg := filepath.Join(fbStage, "photo.jpg")
	_ = os.WriteFile(fbImg, []byte("JPG"), 0644)
	fbOut, _ := classifyAndOrganizeDownloadOutputs(outDir, "media_type_extractor", "skip", "https://www.facebook.com/share/p/abc", []string{fbImg})
	if fbOut != filepath.Join(outDir, "Images", "Facebook", "photo.jpg") {
		t.Fatalf("expected Images/Facebook/photo.jpg, got %q", fbOut)
	}

	// 5. tryDownloadDirectImageURL streams Content-Type: image/png and rejects text/html
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/page") {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not an image</html>"))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nFAKEPNGPAYLOAD"))
	}))
	defer imgSrv.Close()

	dlStage := filepath.Join(outDir, ".tmp-directimg")
	job := &DownloadJob{ID: "imgtest1"}
	gotMain, gotAll, err := tryDownloadDirectImageURL(context.Background(), imgSrv.URL+"/pic/sample", dlStage, job)
	if err != nil || len(gotAll) != 1 || !strings.HasSuffix(gotMain, ".png") {
		t.Fatalf("tryDownloadDirectImageURL failed: main=%q all=%v err=%v", gotMain, gotAll, err)
	}
	finalImg, _ := classifyAndOrganizeDownloadOutputs(outDir, "media_type", "skip", imgSrv.URL+"/pic/sample", gotAll)
	if filepath.Dir(finalImg) != filepath.Join(outDir, "Images") {
		t.Fatalf("expected downloaded direct image inside Images/, got %q", finalImg)
	}

	if _, _, htmlErr := tryDownloadDirectImageURL(context.Background(), imgSrv.URL+"/page", dlStage, job); htmlErr == nil {
		t.Fatalf("expected text/html URL to be rejected by tryDownloadDirectImageURL")
	}
}

func TestR3PStatusAndSetSystemControlTools(t *testing.T) {
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatalf("initSettingsDBAt failed: %v", err)
	}
	defer closeSettingsDB()

	// Seed synthetic GDrive state in RAM + BoltDB (with synthetic secret tokens that MUST NEVER leak!)
	gdriveConfigLock.Lock()
	origGDrive := currentGDriveCfg
	currentGDriveCfg = GDriveSyncConfig{
		Enabled:         true,
		Direction:       "two_way",
		IntervalMinutes: 30,
		FilesSynced:     1730,
		LastStatus:      "success",
		LocalDir:        "/mnt/sda1/Share/TestCloud",
		DriveFolderID:   "folder_test_id_123",
		AccessToken:     "FAKE_ACCESS_TOKEN_DO_NOT_LEAK",
		RefreshToken:    "FAKE_REFRESH_TOKEN_DO_NOT_LEAK",
		ClientSecret:    "FAKE_CLIENT_SECRET_DO_NOT_LEAK",
	}
	gdriveConfigLock.Unlock()
	defer func() {
		gdriveConfigLock.Lock()
		currentGDriveCfg = origGDrive
		gdriveConfigLock.Unlock()
	}()
	_ = saveGDriveConfigToFile()

	// 1. <r3p_status scope="gdrive" /> returns real live direction and redacts ALL OAuth secrets
	statusOut := formatR3PSystemStatusForTool("gdrive")
	if !strings.Contains(statusOut, "two_way") || !strings.Contains(statusOut, "1730") {
		t.Fatalf("expected live gdrive status with two_way & 1730, got:\n%s", statusOut)
	}
	if strings.Contains(statusOut, "FAKE_ACCESS_TOKEN") || strings.Contains(statusOut, "FAKE_REFRESH_TOKEN") || strings.Contains(statusOut, "FAKE_CLIENT_SECRET") {
		t.Fatalf("OAuth secret leaked in <r3p_status> output:\n%s", statusOut)
	}

	// 2. Targeted live context triggers on Cloud query, stays empty on unrelated photo query
	cloudCtx := buildTargetedLiveR3PContextForQuery(`kiểm tra "Hướng Đồng Bộ" của Cloud`)
	if !strings.Contains(cloudCtx, "two_way") {
		t.Fatalf("expected targeted live context for Cloud query, got: %q", cloudCtx)
	}
	if unrelated := buildTargetedLiveR3PContextForQuery("gửi cho tôi 3 ảnh đẹp"); unrelated != "" {
		t.Fatalf("expected empty targeted context for unrelated photo query, got: %q", unrelated)
	}

	// 3. <gdrive_set_direction> updates RAM + BoltDB and supports Vietnamese aliases
	msg, err := setGDriveSyncDirectionForTool("download_only")
	if err != nil || !strings.Contains(msg, "download_only") {
		t.Fatalf("setGDriveSyncDirectionForTool failed: msg=%q err=%v", msg, err)
	}
	var persistedGD GDriveSyncConfig
	if !settingsDBLoadJSON(bucketSettings, "gdrive_sync", "", &persistedGD) || persistedGD.Direction != "download_only" {
		t.Fatalf("expected download_only persisted in r3p.db, got %+v", persistedGD)
	}
	if _, err := setGDriveSyncDirectionForTool("Hai chiều"); err != nil {
		t.Fatalf("Vietnamese alias 'Hai chiều' failed: %v", err)
	}
	gdriveConfigLock.RLock()
	dirNow := currentGDriveCfg.Direction
	gdriveConfigLock.RUnlock()
	if dirNow != "two_way" {
		t.Fatalf("expected two_way after Vietnamese alias, got %q", dirNow)
	}

	// 4. <r3p_set> applies allowlisted settings, rejects secrets & passwordless WebDAV enable
	okOut, okErr := applyR3PSettingsForTool("gdrive.interval_minutes=60\ndownloader.output_structure=media_type_date\nlab.digest_hour=9\nai.fallback_enabled=true")
	if okErr != nil || !strings.Contains(okOut, "60 phút") || !strings.Contains(okOut, "media_type_date") {
		t.Fatalf("applyR3PSettingsForTool valid batch failed: out=%q err=%v", okOut, okErr)
	}
	if loadLabMonitorConfig().DigestHour != 9 {
		t.Fatalf("expected lab digest_hour=9 persisted")
	}
	if _, secErr := applyR3PSettingsForTool("webdav.password=123456"); secErr == nil {
		t.Fatalf("expected secret key webdav.password to be rejected")
	}
	saveWebDAVConfig(WebDAVConfig{Enabled: false, ReadOnly: true, Username: "r3p", Password: "", RootDir: "/mnt/sda1/Share"})
	if _, noPassErr := applyR3PSettingsForTool("webdav.enabled=true"); noPassErr == nil {
		t.Fatalf("expected webdav.enabled=true without password to be rejected")
	}

	// 5. executeAIToolBlocks gates and strips all 3 new tools when allowExec=false
	blocked := `<r3p_status scope="all" /><gdrive_set_direction>download_only</gdrive_set_direction><r3p_set>gdrive.enabled=false</r3p_set>Hi`
	evts, _, outs, clean := executeAIToolBlocks(blocked, false)
	if len(evts) != 0 || len(outs) != 0 || clean != "Hi" {
		t.Fatalf("expected tools blocked & stripped when allowExec=false, got evts=%d outs=%d clean=%q", len(evts), len(outs), clean)
	}
}

func TestAgentModelIdentityLabels(t *testing.T) {
	if got := formatTelegramAgentHeader("gemini", "gemini-3.1-flash-lite-preview", false); got != "✨ [Gemini 3.1 Flash Lite]" {
		t.Fatalf("primary gemini header = %q", got)
	}
	if got := formatTelegramAgentHeader("deepseek", "deepseek-chat", true); got != "🐋 [DeepSeek V3 · Dự phòng]" {
		t.Fatalf("fallback deepseek-chat header = %q", got)
	}
	if got := formatTelegramAgentHeader("deepseek", "deepseek-reasoner", true); got != "🐋 [DeepSeek R1 · Dự phòng]" {
		t.Fatalf("fallback deepseek-reasoner header = %q", got)
	}
	if got := formatTelegramAgentHeader("openai", "gpt-4o-mini", false); got != "🧠 [GPT-4o mini]" {
		t.Fatalf("openai header = %q", got)
	}
}

func TestTikTokPhotoSlideshowDownloader(t *testing.T) {
	if !isTikTokPhotoURLLikely("https://www.tiktok.com/@creator/photo/7707964126550691079?is_from_webapp=1") {
		t.Fatalf("expected TikTok /photo/ URL to be detected")
	}
	if isTikTokPhotoURLLikely("https://www.tiktok.com/@creator/video/7707964126550691079") {
		t.Fatalf("expected TikTok /video/ URL not to trigger /photo/ fast path")
	}
	if !isTikTokDomain("https://vt.tiktok.com/ZSY12345/") || isTikTokDomain("https://evil-tiktok.com/photo/1") {
		t.Fatalf("unexpected isTikTokDomain results")
	}

	// 1. Direct SSR JSON parser extracts title, author & all slide URLs
	ssrHTML := `<html><head></head><body><script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">` +
		`{"__DEFAULT_SCOPE__":{"webapp.video-detail":{"itemInfo":{"itemStruct":{"desc":"Summer Trip","author":{"uniqueId":"demo_user"},` +
		`"imagePost":{"images":[{"imageURL":{"urlList":["https://cdn.example.com/s1.jpg"]}},{"imageURL":{"urlList":["https://cdn.example.com/s2.webp"]}}]}}}}}}</script></body></html>`
	title, author, imgs := extractTikTokSSRImages(ssrHTML)
	if title != "Summer Trip" || author != "demo_user" || len(imgs) != 2 {
		t.Fatalf("SSR parse mismatch: title=%q author=%q imgs=%v", title, author, imgs)
	}

	// 2. Fallback TikWM JSON extractor + multi-slide download -> organized into Images/
	var srvURL string
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"msg":"success","data":{"id":"123","title":"Beach Album","author":{"unique_id":"traveler"},"images":["` + srvURL + `/slide1","` + srvURL + `/slide2"]}}`))
		case "/slide1":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("\xff\xd8\xffFAKEJPG1"))
		case "/slide2":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write([]byte("RIFFFAKEWEBP2"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()
	srvURL = mockSrv.URL

	origEp := tikwmAPIEndpoint
	tikwmAPIEndpoint = mockSrv.URL + "/api/"
	defer func() { tikwmAPIEndpoint = origEp }()

	t2, a2, imgs2, err := fetchTikWMPhotoAlbum(context.Background(), mockSrv.Client(), "https://www.tiktok.com/@traveler/photo/123")
	if err != nil || t2 != "Beach Album" || a2 != "traveler" || len(imgs2) != 2 {
		t.Fatalf("fetchTikWMPhotoAlbum failed: t=%q a=%q imgs=%v err=%v", t2, a2, imgs2, err)
	}

	outDir := t.TempDir()
	stage := filepath.Join(outDir, ".tmp-tt1")
	job := &DownloadJob{ID: "ttjob1"}
	// Disable SSR request delay by passing synthetic URL; client will hit mock TikWM fallback
	mainP, allP, dlErr := tryDownloadTikTokPhotoPost(context.Background(), "https://www.tiktok.com/@traveler/photo/123", stage, job)
	if dlErr != nil || len(allP) != 2 || mainP == "" {
		t.Fatalf("tryDownloadTikTokPhotoPost failed: main=%q all=%v err=%v", mainP, allP, dlErr)
	}
	finalMain, finalAll := classifyAndOrganizeDownloadOutputs(outDir, "media_type", "skip", "https://www.tiktok.com/@traveler/photo/123", allP)
	if len(finalAll) != 2 || filepath.Dir(finalMain) != filepath.Join(outDir, "Images") {
		t.Fatalf("expected 2 slides inside Images/, got main=%q all=%v", finalMain, finalAll)
	}
}

func TestNanoBananaImageEditAndOfflineTransform(t *testing.T) {
	// 1. Caption intent detection
	if ok, pr := isImageEditRequestCaption("/edit xóa phông phía sau"); !ok || pr != "xóa phông phía sau" {
		t.Fatalf("expected /edit prefix match, got ok=%v pr=%q", ok, pr)
	}
	if ok, _ := isImageEditRequestCaption("làm nét ảnh này và đổi sang phong cách anime"); !ok {
		t.Fatalf("expected Vietnamese edit caption to match")
	}
	if ok, _ := isImageEditRequestCaption("hóa đơn tiền điện tháng 12"); ok {
		t.Fatalf("expected plain receipt caption NOT to trigger image edit")
	}

	// 2. Setup temp BoltDB + temp USB storage + synthetic 40x20 PNG
	tmp := t.TempDir()
	if err := initSettingsDBAt(filepath.Join(tmp, "r3p.db")); err != nil {
		t.Fatalf("initSettingsDBAt failed: %v", err)
	}
	defer closeSettingsDB()

	origRoot := aiStorageIndexRoot
	aiStorageIndexRoot = tmp
	defer func() {
		aiStorageIndexRoot = origRoot
		invalidateStorageIndexCache()
		mediaTagsMu.Lock()
		mediaTagsReady = false
		mediaTagsCache = nil
		mediaTagsMu.Unlock()
	}()

	srcDir := filepath.Join(tmp, "Share", "Inbox", "Photos")
	_ = os.MkdirAll(srcDir, 0755)
	srcImgPath := filepath.Join(srcDir, "sample.png")
	srcImg := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			srcImg.Set(x, y, color.RGBA{R: 50, G: 120, B: 220, A: 255})
		}
	}
	var srcBuf bytes.Buffer
	_ = png.Encode(&srcBuf, srcImg)
	_ = os.WriteFile(srcImgPath, srcBuf.Bytes(), 0644)
	invalidateStorageIndexCache()

	// 3. Mock Gemini Image API: first model returns 404 -> automatic cascade to gemini-2.5-flash-image returns PNG
	outPNG64 := base64.StdEncoding.EncodeToString(srcBuf.Bytes())
	var sawAPIKeyHeader string
	calls := 0
	mockImgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		sawAPIKeyHeader = r.Header.Get("x-goog-api-key")
		if strings.Contains(r.URL.Path, "gemini-3.1-flash-image") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"model not found"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"Edited cleanly"},{"inlineData":{"mimeType":"image/png","data":"` + outPNG64 + `"}}]}}],"finishReason":"STOP"}`))
	}))
	defer mockImgSrv.Close()

	origImgBase := geminiImageBaseURL
	geminiImageBaseURL = mockImgSrv.URL
	defer func() { geminiImageBaseURL = origImgBase }()

	saveAIConfig(AIConfig{
		Provider:   "gemini",
		APIKey:     "FAKE_GEMINI_IMG_KEY_777",
		Model:      "gemini-3.1-flash-lite",
		ImageModel: "gemini-3.1-flash-image",
	})

	editRes, err := editOrGenerateImageAndSave("xóa nền đẹp", []string{"latest"}, "1:1")
	if err != nil {
		t.Fatalf("editOrGenerateImageAndSave failed: %v", err)
	}
	if sawAPIKeyHeader != "FAKE_GEMINI_IMG_KEY_777" {
		t.Fatalf("expected x-goog-api-key header, got %q", sawAPIKeyHeader)
	}
	if calls < 2 || editRes.Model != "gemini-2.5-flash-image" {
		t.Fatalf("expected cascade fallback to gemini-2.5-flash-image, got calls=%d model=%q", calls, editRes.Model)
	}
	if !strings.Contains(editRes.SavedPath, "AI_Edited") {
		t.Fatalf("expected saved path in AI_Edited/, got %q", editRes.SavedPath)
	}
	if _, statErr := os.Stat(filepath.FromSlash(editRes.SavedPath)); statErr != nil {
		t.Fatalf("saved edited image missing on disk: %v", statErr)
	}

	// 4. Pure-Go offline transform (rotate:90 swaps 80x40 -> 40x80, then resize max_dim 40 -> 20x40)
	trRes, trErr := transformImageOfflinePureGo(srcImgPath, "rotate:90,resize:40,format:jpg,compress:80")
	if trErr != nil {
		t.Fatalf("transformImageOfflinePureGo failed: %v", trErr)
	}
	trFile, _ := os.Open(filepath.FromSlash(trRes.SavedPath))
	defer trFile.Close()
	decCfg, decFmt, decErr := image.DecodeConfig(trFile)
	if decErr != nil || decFmt != "jpeg" || decCfg.Width != 20 || decCfg.Height != 40 {
		t.Fatalf("unexpected offline transform output: fmt=%q %dx%d err=%v", decFmt, decCfg.Width, decCfg.Height, decErr)
	}

	// 5. executeAIToolBlocks gates and strips image tools when allowExec=false OR when ImageEditEnabled=false
	blocked := `<image_edit path="latest" prompt="test" /><image_generate prompt="cat" /><image_transform path="latest" op="rotate:90" />Done`
	evts, _, outs, clean := executeAIToolBlocks(blocked, false)
	if len(evts) != 0 || len(outs) != 0 || clean != "Done" {
		t.Fatalf("expected image tools blocked when allowExec=false, got evts=%d outs=%d clean=%q", len(evts), len(outs), clean)
	}
	saveAIConfig(AIConfig{Provider: "gemini", ImageEditEnabled: false})
	evtsOff, _, outsOff, _ := executeAIToolBlocks(`<image_edit path="latest" prompt="test" />`, true)
	if len(evtsOff) != 1 || evtsOff[0].Success || !strings.Contains(strings.Join(outsOff, ""), "tạm tắt") {
		t.Fatalf("expected disabled image_edit notice when ImageEditEnabled=false, got evts=%+v outs=%v", evtsOff, outsOff)
	}
}
