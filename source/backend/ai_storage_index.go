package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	storageIndexDefaultRoot = "/mnt/sda1"
	storageIndexCacheTTL    = 30 * time.Second
	storageIndexMaxFiles    = 25000
	storageIndexMaxDepth    = 10
	storageIndexFileName    = ".r3p-storage-index.json"
)

type StorageDirSummary struct {
	Path              string `json:"path"`
	RelPath           string `json:"rel_path"`
	Name              string `json:"name"`
	Depth             int    `json:"depth"`
	SubdirCount       int    `json:"subdir_count"`
	DirectFiles       int    `json:"direct_files"`
	RecursiveFiles    int    `json:"recursive_files"`
	DirectImages      int    `json:"direct_images"`
	RecursiveImages   int    `json:"recursive_images"`
	DirectVideos      int    `json:"direct_videos"`
	RecursiveVideos   int    `json:"recursive_videos"`
	DirectAudio       int    `json:"direct_audio"`
	RecursiveAudio    int    `json:"recursive_audio"`
	DirectArchives    int    `json:"direct_archives"`
	RecursiveArchives int    `json:"recursive_archives"`
	DirectDocs        int    `json:"direct_docs"`
	RecursiveDocs     int    `json:"recursive_docs"`
	DirectOther       int    `json:"direct_other"`
	RecursiveOther    int    `json:"recursive_other"`
	DirectBytes       int64  `json:"direct_bytes"`
	RecursiveBytes    int64  `json:"recursive_bytes"`
	LatestModUnix     int64  `json:"latest_mod_unix,omitempty"`
}

type StorageFileEntry struct {
	Path     string `json:"path"`
	RelPath  string `json:"rel_path"`
	Dir      string `json:"dir"`
	Name     string `json:"name"`
	Ext      string `json:"ext"`
	Category string `json:"category"` // image, video, audio, archive, document, other
	Size     int64  `json:"size"`
	ModUnix  int64  `json:"mod_unix"`
	ModTime  string `json:"mod_time"`
}

type StorageIndexSnapshot struct {
	Root           string              `json:"root"`
	Mounted        bool                `json:"mounted"`
	ScannedAt      string              `json:"scanned_at"`
	ScanDurationMs int64               `json:"scan_duration_ms"`
	Truncated      bool                `json:"truncated,omitempty"`
	TotalDirs      int                 `json:"total_dirs"`
	TotalFiles     int                 `json:"total_files"`
	TotalBytes     int64               `json:"total_bytes"`
	CategoryCounts map[string]int      `json:"category_counts"`
	Dirs           []StorageDirSummary `json:"dirs"`
	Files          []StorageFileEntry  `json:"files,omitempty"`
}

var (
	aiStorageIndexRoot = storageIndexDefaultRoot

	storageIndexMu          sync.RWMutex
	storageIndexCache       *StorageIndexSnapshot
	storageIndexCachedAt    time.Time
	storageIndexLastSavedFP string
)

func invalidateStorageIndexCache() {
	storageIndexMu.Lock()
	storageIndexCachedAt = time.Time{}
	storageIndexCache = nil
	storageIndexMu.Unlock()
}

func isIgnoredStorageDirName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "lost+found", ".tg_tmp", "__pycache__", ".git", ".svn",
		".spotlight-v100", ".trashes", "$recycle.bin", "system volume information":
		return true
	}
	return strings.HasPrefix(lower, ".r3p-")
}

func isIgnoredStorageFileName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "desktop.ini", "thumbs.db", ".ds_store", storageIndexFileName:
		return true
	}
	return strings.HasPrefix(lower, ".r3p-") || strings.HasSuffix(lower, ".part.tmp")
}

func classifyStorageFile(ext string) string {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".heic", ".heif", ".avif":
		return "image"
	case ".mp4", ".mkv", ".webm", ".mov", ".avi", ".m4v", ".ts", ".flv", ".3gp", ".wmv":
		return "video"
	case ".mp3", ".m4a", ".ogg", ".flac", ".wav", ".aac", ".wma", ".opus":
		return "audio"
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".r3pbak":
		return "archive"
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx",
		".txt", ".md", ".csv", ".json", ".xml", ".html", ".htm",
		".log", ".conf", ".ini", ".yaml", ".yml":
		return "document"
	default:
		return "other"
	}
}

