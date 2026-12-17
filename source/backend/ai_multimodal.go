package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// MediaTagEntry stores searchable AI-generated metadata on USB (/mnt/sda1/.r3p-media-tags.json)
// so NAND flash receives zero writes during photo tagging or note summarization.
type MediaTagEntry struct {
	ID        string   `json:"id"`
	RelPath   string   `json:"rel_path"`
	FullPath  string   `json:"full_path"`
	Category  string   `json:"category"` // photo, document, note
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Tags      []string `json:"tags"`
	Source    string   `json:"source"`
	SizeBytes int64    `json:"size_bytes"`
	SHA256    string   `json:"sha256,omitempty"`
	CreatedAt string   `json:"created_at"`
}

type mediaTagsStore struct {
	UpdatedAt string          `json:"updated_at"`
	Entries   []MediaTagEntry `json:"entries"`
}

var (
	mediaTagsMu    sync.Mutex
	mediaTagsCache []MediaTagEntry
	mediaTagsReady bool

	reScriptStyle = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|<style[^>]*>.*?</style>|<noscript[^>]*>.*?</noscript>|<svg[^>]*>.*?</svg>|<iframe[^>]*>.*?</iframe>`)
	reHTMLTag     = regexp.MustCompile(`(?s)<[^>]+>`)
	reHTMLTitle   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMultiSpace  = regexp.MustCompile(`[ \t\r\f\v]+`)
	reMultiNL     = regexp.MustCompile(`\n{3,}`)
	reSlugUnsafe  = regexp.MustCompile(`[^a-z0-9-]+`)
)

func mediaTagsFilePath() string {
	root := strings.TrimSpace(aiStorageIndexRoot)
	if root == "" {
		root = "/mnt/sda1"
	}
	return filepath.Join(root, ".r3p-media-tags.json")
}

func loadMediaTagsLocked() []MediaTagEntry {
	if mediaTagsReady {
		return mediaTagsCache
	}
	mediaTagsCache = nil
	if raw, err := os.ReadFile(mediaTagsFilePath()); err == nil {
		var st mediaTagsStore
		if json.Unmarshal(raw, &st) == nil {
			mediaTagsCache = st.Entries
		}
	}
	mediaTagsReady = true
	return mediaTagsCache
}

func saveMediaTagsLocked() error {
	st := mediaTagsStore{
		UpdatedAt: time.Now().Format(time.RFC3339),
		Entries:   mediaTagsCache,
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	target := mediaTagsFilePath()
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func resetMediaTagsCache() {
	mediaTagsMu.Lock()
	defer mediaTagsMu.Unlock()
	mediaTagsCache = nil
	mediaTagsReady = false
}

func upsertMediaTagEntry(entry MediaTagEntry) error {
	mediaTagsMu.Lock()
	defer mediaTagsMu.Unlock()
	entries := loadMediaTagsLocked()
	if entry.ID == "" {
		entry.ID = "tag_" + randHex(6)
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = time.Now().Format("2006-01-02 15:04:05")
	}
	replaced := false
	for i := range entries {
		if entries[i].FullPath == entry.FullPath && entry.FullPath != "" {
			entries[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		entries = append([]MediaTagEntry{entry}, entries...)
		if len(entries) > 2000 {
			entries = entries[:2000]
		}
	}
	mediaTagsCache = entries
	return saveMediaTagsLocked()
}

func searchMediaTagEntries(query string, limit int) []MediaTagEntry {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	mediaTagsMu.Lock()
	entries := append([]MediaTagEntry{}, loadMediaTagsLocked()...)
	mediaTagsMu.Unlock()

	qFold := foldVietnameseText(strings.TrimSpace(query))
	if qFold == "" {
		if len(entries) > limit {
			return entries[:limit]
		}
		return entries
	}
	tokens := strings.Fields(qFold)
	type scored struct {
		entry MediaTagEntry
		score int
	}
	var hits []scored
	for _, e := range entries {
		hayTitle := foldVietnameseText(e.Title)
		hayTags := foldVietnameseText(strings.Join(e.Tags, " "))
		haySummary := foldVietnameseText(e.Summary)
		hayPath := foldVietnameseText(e.RelPath)
		score := 0
		if strings.Contains(hayTitle, qFold) {
			score += 10
		}
		if strings.Contains(hayTags, qFold) {
			score += 10
		}
		if strings.Contains(haySummary, qFold) {
			score += 6
		}
		for _, tok := range tokens {
			if len(tok) < 2 {
				continue
			}
			if strings.Contains(hayTags, tok) {
				score += 5
			}
			if strings.Contains(hayTitle, tok) {
				score += 4
			}
			if strings.Contains(haySummary, tok) {
				score += 3
			}
			if strings.Contains(hayPath, tok) {
				score += 2
			}
		}
		if score > 0 {
			hits = append(hits, scored{entry: e, score: score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].entry.CreatedAt > hits[j].entry.CreatedAt
	})
	out := make([]MediaTagEntry, 0, minInt(len(hits), limit))
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].entry)
	}
	return out
}

func slugifyVietnamese(s string, maxLen int) string {
	folded := foldVietnameseText(strings.TrimSpace(s))
	folded = strings.ReplaceAll(folded, " ", "-")
	folded = reSlugUnsafe.ReplaceAllString(folded, "-")
	for strings.Contains(folded, "--") {
		folded = strings.ReplaceAll(folded, "--", "-")
	}
	folded = strings.Trim(folded, "-")
	if maxLen > 0 && len(folded) > maxLen {
		folded = strings.Trim(folded[:maxLen], "-")
	}
	if folded == "" {
		return "item"
	}
	return folded
}

// callVisionLLMAPI sends an image + instruction via OpenAI-compatible vision format (supported by Gemini OpenAI endpoint & GPT-4o).
func callVisionLLMAPI(cfg AIConfig, prompt, mimeType string, imgBytes []byte) (string, error) {
	if !hasUsablePrimaryAI(cfg) {
		return "", errors.New("chưa cấu hình API chính hỗ trợ Vision (Gemini/OpenAI)")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURLForProvider(cfg.Provider)
	}
	if err := validateAIBaseURL(baseURL); err != nil {
		return "", err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = defaultModelForProvider(cfg.Provider)
	}
	endpoint := baseURL
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	dataURI := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(imgBytes)
	payload := map[string]interface{}{
		"model":       model,
		"temperature": 0.2,
		"messages": []map[string]interface{}{
			{
				"role": "user",
				"content": []map[string]interface{}{
					{"type": "text", "text": prompt},
					{"type": "image_url", "image_url": map[string]string{"url": dataURI}},
				},
			},
		},
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	client := newAIHTTPClient(baseURL, 45*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New(strings.ReplaceAll(err.Error(), strings.TrimSpace(cfg.APIKey), "[REDACTED]"))
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("Vision API HTTP %d: %s", resp.StatusCode, strings.ReplaceAll(string(respBytes), strings.TrimSpace(cfg.APIKey), "[REDACTED]"))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", errors.New("invalid vision API response")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

// extractReadableTextFromHTML strips scripts/styles/tags cleanly in pure Go.
func extractReadableTextFromHTML(rawHTML string) (title string, cleanText string) {
	if m := reHTMLTitle.FindStringSubmatch(rawHTML); len(m) >= 2 {
		title = strings.TrimSpace(html.UnescapeString(reHTMLTag.ReplaceAllString(m[1], "")))
	}
	stripped := reScriptStyle.ReplaceAllString(rawHTML, " ")
	stripped = strings.ReplaceAll(stripped, "</p>", "\n")
	stripped = strings.ReplaceAll(stripped, "<br>", "\n")
	stripped = strings.ReplaceAll(stripped, "<br/>", "\n")
	stripped = strings.ReplaceAll(stripped, "</div>", "\n")
	stripped = strings.ReplaceAll(stripped, "</li>", "\n")
	stripped = reHTMLTag.ReplaceAllString(stripped, " ")
	stripped = html.UnescapeString(stripped)
	stripped = reMultiSpace.ReplaceAllString(stripped, " ")
	var lines []string
	for _, ln := range strings.Split(stripped, "\n") {
		ln = strings.TrimSpace(ln)
		if len(ln) >= 2 {
			lines = append(lines, ln)
		}
	}
	cleanText = reMultiNL.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	return title, strings.TrimSpace(cleanText)
}

// summarizeWebURLAndSave fetches a public URL safely (SSRF-guarded), summarizes via LLM (Gemini -> DeepSeek failover),
// saves a clean Markdown note on /mnt/sda1/Share/Notes/, and indexes its tags.
func summarizeWebURLAndSave(rawURL string) (MediaTagEntry, string, error) {
	u := strings.TrimSpace(rawURL)
	if err := validateAIBaseURL(u); err != nil {
		return MediaTagEntry{}, "", fmt.Errorf("URL không hợp lệ hoặc bị chặn: %w", err)
	}
	if isLocalAIBaseURL(u) {
		return MediaTagEntry{}, "", errors.New("chặn truy cập URL nội bộ/loopback vì lý do bảo mật SSRF")
	}
	client := newAIHTTPClient(u, 25*time.Second)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return MediaTagEntry{}, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; R3P-MiniLab/1.3)")
	resp, err := client.Do(req)
	if err != nil {
		return MediaTagEntry{}, "", fmt.Errorf("không tải được URL: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return MediaTagEntry{}, "", fmt.Errorf("URL trả về HTTP %d", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1536*1024))
	if err != nil {
		return MediaTagEntry{}, "", err
	}
	title, readable := extractReadableTextFromHTML(string(bodyBytes))
	if len(readable) < 40 {
		return MediaTagEntry{}, "", errors.New("trang web không có đủ nội dung văn bản để tóm tắt (có thể yêu cầu JavaScript)")
	}
	if len(readable) > 12000 {
		readable = readable[:12000]
	}

	cfg := loadAIConfig()
	if !hasAnyConfiguredAIProvider(cfg) {
		return MediaTagEntry{}, "", errors.New("chưa cấu hình API Key AI (Gemini hoặc DeepSeek dự phòng)")
	}

	sysPrompt := "Bạn là trợ lý tóm tắt tài liệu tiếng Việt gọn gàng. Hãy tóm tắt bài viết dưới đây thành 4-6 gạch đầu dòng cốt lõi, dễ đọc. Ở dòng cuối cùng, ghi đúng định dạng: TAGS: tag1, tag2, tag3, tag4"
	userPrompt := fmt.Sprintf("Tiêu đề: %s\nURL: %s\n\nNội dung:\n%s", title, u, readable)
	summary, err := callLLMAPI(cfg, []map[string]string{
		{"role": "system", "content": sysPrompt},
		{"role": "user", "content": userPrompt},
	})
	if err != nil {
		return MediaTagEntry{}, "", err
	}
	summary = strings.TrimSpace(summary)

	// Extract tags from final TAGS: line if present
	var tags []string
	for _, ln := range strings.Split(summary, "\n") {
		trim := strings.TrimSpace(ln)
		if strings.HasPrefix(strings.ToUpper(trim), "TAGS:") {
			for _, tk := range strings.Split(trim[5:], ",") {
				tk = strings.TrimSpace(strings.Trim(tk, "#*`"))
				if tk != "" {
					tags = append(tags, tk)
				}
			}
		}
	}
	if title == "" {
		title = "Ghi chú web"
	}

	root := strings.TrimSpace(aiStorageIndexRoot)
	if root == "" {
		root = "/mnt/sda1"
	}
	notesDir := filepath.Join(root, "Share", "Notes")
	_ = os.MkdirAll(notesDir, 0755)
	fileName := fmt.Sprintf("%s-%s.md", time.Now().Format("20060102-1504"), slugifyVietnamese(title, 48))
	fullPath := filepath.Join(notesDir, fileName)
	mdContent := fmt.Sprintf("# %s\n\n- **Nguồn:** %s\n- **Lưu lúc:** %s\n- **Thẻ:** %s\n\n---\n\n%s\n",
		title, u, time.Now().Format("2006-01-02 15:04:05"), strings.Join(tags, ", "), summary)
	if err := os.WriteFile(fullPath, []byte(mdContent), 0644); err != nil {
		return MediaTagEntry{}, summary, fmt.Errorf("tóm tắt thành công nhưng lỗi ghi file: %w", err)
	}
	sumHex := sha256.Sum256([]byte(mdContent))
	relPath := filepath.ToSlash(filepath.Join("Share", "Notes", fileName))
	entry := MediaTagEntry{
		RelPath:   relPath,
		FullPath:  filepath.ToSlash(fullPath),
		Category:  "note",
		Title:     title,
		Summary:   summary,
		Tags:      tags,
		Source:    "web_summary",
		SizeBytes: int64(len(mdContent)),
		SHA256:    hex.EncodeToString(sumHex[:]),
	}
	_ = upsertMediaTagEntry(entry)
	invalidateStorageIndexCache()
	return entry, summary, nil
}

