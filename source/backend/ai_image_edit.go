package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultGeminiImageModel = "gemini-3.1-flash-image"
	maxInputImageEditBytes  = 15 * 1024 * 1024
	maxImageAPIRespBytes    = 25 * 1024 * 1024
)

var geminiImageBaseURL = "https://generativelanguage.googleapis.com/v1beta/models"

type ImageEditResult struct {
	SavedPath  string `json:"saved_path"`
	RelPath    string `json:"rel_path"`
	Model      string `json:"model"`
	ModelLabel string `json:"model_label"`
	SizeBytes  int64  `json:"size_bytes"`
	MimeType   string `json:"mime_type"`
	Caption    string `json:"caption,omitempty"`
}

func formatImageModelLabel(model string) string {
	ml := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(ml, "gemini-3.1-flash-lite-image"):
		return "🍌 Nano Banana 2 Lite (" + model + ")"
	case strings.HasPrefix(ml, "gemini-3.1-flash-image"):
		return "🍌 Nano Banana 2 (" + model + ")"
	case strings.HasPrefix(ml, "gemini-3-pro-image") || strings.Contains(ml, "nano-banana-pro"):
		return "🍌 Nano Banana Pro (" + model + ")"
	case strings.HasPrefix(ml, "gemini-2.5-flash-image"):
		return "🍌 Nano Banana (" + model + ")"
	case strings.Contains(ml, "nano-banana-3"):
		return "🍌 Nano Banana 3 (" + model + ")"
	case strings.Contains(ml, "nano-banana-2.1"):
		return "🍌 Nano Banana 2.1 (" + model + ")"
	case ml == "offline-go":
		return "🖼️ R3P Offline Image Engine"
	default:
		return "🍌 " + defaultIfEmpty(model, defaultGeminiImageModel)
	}
}

func resolveGeminiImageAPIKey(cfg AIConfig) (string, error) {
	if strings.EqualFold(strings.TrimSpace(cfg.Provider), "gemini") && strings.TrimSpace(cfg.APIKey) != "" {
		return strings.TrimSpace(cfg.APIKey), nil
	}
	if strings.EqualFold(strings.TrimSpace(cfg.FallbackProvider), "gemini") && strings.TrimSpace(cfg.FallbackAPIKey) != "" {
		return strings.TrimSpace(cfg.FallbackAPIKey), nil
	}
	// If provider wasn't explicitly named gemini but base URL points to Google Gemini, still use it.
	if strings.Contains(strings.ToLower(cfg.BaseURL), "generativelanguage.googleapis.com") && strings.TrimSpace(cfg.APIKey) != "" {
		return strings.TrimSpace(cfg.APIKey), nil
	}
	return "", errors.New("chưa có Google Gemini API Key (cần Gemini Key để dùng Nano Banana sửa/tạo ảnh AI)")
}

func detectImageMimeType(path string, data []byte) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	}
	if len(data) > 0 {
		ct := http.DetectContentType(data)
		if strings.HasPrefix(ct, "image/") {
			return ct
		}
	}
	return "image/jpeg"
}

func extFromImageMime(mimeType string) string {
	ml := strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.Contains(ml, "png"):
		return ".png"
	case strings.Contains(ml, "webp"):
		return ".webp"
	case strings.Contains(ml, "gif"):
		return ".gif"
	default:
		return ".jpg"
	}
}

func isValidAspectRatio(ar string) bool {
	switch strings.TrimSpace(ar) {
	case "1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "4:5", "5:4", "21:9":
		return true
	default:
		return false
	}
}

