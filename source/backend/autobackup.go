package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type AutoBackupConfig struct {
	Enabled       bool   `json:"enabled"`
	Schedule      string `json:"schedule"`       // e.g. "0 2 * * *" (5-field cron)
	BackupType    string `json:"backup_type"`    // "full", "config", "db"
	TargetDir     string `json:"target_dir"`     // e.g. "/mnt/sda1/backups"
	RetentionDays int    `json:"retention_days"` // e.g. 14 (0 = do not prune)
	Encrypt       bool   `json:"encrypt"`        // encrypt scheduled/CLI backups when true
	Passphrase    string `json:"passphrase"`     // masked in API responses; never logged
	LastRun       string `json:"last_run"`
	LastStatus    string `json:"last_status"`
	LastFile      string `json:"last_file"`
	LastOutput    string `json:"last_output"`
}

type BackupFileInfo struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   string `json:"mod_time"`
	Type      string `json:"type"`
}

var (
	autoBackupMu     sync.Mutex
	autoBackupFile   = "/etc/r3p/autobackup.json"
	defaultBackupDir = "/mnt/sda1/backups"
)

func getDefaultAutoBackupConfig() AutoBackupConfig {
	return AutoBackupConfig{
		Enabled:       false,
		Schedule:      "0 2 * * *",
		BackupType:    "full",
		TargetDir:     defaultBackupDir,
		RetentionDays: 14,
		LastRun:       "",
		LastStatus:    "ready",
		LastFile:      "",
		LastOutput:    "",
	}
}

func loadAutoBackupConfig() AutoBackupConfig {
	cfg := getDefaultAutoBackupConfig()
	settingsDBLoadJSON(bucketSettings, "autobackup", autoBackupFile, &cfg)
	if cfg.Schedule == "" {
		cfg.Schedule = "0 2 * * *"
	}
	if cfg.BackupType == "" {
		cfg.BackupType = "full"
	}
	if cfg.TargetDir == "" {
		cfg.TargetDir = defaultBackupDir
	}
	if cfg.RetentionDays < 0 {
		cfg.RetentionDays = 14
	}
	return cfg
}

func saveAutoBackupConfig(cfg AutoBackupConfig) error {
	_ = os.MkdirAll("/etc/r3p", 0755)
	return settingsDBSaveJSON(bucketSettings, "autobackup", autoBackupFile, 0600, cfg)
}

const autoBackupPassphraseMask = "••••••••"

func isMaskedAutoBackupPassphrase(p string) bool {
	t := strings.TrimSpace(p)
	return t != "" && strings.HasPrefix(t, "••••")
}

// publicAutoBackupConfig returns a copy safe to send to the UI. The stored
// passphrase must never be returned in clear text.
func publicAutoBackupConfig(cfg AutoBackupConfig) AutoBackupConfig {
	if cfg.Passphrase != "" {
		cfg.Passphrase = autoBackupPassphraseMask
	}
	return cfg
}

// mergeAutoBackupEncryption applies the request's optional encrypt/passphrase
// fields. A nil field or a masked passphrase preserves the stored value; a
// newly supplied passphrase must satisfy the minimum length.
func mergeAutoBackupEncryption(current AutoBackupConfig, encrypt *bool, passphrase *string) (AutoBackupConfig, error) {
	if encrypt != nil {
		current.Encrypt = *encrypt
	}
	if passphrase != nil {
		p := *passphrase
		if strings.TrimSpace(p) != "" && !isMaskedAutoBackupPassphrase(p) {
			if err := validateBackupPassphrase(p); err != nil {
				return current, err
			}
			current.Passphrase = p
		}
	}
	if current.Encrypt {
		if err := validateBackupPassphrase(current.Passphrase); err != nil {
			return current, fmt.Errorf("encryption enabled but passphrase is missing or invalid: %w", err)
		}
	}
	return current, nil
}