func normalizeStorageTypeFilter(raw string) string {
	s := foldVietnameseText(strings.TrimSpace(raw))
	switch s {
	case "", "all", "tat ca", "any", "*":
		return "all"
	case "image", "images", "img", "photo", "photos", "pic", "picture", "anh", "hinh", "hinh anh":
		return "image"
	case "video", "videos", "vid", "clip", "clips", "mp4", "phim":
		return "video"
	case "audio", "music", "mp3", "nhac", "am thanh", "voice":
		return "audio"
	case "archive", "archives", "zip", "tar", "tar.gz", "rar", "7z", "nen", "file nen", "backup":
		return "archive"
	case "document", "documents", "doc", "docs", "text", "pdf", "tai lieu", "van ban":
		return "document"
	case "media":
		return "media"
	case "other", "khac":
		return "other"
	default:
		return s
	}
}

func matchesStorageType(category, filter string) bool {
	f := normalizeStorageTypeFilter(filter)
	if f == "all" || f == "" {
		return true
	}
	if f == "media" {
		return category == "image" || category == "video"
	}
	return category == f
}

func scanStorageIndex(root string) *StorageIndexSnapshot {
	t0 := time.Now()
	cleanRoot := filepath.Clean(root)
	snap := &StorageIndexSnapshot{
		Root:           filepath.ToSlash(cleanRoot),
		ScannedAt:      time.Now().Format("2006-01-02 15:04:05"),
		CategoryCounts: map[string]int{"image": 0, "video": 0, "audio": 0, "archive": 0, "document": 0, "other": 0},
	}

	st, err := os.Stat(cleanRoot)
	if err != nil || !st.IsDir() {
		snap.ScanDurationMs = time.Since(t0).Milliseconds()
		return snap
	}
	snap.Mounted = true

	dirMap := map[string]*StorageDirSummary{}
	ensureDir := func(fullPath string) *StorageDirSummary {
		slashPath := filepath.ToSlash(filepath.Clean(fullPath))
		if d, ok := dirMap[slashPath]; ok {
			return d
		}
		rel, rErr := filepath.Rel(cleanRoot, fullPath)
		if rErr != nil || rel == "." {
			rel = ""
		} else {
			rel = filepath.ToSlash(rel)
		}
		depth := 0
		if rel != "" {
			depth = strings.Count(rel, "/") + 1
		}
		name := filepath.Base(slashPath)
		if rel == "" {
			name = filepath.Base(filepath.ToSlash(cleanRoot))
		}
		d := &StorageDirSummary{
			Path:    slashPath,
			RelPath: rel,
			Name:    name,
			Depth:   depth,
		}
		dirMap[slashPath] = d
		return d
	}

	rootSlash := filepath.ToSlash(cleanRoot)
	ensureDir(cleanRoot)

	var files []StorageFileEntry
	fileCount := 0

	_ = filepath.WalkDir(cleanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == cleanRoot {
			return nil
		}
		name := entry.Name()
		// Never follow symlinks out of /mnt/sda1
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(cleanRoot, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		depth := strings.Count(relSlash, "/") + 1

		if entry.IsDir() {
			if isIgnoredStorageDirName(name) || depth > storageIndexMaxDepth {
				return filepath.SkipDir
			}
			ensureDir(path)
			parentSlash := filepath.ToSlash(filepath.Dir(path))
			if parentDir := ensureDir(parentSlash); parentDir != nil {
				parentDir.SubdirCount++
			}
			return nil
		}

		if isIgnoredStorageFileName(name) {
			return nil
		}
		if fileCount >= storageIndexMaxFiles {
			snap.Truncated = true
			return nil
		}
		info, iErr := entry.Info()
		if iErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		fileCount++

		slashPath := filepath.ToSlash(path)
		parentSlash := filepath.ToSlash(filepath.Dir(path))
		ext := strings.ToLower(filepath.Ext(name))
		cat := classifyStorageFile(ext)
		size := info.Size()
		modUnix := info.ModTime().Unix()

		files = append(files, StorageFileEntry{
			Path:     slashPath,
			RelPath:  relSlash,
			Dir:      parentSlash,
			Name:     name,
			Ext:      ext,
			Category: cat,
			Size:     size,
			ModUnix:  modUnix,
			ModTime:  info.ModTime().Format("2006-01-02 15:04"),
		})

		snap.TotalFiles++
		snap.TotalBytes += size
		snap.CategoryCounts[cat]++

		// Attribute direct stats to parent dir and recursive stats up to root.
		cur := parentSlash
		first := true
		for {
			d := ensureDir(cur)
			if first {
				d.DirectFiles++
				d.DirectBytes += size
				switch cat {
				case "image":
					d.DirectImages++
				case "video":
					d.DirectVideos++
				case "audio":
					d.DirectAudio++
				case "archive":
					d.DirectArchives++
				case "document":
					d.DirectDocs++
				default:
					d.DirectOther++
				}
				first = false
			}
			d.RecursiveFiles++
			d.RecursiveBytes += size
			switch cat {
			case "image":
				d.RecursiveImages++
			case "video":
				d.RecursiveVideos++
			case "audio":
				d.RecursiveAudio++
			case "archive":
				d.RecursiveArchives++
			case "document":
				d.RecursiveDocs++
			default:
				d.RecursiveOther++
			}
			if modUnix > d.LatestModUnix {
				d.LatestModUnix = modUnix
			}
			if cur == rootSlash || cur == "/" || cur == "." {
				break
			}
			next := filepath.ToSlash(filepath.Dir(cur))
			if next == cur {
				break
			}
			cur = next
		}
		return nil
	})

	dirs := make([]StorageDirSummary, 0, len(dirMap))
	for _, d := range dirMap {
		dirs = append(dirs, *d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		return dirs[i].Path < dirs[j].Path
	})

	snap.Dirs = dirs
	snap.TotalDirs = len(dirs)
	snap.Files = files
	snap.ScanDurationMs = time.Since(t0).Milliseconds()
	return snap
}