func aiEditedImagesDir() string {
	root := strings.TrimSpace(aiStorageIndexRoot)
	if root == "" {
		root = "/mnt/sda1"
	}
	dir := filepath.Join(root, "Share", "Downloads", "Images", "AI_Edited")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// findLatestEditableImage locates the newest photo in Inbox/Photos or Downloads/Images for quick "/edit <prompt>" use.
func findLatestEditableImage() (string, error) {
	snap := getStorageIndexSnapshot(false)
	var imgs []StorageFileEntry
	for _, f := range snap.Files {
		if f.Category != "image" {
			continue
		}
		relLow := strings.ToLower(filepath.ToSlash(f.RelPath))
		if strings.Contains(relLow, "inbox/photos") || strings.Contains(relLow, "downloads/images") || strings.Contains(relLow, "share/photos") {
			imgs = append(imgs, f)
		}
	}
	if len(imgs) == 0 {
		for _, f := range snap.Files {
			if f.Category == "image" {
				imgs = append(imgs, f)
			}
		}
	}
	if len(imgs) == 0 {
		return "", errors.New("không tìm thấy ảnh nào trên /mnt/sda1 để chỉnh sửa")
	}
	sort.Slice(imgs, func(i, j int) bool {
		return imgs[i].ModUnix > imgs[j].ModUnix
	})
	return filepath.FromSlash(imgs[0].Path), nil
}

// resolveInputImagePaths validates and resolves 0..4 input image paths safely within /mnt/sda1 (or test root).
func resolveInputImagePaths(rawPaths []string) ([]string, error) {
	snap := getStorageIndexSnapshot(false)
	var resolved []string
	for _, rp := range rawPaths {
		rp = strings.TrimSpace(rp)
		if rp == "" {
			continue
		}
		if strings.EqualFold(rp, "latest") || strings.EqualFold(rp, "newest") || strings.EqualFold(rp, "gan nhat") {
			latest, err := findLatestEditableImage()
			if err != nil {
				return nil, err
			}
			resolved = append(resolved, latest)
			continue
		}
		target, isDir, err := resolveStorageTarget(rp, snap)
		if err != nil {
			return nil, fmt.Errorf("không tìm thấy ảnh %q: %w", rp, err)
		}
		if isDir {
			return nil, fmt.Errorf("%q là thư mục, cần đường dẫn tệp ảnh cụ thể", rp)
		}
		st, sErr := os.Stat(target)
		if sErr != nil || st.IsDir() {
			return nil, fmt.Errorf("không đọc được tệp ảnh %q", rp)
		}
		if st.Size() <= 0 || st.Size() > maxInputImageEditBytes {
			return nil, fmt.Errorf("ảnh %q vượt quá giới hạn 15 MB (%s)", filepath.Base(target), fmtBytesHuman(st.Size()))
		}
		resolved = append(resolved, target)
		if len(resolved) >= 4 {
			break
		}
	}
	return resolved, nil
}

// callGeminiImageAPI calls Google Gemini Native generateContent (Nano Banana / Nano Banana 2 / Nano Banana Pro)
// for both AI image editing (with inputImagePaths) and text-to-image generation (empty inputImagePaths).
func callGeminiImageAPI(cfg AIConfig, prompt string, inputImagePaths []string, aspectRatio string) (imgBytes []byte, mimeType string, captionText string, usedModel string, err error) {
	apiKey, err := resolveGeminiImageAPIKey(cfg)
	if err != nil {
		return nil, "", "", "", err
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, "", "", "", errors.New("vui lòng nhập mô tả chỉnh sửa/tạo ảnh")
	}

	parts := []map[string]interface{}{
		{"text": prompt},
	}
	for _, p := range inputImagePaths {
		raw, rErr := os.ReadFile(p)
		if rErr != nil {
			return nil, "", "", "", fmt.Errorf("không đọc được ảnh đầu vào %s: %w", filepath.Base(p), rErr)
		}
		mt := detectImageMimeType(p, raw)
		parts = append(parts, map[string]interface{}{
			"inlineData": map[string]string{
				"mimeType": mt,
				"data":     base64.StdEncoding.EncodeToString(raw),
			},
		})
	}

	genCfg := map[string]interface{}{
		"responseModalities": []string{"TEXT", "IMAGE"},
	}
	if isValidAspectRatio(aspectRatio) {
		genCfg["imageConfig"] = map[string]string{
			"aspectRatio": strings.TrimSpace(aspectRatio),
		}
	}

	reqPayload := map[string]interface{}{
		"contents": []map[string]interface{}{
			{"parts": parts},
		},
		"generationConfig": genCfg,
	}
	payloadBytes, _ := json.Marshal(reqPayload)

	preferred := strings.TrimSpace(cfg.ImageModel)
	if preferred == "" {
		preferred = defaultGeminiImageModel
	}
	candidates := []string{preferred}
	for _, fb := range []string{
		"gemini-3.1-flash-image",
		"gemini-2.5-flash-image",
		"gemini-3-pro-image",
		"gemini-3.1-flash-image-preview",
		"gemini-nano-banana-3",
	} {
		if fb != preferred {
			candidates = append(candidates, fb)
		}
	}

	base := strings.TrimRight(strings.TrimSpace(geminiImageBaseURL), "/")
	client := &http.Client{Timeout: 90 * time.Second}
	var lastErr error

	redactKey := func(s string) string {
		if apiKey != "" {
			return strings.ReplaceAll(s, apiKey, "[REDACTED]")
		}
		return s
	}

	for _, tryModel := range candidates {
		endpoint := fmt.Sprintf("%s/%s:generateContent", base, tryModel)
		req, rErr := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
		if rErr != nil {
			return nil, "", "", tryModel, errors.New(redactKey(rErr.Error()))
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-goog-api-key", apiKey)

		resp, dErr := client.Do(req)
		if dErr != nil {
			lastErr = errors.New(redactKey(dErr.Error()))
			return nil, "", "", tryModel, lastErr
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxImageAPIRespBytes))
		resp.Body.Close()

		if resp.StatusCode >= 300 {
			rawErrStr := string(respBytes)
			if resp.StatusCode == 429 && strings.Contains(rawErrStr, "limit: 0") {
				lastErr = fmt.Errorf("API Key Gemini hiện ở Free Tier (quota tạo/sửa ảnh = 0 cho %s). Lưu ý: gói Google AI Ultra không tự cấp quota cho Gemini Developer API — hãy bật Billing (Tier 1) trong Google AI Studio (aistudio.google.com) để dùng Nano Banana sửa/tạo ảnh AI", tryModel)
				continue
			}
			errPreview := rawErrStr
			if len(errPreview) > 360 {
				errPreview = errPreview[:360] + "..."
			}
			lastErr = fmt.Errorf("Gemini Image HTTP %d (%s): %s", resp.StatusCode, tryModel, redactKey(errPreview))
			if resp.StatusCode == 404 || resp.StatusCode == 429 || resp.StatusCode == 503 {
				continue
			}
			return nil, "", "", tryModel, lastErr
		}

		var parsed struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text       string `json:"text"`
						InlineData *struct {
							MimeType string `json:"mimeType"`
							Data     string `json:"data"`
						} `json:"inlineData"`
						InlineDataSnake *struct {
							MimeType string `json:"mime_type"`
							Data     string `json:"data"`
						} `json:"inline_data"`
					} `json:"parts"`
				} `json:"content"`
				FinishReason string `json:"finishReason"`
			} `json:"candidates"`
		}
		if uErr := json.Unmarshal(respBytes, &parsed); uErr != nil {
			lastErr = fmt.Errorf("lỗi phân tích phản hồi Gemini Image (%s): %v", tryModel, uErr)
			continue
		}

		var textParts []string
		var outImg []byte
		var outMime string
		for _, cand := range parsed.Candidates {
			for _, p := range cand.Content.Parts {
				if t := strings.TrimSpace(p.Text); t != "" {
					textParts = append(textParts, t)
				}
				if outImg == nil {
					var b64, mt string
					if p.InlineData != nil && p.InlineData.Data != "" {
						b64, mt = p.InlineData.Data, p.InlineData.MimeType
					} else if p.InlineDataSnake != nil && p.InlineDataSnake.Data != "" {
						b64, mt = p.InlineDataSnake.Data, p.InlineDataSnake.MimeType
					}
					if b64 != "" {
						if dec, decErr := base64.StdEncoding.DecodeString(b64); decErr == nil && len(dec) > 0 {
							outImg = dec
							outMime = defaultIfEmpty(mt, "image/png")
						}
					}
				}
			}
		}

		if len(outImg) > 0 {
			return outImg, outMime, strings.TrimSpace(strings.Join(textParts, "\n")), tryModel, nil
		}
		if len(textParts) > 0 {
			return nil, "", "", tryModel, fmt.Errorf("model %s không trả về ảnh (phản hồi: %s)", tryModel, strings.Join(textParts, " "))
		}
		lastErr = fmt.Errorf("model %s trả về phản hồi trống không có dữ liệu ảnh", tryModel)
	}

	if lastErr == nil {
		lastErr = errors.New("không có model Gemini Image nào khả dụng")
	}
	return nil, "", "", preferred, lastErr
}