// downloadTelegramFileByID fetches a photo/document from Telegram Bot API directly to destPath (streaming, zero RAM spike).
func downloadTelegramFileByID(botToken, fileID, destPath string, maxBytes int64) (int64, string, error) {
	base := strings.TrimRight(telegramAPIBaseURL, "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	client := newTelegramHTTPClient(45 * time.Second)
	metaURL := fmt.Sprintf("%s/bot%s/getFile?file_id=%s", base, botToken, fileID)
	resp, err := client.Get(metaURL)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	metaBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	var meta struct {
		OK     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
			FileSize int64  `json:"file_size"`
		} `json:"result"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(metaBytes, &meta); err != nil || !meta.OK || meta.Result.FilePath == "" {
		return 0, "", fmt.Errorf("Telegram getFile lỗi: %s", meta.Description)
	}
	if maxBytes > 0 && meta.Result.FileSize > maxBytes {
		return 0, "", fmt.Errorf("tệp vượt giới hạn nhận %.1f MB", float64(maxBytes)/(1024*1024))
	}

	dlURL := fmt.Sprintf("%s/file/bot%s/%s", base, botToken, meta.Result.FilePath)
	dlResp, err := client.Get(dlURL)
	if err != nil {
		return 0, "", err
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode >= 300 {
		return 0, "", fmt.Errorf("tải tệp Telegram HTTP %d", dlResp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return 0, "", err
	}
	out, err := os.Create(destPath)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	n, cpErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(dlResp.Body, maxBytes+1))
	closeErr := out.Close()
	if cpErr != nil {
		_ = os.Remove(destPath)
		return 0, "", cpErr
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return 0, "", closeErr
	}
	if maxBytes > 0 && n > maxBytes {
		_ = os.Remove(destPath)
		return 0, "", fmt.Errorf("tệp vượt giới hạn nhận %.1f MB", float64(maxBytes)/(1024*1024))
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// processTelegramIncomingAttachment saves a photo/document sent via Telegram to /mnt/sda1/Share/Inbox
// and uses Gemini Vision / LLM to tag & summarize it automatically.
func processTelegramIncomingAttachment(botToken, chatID, fileID, origFileName, mimeType, caption string, isPhoto bool) string {
	root := strings.TrimSpace(aiStorageIndexRoot)
	if root == "" {
		root = "/mnt/sda1"
	}
	ext := strings.ToLower(filepath.Ext(origFileName))
	if isPhoto && ext == "" {
		ext = ".jpg"
	}
	subDir := "Docs"
	category := "document"
	if isPhoto || ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp" {
		subDir = "Photos"
		category = "photo"
		if mimeType == "" {
			mimeType = "image/jpeg"
		}
	}
	inboxDir := filepath.Join(root, "Share", "Inbox", subDir)
	stamp := time.Now().Format("20060102-150405")
	baseName := slugifyVietnamese(strings.TrimSuffix(origFileName, filepath.Ext(origFileName)), 40)
	if baseName == "item" {
		baseName = category
	}
	destPath := filepath.Join(inboxDir, fmt.Sprintf("%s-%s%s", stamp, baseName, ext))

	const maxInboundBytes = 20 << 20 // 20MB Telegram getFile cap
	size, sumHex, err := downloadTelegramFileByID(botToken, fileID, destPath, maxInboundBytes)
	if err != nil {
		return "❌ Không tải được tệp gửi từ Telegram: " + err.Error()
	}

	title := strings.TrimSpace(caption)
	if title == "" {
		title = filepath.Base(destPath)
	}
	summary := strings.TrimSpace(caption)
	var tags []string

	cfg := loadAIConfig()
	// If user sent a photo with an image-edit caption (e.g. "xóa nền", "/edit ...", "phong cách anime"),
	// immediately edit with Nano Banana AI and send the result back to Telegram!
	if category == "photo" {
		if wantEdit, editPrompt := isImageEditRequestCaption(caption); wantEdit && editPrompt != "" {
			invalidateStorageIndexCache()
			_ = sendR3pTelegramMsg(chatID, fmt.Sprintf("🍌 Đang chỉnh sửa ảnh bằng %s...\nYêu cầu: _%s_", formatImageModelLabel(cfg.ImageModel), editPrompt))
			sendR3pTelegramChatAction(chatID, "upload_photo")
			editRes, editErr := editOrGenerateImageAndSave(editPrompt, []string{destPath}, "")
			if editErr != nil {
				return fmt.Sprintf("📥 Đã lưu ảnh gốc tại `/mnt/sda1/%s`.\n❌ Lỗi chỉnh sửa ảnh AI: %v",
					strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(destPath, root)), "/"), editErr)
			}
			tgCap := fmt.Sprintf("%s\n✨ %s\n💾 /mnt/sda1/%s (%s)", editRes.ModelLabel, editPrompt, editRes.RelPath, fmtBytesHuman(editRes.SizeBytes))
			if _, sErr := sendTelegramSingleFile(chatID, editRes.SavedPath, "photo", tgCap, false, 0); sErr != nil {
				return fmt.Sprintf("✅ Đã chỉnh sửa ảnh bằng %s và lưu tại `/mnt/sda1/%s` (%s), nhưng lỗi gửi qua Telegram: %v",
					editRes.ModelLabel, editRes.RelPath, fmtBytesHuman(editRes.SizeBytes), sErr)
			}
			return ""
		}
	}
	if category == "photo" && size <= (6<<20) && hasUsablePrimaryAI(cfg) {
		if imgBytes, rErr := os.ReadFile(destPath); rErr == nil {
			visionPrompt := "Hãy nhìn ảnh này và trả lời DUY NHẤT 1 đối tượng JSON (không markdown) gồm: {\"title\":\"tiêu đề ngắn tiếng Việt dưới 40 ký tự\",\"summary\":\"mô tả ngắn gọn nội dung ảnh 1-2 câu tiếng Việt\",\"tags\":[\"tag1\",\"tag2\",\"tag3\",\"tag4\"]}"
			if caption != "" {
				visionPrompt += "\nGhi chú của người dùng: " + caption
			}
			if raw, vErr := callVisionLLMAPI(cfg, visionPrompt, mimeType, imgBytes); vErr == nil {
				cleaned := strings.TrimSpace(raw)
				if idx := strings.Index(cleaned, "{"); idx >= 0 {
					if end := strings.LastIndex(cleaned, "}"); end > idx {
						cleaned = cleaned[idx : end+1]
					}
				}
				var parsed struct {
					Title   string   `json:"title"`
					Summary string   `json:"summary"`
					Tags    []string `json:"tags"`
				}
				if json.Unmarshal([]byte(cleaned), &parsed) == nil {
					if strings.TrimSpace(parsed.Title) != "" {
						title = strings.TrimSpace(parsed.Title)
						// Rename file cleanly using AI title
						niceName := fmt.Sprintf("%s-%s%s", stamp, slugifyVietnamese(title, 44), ext)
						nicePath := filepath.Join(inboxDir, niceName)
						if os.Rename(destPath, nicePath) == nil {
							destPath = nicePath
						}
					}
					if strings.TrimSpace(parsed.Summary) != "" {
						summary = strings.TrimSpace(parsed.Summary)
					}
					tags = parsed.Tags
				}
			}
		}
	} else if (ext == ".txt" || ext == ".md" || ext == ".csv" || ext == ".log" || ext == ".json") && size <= (512<<10) && hasAnyConfiguredAIProvider(cfg) {
		if rawBytes, rErr := os.ReadFile(destPath); rErr == nil {
			content := string(rawBytes)
			if len(content) > 10000 {
				content = content[:10000]
			}
			if llmSum, lErr := callLLMAPI(cfg, []map[string]string{
				{"role": "system", "content": "Tóm tắt ngắn gọn tệp tài liệu sau bằng tiếng Việt (3-5 gạch đầu dòng). Dòng cuối ghi: TAGS: tag1, tag2, tag3"},
				{"role": "user", "content": content},
			}); lErr == nil {
				summary = strings.TrimSpace(llmSum)
				for _, ln := range strings.Split(summary, "\n") {
					tr := strings.TrimSpace(ln)
					if strings.HasPrefix(strings.ToUpper(tr), "TAGS:") {
						for _, tk := range strings.Split(tr[5:], ",") {
							tk = strings.TrimSpace(tk)
							if tk != "" {
								tags = append(tags, tk)
							}
						}
					}
				}
			}
		}
	}

	relPath := filepath.ToSlash(strings.TrimPrefix(destPath, root))
	relPath = strings.TrimPrefix(relPath, "/")
	entry := MediaTagEntry{
		RelPath:   relPath,
		FullPath:  filepath.ToSlash(destPath),
		Category:  category,
		Title:     title,
		Summary:   summary,
		Tags:      tags,
		Source:    "telegram",
		SizeBytes: size,
		SHA256:    sumHex,
	}
	_ = upsertMediaTagEntry(entry)
	invalidateStorageIndexCache()

	var b strings.Builder
	fmt.Fprintf(&b, "📥 Đã lưu vào `/mnt/sda1/%s` (%s)\n", relPath, fmtBytesHuman(size))
	if title != "" && title != filepath.Base(destPath) {
		fmt.Fprintf(&b, "🏷️ **Tiêu đề:** %s\n", title)
	}
	if len(tags) > 0 {
		fmt.Fprintf(&b, "🔖 **Thẻ tìm kiếm:** %s\n", strings.Join(tags, ", "))
	}
	if summary != "" {
		fmt.Fprintf(&b, "📝 **Tóm tắt:** %s", summary)
	}
	return strings.TrimSpace(b.String())
}

// DuplicateFileGroup represents 2+ byte-identical files (verified via 2-phase Size -> SHA-256).
type DuplicateFileGroup struct {
	SHA256       string   `json:"sha256"`
	SizeBytes    int64    `json:"size_bytes"`
	WastedBytes  int64    `json:"wasted_bytes"`
	Files        []string `json:"files"`
}

type DuplicateScanResult struct {
	Root               string               `json:"root"`
	ScannedFiles       int                  `json:"scanned_files"`
	DuplicateGroups    []DuplicateFileGroup `json:"duplicate_groups"`
	TotalDuplicateCopy int                  `json:"total_duplicate_copies"`
	TotalWastedBytes   int64                `json:"total_wasted_bytes"`
	TotalWastedHuman   string               `json:"total_wasted_human"`
}

func hashFileStreamingSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 32*1024)
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// findStorageDuplicates performs a memory-safe 2-phase duplicate scan (Size bucket -> streaming SHA-256).
// Strictly read-only: never deletes any user data automatically.
func findStorageDuplicates(targetPath string, minBytes int64, maxGroups int) DuplicateScanResult {
	if minBytes <= 0 {
		minBytes = 10 * 1024 // default 10 KB
	}
	if maxGroups <= 0 || maxGroups > 50 {
		maxGroups = 20
	}
	snap := getStorageIndexSnapshot(false)
	root := snap.Root
	prefix := ""
	if strings.TrimSpace(targetPath) != "" {
		if resolved, isDir, err := resolveStorageTarget(targetPath, snap); err == nil && isDir {
			prefix = filepath.ToSlash(resolved)
		}
	}
	if prefix == "" {
		prefix = filepath.ToSlash(root)
	}

	bySize := make(map[int64][]StorageFileEntry)
	scanned := 0
	for _, f := range snap.Files {
		fullSlash := filepath.ToSlash(f.Path)
		if !strings.HasPrefix(fullSlash, prefix) {
			continue
		}
		if f.Size < minBytes {
			continue
		}
		scanned++
		bySize[f.Size] = append(bySize[f.Size], f)
	}

	var groups []DuplicateFileGroup
	var totalWasted int64
	totalCopies := 0
	for sz, candidates := range bySize {
		if len(candidates) < 2 {
			continue
		}
		byHash := make(map[string][]string)
		for _, c := range candidates {
			if sum, err := hashFileStreamingSHA256(filepath.FromSlash(c.Path)); err == nil {
				byHash[sum] = append(byHash[sum], filepath.ToSlash(c.Path))
			}
		}
		for sum, paths := range byHash {
			if len(paths) < 2 {
				continue
			}
			sort.Strings(paths)
			wasted := sz * int64(len(paths)-1)
			totalWasted += wasted
			totalCopies += len(paths) - 1
			groups = append(groups, DuplicateFileGroup{
				SHA256:      sum[:16],
				SizeBytes:   sz,
				WastedBytes: wasted,
				Files:       paths,
			})
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].WastedBytes > groups[j].WastedBytes
	})
	if len(groups) > maxGroups {
		groups = groups[:maxGroups]
	}
	return DuplicateScanResult{
		Root:               prefix,
		ScannedFiles:       scanned,
		DuplicateGroups:    groups,
		TotalDuplicateCopy: totalCopies,
		TotalWastedBytes:   totalWasted,
		TotalWastedHuman:   fmtBytesHuman(totalWasted),
	}
}

func formatDuplicatesForTool(res DuplicateScanResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Quét trùng lặp (chỉ đọc) tại %s (%d tệp >= ngưỡng):\n", res.Root, res.ScannedFiles)
	if len(res.DuplicateGroups) == 0 {
		b.WriteString("Không tìm thấy tệp trùng lặp nào.")
		return b.String()
	}
	fmt.Fprintf(&b, "Tìm thấy %d nhóm (%d bản sao dư, có thể tiết kiệm %s):\n",
		len(res.DuplicateGroups), res.TotalDuplicateCopy, res.TotalWastedHuman)
	for i, g := range res.DuplicateGroups {
		fmt.Fprintf(&b, "%d. [%s · %s mỗi file · dư %s]\n", i+1, g.SHA256, fmtBytesHuman(g.SizeBytes), fmtBytesHuman(g.WastedBytes))
		for _, p := range g.Files {
			fmt.Fprintf(&b, "   - %s\n", p)
		}
	}
	return strings.TrimSpace(b.String())
}

func formatTopStorageDirsForTool(limit int) string {
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	snap := getStorageIndexSnapshot(false)
	dirs := append([]StorageDirSummary{}, snap.Dirs...)
	sort.Slice(dirs, func(i, j int) bool {
		return dirs[i].RecursiveBytes > dirs[j].RecursiveBytes
	})
	var b strings.Builder
	fmt.Fprintf(&b, "Top thư mục nặng nhất trên %s (tổng %d tệp, %s):\n", snap.Root, snap.TotalFiles, fmtBytesHuman(snap.TotalBytes))
	shown := 0
	for _, d := range dirs {
		if d.RelPath == "" || d.RelPath == "." || d.RecursiveBytes == 0 {
			continue
		}
		fmt.Fprintf(&b, "- %s: %s (%d tệp)\n", d.RelPath, fmtBytesHuman(d.RecursiveBytes), d.RecursiveFiles)
		shown++
		if shown >= limit {
			break
		}
	}
	if shown == 0 {
		b.WriteString("(Chưa có thư mục chứa dữ liệu)")
	}
	return strings.TrimSpace(b.String())
}

// REST handlers for Media Tags, URL Summarizer & Duplicate Finder
func handleAIMediaTags(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	hits := searchMediaTagEntries(q, 30)
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"query":   q,
		"count":   len(hits),
		"entries": hits,
	})
}

func handleAISummarizeURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
		writeJSON(w, http.StatusBadRequest, false, "missing url")
		return
	}
	entry, summary, err := summarizeWebURLAndSave(body.URL)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, false, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"entry":   entry,
		"summary": summary,
	})
}

func handleNASDuplicates(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	path := r.URL.Query().Get("path")
	res := findStorageDuplicates(path, 10*1024, 30)
	writeJSON(w, http.StatusOK, true, res)
}