func persistStorageIndexSnapshotAsync(snap *StorageIndexSnapshot) {
	if snap == nil || !snap.Mounted {
		return
	}
	fp := fmt.Sprintf("%s|%d|%d|%d", snap.Root, snap.TotalDirs, snap.TotalFiles, snap.TotalBytes)
	storageIndexMu.Lock()
	if storageIndexLastSavedFP == fp {
		storageIndexMu.Unlock()
		return
	}
	storageIndexLastSavedFP = fp
	storageIndexMu.Unlock()

	// Persist lightweight summary (without wearing NAND /overlay):
	// prefer /mnt/sda1/.r3p-storage-index.json (USB), fallback to /tmp (RAM tmpfs).
	compact := *snap
	compact.Files = nil // keep index file tiny; full file list lives in RAM
	raw, err := json.MarshalIndent(compact, "", "  ")
	if err != nil {
		return
	}
	go func(root string, data []byte) {
		target := filepath.Join(filepath.FromSlash(root), storageIndexFileName)
		if err := os.WriteFile(target, data, 0644); err != nil {
			_ = os.WriteFile(filepath.Join(os.TempDir(), "r3p-storage-index.json"), data, 0644)
		}
	}(snap.Root, raw)
}

func getStorageIndexSnapshot(forceRefresh bool) *StorageIndexSnapshot {
	root := aiStorageIndexRoot
	if strings.TrimSpace(root) == "" {
		root = storageIndexDefaultRoot
	}
	cleanRoot := filepath.ToSlash(filepath.Clean(root))

	if !forceRefresh {
		storageIndexMu.RLock()
		if storageIndexCache != nil &&
			storageIndexCache.Root == cleanRoot &&
			!storageIndexCachedAt.IsZero() &&
			time.Since(storageIndexCachedAt) < storageIndexCacheTTL {
			snap := storageIndexCache
			storageIndexMu.RUnlock()
			return snap
		}
		storageIndexMu.RUnlock()
	}

	snap := scanStorageIndex(root)
	storageIndexMu.Lock()
	storageIndexCache = snap
	storageIndexCachedAt = time.Now()
	storageIndexMu.Unlock()

	persistStorageIndexSnapshotAsync(snap)
	return snap
}