// editOrGenerateImageAndSave runs Nano Banana image editing or generation, saves directly on USB (/mnt/sda1),
// updates the media tag index, and returns the saved artifact metadata.
func editOrGenerateImageAndSave(prompt string, rawInputPaths []string, aspectRatio string) (ImageEditResult, error) {
	cfg := loadAIConfig()
	resolvedInputs, err := resolveInputImagePaths(rawInputPaths)
	if err != nil {
		return ImageEditResult{}, err
	}

	imgBytes, mimeType, aiNote, usedModel, err := callGeminiImageAPI(cfg, prompt, resolvedInputs, aspectRatio)
	if err != nil {
		return ImageEditResult{}, err
	}

	outDir := aiEditedImagesDir()
	prefix := "ai_gen"
	if len(resolvedInputs) > 0 {
		prefix = "ai_edit"
	}
	slug := slugifyVietnamese(prompt, 36)
	if slug == "" {
		slug = "image"
	}
	ext := extFromImageMime(mimeType)
	fileName := fmt.Sprintf("%s_%s_%s%s", prefix, time.Now().Format("20060102-150405"), slug, ext)
	destPath := filepath.Join(outDir, fileName)
	if wErr := os.WriteFile(destPath, imgBytes, 0644); wErr != nil {
		return ImageEditResult{}, fmt.Errorf("không lưu được ảnh lên USB: %w", wErr)
	}

	root := strings.TrimSpace(aiStorageIndexRoot)
	if root == "" {
		root = "/mnt/sda1"
	}
	relPath := filepath.ToSlash(destPath)
	if rel, rErr := filepath.Rel(root, destPath); rErr == nil {
		relPath = filepath.ToSlash(rel)
	}

	_ = upsertMediaTagEntry(MediaTagEntry{
		RelPath:   relPath,
		FullPath:  filepath.ToSlash(destPath),
		Category:  "photo",
		Title:     prompt,
		Summary:   fmt.Sprintf("Ảnh tạo/chỉnh sửa bằng %s. %s", formatImageModelLabel(usedModel), aiNote),
		Tags:      []string{"ai-edited", "nano-banana", prefix},
		Source:    "ai_image",
		SizeBytes: int64(len(imgBytes)),
	})
	invalidateStorageIndexCache()

	return ImageEditResult{
		SavedPath:  filepath.ToSlash(destPath),
		RelPath:    relPath,
		Model:      usedModel,
		ModelLabel: formatImageModelLabel(usedModel),
		SizeBytes:  int64(len(imgBytes)),
		MimeType:   mimeType,
		Caption:    aiNote,
	}, nil
}

