package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	telegramMaxBotFileBytes    int64 = 50 * 1024 * 1024
	telegramSafeArchiveBytes   int64 = 49*1024*1024 + 512*1024
	telegramMaxPhotoBytes      int64 = 10 * 1024 * 1024
	telegramDefaultSplitPartMB       = 45
	telegramMaxSplitParts            = 12
	telegramMaxArchiveRawBytes int64 = 150 * 1024 * 1024
	telegramMaxAlbumBatchSize        = 10
	telegramMaxSendBatchFiles        = 20
)

// Overridable in unit tests so we can verify multipart uploads against httptest.
var telegramAPIBaseURL = "https://api.telegram.org"

type telegramAPIResp struct {
	OK          bool   `json:"ok"`
	ErrorCode   int    `json:"error_code"`
	Description string `json:"description"`
}

func resolveTelegramBotCredentials(chatID string) (string, string, error) {
	dlMu.Lock()
	tok := strings.TrimSpace(dlConfig.TelegramBotToken)
	allowed := strings.TrimSpace(dlConfig.TelegramAllowedChatId)
	dlMu.Unlock()

	if tok == "" {
		tok = strings.TrimSpace(telegramDownloader.currentToken())
	}
	if tok == "" {
		return "", "", errors.New("chưa cấu hình Telegram Bot Token")
	}

	cid := strings.TrimSpace(chatID)
	if cid == "" && allowed != "" {
		fields := strings.FieldsFunc(allowed, func(r rune) bool {
			return r == ',' || r == ' ' || r == ';' || r == '|'
		})
		if len(fields) > 0 {
			cid = strings.TrimSpace(fields[0])
		}
	}
	if cid == "" {
		return "", "", errors.New("chưa xác định được Telegram Chat ID đích")
	}
	return tok, cid, nil
}

func telegramAllowedSendRoots() []string {
	roots := []string{
		aiStorageIndexRoot,
		"/mnt/sda1",
		"/overlay/downloads",
		"/tmp",
	}
	if tmp := strings.TrimSpace(os.TempDir()); tmp != "" {
		roots = append(roots, tmp)
	}
	seen := map[string]struct{}{}
	var out []string
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		clean := filepath.Clean(r)
		candidates := []string{clean}
		if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
			candidates = append(candidates, filepath.Clean(resolved))
		}
		for _, c := range candidates {
			slash := filepath.ToSlash(c)
			if _, ok := seen[slash]; !ok {
				seen[slash] = struct{}{}
				out = append(out, slash)
			}
		}
	}
	return out
}

func isPathInsideRoot(targetSlash, rootSlash string) bool {
	if targetSlash == rootSlash {
		return true
	}
	if rootSlash == "/" {
		return false
	}
	return strings.HasPrefix(targetSlash, rootSlash+"/")
}

func isBlockedTelegramFileName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "r3p.db", "r3p.db.lock", "r3p.db-wal", "r3p.db-shm",
		"api-token", "api.key", "uhttpd.key", "shadow", "passwd",
		"credentials.txt", "telegram.json", "ai_config.json",
		"ai_sessions.json", "ai_memory.json", "gdrive_sync.json",
		"downloader.json", "downloader-cookies.txt", "aria2-rpc-token",
		storageIndexFileName:
		return true
	}
	return strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".pem")
}