// validateAutoBackupTargetDir restricts auto-backup destinations to mounted
// storage/temp roots and rejects shell metacharacters, whitespace and control
// characters. The path is interpolated into a root cron command by
// syncAutoBackupToCron, so this validation is security-critical.
func validateAutoBackupTargetDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("target directory is required")
	}
	disallowed := " \t\r\n;|&$()<>`'\"*?[]{}!#~"
	if runtime.GOOS != "windows" {
		disallowed += "\\"
	}
	if strings.ContainsAny(trimmed, disallowed) {
		return "", fmt.Errorf("target directory contains disallowed characters")
	}
	if strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("target directory must not contain '..'")
	}
	clean := filepath.Clean(trimmed)
	if clean == "." || clean == string(filepath.Separator) {
		return "", fmt.Errorf("target directory is invalid")
	}
	if !filepath.IsAbs(clean) && !strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("target directory must be an absolute path")
	}
	allowedRoots := []string{"/mnt", "/media", "/overlay", "/tmp", os.TempDir()}
	for _, base := range allowedRoots {
		if base == "" {
			continue
		}
		baseClean := filepath.Clean(base)
		rel, err := filepath.Rel(baseClean, clean)
		if err != nil || rel == "." || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		return clean, nil
	}
	return "", fmt.Errorf("target directory must be under /mnt, /media, /overlay or /tmp")
}

// syncAutoBackupToCron updates /etc/crontabs/root with the configured auto-backup job.
func syncAutoBackupToCron(cfg AutoBackupConfig) error {
	cronMu.Lock()
	defer cronMu.Unlock()

	targetDir, err := validateAutoBackupTargetDir(cfg.TargetDir)
	if err != nil {
		return err
	}
	if !isValidCronSchedule(cfg.Schedule) {
		return fmt.Errorf("invalid backup cron schedule")
	}
	bType := strings.ToLower(strings.TrimSpace(cfg.BackupType))
	switch bType {
	case "full", "config", "db":
	default:
		bType = "full"
	}
	if cfg.Encrypt {
		if err := validateBackupPassphrase(cfg.Passphrase); err != nil {
			return fmt.Errorf("auto backup encryption is enabled but the passphrase is invalid: %w", err)
		}
	}

	entries := loadRootCrontab()
	var updated []CronEntry
	found := false

	cronCmd := fmt.Sprintf("/usr/bin/r3p-api backup %s %s %d", bType, targetDir, cfg.RetentionDays)
	cronDesc := fmt.Sprintf("R3P_AUTO_BACKUP: Auto backup %s to %s (retention %dd)", bType, targetDir, cfg.RetentionDays)

	for _, e := range entries {
		// Identify auto-backup job by r3p-api backup command or description tag
		if strings.Contains(e.Command, "r3p-api backup") || strings.Contains(e.Description, "R3P_AUTO_BACKUP") {
			found = true
			if cfg.Enabled {
				e.Schedule = cfg.Schedule
				e.Command = cronCmd
				e.Description = cronDesc
				e.Enabled = true
				updated = append(updated, e)
			}
			// If not enabled, we omit it to keep crontabs clean, or set e.Enabled = false
			continue
		}
		updated = append(updated, e)
	}

	if cfg.Enabled && !found {
		updated = append(updated, CronEntry{
			Index:       len(updated),
			Schedule:    cfg.Schedule,
			Command:     cronCmd,
			Description: cronDesc,
			Enabled:     true,
		})
	}

	saveRootCrontab(updated)
	return nil
}

// executeAutoBackup is the CLI/cron-compatible entry point. Encryption settings
// are loaded from persistent settings so the cron command itself never needs
// to contain (or log) a passphrase.
func executeAutoBackup(backupType, targetDir string, retentionDays int) (string, error) {
	cfg := loadAutoBackupConfig()
	cfg.BackupType = backupType
	cfg.TargetDir = targetDir
	cfg.RetentionDays = retentionDays
	return executeAutoBackupWithConfig(cfg)
}