// isImageEditRequestCaption detects if a user attached a photo on Telegram with an image-edit prompt.
func isImageEditRequestCaption(caption string) (bool, string) {
	raw := strings.TrimSpace(caption)
	if raw == "" {
		return false, ""
	}
	lower := strings.ToLower(raw)
	for _, pfx := range []string{"/edit ", "/sua ", "/chinh ", "/banana ", "/ai "} {
		if strings.HasPrefix(lower, pfx) {
			return true, strings.TrimSpace(raw[len(pfx):])
		}
	}
	folded := foldVietnameseText(raw)
	editKeywords := []string{
		"chinh sua", "sua anh", "chinh anh", "chinh sang", "lam net", "lam dep",
		"xoa nen", "tach nen", "xoa phong", "xoa nguoi", "xoa vat", "xoa chu",
		"doi nen", "thay nen", "doi mau", "thay ao", "thay trang phuc", "thay quan ao",
		"phuc che", "to mau", "len mau", "bien thanh", "phong cach", "ve lai",
		"tao hieu ung", "bo goc", "them hieu ung", "lam mo nen", "xoa mun",
		"anime", "ghibli", "cyberpunk", "cinematic", "photoshop", "retouch",
		"remove background", "upscale", "enhance", "edit this", "edit photo", "recolor",
	}
	for _, kw := range editKeywords {
		if strings.Contains(folded, kw) {
			return true, raw
		}
	}
	return false, ""
}