// validateTelegramSendPath enforces strict allowlisted directories (/mnt/sda1,
// /overlay/downloads, /tmp) and resolves symlinks so sensitive system files
// can never be exfiltrated via Telegram.
func validateTelegramSendPath(rawPath string) (string, os.FileInfo, error) {
	p := strings.TrimSpace(strings.Trim(rawPath, `"'`))
	if p == "" || strings.ContainsRune(p, '\x00') {
		return "", nil, errors.New("đường dẫn tệp trống hoặc không hợp lệ")
	}
	for _, seg := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if seg == ".." {
			return "", nil, fmt.Errorf("không cho phép '..' trong đường dẫn: %s", p)
		}
	}

	nativePath := filepath.Clean(filepath.FromSlash(p))
	cleanSlash := filepath.ToSlash(nativePath)
	if isSensitiveExplorerPath(cleanSlash) || isBlockedTelegramFileName(filepath.Base(nativePath)) {
		return "", nil, fmt.Errorf("từ chối gửi tệp nhạy cảm của hệ thống: %s", cleanSlash)
	}

	resolvedNative, err := filepath.EvalSymlinks(nativePath)
	if err != nil {
		return "", nil, fmt.Errorf("không tìm thấy đường dẫn %s: %w", cleanSlash, err)
	}
	resolvedSlash := filepath.ToSlash(filepath.Clean(resolvedNative))
	if isSensitiveExplorerPath(resolvedSlash) || isBlockedTelegramFileName(filepath.Base(resolvedNative)) {
		return "", nil, fmt.Errorf("từ chối gửi tệp nhạy cảm (qua symlink): %s", cleanSlash)
	}

	allowed := false
	for _, rootSlash := range telegramAllowedSendRoots() {
		if isPathInsideRoot(resolvedSlash, rootSlash) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", nil, fmt.Errorf("chỉ cho phép gửi tệp nằm trong %s, /overlay/downloads hoặc /tmp (đường dẫn bị chặn: %s)", aiStorageIndexRoot, cleanSlash)
	}

	st, err := os.Stat(resolvedNative)
	if err != nil {
		return "", nil, fmt.Errorf("không thể đọc thông tin tệp %s: %w", cleanSlash, err)
	}
	return resolvedNative, st, nil
}

func truncateTelegramCaption(s string) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= 1000 {
		return s
	}
	return string(runes[:997]) + "..."
}

func detectRouterAccessHosts() (string, string) {
	// 1. Prefer an active private non-loopback IPv4 (e.g., 192.168.1.7 on wwan or LAN IP).
	lanHost := ""
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, aErr := iface.Addrs()
			if aErr != nil {
				continue
			}
			for _, addr := range addrs {
				var ip net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				ip4 := ip.To4()
				if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
					continue
				}
				if ip4.IsPrivate() {
					// Prefer wwan/eth upstream IP if not default 192.168.2.1, else keep first private IP.
					if lanHost == "" || (lanHost == "192.168.2.1" && ip4.String() != "192.168.2.1") {
						lanHost = ip4.String()
					}
				}
			}
		}
	}
	if lanHost == "" {
		lanHost = getRouterLanIP()
	}

	ddnsHost := ""
	ddns := loadDDNSConfig()
	if ddns.Enabled && strings.TrimSpace(ddns.Domain) != "" {
		dom := strings.TrimSpace(ddns.Domain)
		if strings.EqualFold(ddns.Provider, "duckdns") && !strings.Contains(dom, ".") {
			dom += ".duckdns.org"
		}
		ddnsHost = dom
	}
	return lanHost, ddnsHost
}

func buildR3PFileViewLinks(filePath string) string {
	slashPath := filepath.ToSlash(filepath.Clean(filePath))
	lanHost, ddnsHost := detectRouterAccessHosts()
	isDir := false
	if st, err := os.Stat(filepath.FromSlash(slashPath)); err == nil && st.IsDir() {
		isDir = true
	}
	var lines []string
	if isDir {
		if lanHost != "" {
			lines = append(lines, fmt.Sprintf("- Mở File Explorer (LAN): https://%s:8443/files (thư mục: %s)", lanHost, slashPath))
		}
		if ddnsHost != "" {
			lines = append(lines, fmt.Sprintf("- Mở File Explorer (DDNS): https://%s:8443/files (thư mục: %s)", ddnsHost, slashPath))
		}
		return strings.Join(lines, "\n")
	}
	encoded := url.QueryEscape(slashPath)
	if lanHost != "" {
		lines = append(lines, fmt.Sprintf("- Link tải LAN: https://%s:8443/api/v1/explorer/raw?path=%s&download=1", lanHost, encoded))
	}
	if ddnsHost != "" {
		lines = append(lines, fmt.Sprintf("- Link tải DDNS: https://%s:8443/api/v1/explorer/raw?path=%s&download=1", ddnsHost, encoded))
	}
	return strings.Join(lines, "\n")
}