// executeAutoBackupWithConfig performs the actual backup, saves it into
// targetDir, encrypts it when configured, and prunes old backups.
func executeAutoBackupWithConfig(cfg AutoBackupConfig) (string, error) {
	autoBackupMu.Lock()
	defer autoBackupMu.Unlock()

	targetDir, err := validateAutoBackupTargetDir(cfg.TargetDir)
	if err != nil {
		return "", err
	}
	bType := strings.ToLower(strings.TrimSpace(cfg.BackupType))
	switch bType {
	case "full", "config", "db":
	default:
		bType = "full"
	}
	if cfg.Encrypt {
		if err := validateBackupPassphrase(cfg.Passphrase); err != nil {
			return "", fmt.Errorf("encrypted auto backup cannot start: %w", err)
		}
	}

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return "", fmt.Errorf("không thể tạo thư mục lưu bản sao lưu %s: %w", targetDir, err)
	}

	ts := time.Now().Format("20060102-150405")
	ext := ".tar.gz"
	if cfg.Encrypt {
		ext = ".r3pbak"
	}
	fileName := fmt.Sprintf("r3p-backup-%s-%s%s", bType, ts, ext)
	outPath := filepath.Join(targetDir, fileName)

	build := func(dest string) error {
		switch bType {
		case "config":
			return buildSanitizedConfigTarGz(dest)
		case "db":
			_ = syncSettingsDB()
			return buildSettingsDBSnapshotTarGz(dest)
		default:
			_ = syncSettingsDB()
			return buildFullConfigTarGz(dest)
		}
	}

	var execOutput string
	var backupErr error
	if cfg.Encrypt {
		tmp, tmpErr := os.CreateTemp("", "r3p-autobackup-*.tar.gz")
		if tmpErr != nil {
			backupErr = fmt.Errorf("create plaintext temp: %w", tmpErr)
		} else {
			tmpPath := tmp.Name()
			tmp.Close()
			defer os.Remove(tmpPath)
			if err := build(tmpPath); err != nil {
				backupErr = err
				execOutput = "Encrypted backup build error: " + err.Error()
			} else if err := encryptBackupFile(tmpPath, outPath, cfg.Passphrase); err != nil {
				backupErr = err
				execOutput = "Encrypted backup error: " + err.Error()
				_ = os.Remove(outPath)
			} else {
				execOutput = "Encrypted " + bType + " backup created successfully."
			}
		}
	} else {
		if err := build(outPath); err != nil {
			backupErr = err
			execOutput = "Backup build error: " + err.Error()
			_ = os.Remove(outPath)
		} else {
			switch bType {
			case "config":
				execOutput = "Sanitized config backup created successfully."
			case "db":
				execOutput = "Settings database snapshot created successfully."
			default:
				execOutput = "Full system backup created successfully."
			}
		}
	}

	cfg.LastRun = time.Now().Format("2006-01-02 15:04:05")
	if backupErr != nil {
		cfg.LastStatus = "failed: " + backupErr.Error()
		cfg.LastOutput = execOutput
		_ = saveAutoBackupConfig(cfg)
		return "", backupErr
	}

	cfg.LastStatus = "success"
	cfg.LastFile = fileName
	cfg.LastOutput = execOutput
	_ = saveAutoBackupConfig(cfg)

	// Prune backups older than retentionDays
	if cfg.RetentionDays > 0 {
		pruneOldBackups(targetDir, cfg.RetentionDays)
	}

	log.Printf("[autobackup] %s backup completed (encrypted=%t): %s", bType, cfg.Encrypt, outPath)
	return outPath, nil
}

// buildSettingsDBSnapshotTarGz compresses the real settings database
// (/etc/r3p/r3p.db) and release metadata.
func buildSettingsDBSnapshotTarGz(destPath string) error {
	return buildSettingsDBSnapshotTarGzAt(destPath, backupSourceRoot)
}