// ─── Pure-Go Offline Basic Image Transforms (0 API cost, stdlib only) ────────

func rotateImage90CW(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func flipImage(src image.Image, horizontal bool) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if horizontal {
				dst.Set(w-1-x, y, src.At(b.Min.X+x, b.Min.Y+y))
			} else {
				dst.Set(x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
	}
	return dst
}

func resizeImageBilinear(src image.Image, newW, newH int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	xRatio := float64(sw-1) / float64(maxInt1(newW-1, 1))
	yRatio := float64(sh-1) / float64(maxInt1(newH-1, 1))
	for y := 0; y < newH; y++ {
		fy := float64(y) * yRatio
		y0 := int(math.Floor(fy))
		y1 := minInt(y0+1, sh-1)
		dy := fy - float64(y0)
		for x := 0; x < newW; x++ {
			fx := float64(x) * xRatio
			x0 := int(math.Floor(fx))
			x1 := minInt(x0+1, sw-1)
			dx := fx - float64(x0)

			r00, g00, b00, a00 := src.At(b.Min.X+x0, b.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(b.Min.X+x1, b.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(b.Min.X+x0, b.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(b.Min.X+x1, b.Min.Y+y1).RGBA()

			interp := func(c00, c10, c01, c11 uint32) uint8 {
				top := float64(c00)*(1-dx) + float64(c10)*dx
				bot := float64(c01)*(1-dx) + float64(c11)*dx
				val := (top*(1-dy) + bot*dy) / 257.0
				if val < 0 {
					return 0
				}
				if val > 255 {
					return 255
				}
				return uint8(val + 0.5)
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: interp(r00, r10, r01, r11),
				G: interp(g00, g10, g01, g11),
				B: interp(b00, b10, b01, b11),
				A: interp(a00, a10, a01, a11),
			})
		}
	}
	return dst
}

func maxInt1(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// transformImageOfflinePureGo applies fast offline transforms (rotate:90|180|270, flip:h|v, resize:1280 or 800x600, compress:80, format:jpg|png).
func transformImageOfflinePureGo(rawPath, opSpec string) (ImageEditResult, error) {
	resolved, err := resolveInputImagePaths([]string{rawPath})
	if err != nil || len(resolved) == 0 {
		if err == nil {
			err = errors.New("thiếu đường dẫn ảnh cần xử lý")
		}
		return ImageEditResult{}, err
	}
	srcPath := resolved[0]
	f, err := os.Open(srcPath)
	if err != nil {
		return ImageEditResult{}, err
	}
	img, srcFmt, decErr := image.Decode(f)
	f.Close()
	if decErr != nil {
		return ImageEditResult{}, fmt.Errorf("chỉ hỗ trợ đọc JPG/PNG offline (ảnh WebP/HEIC hãy dùng <image_edit> AI): %w", decErr)
	}

	outFmt := "jpg"
	if srcFmt == "png" {
		outFmt = "png"
	}
	jpegQuality := 85

	ops := strings.FieldsFunc(opSpec, func(r rune) bool { return r == ',' || r == ';' || r == '|' })
	if len(ops) == 0 {
		return ImageEditResult{}, errors.New("thiếu thao tác (vd: rotate:90, flip:h, resize:1280, compress:80, format:jpg)")
	}
	for _, rawOp := range ops {
		part := strings.ToLower(strings.TrimSpace(rawOp))
		if part == "" {
			continue
		}
		kv := strings.SplitN(strings.ReplaceAll(part, "=", ":"), ":", 2)
		cmd := strings.TrimSpace(kv[0])
		arg := ""
		if len(kv) == 2 {
			arg = strings.TrimSpace(kv[1])
		}
		switch cmd {
		case "rotate":
			deg, _ := strconv.Atoi(arg)
			turns := ((deg / 90) % 4 + 4) % 4
			for i := 0; i < turns; i++ {
				img = rotateImage90CW(img)
			}
		case "flip":
			img = flipImage(img, arg != "v" && arg != "vertical")
		case "resize", "max_dim":
			b := img.Bounds()
			sw, sh := b.Dx(), b.Dy()
			if strings.Contains(arg, "x") {
				wh := strings.SplitN(arg, "x", 2)
				nw, _ := strconv.Atoi(wh[0])
				nh, _ := strconv.Atoi(wh[1])
				if nw > 0 && nh > 0 && nw <= 4096 && nh <= 4096 {
					img = resizeImageBilinear(img, nw, nh)
				}
			} else if maxDim, _ := strconv.Atoi(arg); maxDim >= 32 && maxDim <= 4096 {
				if sw > maxDim || sh > maxDim {
					if sw >= sh {
						img = resizeImageBilinear(img, maxDim, int(float64(sh)*float64(maxDim)/float64(sw)))
					} else {
						img = resizeImageBilinear(img, int(float64(sw)*float64(maxDim)/float64(sh)), maxDim)
					}
				}
			}
		case "compress", "quality":
			q, _ := strconv.Atoi(arg)
			if q >= 10 && q <= 95 {
				jpegQuality = q
				outFmt = "jpg"
			}
		case "format":
			if arg == "png" {
				outFmt = "png"
			} else if arg == "jpg" || arg == "jpeg" {
				outFmt = "jpg"
			}
		}
	}

	var buf bytes.Buffer
	ext := ".jpg"
	mimeType := "image/jpeg"
	if outFmt == "png" {
		ext = ".png"
		mimeType = "image/png"
		if err := png.Encode(&buf, img); err != nil {
			return ImageEditResult{}, err
		}
	} else {
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return ImageEditResult{}, err
		}
	}

	outDir := aiEditedImagesDir()
	baseName := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))
	if len(baseName) > 40 {
		baseName = baseName[:40]
	}
	destPath := filepath.Join(outDir, fmt.Sprintf("%s_edited_%s%s", sanitizeDownloadFilename(baseName), time.Now().Format("150405"), ext))
	if err := os.WriteFile(destPath, buf.Bytes(), 0644); err != nil {
		return ImageEditResult{}, err
	}
	root := strings.TrimSpace(aiStorageIndexRoot)
	if root == "" {
		root = "/mnt/sda1"
	}
	relPath := filepath.ToSlash(destPath)
	if rel, rErr := filepath.Rel(root, destPath); rErr == nil {
		relPath = filepath.ToSlash(rel)
	}
	invalidateStorageIndexCache()

	return ImageEditResult{
		SavedPath:  filepath.ToSlash(destPath),
		RelPath:    relPath,
		Model:      "offline-go",
		ModelLabel: formatImageModelLabel("offline-go"),
		SizeBytes:  int64(buf.Len()),
		MimeType:   mimeType,
		Caption:    fmt.Sprintf("Đã xử lý offline (%s): %dx%d", opSpec, img.Bounds().Dx(), img.Bounds().Dy()),
	}, nil
}

// POST /api/v1/ai/image-edit
func handleAIImageEdit(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	if !loadAIConfig().ImageEditEnabled {
		writeJSON(w, http.StatusServiceUnavailable, false, "tính năng chỉnh sửa/tạo ảnh AI hiện đang tạm tắt")
		return
	}
	var body struct {
		Prompt      string   `json:"prompt"`
		Path        string   `json:"path"`
		Paths       []string `json:"paths"`
		AspectRatio string   `json:"aspect_ratio"`
		Op          string   `json:"op"` // optional offline transform op
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
		return
	}
	if strings.TrimSpace(body.Op) != "" {
		res, err := transformImageOfflinePureGo(body.Path, body.Op)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, true, res)
		return
	}
	inputs := body.Paths
	if strings.TrimSpace(body.Path) != "" {
		inputs = append([]string{body.Path}, inputs...)
	}
	res, err := editOrGenerateImageAndSave(body.Prompt, inputs, body.AspectRatio)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, false, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true, res)
}