func resolveTelegramUploadEndpoint(filePath string, size int64, requestedMode string) (method, fieldName, chatAction string) {
	ext := strings.ToLower(filepath.Ext(filePath))
	mode := strings.ToLower(strings.TrimSpace(requestedMode))

	switch mode {
	case "document", "doc", "file", "archive":
		return "sendDocument", "document", "upload_document"
	case "photo", "image", "img":
		if size <= telegramMaxPhotoBytes && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp") {
			return "sendPhoto", "photo", "upload_photo"
		}
		return "sendDocument", "document", "upload_document"
	case "video", "vid":
		return "sendVideo", "video", "upload_video"
	case "audio", "music":
		return "sendAudio", "audio", "upload_document"
	}

	// Auto-detect by extension
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
		if size <= telegramMaxPhotoBytes {
			return "sendPhoto", "photo", "upload_photo"
		}
		return "sendDocument", "document", "upload_document"
	case ".gif":
		return "sendAnimation", "animation", "upload_video"
	case ".mp4", ".mov", ".m4v":
		return "sendVideo", "video", "upload_video"
	case ".mp3", ".m4a", ".ogg", ".flac", ".wav", ".aac", ".opus":
		return "sendAudio", "audio", "upload_document"
	default:
		return "sendDocument", "document", "upload_document"
	}
}

func sendTelegramChatActionWithToken(tok, chatID, action string) {
	if tok == "" || chatID == "" || action == "" {
		return
	}
	payload, _ := json.Marshal(map[string]string{"chat_id": chatID, "action": action})
	client := newTelegramHTTPClient(5 * time.Second)
	resp, err := client.Post(telegramAPIBaseURL+"/bot"+tok+"/sendChatAction", "application/json", strings.NewReader(string(payload)))
	if err == nil && resp != nil {
		resp.Body.Close()
	}
}

func streamTelegramMultipartReader(tok, method, chatID, fieldName, fileName string, src io.Reader, extraFields map[string]string) error {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	writeErrCh := make(chan error, 1)
	go func() {
		var wErr error
		defer func() {
			if cErr := mw.Close(); cErr != nil && wErr == nil {
				wErr = cErr
			}
			if wErr != nil {
				_ = pw.CloseWithError(wErr)
			} else {
				_ = pw.Close()
			}
			writeErrCh <- wErr
		}()

		if err := mw.WriteField("chat_id", chatID); err != nil {
			wErr = err
			return
		}
		for k, v := range extraFields {
			if strings.TrimSpace(v) == "" {
				continue
			}
			if err := mw.WriteField(k, v); err != nil {
				wErr = err
				return
			}
		}
		part, err := mw.CreateFormFile(fieldName, fileName)
		if err != nil {
			wErr = err
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			wErr = err
			return
		}
	}()

	endpoint := fmt.Sprintf("%s/bot%s/%s", strings.TrimRight(telegramAPIBaseURL, "/"), tok, method)
	req, err := http.NewRequest(http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		<-writeErrCh
		return errors.New(sanitizeTelegramError(tok, err))
	}
	req.Header.Set("Content-Type", contentType)

	client := newTelegramHTTPClient(180 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		_ = pr.Close()
		<-writeErrCh
		return errors.New(sanitizeTelegramError(tok, err))
	}
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	resp.Body.Close()
	wErr := <-writeErrCh
	if wErr != nil {
		return errors.New(sanitizeTelegramError(tok, wErr))
	}

	var tgResp telegramAPIResp
	_ = json.Unmarshal(bodyBytes, &tgResp)
	if resp.StatusCode >= 300 || !tgResp.OK {
		if tgResp.Description != "" {
			return fmt.Errorf("Telegram %s HTTP %d (%d): %s", method, resp.StatusCode, tgResp.ErrorCode, tgResp.Description)
		}
		return fmt.Errorf("Telegram %s HTTP %d", method, resp.StatusCode)
	}
	return nil
}