// queryMentionsStorage checks if the user's message relates to files, media, /mnt/sda1,
// or any actual directory name currently present in /mnt/sda1.
func queryMentionsStorage(query string) bool {
	folded := foldVietnameseText(strings.TrimSpace(query))
	if folded == "" {
		return false
	}
	keywords := []string{
		"sda1", "mnt", "usb", "o cung", "luu tru", "share",
		"thu muc", "folder", "dir", "file", "tep", "tap tin",
		"anh", "hinh", "photo", "image", "jpg", "jpeg", "png", "webp", "album",
		"video", "clip", "mp4", "mkv", "mov", "phim",
		"nhac", "audio", "mp3", "am thanh",
		"nen", "zip", "tar", "archive", "backup", "r3pbak",
		"gui", "send", "share", "tim", "search", "liet ke", "list",
		"random", "ngau nhien", "bat ki", "bat ky", "moi nhat", "latest",
		"download", "tai ve", "tai xuong", "chia nho", "split",
		"bao nhieu", "nhieu nhat", "trong khong", "co gi", "cau truc",
	}
	for _, kw := range keywords {
		if strings.Contains(folded, kw) {
			return true
		}
	}

	// Dynamic match against live directory names in /mnt/sda1 (e.g., "summer", "downloads", "backups").
	snap := getStorageIndexSnapshot(false)
	if snap != nil && snap.Mounted {
		for _, d := range snap.Dirs {
			if d.RelPath == "" {
				continue
			}
			dn := foldVietnameseText(d.Name)
			if len(dn) >= 3 && strings.Contains(folded, dn) {
				return true
			}
		}
	}
	return false
}

// formatStorageSummaryForPrompt builds a compact, 100% factual live tree of /mnt/sda1
// so the AI Agent never hallucinates directory paths or media counts.
func formatStorageSummaryForPrompt(snap *StorageIndexSnapshot) string {
	if snap == nil || !snap.Mounted {
		return fmt.Sprintf("Ổ lưu trữ %s hiện chưa được gắn (unmounted) hoặc không tồn tại.", aiStorageIndexRoot)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Root: %s | Quét lúc: %s (%dms) | Tổng: %d tệp (%s) trong %d thư mục | Ảnh: %d | Video: %d | Audio: %d | File nén: %d | Tài liệu: %d\n",
		snap.Root, snap.ScannedAt, snap.ScanDurationMs,
		snap.TotalFiles, fmtBytesHuman(snap.TotalBytes), snap.TotalDirs,
		snap.CategoryCounts["image"], snap.CategoryCounts["video"], snap.CategoryCounts["audio"],
		snap.CategoryCounts["archive"], snap.CategoryCounts["document"])

	// Precompute top image & video directories (direct and recursive) to prevent miscounting.
	var leafImgDirs, leafVidDirs []StorageDirSummary
	for _, d := range snap.Dirs {
		if d.RelPath == "" {
			continue
		}
		if d.DirectImages > 0 {
			leafImgDirs = append(leafImgDirs, d)
		}
		if d.DirectVideos > 0 {
			leafVidDirs = append(leafVidDirs, d)
		}
	}
	sort.Slice(leafImgDirs, func(i, j int) bool {
		if leafImgDirs[i].DirectImages != leafImgDirs[j].DirectImages {
			return leafImgDirs[i].DirectImages > leafImgDirs[j].DirectImages
		}
		return leafImgDirs[i].Path < leafImgDirs[j].Path
	})
	sort.Slice(leafVidDirs, func(i, j int) bool {
		if leafVidDirs[i].DirectVideos != leafVidDirs[j].DirectVideos {
			return leafVidDirs[i].DirectVideos > leafVidDirs[j].DirectVideos
		}
		return leafVidDirs[i].Path < leafVidDirs[j].Path
	})

	if len(leafImgDirs) > 0 {
		limit := len(leafImgDirs)
		if limit > 6 {
			limit = 6
		}
		var parts []string
		for _, d := range leafImgDirs[:limit] {
			parts = append(parts, fmt.Sprintf("%s (%d ảnh)", d.Path, d.DirectImages))
		}
		fmt.Fprintf(&b, "- Top thư mục chứa nhiều ảnh trực tiếp: %s\n", strings.Join(parts, ", "))
	}
	if len(leafVidDirs) > 0 {
		limit := len(leafVidDirs)
		if limit > 5 {
			limit = 5
		}
		var parts []string
		for _, d := range leafVidDirs[:limit] {
			parts = append(parts, fmt.Sprintf("%s (%d video)", d.Path, d.DirectVideos))
		}
		fmt.Fprintf(&b, "- Top thư mục chứa nhiều video trực tiếp: %s\n", strings.Join(parts, ", "))
	}

	b.WriteString("Cây thư mục thực tế:\n")
	maxDirs := 60
	shown := 0
	for _, d := range snap.Dirs {
		if d.RelPath == "" {
			continue
		}
		if shown >= maxDirs {
			fmt.Fprintf(&b, "... (và %d thư mục con khác; dùng <storage_search> để tìm thêm)\n", len(snap.Dirs)-1-shown)
			break
		}
		shown++
		if d.RecursiveFiles == 0 {
			fmt.Fprintf(&b, "- %s (TRỐNG: 0 tệp)\n", d.Path)
			continue
		}
		var counts []string
		if d.RecursiveImages > 0 {
			counts = append(counts, fmt.Sprintf("%d ảnh", d.RecursiveImages))
		}
		if d.RecursiveVideos > 0 {
			counts = append(counts, fmt.Sprintf("%d video", d.RecursiveVideos))
		}
		if d.RecursiveAudio > 0 {
			counts = append(counts, fmt.Sprintf("%d audio", d.RecursiveAudio))
		}
		if d.RecursiveArchives > 0 {
			counts = append(counts, fmt.Sprintf("%d nén", d.RecursiveArchives))
		}
		if d.RecursiveDocs > 0 {
			counts = append(counts, fmt.Sprintf("%d tài liệu", d.RecursiveDocs))
		}
		if d.RecursiveOther > 0 {
			counts = append(counts, fmt.Sprintf("%d khác", d.RecursiveOther))
		}
		subNote := ""
		if d.SubdirCount > 0 {
			subNote = fmt.Sprintf(", %d thư mục con", d.SubdirCount)
		}
		fmt.Fprintf(&b, "- %s [%s | %s%s]\n", d.Path, strings.Join(counts, ", "), fmtBytesHuman(d.RecursiveBytes), subNote)
	}
	return strings.TrimSpace(b.String())
}