func buildSettingsDBSnapshotTarGzAt(destPath, root string) error {
	items := []backupArchiveItem{{name: "etc/r3p/", mode: 0755, modTime: time.Now(), isDir: true}}
	for _, rel := range []string{"etc/r3p/r3p.db", "etc/r3p/version.json", "etc/r3p/SYSTEM_BLUEPRINT.md"} {
		if rel == "etc/r3p/r3p.db" && isSystemBackupRoot(root) {
			if data, ok := snapshotSettingsDBBytes(); ok {
				appendBackupFile(&items, root, rel, data, 0600, time.Now())
				continue
			}
		}
		data, info, ok, err := readBackupRelativeFile(root, rel)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		appendBackupFile(&items, root, rel, data, int64(info.Mode().Perm()), info.ModTime())
	}
	return writeBackupTarGz(destPath, items)
}

func isListableBackupFileName(name string) bool {
	if !strings.HasPrefix(name, "r3p-backup-") {
		return false
	}
	return strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tar") ||
		strings.HasSuffix(name, ".r3pbak")
}

// pruneOldBackups deletes backups older than retentionDays in targetDir.
func pruneOldBackups(targetDir string, retentionDays int) {
	if retentionDays <= 0 {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "r3p-backup-") &&
			(strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".r3pbak")) {
			info, iErr := e.Info()
			if iErr == nil && info.ModTime().Before(cutoff) {
				full := filepath.Join(targetDir, name)
				_ = os.Remove(full)
				log.Printf("[autobackup] pruned expired backup: %s (older than %d days)", name, retentionDays)
			}
		}
	}
}

// listExistingBackups scans targetDir for plaintext and encrypted backups.
func listExistingBackups(targetDir string) []BackupFileInfo {
	cleanDir := filepath.Clean(targetDir)
	entries, err := os.ReadDir(cleanDir)
	if err != nil {
		return []BackupFileInfo{}
	}
	var res []BackupFileInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if isListableBackupFileName(name) {
			info, iErr := e.Info()
			if iErr != nil {
				continue
			}
			bType := "full"
			if strings.Contains(name, "-config-") {
				bType = "config"
			} else if strings.Contains(name, "-db-") {
				bType = "db"
			}
			res = append(res, BackupFileInfo{
				Name:      name,
				Path:      filepath.Join(cleanDir, name),
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().Format("2006-01-02 15:04:05"),
				Type:      bType,
			})
		}
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].ModTime > res[j].ModTime
	})
	return res
}

// ─── HTTP Endpoints ──────────────────────────────────────────────────────────