// sendTelegramSingleFile streams one validated local file to Telegram.
// If size > 50MB and allowSplit == false, returns a friendly report with R3P view links.
func sendTelegramSingleFile(chatID, rawPath, mode, caption string, allowSplit bool, splitPartMB int) (string, error) {
	tok, cid, err := resolveTelegramBotCredentials(chatID)
	if err != nil {
		return "", err
	}

	resolved, st, err := validateTelegramSendPath(rawPath)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s là thư mục; hãy dùng <telegram_send_archive> để nén hoặc thêm thuộc tính type/random/latest", filepath.ToSlash(resolved))
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s không phải tệp tin thông thường", filepath.ToSlash(resolved))
	}

	slashPath := filepath.ToSlash(resolved)
	baseName := filepath.Base(resolved)
	size := st.Size()

	if size == 0 {
		return "", fmt.Errorf("tệp %s có dung lượng 0 byte, Telegram không cho phép gửi tệp rỗng", baseName)
	}

	if size > telegramMaxBotFileBytes {
		if allowSplit {
			return sendTelegramSplitFile(cid, resolved, splitPartMB, caption)
		}
		links := buildR3PFileViewLinks(slashPath)
		return fmt.Sprintf(
			"OVERSIZE: Tệp %s có dung lượng %s, vượt giới hạn 50 MB của Telegram Bot API nên không gửi trực tiếp được.\nĐường dẫn trên R3P: %s\n%s\nGợi ý: Nếu người dùng yêu cầu chia nhỏ, có thể dùng <telegram_split_send path=%q part_mb=\"45\" /> để cắt thành từng phần ~45 MB.",
			baseName, fmtBytesHuman(size), slashPath, links, slashPath,
		), nil
	}

	method, fieldName, action := resolveTelegramUploadEndpoint(resolved, size, mode)
	sendTelegramChatActionWithToken(tok, cid, action)

	uploadOnce := func(m, fName string) error {
		f, oErr := os.Open(resolved)
		if oErr != nil {
			return oErr
		}
		defer f.Close()
		extra := map[string]string{}
		if c := truncateTelegramCaption(caption); c != "" {
			extra["caption"] = c
		}
		if m == "sendVideo" {
			extra["supports_streaming"] = "true"
		}
		return streamTelegramMultipartReader(tok, m, cid, fName, baseName, f, extra)
	}

	if uErr := uploadOnce(method, fieldName); uErr != nil {
		// Automatic fallback to sendDocument when Telegram rejects media dimensions/codec.
		if method != "sendDocument" && strings.Contains(uErr.Error(), "HTTP 400") {
			sendTelegramChatActionWithToken(tok, cid, "upload_document")
			if fbErr := uploadOnce("sendDocument", "document"); fbErr == nil {
				return fmt.Sprintf("OK: Đã gửi %s (%s) qua Telegram (sendDocument fallback).", baseName, fmtBytesHuman(size)), nil
			}
		}
		return "", uErr
	}

	return fmt.Sprintf("OK: Đã gửi %s (%s) qua Telegram (%s).", baseName, fmtBytesHuman(size), method), nil
}

// sendTelegramSplitFile splits a >50MB file into ~45MB parts on the fly via io.SectionReader
// (zero extra /tmp or NAND disk usage) and uploads each part sequentially via sendDocument.
func sendTelegramSplitFile(chatID, rawPath string, partMB int, caption string) (string, error) {
	tok, cid, err := resolveTelegramBotCredentials(chatID)
	if err != nil {
		return "", err
	}
	resolved, st, err := validateTelegramSendPath(rawPath)
	if err != nil {
		return "", err
	}
	if st.IsDir() || !st.Mode().IsRegular() {
		return "", fmt.Errorf("chỉ hỗ trợ chia nhỏ tệp tin thông thường: %s", filepath.ToSlash(resolved))
	}

	if partMB <= 0 {
		partMB = telegramDefaultSplitPartMB
	}
	if partMB < 5 {
		partMB = 5
	}
	if partMB > 48 {
		partMB = 48
	}
	chunkBytes := int64(partMB) * 1024 * 1024
	totalSize := st.Size()
	totalParts := int((totalSize + chunkBytes - 1) / chunkBytes)
	if totalParts <= 1 {
		return sendTelegramSingleFile(cid, resolved, "document", caption, false, partMB)
	}
	if totalParts > telegramMaxSplitParts {
		links := buildR3PFileViewLinks(filepath.ToSlash(resolved))
		return fmt.Sprintf(
			"OVERSIZE: Tệp %s (%s) cần chia thành %d phần (vượt ngưỡng an toàn %d phần). Hãy tải trực tiếp qua R3P:\nĐường dẫn: %s\n%s",
			filepath.Base(resolved), fmtBytesHuman(totalSize), totalParts, telegramMaxSplitParts, filepath.ToSlash(resolved), links,
		), nil
	}

	f, err := os.Open(resolved)
	if err != nil {
		return "", err
	}
	defer f.Close()

	baseName := filepath.Base(resolved)
	for i := 0; i < totalParts; i++ {
		offset := int64(i) * chunkBytes
		partLen := chunkBytes
		if offset+partLen > totalSize {
			partLen = totalSize - offset
		}
		partName := fmt.Sprintf("%s.part%03d", baseName, i+1)
		partCaption := fmt.Sprintf("Phần %d/%d — %s (%s)", i+1, totalParts, baseName, fmtBytesHuman(partLen))
		if i == 0 && strings.TrimSpace(caption) != "" {
			partCaption = strings.TrimSpace(caption) + "\n" + partCaption
		}
		if i == totalParts-1 {
			partCaption += fmt.Sprintf("\nGhép lại: cat %s.part* > %s", baseName, baseName)
		}

		sendTelegramChatActionWithToken(tok, cid, "upload_document")
		sr := io.NewSectionReader(f, offset, partLen)
		if uErr := streamTelegramMultipartReader(tok, "sendDocument", cid, "document", partName, sr, map[string]string{
			"caption": truncateTelegramCaption(partCaption),
		}); uErr != nil {
			return "", fmt.Errorf("lỗi gửi phần %d/%d (%s): %w", i+1, totalParts, partName, uErr)
		}
	}

	return fmt.Sprintf("OK: Đã chia và gửi đủ %d/%d phần (~%d MB/phần) của tệp %s (%s) qua Telegram.", totalParts, totalParts, partMB, baseName, fmtBytesHuman(totalSize)), nil
}