// resolveStorageTarget resolves either a full path or a fuzzy folder/file name (e.g. "Summer",
// "Share/Gallery/Summer", "Da Lat") against the live /mnt/sda1 index.
func resolveStorageTarget(rawPath string, snap *StorageIndexSnapshot) (string, bool, error) {
	p := strings.TrimSpace(strings.Trim(rawPath, `"'`))
	if p == "" {
		if snap != nil && snap.Root != "" {
			return snap.Root, true, nil
		}
		return aiStorageIndexRoot, true, nil
	}
	p = strings.ReplaceAll(p, "\\", "/")

	// 1. Direct path check
	if st, err := os.Stat(p); err == nil {
		return filepath.ToSlash(filepath.Clean(p)), st.IsDir(), nil
	}

	root := aiStorageIndexRoot
	if snap != nil && snap.Root != "" {
		root = snap.Root
	}

	// 2. Relative to root (/mnt/sda1/...) or /mnt/sda1/Share/...
	trimmedRel := strings.TrimPrefix(p, "/")
	for _, cand := range []string{
		filepath.Join(filepath.FromSlash(root), filepath.FromSlash(trimmedRel)),
		filepath.Join(filepath.FromSlash(root), "Share", filepath.FromSlash(trimmedRel)),
	} {
		if st, err := os.Stat(cand); err == nil {
			return filepath.ToSlash(filepath.Clean(cand)), st.IsDir(), nil
		}
	}

	if snap == nil {
		snap = getStorageIndexSnapshot(false)
	}
	if snap == nil || !snap.Mounted {
		return "", false, fmt.Errorf("không tìm thấy đường dẫn %q (ổ lưu trữ %s chưa sẵn sàng)", rawPath, root)
	}

	qFold := foldVietnameseText(strings.Trim(trimmedRel, "/"))

	// 3. Exact folded path / relpath / directory basename match
	var exactDirMatches []string
	var suffixDirMatches []string
	var partialDirMatches []string
	for _, d := range snap.Dirs {
		if d.RelPath == "" {
			continue
		}
		pathFold := foldVietnameseText(d.Path)
		relFold := foldVietnameseText(d.RelPath)
		nameFold := foldVietnameseText(d.Name)
		if pathFold == qFold || relFold == qFold || nameFold == qFold {
			exactDirMatches = append(exactDirMatches, d.Path)
		} else if strings.HasSuffix(relFold, "/"+qFold) {
			suffixDirMatches = append(suffixDirMatches, d.Path)
		} else if len(qFold) >= 3 && (strings.Contains(nameFold, qFold) || strings.Contains(relFold, qFold)) {
			partialDirMatches = append(partialDirMatches, d.Path)
		}
	}
	if len(exactDirMatches) == 1 {
		return exactDirMatches[0], true, nil
	}
	if len(exactDirMatches) > 1 {
		return "", false, fmt.Errorf("có nhiều thư mục khớp %q: %s — hãy chỉ rõ đường dẫn đầy đủ", rawPath, strings.Join(exactDirMatches, ", "))
	}
	if len(suffixDirMatches) == 1 {
		return suffixDirMatches[0], true, nil
	}
	if len(partialDirMatches) == 1 {
		return partialDirMatches[0], true, nil
	}

	// 4. Exact or partial file match by filename / relpath
	var exactFileMatches []string
	var partialFileMatches []string
	for _, f := range snap.Files {
		nameFold := foldVietnameseText(f.Name)
		relFold := foldVietnameseText(f.RelPath)
		if nameFold == qFold || relFold == qFold || foldVietnameseText(f.Path) == qFold {
			exactFileMatches = append(exactFileMatches, f.Path)
		} else if len(qFold) >= 3 && strings.Contains(nameFold, qFold) {
			partialFileMatches = append(partialFileMatches, f.Path)
		}
	}
	if len(exactFileMatches) == 1 {
		return exactFileMatches[0], false, nil
	}
	if len(exactFileMatches) > 1 {
		return "", false, fmt.Errorf("có %d tệp trùng tên %q: %s", len(exactFileMatches), rawPath, strings.Join(exactFileMatches[:minInt(5, len(exactFileMatches))], ", "))
	}
	if len(partialDirMatches) > 1 {
		return "", false, fmt.Errorf("có nhiều thư mục gần khớp %q: %s", rawPath, strings.Join(partialDirMatches[:minInt(8, len(partialDirMatches))], ", "))
	}
	if len(partialFileMatches) == 1 {
		return partialFileMatches[0], false, nil
	}
	if len(partialFileMatches) > 1 {
		return "", false, fmt.Errorf("có %d tệp gần khớp %q: %s", len(partialFileMatches), rawPath, strings.Join(partialFileMatches[:minInt(8, len(partialFileMatches))], ", "))
	}

	return "", false, fmt.Errorf("không tìm thấy thư mục hoặc tệp khớp với %q trong %s", rawPath, snap.Root)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func cryptoRandIntn(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err == nil {
		return int(v.Int64())
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int(binary.LittleEndian.Uint64(b[:]) % uint64(n))
}

func shuffleStorageFiles(files []StorageFileEntry) {
	for i := len(files) - 1; i > 0; i-- {
		j := cryptoRandIntn(i + 1)
		files[i], files[j] = files[j], files[i]
	}
}

func sortStorageFiles(files []StorageFileEntry, sortMode string) {
	switch strings.ToLower(strings.TrimSpace(sortMode)) {
	case "random", "rand", "shuffle":
		shuffleStorageFiles(files)
	case "newest", "latest", "recent", "desc":
		sort.Slice(files, func(i, j int) bool {
			if files[i].ModUnix != files[j].ModUnix {
				return files[i].ModUnix > files[j].ModUnix
			}
			return files[i].Path < files[j].Path
		})
	case "oldest", "asc":
		sort.Slice(files, func(i, j int) bool {
			if files[i].ModUnix != files[j].ModUnix {
				return files[i].ModUnix < files[j].ModUnix
			}
			return files[i].Path < files[j].Path
		})
	case "largest", "biggest", "size", "size_desc":
		sort.Slice(files, func(i, j int) bool {
			if files[i].Size != files[j].Size {
				return files[i].Size > files[j].Size
			}
			return files[i].Path < files[j].Path
		})
	case "smallest", "size_asc":
		sort.Slice(files, func(i, j int) bool {
			if files[i].Size != files[j].Size {
				return files[i].Size < files[j].Size
			}
			return files[i].Path < files[j].Path
		})
	default:
		sort.Slice(files, func(i, j int) bool {
			return files[i].Path < files[j].Path
		})
	}
}

func selectStorageFiles(pathExpr, typeFilter, sortMode string, limit int, recursiveMode string, forceRefresh bool) (string, []StorageFileEntry, []StorageDirSummary, error) {
	snap := getStorageIndexSnapshot(forceRefresh)
	if snap == nil || !snap.Mounted {
		return "", nil, nil, fmt.Errorf("ổ lưu trữ %s hiện chưa được gắn", aiStorageIndexRoot)
	}

	resolved, isDir, err := resolveStorageTarget(pathExpr, snap)
	if err != nil {
		return "", nil, nil, err
	}
	if !isDir {
		for _, f := range snap.Files {
			if f.Path == resolved {
				return resolved, []StorageFileEntry{f}, nil, nil
			}
		}
		st, sErr := os.Stat(filepath.FromSlash(resolved))
		if sErr != nil {
			return "", nil, nil, sErr
		}
		name := filepath.Base(resolved)
		ext := strings.ToLower(filepath.Ext(name))
		return resolved, []StorageFileEntry{{
			Path:     resolved,
			Dir:      filepath.ToSlash(filepath.Dir(resolved)),
			Name:     name,
			Ext:      ext,
			Category: classifyStorageFile(ext),
			Size:     st.Size(),
			ModUnix:  st.ModTime().Unix(),
			ModTime:  st.ModTime().Format("2006-01-02 15:04"),
		}}, nil, nil
	}

	prefix := resolved + "/"
	var subdirs []StorageDirSummary
	for _, d := range snap.Dirs {
		if d.Path == resolved {
			continue
		}
		if strings.HasPrefix(d.Path, prefix) {
			rest := strings.TrimPrefix(d.Path, prefix)
			if !strings.Contains(rest, "/") {
				subdirs = append(subdirs, d)
			}
		}
	}

	wantRec := strings.ToLower(strings.TrimSpace(recursiveMode))
	var directMatches []StorageFileEntry
	var recursiveMatches []StorageFileEntry
	for _, f := range snap.Files {
		if !matchesStorageType(f.Category, typeFilter) {
			continue
		}
		if f.Dir == resolved {
			directMatches = append(directMatches, f)
			recursiveMatches = append(recursiveMatches, f)
		} else if strings.HasPrefix(f.Path, prefix) {
			recursiveMatches = append(recursiveMatches, f)
		}
	}

	chosen := directMatches
	if wantRec == "true" || wantRec == "1" || (wantRec != "false" && wantRec != "0" && len(directMatches) == 0 && len(recursiveMatches) > 0) {
		chosen = recursiveMatches
	}

	sortStorageFiles(chosen, sortMode)
	if limit > 0 && len(chosen) > limit {
		chosen = chosen[:limit]
	}
	return resolved, chosen, subdirs, nil
}

func formatStorageListForTool(pathExpr, typeFilter, sortMode string, limit int, recursiveMode string, forceRefresh bool) (string, error) {
	if limit <= 0 {
		limit = 25
	}
	if limit > 60 {
		limit = 60
	}
	resolved, files, subdirs, err := selectStorageFiles(pathExpr, typeFilter, sortMode, limit, recursiveMode, forceRefresh)
	if err != nil {
		return "", err
	}

	// Count total matching before limit so the agent knows exact totals.
	_, allMatched, _, _ := selectStorageFiles(resolved, typeFilter, "name", 0, recursiveMode, false)
	totalMatched := len(allMatched)

	var b strings.Builder
	fmt.Fprintf(&b, "Thư mục/Đích: %s | Bộ lọc loại=%s | Sắp xếp=%s | Tổng tệp khớp: %d (hiển thị %d)\n",
		resolved, normalizeStorageTypeFilter(typeFilter), defaultIfEmpty(sortMode, "name"), totalMatched, len(files))

	if len(subdirs) > 0 {
		b.WriteString("Thư mục con trực tiếp:\n")
		maxSubs := minInt(30, len(subdirs))
		for _, d := range subdirs[:maxSubs] {
			if d.RecursiveFiles == 0 {
				fmt.Fprintf(&b, "  [DIR] %s (TRỐNG)\n", d.Path)
			} else {
				fmt.Fprintf(&b, "  [DIR] %s (%d tệp: %d ảnh, %d video, %d nén | %s)\n",
					d.Path, d.RecursiveFiles, d.RecursiveImages, d.RecursiveVideos, d.RecursiveArchives, fmtBytesHuman(d.RecursiveBytes))
			}
		}
		if len(subdirs) > maxSubs {
			fmt.Fprintf(&b, "  ...(và %d thư mục con khác)\n", len(subdirs)-maxSubs)
		}
	}

	if len(files) == 0 {
		b.WriteString("Không có tệp tin nào khớp điều kiện trong thư mục này.\n")
	} else {
		b.WriteString("Danh sách tệp:\n")
		for i, f := range files {
			fmt.Fprintf(&b, "  %d. %s [%s | %s | %s]\n", i+1, f.Path, f.Category, fmtBytesHuman(f.Size), f.ModTime)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func formatStorageSearchForTool(query, pathExpr, typeFilter, sortMode string, limit int) (string, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	snap := getStorageIndexSnapshot(false)
	if snap == nil || !snap.Mounted {
		return "", fmt.Errorf("ổ lưu trữ %s hiện chưa được gắn", aiStorageIndexRoot)
	}

	scopePrefix := snap.Root
	if strings.TrimSpace(pathExpr) != "" {
		resolved, _, err := resolveStorageTarget(pathExpr, snap)
		if err != nil {
			return "", err
		}
		scopePrefix = resolved
	}

	qTrim := strings.TrimSpace(query)
	tokens := tokenizeSearchQuery(qTrim)
	qFold := foldVietnameseText(qTrim)

	var matchedDirs []StorageDirSummary
	if qFold != "" {
		for _, d := range snap.Dirs {
			if d.RelPath == "" {
				continue
			}
			if d.Path != scopePrefix && !strings.HasPrefix(d.Path, scopePrefix+"/") {
				continue
			}
			df := foldVietnameseText(d.RelPath)
			matched := strings.Contains(df, qFold)
			if !matched && len(tokens) > 0 {
				allOK := true
				for _, t := range tokens {
					if !strings.Contains(df, t) {
						allOK = false
						break
					}
				}
				matched = allOK
			}
			if matched {
				matchedDirs = append(matchedDirs, d)
			}
		}
	}

	var matchedFiles []StorageFileEntry
	for _, f := range snap.Files {
		if f.Path != scopePrefix && !strings.HasPrefix(f.Path, scopePrefix+"/") {
			continue
		}
		if !matchesStorageType(f.Category, typeFilter) {
			continue
		}
		if qFold != "" {
			rf := foldVietnameseText(f.RelPath)
			matched := strings.Contains(rf, qFold)
			if !matched && len(tokens) > 0 {
				allOK := true
				for _, t := range tokens {
					if !strings.Contains(rf, t) {
						allOK = false
						break
					}
				}
				matched = allOK
			}
			if !matched {
				continue
			}
		}
		matchedFiles = append(matchedFiles, f)
	}

	sortStorageFiles(matchedFiles, defaultIfEmpty(sortMode, "newest"))
	totalFiles := len(matchedFiles)
	if len(matchedFiles) > limit {
		matchedFiles = matchedFiles[:limit]
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Tìm kiếm trong %s | Từ khóa=%q | Loại=%s | Khớp %d thư mục, %d tệp\n",
		scopePrefix, qTrim, normalizeStorageTypeFilter(typeFilter), len(matchedDirs), totalFiles)

	if len(matchedDirs) > 0 {
		b.WriteString("Thư mục khớp:\n")
		for _, d := range matchedDirs[:minInt(15, len(matchedDirs))] {
			fmt.Fprintf(&b, "  [DIR] %s (%d tệp: %d ảnh, %d video, %d nén | %s)\n",
				d.Path, d.RecursiveFiles, d.RecursiveImages, d.RecursiveVideos, d.RecursiveArchives, fmtBytesHuman(d.RecursiveBytes))
		}
	}
	if len(matchedFiles) > 0 {
		b.WriteString("Tệp khớp:\n")
		for i, f := range matchedFiles {
			fmt.Fprintf(&b, "  %d. %s [%s | %s | %s]\n", i+1, f.Path, f.Category, fmtBytesHuman(f.Size), f.ModTime)
		}
	}
	if len(matchedDirs) == 0 && len(matchedFiles) == 0 {
		b.WriteString("Không tìm thấy thư mục hay tệp nào phù hợp.")
	}
	return strings.TrimSpace(b.String()), nil
}

func defaultIfEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}

// GET /api/v1/ai/storage-index?refresh=1
func handleAIStorageIndex(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	snap := getStorageIndexSnapshot(refresh)
	if snap == nil {
		writeJSON(w, http.StatusInternalServerError, false, errors.New("storage index unavailable").Error())
		return
	}
	compact := *snap
	compact.Files = nil
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"index":   compact,
		"summary": formatStorageSummaryForPrompt(snap),
	})
}