// handleSystemAutoBackup handles GET (status/list) and POST (save config & sync to cron)
func handleSystemAutoBackup(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}

	if r.Method == http.MethodGet {
		cfg := loadAutoBackupConfig()
		backups := listExistingBackups(cfg.TargetDir)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"config":  publicAutoBackupConfig(cfg),
			"backups": backups,
			"total":   len(backups),
		})
		return
	}

	if r.Method == http.MethodPost {
		var req struct {
			Enabled       bool    `json:"enabled"`
			Schedule      string  `json:"schedule"`
			BackupType    string  `json:"backup_type"`
			TargetDir     string  `json:"target_dir"`
			RetentionDays int     `json:"retention_days"`
			Encrypt       *bool   `json:"encrypt"`
			Passphrase    *string `json:"passphrase"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Dữ liệu JSON không hợp lệ: "+err.Error())
			return
		}

		req.Schedule = strings.TrimSpace(req.Schedule)
		if req.Schedule == "" {
			req.Schedule = "0 2 * * *"
		}
		if !isValidCronSchedule(req.Schedule) {
			writeJSON(w, http.StatusBadRequest, false, "Biểu thức lịch Cron không hợp lệ (cần đúng chuẩn 5 trường ví dụ: '0 2 * * *')")
			return
		}

		req.BackupType = strings.ToLower(strings.TrimSpace(req.BackupType))
		switch req.BackupType {
		case "full", "config", "db":
		default:
			req.BackupType = "full"
		}

		current := loadAutoBackupConfig()
		targetInput := strings.TrimSpace(req.TargetDir)
		if targetInput == "" {
			targetInput = current.TargetDir
			if targetInput == "" {
				targetInput = defaultBackupDir
			}
		}
		targetDir, err := validateAutoBackupTargetDir(targetInput)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		if err := os.MkdirAll(targetDir, 0755); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Không thể tạo thư mục lưu trữ: "+err.Error())
			return
		}

		if req.RetentionDays < 0 {
			req.RetentionDays = 14
		}

		current.Enabled = req.Enabled
		current.Schedule = req.Schedule
		current.BackupType = req.BackupType
		current.TargetDir = targetDir
		current.RetentionDays = req.RetentionDays
		current, err = mergeAutoBackupEncryption(current, req.Encrypt, req.Passphrase)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}

		if err := saveAutoBackupConfig(current); err != nil {
			writeJSON(w, http.StatusInternalServerError, false, "Lỗi khi lưu cài đặt: "+err.Error())
			return
		}

		if err := syncAutoBackupToCron(current); err != nil {
			writeJSON(w, http.StatusInternalServerError, false, "Lỗi khi đồng bộ sang /etc/crontabs/root: "+err.Error())
			return
		}

		backups := listExistingBackups(current.TargetDir)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"message": "Đã lưu cài đặt và đồng bộ lịch sao lưu thành công sang /etc/crontabs/root!",
			"config":  publicAutoBackupConfig(current),
			"backups": backups,
		})
		return
	}

	writeJSON(w, http.StatusMethodNotAllowed, false, "Phương thức không được hỗ trợ")
}

// handleSystemAutoBackupRun triggers an immediate backup using current settings
func handleSystemAutoBackupRun(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "Phương thức không được hỗ trợ")
		return
	}

	cfg := loadAutoBackupConfig()
	createdPath, err := executeAutoBackupWithConfig(cfg)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "Chạy sao lưu thất bại: "+err.Error())
		return
	}

	backups := listExistingBackups(cfg.TargetDir)
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"message":      "Đã tạo bản sao lưu thành công tại " + filepath.Base(createdPath),
		"created_file": filepath.Base(createdPath),
		"config":       publicAutoBackupConfig(loadAutoBackupConfig()),
		"backups":      backups,
	})
}

// handleSystemAutoBackupFile handles downloading or deleting a specific backup file
func handleSystemAutoBackupFile(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}

	fileName := filepath.Base(r.URL.Query().Get("file"))
	if fileName == "" || fileName == "." || fileName == ".." || !isListableBackupFileName(fileName) {
		writeJSON(w, http.StatusBadRequest, false, "Tên file sao lưu không hợp lệ")
		return
	}

	cfg := loadAutoBackupConfig()
	targetDir, err := validateAutoBackupTargetDir(cfg.TargetDir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, err.Error())
		return
	}
	fullPath := filepath.Join(targetDir, fileName)

	if r.Method == http.MethodGet {
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			writeJSON(w, http.StatusNotFound, false, "File sao lưu không tồn tại")
			return
		}
		contentType := "application/octet-stream"
		if strings.HasSuffix(fileName, ".tar.gz") {
			contentType = "application/gzip"
		} else if strings.HasSuffix(fileName, ".tar") {
			contentType = "application/x-tar"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
		http.ServeFile(w, r, fullPath)
		return
	}

	if r.Method == http.MethodDelete {
		if err := os.Remove(fullPath); err != nil {
			writeJSON(w, http.StatusInternalServerError, false, "Không thể xóa file sao lưu: "+err.Error())
			return
		}
		backups := listExistingBackups(cfg.TargetDir)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"message": "Đã xóa bản sao lưu " + fileName + " thành công!",
			"backups": backups,
		})
		return
	}

	writeJSON(w, http.StatusMethodNotAllowed, false, "Phương thức không được hỗ trợ")
}