type telegramAlbumItem struct {
	ResolvedPath string
	BaseName     string
	MediaType    string // "photo" or "video"
	Size         int64
}

func sendTelegramMediaGroupBatch(tok, chatID string, batch []telegramAlbumItem, caption string) error {
	if len(batch) == 0 {
		return nil
	}
	type inputMedia struct {
		Type              string `json:"type"`
		Media             string `json:"media"`
		Caption           string `json:"caption,omitempty"`
		SupportsStreaming bool   `json:"supports_streaming,omitempty"`
	}
	mediaList := make([]inputMedia, len(batch))
	for i, item := range batch {
		im := inputMedia{
			Type:  item.MediaType,
			Media: fmt.Sprintf("attach://file%d", i),
		}
		if item.MediaType == "video" {
			im.SupportsStreaming = true
		}
		if i == 0 && strings.TrimSpace(caption) != "" {
			im.Caption = truncateTelegramCaption(caption)
		}
		mediaList[i] = im
	}
	mediaJSON, err := json.Marshal(mediaList)
	if err != nil {
		return err
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	writeErrCh := make(chan error, 1)
	go func() {
		var wErr error
		defer func() {
			if cErr := mw.Close(); cErr != nil && wErr == nil {
				wErr = cErr
			}
			if wErr != nil {
				_ = pw.CloseWithError(wErr)
			} else {
				_ = pw.Close()
			}
			writeErrCh <- wErr
		}()

		if err := mw.WriteField("chat_id", chatID); err != nil {
			wErr = err
			return
		}
		if err := mw.WriteField("media", string(mediaJSON)); err != nil {
			wErr = err
			return
		}
		for i, item := range batch {
			f, oErr := os.Open(item.ResolvedPath)
			if oErr != nil {
				wErr = oErr
				return
			}
			part, pErr := mw.CreateFormFile(fmt.Sprintf("file%d", i), item.BaseName)
			if pErr != nil {
				f.Close()
				wErr = pErr
				return
			}
			_, cErr := io.Copy(part, f)
			f.Close()
			if cErr != nil {
				wErr = cErr
				return
			}
		}
	}()

	endpoint := fmt.Sprintf("%s/bot%s/sendMediaGroup", strings.TrimRight(telegramAPIBaseURL, "/"), tok)
	req, err := http.NewRequest(http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		<-writeErrCh
		return errors.New(sanitizeTelegramError(tok, err))
	}
	req.Header.Set("Content-Type", contentType)

	client := newTelegramHTTPClient(180 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		_ = pr.Close()
		<-writeErrCh
		return errors.New(sanitizeTelegramError(tok, err))
	}
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	resp.Body.Close()
	wErr := <-writeErrCh
	if wErr != nil {
		return errors.New(sanitizeTelegramError(tok, wErr))
	}

	var tgResp telegramAPIResp
	_ = json.Unmarshal(bodyBytes, &tgResp)
	if resp.StatusCode >= 300 || !tgResp.OK {
		if tgResp.Description != "" {
			return fmt.Errorf("Telegram sendMediaGroup HTTP %d (%d): %s", resp.StatusCode, tgResp.ErrorCode, tgResp.Description)
		}
		return fmt.Errorf("Telegram sendMediaGroup HTTP %d", resp.StatusCode)
	}
	return nil
}

// sendTelegramFileBatch sends 1..N validated files using sendMediaGroup (albums)
// for compatible photos/videos and individual uploads for remaining items.
func sendTelegramFileBatch(chatID string, rawPaths []string, mode, caption string, allowSplit bool, splitPartMB int) (string, error) {
	tok, cid, err := resolveTelegramBotCredentials(chatID)
	if err != nil {
		return "", err
	}
	if len(rawPaths) == 0 {
		return "", errors.New("không có tệp tin nào để gửi")
	}
	if len(rawPaths) > telegramMaxSendBatchFiles {
		rawPaths = rawPaths[:telegramMaxSendBatchFiles]
	}
	if len(rawPaths) == 1 {
		return sendTelegramSingleFile(cid, rawPaths[0], mode, caption, allowSplit, splitPartMB)
	}

	var albumItems []telegramAlbumItem
	var singlePaths []string
	var warnings []string

	forceSingle := strings.EqualFold(mode, "document") || strings.EqualFold(mode, "audio")
	for _, rp := range rawPaths {
		resolved, st, vErr := validateTelegramSendPath(rp)
		if vErr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", rp, vErr))
			continue
		}
		if st.IsDir() || !st.Mode().IsRegular() || st.Size() == 0 {
			warnings = append(warnings, fmt.Sprintf("%s: bỏ qua (không phải tệp hợp lệ)", rp))
			continue
		}
		ext := strings.ToLower(filepath.Ext(resolved))
		if !forceSingle {
			if (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp") && st.Size() <= telegramMaxPhotoBytes {
				albumItems = append(albumItems, telegramAlbumItem{
					ResolvedPath: resolved,
					BaseName:     filepath.Base(resolved),
					MediaType:    "photo",
					Size:         st.Size(),
				})
				continue
			}
			if (ext == ".mp4" || ext == ".mov" || ext == ".m4v") && st.Size() <= telegramMaxBotFileBytes {
				albumItems = append(albumItems, telegramAlbumItem{
					ResolvedPath: resolved,
					BaseName:     filepath.Base(resolved),
					MediaType:    "video",
					Size:         st.Size(),
				})
				continue
			}
		}
		singlePaths = append(singlePaths, resolved)
	}

	var sentNames []string
	var oversizeNotes []string

	// If only 1 album-eligible item exists, send via single-file path (Telegram sendMediaGroup requires 2..10 items).
	if len(albumItems) == 1 {
		singlePaths = append([]string{albumItems[0].ResolvedPath}, singlePaths...)
		albumItems = nil
	}

	for start := 0; start < len(albumItems); start += telegramMaxAlbumBatchSize {
		end := start + telegramMaxAlbumBatchSize
		if end > len(albumItems) {
			end = len(albumItems)
		}
		batch := albumItems[start:end]
		if len(batch) == 1 {
			singlePaths = append(singlePaths, batch[0].ResolvedPath)
			continue
		}
		batchCap := ""
		if start == 0 {
			batchCap = caption
		}
		sendTelegramChatActionWithToken(tok, cid, "upload_photo")
		if err := sendTelegramMediaGroupBatch(tok, cid, batch, batchCap); err != nil {
			// Graceful fallback: send items individually so one bad image doesn't fail the entire batch.
			for _, item := range batch {
				res, sErr := sendTelegramSingleFile(cid, item.ResolvedPath, "", "", allowSplit, splitPartMB)
				if sErr != nil {
					warnings = append(warnings, fmt.Sprintf("%s: %v", item.BaseName, sErr))
				} else if strings.HasPrefix(res, "OVERSIZE:") {
					oversizeNotes = append(oversizeNotes, res)
				} else {
					sentNames = append(sentNames, item.BaseName)
				}
			}
		} else {
			for _, item := range batch {
				sentNames = append(sentNames, item.BaseName)
			}
		}
		if end < len(albumItems) {
			time.Sleep(350 * time.Millisecond)
		}
	}

	for i, sp := range singlePaths {
		c := ""
		if i == 0 && len(albumItems) == 0 {
			c = caption
		}
		res, sErr := sendTelegramSingleFile(cid, sp, mode, c, allowSplit, splitPartMB)
		if sErr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", filepath.Base(sp), sErr))
		} else if strings.HasPrefix(res, "OVERSIZE:") {
			oversizeNotes = append(oversizeNotes, res)
		} else {
			sentNames = append(sentNames, filepath.Base(sp))
		}
	}

	if len(sentNames) == 0 && len(oversizeNotes) == 0 {
		return "", fmt.Errorf("không gửi được tệp nào: %s", strings.Join(warnings, "; "))
	}

	var b strings.Builder
	if len(sentNames) > 0 {
		fmt.Fprintf(&b, "OK: Đã gửi %d tệp qua Telegram (%s).", len(sentNames), strings.Join(sentNames, ", "))
	}
	if len(oversizeNotes) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(strings.Join(oversizeNotes, "\n"))
	}
	if len(warnings) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Lưu ý bỏ qua: " + strings.Join(warnings, "; "))
	}
	return strings.TrimSpace(b.String()), nil
}

func isAlreadyCompressedExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".mp4", ".mov", ".m4v", ".mkv", ".webm",
		".mp3", ".m4a", ".aac", ".ogg", ".zip", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".r3pbak":
		return true
	}
	return false
}

type archiveInputFile struct {
	FullPath  string
	EntryName string
	Size      int64
	ModTime   time.Time
	Mode      fs.FileMode
}

func collectFilesForArchive(rawPaths []string) ([]archiveInputFile, int64, string, error) {
	var collected []archiveInputFile
	var totalRaw int64
	defaultName := "r3p-archive"

	for idx, rp := range rawPaths {
		resolved, st, err := validateTelegramSendPath(rp)
		if err != nil {
			return nil, 0, "", err
		}
		if idx == 0 {
			defaultName = sanitizeArchiveBaseName(filepath.Base(resolved))
		}
		if !st.IsDir() {
			if !st.Mode().IsRegular() {
				continue
			}
			totalRaw += st.Size()
			if totalRaw > telegramMaxArchiveRawBytes {
				return nil, totalRaw, defaultName, fmt.Errorf("tổng dung lượng gốc vượt mức nén tạm an toàn (%s > %s)", fmtBytesHuman(totalRaw), fmtBytesHuman(telegramMaxArchiveRawBytes))
			}
			collected = append(collected, archiveInputFile{
				FullPath:  resolved,
				EntryName: filepath.Base(resolved),
				Size:      st.Size(),
				ModTime:   st.ModTime(),
				Mode:      st.Mode(),
			})
			continue
		}

		rootBase := filepath.Base(resolved)
		walkErr := filepath.WalkDir(resolved, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path != resolved && isIgnoredStorageDirName(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if isIgnoredStorageFileName(d.Name()) || isBlockedTelegramFileName(d.Name()) {
				return nil
			}
			info, iErr := d.Info()
			if iErr != nil || !info.Mode().IsRegular() {
				return nil
			}
			totalRaw += info.Size()
			if totalRaw > telegramMaxArchiveRawBytes {
				return fmt.Errorf("tổng dung lượng thư mục vượt mức nén tạm an toàn (%s > %s)", fmtBytesHuman(totalRaw), fmtBytesHuman(telegramMaxArchiveRawBytes))
			}
			rel, rErr := filepath.Rel(resolved, path)
			if rErr != nil {
				return nil
			}
			entryName := filepath.ToSlash(filepath.Join(rootBase, rel))
			collected = append(collected, archiveInputFile{
				FullPath:  path,
				EntryName: entryName,
				Size:      info.Size(),
				ModTime:   info.ModTime(),
				Mode:      info.Mode(),
			})
			return nil
		})
		if walkErr != nil {
			return nil, totalRaw, defaultName, walkErr
		}
	}

	if len(collected) == 0 {
		return nil, 0, defaultName, errors.New("không có tệp tin nào hợp lệ để nén")
	}
	return collected, totalRaw, defaultName, nil
}

func sanitizeArchiveBaseName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".tar.gz")
	name = strings.TrimSuffix(name, ".tgz")
	name = strings.TrimSuffix(name, ".zip")
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r < 32:
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ". _")
	if out == "" {
		return "r3p-archive"
	}
	return out
}

func buildZipArchive(destPath string, files []archiveInputFile) (int64, error) {
	out, err := os.Create(destPath)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(out)
	for _, item := range files {
		hdr := &zip.FileHeader{
			Name:     item.EntryName,
			Modified: item.ModTime,
		}
		if isAlreadyCompressedExt(item.EntryName) {
			hdr.Method = zip.Store
		} else {
			hdr.Method = zip.Deflate
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			return 0, err
		}
		src, err := os.Open(item.FullPath)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			return 0, err
		}
		_, cErr := io.Copy(w, src)
		src.Close()
		if cErr != nil {
			_ = zw.Close()
			_ = out.Close()
			return 0, cErr
		}
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		return 0, err
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	st, err := os.Stat(destPath)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

func buildTarGzArchive(destPath string, files []archiveInputFile) (int64, error) {
	out, err := os.Create(destPath)
	if err != nil {
		return 0, err
	}
	gw, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
	if err != nil {
		_ = out.Close()
		return 0, err
	}
	tw := tar.NewWriter(gw)
	for _, item := range files {
		hdr := &tar.Header{
			Name:    item.EntryName,
			Size:    item.Size,
			Mode:    int64(item.Mode.Perm()),
			ModTime: item.ModTime,
		}
		if hdr.Mode == 0 {
			hdr.Mode = 0644
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = out.Close()
			return 0, err
		}
		src, err := os.Open(item.FullPath)
		if err != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = out.Close()
			return 0, err
		}
		_, cErr := io.Copy(tw, src)
		src.Close()
		if cErr != nil {
			_ = tw.Close()
			_ = gw.Close()
			_ = out.Close()
			return 0, cErr
		}
	}
	if err := tw.Close(); err != nil {
		_ = gw.Close()
		_ = out.Close()
		return 0, err
	}
	if err := gw.Close(); err != nil {
		_ = out.Close()
		return 0, err
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	st, err := os.Stat(destPath)
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// sendTelegramArchive builds a .zip or .tar.gz archive in RAM /tmp using pure Go stdlib
// (no external zip binary needed) and sends it via Telegram if <= 50MB (or splits if requested).
func sendTelegramArchive(chatID string, rawPaths []string, format, customName, caption string, allowSplit bool, splitPartMB int) (string, error) {
	_, cid, err := resolveTelegramBotCredentials(chatID)
	if err != nil {
		return "", err
	}
	files, totalRaw, defName, err := collectFilesForArchive(rawPaths)
	if err != nil {
		return "", err
	}

	ext := ".zip"
	fmtLower := strings.ToLower(strings.TrimSpace(format))
	if fmtLower == "tar.gz" || fmtLower == "tgz" || fmtLower == "targz" {
		ext = ".tar.gz"
	}
	baseName := sanitizeArchiveBaseName(customName)
	if strings.TrimSpace(customName) == "" {
		baseName = defName
	}

	tmpDir, err := os.MkdirTemp("", "r3p-tg-archive-*")
	if err != nil {
		return "", fmt.Errorf("không thể tạo thư mục nén tạm: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, baseName+ext)
	var archiveSize int64
	if ext == ".tar.gz" {
		archiveSize, err = buildTarGzArchive(archivePath, files)
	} else {
		archiveSize, err = buildZipArchive(archivePath, files)
	}
	if err != nil {
		return "", fmt.Errorf("lỗi nén %s: %w", baseName+ext, err)
	}

	if archiveSize > telegramSafeArchiveBytes {
		if allowSplit {
			res, sErr := sendTelegramSplitFile(cid, archivePath, splitPartMB, caption)
			if sErr != nil {
				return "", sErr
			}
			return fmt.Sprintf("%s (đã nén %d tệp, tổng %s)", res, len(files), fmtBytesHuman(archiveSize)), nil
		}
		firstSource := filepath.ToSlash(filepath.Clean(rawPaths[0]))
		links := buildR3PFileViewLinks(firstSource)
		return fmt.Sprintf(
			"OVERSIZE: Gói nén %s (%d tệp, gốc %s -> sau nén %s) vượt giới hạn 50 MB của Telegram nên không thể gửi trực tiếp.\nĐường dẫn nguồn trên R3P: %s\n%s\nGợi ý: Người dùng có thể yêu cầu chia nhỏ gói nén thành từng phần ~45 MB hoặc chọn ít tệp hơn.",
			baseName+ext, len(files), fmtBytesHuman(totalRaw), fmtBytesHuman(archiveSize), firstSource, links,
		), nil
	}

	finalCap := strings.TrimSpace(caption)
	if finalCap == "" {
		finalCap = fmt.Sprintf("%s (%d tệp · %s)", baseName+ext, len(files), fmtBytesHuman(archiveSize))
	}
	res, sErr := sendTelegramSingleFile(cid, archivePath, "document", finalCap, false, 0)
	if sErr != nil {
		return "", sErr
	}
	return fmt.Sprintf("%s (%d tệp trong gói nén)", res, len(files)), nil
}
