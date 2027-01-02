package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── R3P Native Local Downloader & Unified Telegram Bot Poller ───────────────

var (
	downloaderConfigFile    = "/etc/r3p/downloader.json"
	downloaderQueueFile     = "/etc/r3p/downloader-queue.json"
	downloaderSchedulesFile = "/etc/r3p/downloader-schedules.json"
	downloaderCookiesFile   = "/etc/r3p/downloader-cookies.txt"

	legacyLocalConfigFile = "/etc/r3p/local-downloader.json"
	legacySdaDataDir      = "/mnt/sda1/download-host/data"
)

func isSda1Mounted() bool {
	b, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return false
	}
	s := string(b)
	return strings.Contains(s, "/mnt/sda1") || strings.Contains(s, "/mnt/sda ")
}

func getDefaultDownloadOutputDir() string {
	if isSda1Mounted() {
		d := "/mnt/sda1/Share/Downloads"
		if _, err := os.Stat("/mnt/sda1/Share"); os.IsNotExist(err) {
			d = "/mnt/sda1/downloads"
		} else if _, err := os.Stat("/mnt/sda1/Share/Downloads"); os.IsNotExist(err) {
			if st, legErr := os.Stat("/mnt/sda1/downloads"); legErr == nil && st.IsDir() {
				d = "/mnt/sda1/downloads"
			}
		}
		_ = os.MkdirAll(d, 0755)
		return d
	}
	d := "/overlay/downloads"
	_ = os.MkdirAll(d, 0755)
	return d
}

// DownloadPolicySettings controls yt-dlp download behavior on R3P.
type DownloadPolicySettings struct {
	VideoQuality         string  `json:"videoQuality"`
	ThumbnailFormat      string  `json:"thumbnailFormat"`
	OutputStructure      string  `json:"outputStructure"`
	FilenameTemplate     string  `json:"filenameTemplate"`
	MergeAudioVideo      bool    `json:"mergeAudioVideo"`
	MergeOutputFormat    string  `json:"mergeOutputFormat"`
	AllowImageDownloads  bool    `json:"allowImageDownloads"`
	MaxConcurrentJobs    int     `json:"maxConcurrentJobs"`
	FragmentConcurrency  int     `json:"fragmentConcurrency"`
	BandwidthLimit       string  `json:"bandwidthLimit"`
	RetryLimit           int     `json:"retryLimit"`
	RetryBackoffSeconds  int     `json:"retryBackoffSeconds"`
	SocketTimeoutSeconds int     `json:"socketTimeoutSeconds"`
	DuplicateUrlPolicy   string  `json:"duplicateUrlPolicy"`
	ExistingFilePolicy   string  `json:"existingFilePolicy"`
	JobTimeoutMinutes    int     `json:"jobTimeoutMinutes"`
	VerifyOutput         bool    `json:"verifyOutput"`
	AdaptiveMode         bool    `json:"adaptiveMode"`
	MaxOutputDirectoryGb float64 `json:"maxOutputDirectoryGb"`
	MinimumFreeDiskGb    float64 `json:"minimumFreeDiskGb"`
	RuntimeHistoryLimit  int     `json:"runtimeHistoryLimit"`
}

// DownloaderConfig holds persistent configuration for the local R3P downloader and Telegram bot.
type DownloaderConfig struct {
	SchemaVersion         int                    `json:"schemaVersion"`
	SystemID              string                 `json:"systemId"`
	TelegramBotToken      string                 `json:"telegramBotToken"`
	TelegramEnabled       bool                   `json:"telegramEnabled"`
	TelegramAllowedChatId string                 `json:"telegramAllowedChatId"`
	TelegramUpdateOffset  int64                  `json:"telegramUpdateOffset"`
	YtDlpPath             string                 `json:"ytDlpPath"`
	FfmpegPath            string                 `json:"ffmpegPath"`
	DenoPath              string                 `json:"denoPath"`
	OutputDirectory       string                 `json:"outputDirectory"`
	UrlRetentionDays      int                    `json:"urlRetentionDays"`
	DdnsEnabled           bool                   `json:"ddnsEnabled"`
	DdnsDomain            string                 `json:"ddnsDomain"`
	DdnsToken             string                 `json:"ddnsToken"`
	WorkerName            string                 `json:"workerName"`
	CookiesEnabled        bool                   `json:"cookiesEnabled"`
	DownloadSettings      DownloadPolicySettings `json:"downloadSettings"`
	SettingsRevision      int                    `json:"settingsRevision"`
}

// DownloadJob represents a single queued, active, or completed yt-dlp download task.
type DownloadJob struct {
	ID                  string   `json:"id"`
	ScheduleID          string   `json:"scheduleId,omitempty"`
	URL                 string   `json:"url"`
	Source              string   `json:"source"`
	TelegramChatID      string   `json:"telegramChatId,omitempty"`
	OutputDirectory     string   `json:"outputDirectory,omitempty"`
	Quality             string   `json:"quality,omitempty"`
	Attempts            int      `json:"attempts"`
	CreatedAt           string   `json:"createdAt"`
	RuntimeStatus       string   `json:"runtimeStatus"`
	Force               bool     `json:"force"`
	Progress            float64  `json:"progress,omitempty"`
	Speed               string   `json:"speed,omitempty"`
	ETA                 string   `json:"eta,omitempty"`
	OutputPath          string   `json:"outputPath"`
	OutputPaths         []string `json:"outputPaths,omitempty"`
	OutputBytes         int64    `json:"outputBytes"`
	OutputBytesMeasured bool     `json:"outputBytesMeasured,omitempty"`
	Error               string   `json:"error"`
	ReceivedAt          string   `json:"receivedAt"`
	StartedAt           string   `json:"startedAt,omitempty"`
	FinishedAt          string   `json:"finishedAt,omitempty"`
	WorkerID            string   `json:"workerId,omitempty"`
}

// ScheduledDownload represents a recurring automated download job.
type ScheduledDownload struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	OutputDirectory string `json:"outputDirectory"`
	Recurrence      string `json:"recurrence"`
	Time            string `json:"time"`
	Weekday         int    `json:"weekday"`
	DayOfMonth      int    `json:"dayOfMonth"`
	Enabled         bool   `json:"enabled"`
	CreatedAt       string `json:"createdAt"`
	LastRunAt       string `json:"lastRunAt"`
	LastRunStatus   string `json:"lastRunStatus"`
	LastJobID       string `json:"lastJobId"`
	NextRunAt       int64  `json:"nextRunAt"`
}

// TelegramRouteLogEntry records how an incoming Telegram message was analyzed and routed.
type TelegramRouteLogEntry struct {
	ID         string `json:"id"`
	UpdateID   int64  `json:"updateId"`
	ChatID     string `json:"chatId"`
	URL        string `json:"url"`
	Decision   string `json:"decision"`
	Reason     string `json:"reason"`
	JobID      string `json:"jobId"`
	JobStatus  string `json:"jobStatus"`
	ReceivedAt string `json:"receivedAt"`
}

var (
	dlMu              sync.Mutex
	dlConfig          DownloaderConfig
	dlQueue           []*DownloadJob
	dlSchedules       []*ScheduledDownload
	dlTelegramLog     []TelegramRouteLogEntry
	dlActiveCmds      = make(map[string]context.CancelFunc)
	dlTgState         = "initializing" // unconfigured | disabled | initializing | polling | conflict | auth_error | error
	dlTgLastErr       = ""
	dlTgLastErrCode   = 0
	dlTgLastPollAt    = ""
	dlTgLastSuccessAt = ""
	dlTgWebhookURL    = ""
	dlBotUsername     = ""
	dlTgPollCancel    context.CancelFunc
	dlTgWakeCh        = make(chan struct{}, 1)
)

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultDownloaderConfig() DownloaderConfig {
	return DownloaderConfig{
		SchemaVersion:         3,
		SystemID:              "r3p-local-downloader",
		TelegramBotToken:      "",
		TelegramEnabled:       false,
		TelegramAllowedChatId: "",
		TelegramUpdateOffset:  0,
		YtDlpPath:             "/usr/bin/yt-dlp",
		FfmpegPath:            "/usr/bin/ffmpeg",
		DenoPath:              "",
		OutputDirectory:       getDefaultDownloadOutputDir(),
		UrlRetentionDays:      30,
		DdnsEnabled:           false,
		DdnsDomain:            "",
		DdnsToken:             "",
		WorkerName:            "R3P-Local-Downloader",
		DownloadSettings: DownloadPolicySettings{
			VideoQuality:         "best",
			ThumbnailFormat:      "off",
			OutputStructure:      "media_type",
			FilenameTemplate:     "%(title).180B [%(id)s].%(ext)s",
			MergeAudioVideo:      true,
			MergeOutputFormat:    "mp4",
			AllowImageDownloads:  true,
			MaxConcurrentJobs:    1,
			FragmentConcurrency:  4,
			BandwidthLimit:       "",
			RetryLimit:           5,
			RetryBackoffSeconds:  2,
			SocketTimeoutSeconds: 30,
			DuplicateUrlPolicy:   "skip_pending",
			ExistingFilePolicy:   "skip",
			JobTimeoutMinutes:    0,
			VerifyOutput:         true,
			AdaptiveMode:         true,
			MaxOutputDirectoryGb: 0,
			MinimumFreeDiskGb:    1,
			RuntimeHistoryLimit:  100,
		},
		SettingsRevision: 29,
	}
}

// loadOrMigrateDownloaderConfig loads downloader config from r3p.db or /etc/r3p/downloader.json / legacy config once without data loss.
func loadOrMigrateDownloaderConfig(cfgPath string, legacyPaths []string) DownloaderConfig {
	cfg := defaultDownloaderConfig()
	if !settingsDBLoadJSON(bucketSettings, "downloader", cfgPath, &cfg) {
		migrated := false
		for _, legacy := range legacyPaths {
			if lb, lErr := os.ReadFile(legacy); lErr == nil {
				if json.Unmarshal(lb, &cfg) == nil {
					migrated = true
					break
				}
			}
		}
		if migrated {
			cfg.SchemaVersion = 3
			cfg.SystemID = "r3p-local-downloader"
			cfg.WorkerName = "R3P-Local-Downloader"
			_ = settingsDBSaveJSON(bucketSettings, "downloader", cfgPath, 0600, cfg)
		}
	}

	if strings.Contains(cfg.YtDlpPath, "\\") || cfg.YtDlpPath == "" {
		cfg.YtDlpPath = "/usr/bin/yt-dlp"
	}
	if strings.Contains(cfg.FfmpegPath, "\\") || cfg.FfmpegPath == "" {
		cfg.FfmpegPath = "/usr/bin/ffmpeg"
	}
	if strings.Contains(cfg.DenoPath, "\\") {
		cfg.DenoPath = ""
	}
	if strings.Contains(cfg.OutputDirectory, ":") || strings.Contains(cfg.OutputDirectory, "\\") || strings.TrimSpace(cfg.OutputDirectory) == "" {
		cfg.OutputDirectory = getDefaultDownloadOutputDir()
	}
	if strings.Contains(cfg.WorkerName, "DESKTOP-") || strings.TrimSpace(cfg.WorkerName) == "" {
		cfg.WorkerName = "R3P-Local-Downloader"
	}
	if strings.TrimSpace(cfg.SystemID) == "" || cfg.SystemID == "local-host-r3p-linux" {
		cfg.SystemID = "r3p-local-downloader"
	}
	cfg.DownloadSettings.OutputStructure = normalizeDownloadOutputStructure(cfg.DownloadSettings.OutputStructure)
	return cfg
}

func loadJSONWithMigration(primaryPath string, legacyPaths []string, dest interface{}) bool {
	if b, err := os.ReadFile(primaryPath); err == nil {
		return json.Unmarshal(b, dest) == nil
	}
	for _, legacy := range legacyPaths {
		if lb, err := os.ReadFile(legacy); err == nil {
			if json.Unmarshal(lb, dest) == nil {
				return true
			}
		}
	}
	return false
}

func initR3pDownloadRuntime() {
	_ = os.MkdirAll("/etc/r3p", 0755)

	dlConfig = loadOrMigrateDownloaderConfig(downloaderConfigFile, []string{
		legacyLocalConfigFile,
		filepath.Join(legacySdaDataDir, "local-config.json"),
	})
	syncR3pDownloaderSettings()

	var loadedQueue []*DownloadJob
	migratedQueue := false
	if !settingsDBLoadJSON(bucketCollections, "downloader_queue", downloaderQueueFile, &loadedQueue) {
		migratedQueue = loadJSONWithMigration(downloaderQueueFile, []string{
			filepath.Join(legacySdaDataDir, "runtime-queue.json"),
		}, &loadedQueue)
	}
	if loadedQueue == nil {
		loadedQueue = []*DownloadJob{}
	}
	for _, j := range loadedQueue {
		if j.RuntimeStatus == "RUNNING" {
			j.RuntimeStatus = "QUEUED"
		}
	}
	dlMu.Lock()
	dlQueue = loadedQueue
	if migratedQueue {
		saveDownloaderQueue()
	}
	dlMu.Unlock()

	var loadedSchedules []*ScheduledDownload
	migratedSched := false
	if !settingsDBLoadJSON(bucketCollections, "downloader_schedules", downloaderSchedulesFile, &loadedSchedules) {
		migratedSched = loadJSONWithMigration(downloaderSchedulesFile, []string{
			filepath.Join(legacySdaDataDir, "scheduled-downloads.json"),
		}, &loadedSchedules)
	}
	if loadedSchedules == nil {
		loadedSchedules = []*ScheduledDownload{}
	}
	dlMu.Lock()
	dlSchedules = loadedSchedules
	if migratedSched && len(dlSchedules) > 0 {
		saveDownloaderSchedules()
	}
	dlMu.Unlock()

	log.Printf("R3P Native Local Downloader initialized (output=%s)", dlConfig.OutputDirectory)

	go downloadWorkerLoop()
	go r3pTelegramPollerLoop()
}

// getRouterLanIP retrieves the primary LAN IP dynamically configured on the router.
func getRouterLanIP() string {
	if out, err := runCmd(2, "uci", "-q", "get", "network.lan.ipaddr"); err == nil {
		ip := strings.TrimSpace(out)
		if ip != "" && strings.Contains(ip, ".") {
			return ip
		}
	}
	if out, err := runCmd(2, "ip", "-4", "addr", "show", "br-lan"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "inet ") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					ip := strings.Split(fields[1], "/")[0]
					if ip != "" {
						return ip
					}
				}
			}
		}
	}
	return "192.168.2.1"
}

func resolveMountAndSubdir(dir string) (string, string) {
	cleaned := filepath.ToSlash(filepath.Clean(strings.TrimSpace(dir)))
	if strings.HasPrefix(cleaned, "/mnt/sda1/") {
		return "/mnt/sda1", strings.TrimPrefix(cleaned, "/mnt/sda1/")
	}
	if cleaned == "/mnt/sda1" {
		return "/mnt/sda1", ""
	}
	if strings.HasPrefix(cleaned, "/mnt/sda/") {
		return "/mnt/sda1", strings.TrimPrefix(cleaned, "/mnt/sda/")
	}
	if cleaned == "/mnt/sda" {
		return "/mnt/sda1", ""
	}
	if strings.HasPrefix(cleaned, "/overlay/") {
		return "/overlay", strings.TrimPrefix(cleaned, "/overlay/")
	}
	return "/overlay", "downloads"
}

func syncR3pDownloaderSettings() {
	ddnsDom := ""
	if out, err := runCmd(2, "uci", "-q", "get", "ddns.myddns.domain"); err == nil {
		ddnsDom = strings.TrimSpace(out)
	}

	tgPath := strings.TrimSpace(os.Getenv("R3P_TELEGRAM_CONFIG"))
	if tgPath == "" {
		tgPath = "/etc/r3p/telegram.json"
	}
	type tgFileModel struct {
		BotToken string `json:"bot_token"`
		ChatID   string `json:"chat_id"`
		Mount    string `json:"mount"`
		Path     string `json:"path"`
		Enabled  bool   `json:"enabled"`
	}
	var tg tgFileModel
	tgFileExists := false
	if tgPath == "/etc/r3p/telegram.json" {
		tgFileExists = settingsDBLoadJSON(bucketSettings, "telegram", tgPath, &tg)
	} else if b, err := os.ReadFile(tgPath); err == nil {
		if json.Unmarshal(b, &tg) == nil {
			tgFileExists = true
		}
	}

	dlMu.Lock()
	// 1. Preserve valid Linux OutputDirectory instead of overwriting user choices.
	outDir := strings.TrimSpace(dlConfig.OutputDirectory)
	changedCfg := false
	if outDir == "" || strings.Contains(outDir, ":") || strings.Contains(outDir, "\\") {
		outDir = getDefaultDownloadOutputDir()
		dlConfig.OutputDirectory = outDir
		changedCfg = true
	}

	// 2. Telegram API & Chat ID synchronization (never overwrite configured tokens with empty defaults).
	if tg.BotToken != "" && dlConfig.TelegramBotToken == "" {
		dlConfig.TelegramBotToken = tg.BotToken
		dlConfig.TelegramEnabled = tg.Enabled
		changedCfg = true
	}
	if tg.ChatID != "" && dlConfig.TelegramAllowedChatId == "" {
		dlConfig.TelegramAllowedChatId = tg.ChatID
		changedCfg = true
	}

	mountTarget, pathTarget := resolveMountAndSubdir(outDir)

	changedTgFile := false
	if dlConfig.TelegramBotToken != "" {
		if tg.BotToken != dlConfig.TelegramBotToken {
			tg.BotToken = dlConfig.TelegramBotToken
			changedTgFile = true
		}
		if tg.ChatID != dlConfig.TelegramAllowedChatId {
			tg.ChatID = dlConfig.TelegramAllowedChatId
			changedTgFile = true
		}
		if tg.Enabled != dlConfig.TelegramEnabled {
			tg.Enabled = dlConfig.TelegramEnabled
			changedTgFile = true
		}
		if tg.Mount != mountTarget || tg.Path != pathTarget {
			tg.Mount = mountTarget
			tg.Path = pathTarget
			changedTgFile = true
		}
	}

	// 3. DDNS domain synchronization.
	if ddnsDom != "" && dlConfig.DdnsDomain != ddnsDom {
		dlConfig.DdnsDomain = ddnsDom
		changedCfg = true
	}
	ddnsActive := dlConfig.DdnsDomain != "" || dlConfig.DdnsToken != ""
	if dlConfig.DdnsEnabled != ddnsActive {
		dlConfig.DdnsEnabled = ddnsActive
		changedCfg = true
	}

	if changedCfg {
		saveDownloaderConfig()
	}
	syncTok := dlConfig.TelegramBotToken
	syncChat := dlConfig.TelegramAllowedChatId
	syncEn := dlConfig.TelegramEnabled
	dlMu.Unlock()

	_ = os.MkdirAll(outDir, 0755)

	if shouldWriteTelegramFile(tgFileExists, changedTgFile, syncTok) {
		if tgPath == "/etc/r3p/telegram.json" {
			_ = settingsDBSaveJSON(bucketSettings, "telegram", tgPath, 0600, tg)
		} else {
			_ = writePrivateJSON(tgPath, tg)
		}
	}
	telegramDownloader.syncFromDownloader(syncTok, syncChat, syncEn, mountTarget, pathTarget)
}

func shouldWriteTelegramFile(fileExists, changed bool, token string) bool {
	return token != "" && (!fileExists || changed)
}

func wakeUnifiedTelegramPoller(cancelActivePoll bool) {
	if cancelActivePoll {
		dlMu.Lock()
		cancelFn := dlTgPollCancel
		dlMu.Unlock()
		if cancelFn != nil {
			cancelFn()
		}
	}
	select {
	case dlTgWakeCh <- struct{}{}:
	default:
	}
}

func syncTelegramConfigToDownloader(botToken, chatID string, enabled bool, mount, subPath string) {
	botToken = strings.TrimSpace(botToken)
	chatID = strings.TrimSpace(chatID)
	mount = strings.TrimSpace(mount)
	subPath = strings.TrimSpace(subPath)
	var dest string
	if mount != "" || subPath != "" {
		if validated, err := validateDownloadDestination(mount, subPath); err == nil && validated != "" {
			dest = validated
		}
	}
	dlMu.Lock()
	tokenChanged := dlConfig.TelegramBotToken != botToken
	changed := tokenChanged || dlConfig.TelegramAllowedChatId != chatID || dlConfig.TelegramEnabled != enabled
	if tokenChanged {
		dlConfig.TelegramBotToken = botToken
		dlConfig.TelegramUpdateOffset = 0
		dlTgWebhookURL = ""
		dlBotUsername = ""
	}
	dlConfig.TelegramAllowedChatId = chatID
	dlConfig.TelegramEnabled = enabled
	if dest != "" && dlConfig.OutputDirectory != dest {
		dlConfig.OutputDirectory = dest
		changed = true
	}
	if changed {
		saveDownloaderConfig()
	}
	dlMu.Unlock()
	if changed {
		wakeUnifiedTelegramPoller(tokenChanged || !enabled)
	}
}

func appendTelegramRouteLog(entry TelegramRouteLogEntry) {
	if strings.TrimSpace(entry.ReceivedAt) == "" {
		entry.ReceivedAt = time.Now().Format("2006-01-02 15:04:05")
	}
	dlMu.Lock()
	dlTelegramLog = append([]TelegramRouteLogEntry{entry}, dlTelegramLog...)
	if len(dlTelegramLog) > 64 {
		dlTelegramLog = dlTelegramLog[:64]
	}
	dlMu.Unlock()
}

func updateTelegramRouteLogEntry(id, jobStatus, reason string, updateID int64) {
	if id == "" {
		return
	}
	dlMu.Lock()
	for i := range dlTelegramLog {
		if dlTelegramLog[i].ID == id {
			if jobStatus != "" {
				dlTelegramLog[i].JobStatus = jobStatus
			}
			if reason != "" {
				dlTelegramLog[i].Reason = reason
			}
			if updateID > 0 {
				dlTelegramLog[i].UpdateID = updateID
			}
			break
		}
	}
	dlMu.Unlock()
}

func truncateLogText(s string, maxRunes int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

func saveDownloaderConfig() {
	_ = settingsDBSaveJSON(bucketSettings, "downloader", downloaderConfigFile, 0600, dlConfig)
}

func saveDownloaderQueue() {
	_ = settingsDBSaveJSON(bucketCollections, "downloader_queue", downloaderQueueFile, 0600, dlQueue)
}

func saveDownloaderSchedules() {
	_ = settingsDBSaveJSON(bucketCollections, "downloader_schedules", downloaderSchedulesFile, 0600, dlSchedules)
}

func isTerminalDownloadJob(status string) bool {
	return status == "COMPLETED" || status == "FAILED" || status == "ERROR1" || status == "ERROR2" || status == "CANCELLED"
}

var (
	cachedYtVer  string
	cachedYtErr  string
	cachedYtTime time.Time
	cachedYtMu   sync.Mutex
)

func getYtDlpVer() (string, string) {
	cachedYtMu.Lock()
	if !cachedYtTime.IsZero() && ((cachedYtVer != "" && time.Since(cachedYtTime) < 10*time.Minute) || (cachedYtErr != "" && time.Since(cachedYtTime) < 2*time.Minute)) {
		v, e := cachedYtVer, cachedYtErr
		cachedYtMu.Unlock()
		return v, e
	}
	cachedYtMu.Unlock()

	dlMu.Lock()
	bin := dlConfig.YtDlpPath
	dlMu.Unlock()
	if bin == "" {
		bin = "/usr/bin/yt-dlp"
	}
	if _, err := os.Stat(bin); err != nil {
		if p, lookErr := exec.LookPath("yt-dlp"); lookErr == nil {
			bin = p
		}
	}
	// On MT7621 MIPSLE @ 880MHz, python3 yt-dlp initialization takes ~6s, so allow 15s.
	out, err := runCmd(15, bin, "--version")
	cachedYtMu.Lock()
	defer cachedYtMu.Unlock()
	cachedYtTime = time.Now()
	if err != nil || strings.TrimSpace(out) == "" {
		cachedYtVer = ""
		cachedYtErr = "yt-dlp not found"
		return "", "yt-dlp not found"
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	cachedYtVer = strings.TrimSpace(lines[0])
	cachedYtErr = ""
	return cachedYtVer, ""
}

func checkTelegramToken(token string) map[string]interface{} {
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	token = strings.TrimSpace(token)
	if token == "" {
		return map[string]interface{}{
			"configured": false,
			"reachable":  nil,
			"tokenValid": nil,
			"checkedAt":  checkedAt,
			"message":    "Chưa cấu hình Telegram bot token.",
		}
	}
	client := newTelegramHTTPClient(6 * time.Second)
	resp, err := client.Get("https://api.telegram.org/bot" + token + "/getMe")
	if err != nil {
		return map[string]interface{}{
			"configured": true,
			"reachable":  false,
			"tokenValid": nil,
			"checkedAt":  checkedAt,
			"message":    "Không tới được Telegram API: " + sanitizeTelegramError(token, err),
		}
	}
	defer resp.Body.Close()
	var data struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			IsBot     bool   `json:"is_bot"`
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"result"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data)
	if resp.StatusCode == 200 && data.OK && data.Result.IsBot {
		dlMu.Lock()
		if dlConfig.TelegramBotToken == "" || dlConfig.TelegramBotToken == token {
			dlBotUsername = data.Result.Username
		}
		dlMu.Unlock()
		return map[string]interface{}{
			"configured":  true,
			"reachable":   true,
			"tokenValid":  true,
			"botUsername": data.Result.Username,
			"botName":     data.Result.FirstName,
			"checkedAt":   checkedAt,
			"message":     "Telegram API và bot token hoạt động cục bộ trên R3P.",
		}
	}
	return map[string]interface{}{
		"configured": true,
		"reachable":  true,
		"tokenValid": false,
		"checkedAt":  checkedAt,
		"message":    data.Description,
	}
}

func newTelegramHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			IdleConnTimeout:       20 * time.Second,
		},
	}
}

func getTelegramWebhookInfo(token string) (string, error) {
	if strings.TrimSpace(token) == "" {
		return "", nil
	}
	client := newTelegramHTTPClient(6 * time.Second)
	resp, err := client.Get("https://api.telegram.org/bot" + token + "/getWebhookInfo")
	if err != nil {
		return "", errors.New(sanitizeTelegramError(token, err))
	}
	defer resp.Body.Close()
	var data struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			URL string `json:"url"`
		} `json:"result"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data)
	if !data.OK {
		if data.Description != "" {
			return "", fmt.Errorf("%s", data.Description)
		}
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	dlMu.Lock()
	dlTgWebhookURL = data.Result.URL
	dlMu.Unlock()
	return data.Result.URL, nil
}

func ensureTelegramWebhookDeleted(token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	hookURL, err := getTelegramWebhookInfo(token)
	if err != nil {
		return err
	}
	if strings.TrimSpace(hookURL) == "" {
		return nil
	}
	client := newTelegramHTTPClient(8 * time.Second)
	resp, err := client.Get("https://api.telegram.org/bot" + token + "/deleteWebhook?drop_pending_updates=false")
	if err != nil {
		return errors.New(sanitizeTelegramError(token, err))
	}
	defer resp.Body.Close()
	var data struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&data)
	if !data.OK {
		if data.Description != "" {
			return fmt.Errorf("deleteWebhook: %s", data.Description)
		}
		return fmt.Errorf("deleteWebhook: HTTP %d", resp.StatusCode)
	}
	dlMu.Lock()
	dlTgWebhookURL = ""
	dlMu.Unlock()
	return nil
}

func sendR3pTelegramChatAction(chatID, action string) {
	dlMu.Lock()
	tok := dlConfig.TelegramBotToken
	dlMu.Unlock()
	if tok == "" || chatID == "" || action == "" {
		return
	}
	payload := map[string]string{"chat_id": chatID, "action": action}
	b, _ := json.Marshal(payload)
	client := newTelegramHTTPClient(5 * time.Second)
	resp, err := client.Post("https://api.telegram.org/bot"+tok+"/sendChatAction", "application/json", bytes.NewReader(b))
	if err == nil && resp != nil {
		resp.Body.Close()
	}
}

func sendR3pTelegramMsg(chatID, text string) error {
	dlMu.Lock()
	tok := dlConfig.TelegramBotToken
	dlMu.Unlock()
	if tok == "" || chatID == "" {
		return fmt.Errorf("missing token or chat_id")
	}
	chunks := splitTelegramMessage(text, 3800)
	if len(chunks) == 0 {
		return nil
	}
	client := newTelegramHTTPClient(12 * time.Second)
	for _, chunk := range chunks {
		payload := map[string]string{"chat_id": chatID, "text": chunk}
		b, _ := json.Marshal(payload)
		resp, err := client.Post("https://api.telegram.org/bot"+tok+"/sendMessage", "application/json", bytes.NewReader(b))
		if err != nil {
			return errors.New(sanitizeTelegramError(tok, err))
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		var tgResp struct {
			OK          bool   `json:"ok"`
			ErrorCode   int    `json:"error_code"`
			Description string `json:"description"`
		}
		_ = json.Unmarshal(bodyBytes, &tgResp)
		if resp.StatusCode >= 300 || !tgResp.OK {
			if tgResp.Description != "" {
				return fmt.Errorf("Telegram HTTP %d (%d): %s", resp.StatusCode, tgResp.ErrorCode, tgResp.Description)
			}
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
	}
	return nil
}

func downloaderOutputStorageStatus(dir string) map[string]interface{} {
	if dir == "" {
		dlMu.Lock()
		dir = dlConfig.OutputDirectory
		dlMu.Unlock()
	}
	_ = os.MkdirAll(dir, 0755)
	var totalBytes, freeBytes, usedBytes int64
	dfOut, _ := runCmd(3, "df", "-k", dir)
	lines := strings.Split(dfOut, "\n")
	if len(lines) >= 2 {
		f := strings.Fields(lines[1])
		if len(f) >= 4 {
			totK, _ := strconv.ParseInt(f[1], 10, 64)
			usedK, _ := strconv.ParseInt(f[2], 10, 64)
			availK, _ := strconv.ParseInt(f[3], 10, 64)
			totalBytes = totK * 1024
			usedBytes = usedK * 1024
			freeBytes = availK * 1024
		}
	}
	dlMu.Lock()
	minDiskGb := dlConfig.DownloadSettings.MinimumFreeDiskGb
	dlMu.Unlock()
	return map[string]interface{}{
		"writable":     true,
		"usedBytes":    usedBytes,
		"freeBytes":    freeBytes,
		"freeGb":       fmt.Sprintf("%.2f", float64(freeBytes)/(1024*1024*1024)),
		"totalBytes":   totalBytes,
		"limitReached": false,
		"lowDisk":      freeBytes > 0 && freeBytes < int64(minDiskGb*1024*1024*1024),
		"error":        "",
	}
}

func publicDownloaderConfig() map[string]interface{} {
	dlMu.Lock()
	cfg := dlConfig
	dlMu.Unlock()
	tgTail := ""
	if len(cfg.TelegramBotToken) >= 4 {
		tgTail = cfg.TelegramBotToken[len(cfg.TelegramBotToken)-4:]
	}
	chatTail := ""
	if len(cfg.TelegramAllowedChatId) >= 4 {
		chatTail = cfg.TelegramAllowedChatId[len(cfg.TelegramAllowedChatId)-4:]
	}
	cookiesConfigured, cookiesCount, cookiesDomains := downloaderCookiesStatus()
	return map[string]interface{}{
		"systemId":                   cfg.SystemID,
		"platform":                   "linux",
		"schemaVersion":              cfg.SchemaVersion,
		"settingsRevision":           cfg.SettingsRevision,
		"workerName":                 cfg.WorkerName,
		"telegramTokenConfigured":    cfg.TelegramBotToken != "",
		"telegramTokenLast4":         tgTail,
		"telegramEnabled":            cfg.TelegramEnabled,
		"telegramChatIdConfigured":   cfg.TelegramAllowedChatId != "",
		"telegramAllowedChatIdLast4": chatTail,
		"telegramAllowedChatId":      cfg.TelegramAllowedChatId,
		"ytDlpPath":                  cfg.YtDlpPath,
		"ffmpegPath":                 cfg.FfmpegPath,
		"denoPath":                   cfg.DenoPath,
		"outputDirectory":            cfg.OutputDirectory,
		"urlRetentionDays":           cfg.UrlRetentionDays,
		"ddnsEnabled":                cfg.DdnsEnabled,
		"ddnsDomain":                 cfg.DdnsDomain,
		"ddnsTokenConfigured":        cfg.DdnsToken != "",
		"cookiesEnabled":             cfg.CookiesEnabled,
		"cookiesConfigured":          cookiesConfigured,
		"cookiesCount":               cookiesCount,
		"cookiesDomains":             cookiesDomains,
		"downloadSettings":           cfg.DownloadSettings,
	}
}

func checkDownloaderSystemTools() []map[string]interface{} {
	defs := []struct {
		ID       string
		Name     string
		Bin      string
		Args     []string
		Required bool
		Desc     string
	}{
		{"r3p-api", "R3P Core Service", "/usr/bin/r3p-api", nil, true, "Dịch vụ trung tâm R3P Home Server OS (Web UI, REST API v1, Downloader & AI)"},
		{"yt-dlp", "yt-dlp", "/usr/bin/yt-dlp", []string{"--version"}, true, "Công cụ tải video cốt lõi cho YouTube, TikTok, Facebook..."},
		{"ffmpeg", "FFmpeg", "/usr/bin/ffmpeg", []string{"-version"}, true, "Ghép nối âm thanh, video và xử lý media trên Linux"},
		{"aria2c", "aria2c", "/usr/bin/aria2c", []string{"--version"}, false, "Bộ tăng tốc tải phân đoạn đa luồng"},
		{"python", "Python 3", "/usr/bin/python3", []string{"--version"}, true, "Môi trường thực thi yt-dlp trên OpenWrt Linux"},
		{"curl", "cURL", "/usr/bin/curl", []string{"--version"}, true, "Truyền tải HTTP/HTTPS & Telegram API"},
	}

	var results []map[string]interface{}
	for _, d := range defs {
		installed := false
		ver := ""
		binPath := d.Bin
		if _, err := os.Stat(binPath); err != nil {
			if p, lookErr := exec.LookPath(filepath.Base(binPath)); lookErr == nil {
				binPath = p
			}
		}
		if d.ID == "r3p-api" {
			installed = true
			ver = getCurrentSystemVersion().Version
		} else if d.ID == "yt-dlp" {
			v, _ := getYtDlpVer()
			if v != "" {
				installed = true
				ver = v
			}
		} else if _, err := os.Stat(binPath); err == nil {
			installed = true
			if out, cmdErr := runCmd(4, binPath, d.Args...); cmdErr == nil {
				lines := strings.Split(strings.TrimSpace(out), "\n")
				if len(lines) > 0 {
					ver = strings.TrimSpace(lines[0])
					if len(ver) > 48 {
						ver = ver[:48]
					}
				}
			}
		}
		results = append(results, map[string]interface{}{
			"id":        d.ID,
			"name":      d.Name,
			"installed": installed,
			"version":   ver,
			"path":      binPath,
			"required":  d.Required,
			"desc":      d.Desc,
		})
	}
	return results
}

var ytProgressRegex = regexp.MustCompile(`\[download\]\s+([\d.]+)%.*?(?:\s+at\s+(\S+))?(?:\s+ETA\s+(\S+))?`)

func resolveJobVideoQuality(jobQuality, settingsQuality string) string {
	q := strings.ToLower(strings.TrimSpace(jobQuality))
	switch q {
	case "best", "1080p", "720p", "audio":
		return q
	}
	sq := strings.ToLower(strings.TrimSpace(settingsQuality))
	if sq == "" {
		return "best"
	}
	return sq
}

func startDownloadJob(job *DownloadJob) {
	dlMu.Lock()
	cfg := dlConfig
	settings := cfg.DownloadSettings
	outDir := job.OutputDirectory
	if outDir == "" || strings.Contains(outDir, ":") || strings.Contains(outDir, "\\") {
		outDir = cfg.OutputDirectory
	}
	jobTimeoutMin := settings.JobTimeoutMinutes
	if jobTimeoutMin <= 0 {
		jobTimeoutMin = 30
	} else if jobTimeoutMin > 180 {
		jobTimeoutMin = 180
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(jobTimeoutMin)*time.Minute)
	dlActiveCmds[job.ID] = cancel
	job.RuntimeStatus = "RUNNING"
	job.WorkerID = cfg.WorkerName
	job.Attempts++
	job.StartedAt = time.Now().UTC().Format(time.RFC3339)
	vq := resolveJobVideoQuality(job.Quality, settings.VideoQuality)
	saveDownloaderQueue()
	dlMu.Unlock()

	go func() {
		defer cancel()
		defer func() {
			dlMu.Lock()
			delete(dlActiveCmds, job.ID)
			dlMu.Unlock()
		}()

		if err := validatePublicDownloadHost(ctx, job.URL); err != nil {
			finishDownloadJob(job, false, false, "", nil, "URL blocked before download: "+err.Error())
			return
		}

		_ = os.MkdirAll(outDir, 0755)
		structure := normalizeDownloadOutputStructure(settings.OutputStructure)
		tempDir := filepath.Join(outDir, ".tmp-"+job.ID)
		_ = os.MkdirAll(tempDir, 0755)
		defer os.RemoveAll(tempDir)

		// Fast path 1: direct image URLs (e.g. .jpg/.png/.webp/.gif) skip Python yt-dlp startup completely.
		if isDirectImageURLLikely(job.URL) {
			if _, allImg, imgErr := tryDownloadDirectImageURL(ctx, job.URL, tempDir, job); imgErr == nil && len(allImg) > 0 {
				mainOut, finalPaths := classifyAndOrganizeDownloadOutputs(outDir, structure, settings.ExistingFilePolicy, job.URL, allImg)
				finishDownloadJob(job, true, false, mainOut, finalPaths, "")
				return
			}
		}
		// Fast path 2: TikTok Photo / Slideshow URLs (/photo/<id>) are unsupported by yt-dlp; download all slides directly in Go.
		if isTikTokPhotoURLLikely(job.URL) {
			if _, allTT, ttErr := tryDownloadTikTokPhotoPost(ctx, job.URL, tempDir, job); ttErr == nil && len(allTT) > 0 {
				mainOut, finalPaths := classifyAndOrganizeDownloadOutputs(outDir, structure, settings.ExistingFilePolicy, job.URL, allTT)
				finishDownloadJob(job, true, false, mainOut, finalPaths, "")
				return
			} else if ttErr != nil {
				finishDownloadJob(job, false, false, "", nil, "Không tải được album ảnh TikTok: "+ttErr.Error())
				return
			}
		}

		subFolder := ""
		useTempHome := false
		switch structure {
		case "media_type", "media_type_date":
			useTempHome = true
		case "media_type_extractor":
			useTempHome = true
			subFolder = "%(extractor_key)s"
		case "date":
			subFolder = "%(upload_date>%Y-%m-%d)s"
		case "extractor":
			subFolder = "%(extractor_key)s"
		case "extractor_date":
			subFolder = "%(extractor_key)s/%(upload_date>%Y-%m-%d)s"
		}
		tmpl := strings.TrimSpace(settings.FilenameTemplate)
		tmpl = strings.ReplaceAll(tmpl, "..", "")
		tmpl = strings.TrimLeft(tmpl, "/\\")
		if tmpl == "" {
			tmpl = "%(title).180B [%(id)s].%(ext)s"
		}
		homeBase := outDir
		if useTempHome {
			homeBase = tempDir
		}
		targetDir := homeBase
		if subFolder != "" {
			targetDir = filepath.Join(homeBase, subFolder)
		} else {
			_ = os.MkdirAll(targetDir, 0755)
		}

		hasFfmpeg := false
		if _, err := os.Stat("/usr/bin/ffmpeg"); err == nil {
			hasFfmpeg = true
		} else if _, err := exec.LookPath("ffmpeg"); err == nil {
			hasFfmpeg = true
		}

		bin := cfg.YtDlpPath
		if bin == "" {
			bin = "/usr/bin/yt-dlp"
		}

		runYtDlpAttempt := func(fallbackMode bool) ([]string, []string, error) {
			args := buildYtDlpCommandArgs(job, cfg, settings, tempDir, targetDir, tmpl, vq, hasFfmpeg, fallbackMode)
			execBin := bin
			execArgs := args
			if nicePath, nErr := exec.LookPath("nice"); nErr == nil && nicePath != "" {
				execBin = nicePath
				execArgs = append([]string{"-n", "10", bin}, args...)
			}
			cmd := exec.CommandContext(ctx, execBin, execArgs...)
			cmd.Dir = outDir

			stdout, _ := cmd.StdoutPipe()
			stderr, _ := cmd.StderrPipe()
			if err := cmd.Start(); err != nil {
				return nil, nil, fmt.Errorf("Failed to start yt-dlp: %w", err)
			}

			var outPaths []string
			var lastErrLines []string
			var lineMu sync.Mutex

			consumePipe := func(r io.Reader) {
				sc := bufio.NewScanner(r)
				for sc.Scan() {
					line := sc.Text()
					lineMu.Lock()
					if strings.HasPrefix(line, "__OUTPUT__") {
						p := strings.TrimSpace(strings.TrimPrefix(line, "__OUTPUT__"))
						if p != "" {
							outPaths = append(outPaths, p)
						}
					} else if m := ytProgressRegex.FindStringSubmatch(line); len(m) >= 2 {
						pct, _ := strconv.ParseFloat(m[1], 64)
						spd := ""
						eta := ""
						if len(m) >= 3 {
							spd = m[2]
						}
						if len(m) >= 4 {
							eta = m[3]
						}
						dlMu.Lock()
						job.Progress = pct
						job.Speed = spd
						job.ETA = eta
						dlMu.Unlock()
					} else if strings.TrimSpace(line) != "" {
						lastErrLines = append(lastErrLines, strings.TrimSpace(line))
						if len(lastErrLines) > 5 {
							lastErrLines = lastErrLines[len(lastErrLines)-5:]
						}
					}
					lineMu.Unlock()
				}
			}

			var wg sync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); consumePipe(stdout) }()
			go func() { defer wg.Done(); consumePipe(stderr) }()
			wg.Wait()

			return outPaths, lastErrLines, cmd.Wait()
		}

		outPaths, lastErrLines, err := runYtDlpAttempt(false)
		if err != nil && ctx.Err() == nil && isYtDlpFormatUnavailableError(lastErrLines) {
			dlMu.Lock()
			job.Progress = 0
			job.ETA = "Retrying fallback format..."
			dlMu.Unlock()
			outPaths, lastErrLines, err = runYtDlpAttempt(true)
		}

		if ctx.Err() != nil {
			finishDownloadJob(job, false, true, "", nil, "Cancelled by user")
			return
		}
		if err != nil {
			// Fallback 1: Direct image URL (Content-Type: image/*) without image file extension in URL
			if _, allImg, imgErr := tryDownloadDirectImageURL(ctx, job.URL, tempDir, job); imgErr == nil && len(allImg) > 0 {
				mainOut, finalPaths := classifyAndOrganizeDownloadOutputs(outDir, structure, settings.ExistingFilePolicy, job.URL, allImg)
				finishDownloadJob(job, true, false, mainOut, finalPaths, "")
				return
			}
			// Fallback 2: Shortened TikTok links (vt.tiktok.com / vm.tiktok.com) redirecting to /photo/<id> slideshow
			if isTikTokDomain(job.URL) {
				if _, allTT, ttErr := tryDownloadTikTokPhotoPost(ctx, job.URL, tempDir, job); ttErr == nil && len(allTT) > 0 {
					mainOut, finalPaths := classifyAndOrganizeDownloadOutputs(outDir, structure, settings.ExistingFilePolicy, job.URL, allTT)
					finishDownloadJob(job, true, false, mainOut, finalPaths, "")
					return
				}
			}
			// Fallback 3: Check if this URL is an image/photo share post that yt-dlp cannot parse (e.g. Facebook photo / post)
			if _, allP, fbErr := tryDownloadSocialImagePost(ctx, job.URL, tempDir, tempDir, job); fbErr == nil && len(allP) > 0 {
				mainOut, finalPaths := classifyAndOrganizeDownloadOutputs(outDir, structure, settings.ExistingFilePolicy, job.URL, allP)
				finishDownloadJob(job, true, false, mainOut, finalPaths, "")
				return
			}
			errMsg := strings.Join(lastErrLines, " | ")
			if errMsg == "" {
				errMsg = err.Error()
			}
			finishDownloadJob(job, false, false, "", nil, errMsg)
			return
		}

		mainOut, finalPaths := classifyAndOrganizeDownloadOutputs(outDir, structure, settings.ExistingFilePolicy, job.URL, outPaths)
		finishDownloadJob(job, true, false, mainOut, finalPaths, "")
	}()
}

func isYtDlpFormatUnavailableError(errLines []string) bool {
	joined := strings.ToLower(strings.Join(errLines, "\n"))
	return strings.Contains(joined, "requested format is not available") ||
		strings.Contains(joined, "no video formats found")
}

func buildYtDlpCommandArgs(
	job *DownloadJob,
	cfg DownloaderConfig,
	settings DownloadPolicySettings,
	tempDir, targetDir, tmpl, vq string,
	hasFfmpeg, fallbackMode bool,
) []string {
	playerClient := "youtube:player_client=android,ios"
	if fallbackMode {
		playerClient = "youtube:player_client=android_vr,ios,web"
	}
	args := []string{
		"--newline", "--no-warnings", "--progress",
		"--extractor-args", playerClient,
		"--http-chunk-size", "10M",
		"--paths", "temp:" + tempDir,
		"--paths", "home:" + targetDir,
		"-o", tmpl,
		"--print", "after_move:__OUTPUT__%(filepath)s",
	}

	formatSel := "22/18/b/best"
	if hasFfmpeg {
		if fallbackMode {
			formatSel = "bv*+ba/b/best"
		} else {
			formatSel = "bv*+ba/b"
		}
		switch vq {
		case "1080p":
			formatSel = "bv*[height<=1080]+ba/b[height<=1080]/bv*+ba/b/best"
		case "720p":
			formatSel = "bv*[height<=720]+ba/b[height<=720]/bv*+ba/b/best"
		case "audio":
			formatSel = "bestaudio/best"
		}
	} else {
		if fallbackMode {
			formatSel = "b/best"
		} else {
			switch vq {
			case "audio":
				formatSel = "ba/b/best"
			case "720p":
				formatSel = "22/18/best[height<=720]/b/best"
			default:
				formatSel = "22/18/b/best"
			}
		}
	}
	args = append(args, "--format", formatSel)

	if vq == "audio" && hasFfmpeg {
		args = append(args, "--extract-audio", "--audio-format", "mp3")
	} else if hasFfmpeg && settings.MergeAudioVideo && settings.MergeOutputFormat != "" && settings.MergeOutputFormat != "best" {
		args = append(args, "--remux-video", settings.MergeOutputFormat)
	}

	// Cap concurrent fragments to 4 so large files do not exhaust 512MB RAM on MT7621AT.
	frag := settings.FragmentConcurrency
	if frag < 1 {
		frag = 2
	} else if frag > 4 {
		frag = 4
	}
	args = append(args,
		"--concurrent-fragments", strconv.Itoa(frag),
		"--retries", strconv.Itoa(settings.RetryLimit),
		"--socket-timeout", strconv.Itoa(settings.SocketTimeoutSeconds),
		"--playlist-end", "10",
	)
	if settings.BandwidthLimit != "" {
		args = append(args, "--limit-rate", settings.BandwidthLimit)
	}
	if job.Force || settings.ExistingFilePolicy == "overwrite" {
		args = append(args, "--force-overwrites")
	} else {
		args = append(args, "--no-overwrites")
	}
	if hasFfmpeg {
		if cfg.FfmpegPath != "" {
			args = append(args, "--ffmpeg-location", cfg.FfmpegPath)
		}
		// Limit ffmpeg muxing/transcoding threads to 2 to keep router services responsive on large files.
		args = append(args, "--postprocessor-args", "ffmpeg:-threads 2")
	}
	if cfg.CookiesEnabled {
		if st, cErr := os.Stat(downloaderCookiesFile); cErr == nil && !st.IsDir() && st.Size() > 0 {
			args = append(args, "--cookies", downloaderCookiesFile)
		}
	}
	args = append(args, "--", job.URL)
	return args
}

func finishDownloadJob(job *DownloadJob, success, cancelled bool, outPath string, outPaths []string, errMsg string) {
	var totalBytes int64
	for _, p := range outPaths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			totalBytes += st.Size()
		}
	}
	if totalBytes == 0 && outPath != "" {
		if st, err := os.Stat(outPath); err == nil && !st.IsDir() {
			totalBytes = st.Size()
		}
	}

	dlMu.Lock()
	job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	job.OutputPath = outPath
	job.OutputPaths = outPaths
	job.OutputBytes = totalBytes
	job.OutputBytesMeasured = totalBytes > 0
	if cancelled {
		job.RuntimeStatus = "CANCELLED"
		job.Error = "Cancelled"
	} else if success {
		job.RuntimeStatus = "COMPLETED"
		job.Progress = 100
		job.Speed = ""
		job.ETA = "00:00"
		job.Error = ""
	} else {
		job.RuntimeStatus = "FAILED"
		job.Error = errMsg
	}

	for i := range dlTelegramLog {
		if dlTelegramLog[i].JobID == job.ID {
			dlTelegramLog[i].JobStatus = job.RuntimeStatus
			if errMsg != "" {
				dlTelegramLog[i].Reason = errMsg
			}
		}
	}
	saveDownloaderQueue()
	dlMu.Unlock()
	if success {
		invalidateStorageIndexCache()
	}

	if job.TelegramChatID != "" && !cancelled {
		var msg string
		if success {
			name := filepath.Base(outPath)
			if name == "" || name == "." {
				name = "media file"
			}
			icon, label := mediaFolderLabel(classifyMediaDownloadFolder(outPath))
			fileLine := fmt.Sprintf("%s (%s)", name, fmtBytesHuman(totalBytes))
			if len(outPaths) > 1 {
				fileLine = fmt.Sprintf("%d tệp — %s (%s)", len(outPaths), name, fmtBytesHuman(totalBytes))
			}
			msg = fmt.Sprintf("✅ Tải hoàn tất (#%s)!\n%s Phân loại: %s\nFile: %s\nLưu tại: %s", job.ID, icon, label, fileLine, filepath.ToSlash(filepath.Dir(outPath)))
		} else {
			cleanErr := errMsg
			if len(cleanErr) > 350 {
				cleanErr = cleanErr[:350] + "..."
			}
			if strings.Contains(errMsg, "Unsupported URL") && strings.Contains(errMsg, "/photo/") {
				cleanErr = "Không trích xuất được ảnh từ bài TikTok Photo này (bài có thể ở chế độ riêng tư hoặc đã bị xóa)."
			} else if strings.Contains(errMsg, "Cannot parse data") || strings.Contains(errMsg, "login.php") {
				cleanErr = "Nội dung này ở chế độ riêng tư (bạn bè/nhóm kín) hoặc Facebook yêu cầu đăng nhập."
			}
			msg = fmt.Sprintf("❌ Job #%s thất bại:\n%s", job.ID, cleanErr)
		}
		_ = sendR3pTelegramMsg(job.TelegramChatID, msg)
	}
}

// tryDownloadSocialImagePost handles image/photo posts (e.g. Facebook share post/photo)
// that yt-dlp cannot parse because they lack video streams.
func tryDownloadSocialImagePost(ctx context.Context, rawURL, targetDir, tempDir string, job *DownloadJob) (string, []string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", nil, err
	}
	host := strings.ToLower(u.Host)
	isFB := strings.Contains(host, "facebook.com") || strings.Contains(host, "fb.watch") || strings.Contains(host, "fb.com")
	if !isFB {
		return "", nil, fmt.Errorf("not a supported social image domain")
	}

	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}

	dlMu.Lock()
	cookiesEnabled := dlConfig.CookiesEnabled
	dlMu.Unlock()
	var activeCookies []*http.Cookie
	if cookiesEnabled {
		activeCookies = parseCookiesForURL(rawURL)
	}

	fetchMeta := func(ua string) (string, error) {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if rErr != nil {
			return "", rErr
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "vi,en;q=0.9")
		for _, ck := range activeCookies {
			req.AddCookie(ck)
		}
		resp, dErr := client.Do(req)
		if dErr != nil {
			return "", dErr
		}
		defer resp.Body.Close()
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		return string(bodyBytes), nil
	}

	// If authenticated cookies are present, try a desktop browser UA first to access non-public posts;
	// otherwise fall back to mobile/crawler UAs that trigger Facebook's OpenGraph server rendering.
	var htmlContent string
	if len(activeCookies) > 0 {
		htmlContent, _ = fetchMeta("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	}
	if !strings.Contains(htmlContent, "og:image") {
		htmlContent, _ = fetchMeta("WhatsApp/2.21.12.21 A")
	}
	if !strings.Contains(htmlContent, "og:image") {
		htmlContent, _ = fetchMeta("facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)")
	}

	ogImgRegex := regexp.MustCompile(`(?i)<meta\s+(?:property|name)=["']og:image["']\s+content=["']([^"']+)["']`)
	matches := ogImgRegex.FindAllStringSubmatch(htmlContent, -1)
	if len(matches) == 0 {
		ogImgRegex2 := regexp.MustCompile(`(?i)<meta\s+content=["']([^"']+)["']\s+(?:property|name)=["']og:image["']`)
		matches = ogImgRegex2.FindAllStringSubmatch(htmlContent, -1)
	}

	var imgURLs []string
	seen := make(map[string]bool)
	for _, m := range matches {
		if len(m) >= 2 {
			uStr := html.UnescapeString(m[1])
			if strings.HasPrefix(uStr, "http") && !seen[uStr] && !strings.Contains(uStr, "rsrc.php") {
				seen[uStr] = true
				imgURLs = append(imgURLs, uStr)
			}
		}
	}

	if len(imgURLs) == 0 {
		fbcdnRegex := regexp.MustCompile(`https://[^"'\s<>]+\.fbcdn\.net/[^"'\s<>]+`)
		for _, m := range fbcdnRegex.FindAllString(htmlContent, 10) {
			uStr := html.UnescapeString(m)
			if !seen[uStr] && !strings.Contains(uStr, "rsrc.php") && strings.Contains(uStr, "stp=dst-jpg") {
				seen[uStr] = true
				imgURLs = append(imgURLs, uStr)
			}
		}
	}

	if len(imgURLs) == 0 {
		return "", nil, fmt.Errorf("không tìm thấy ảnh trong bài viết Facebook này")
	}

	title := "Facebook_Photo"
	ogTitleRegex := regexp.MustCompile(`(?i)<meta\s+(?:property|name)=["']og:title["']\s+content=["']([^"']+)["']`)
	if tm := ogTitleRegex.FindStringSubmatch(htmlContent); len(tm) >= 2 {
		t := html.UnescapeString(tm[1])
		t = strings.TrimSpace(t)
		if t != "" {
			title = t
		}
	}
	safeTitle := sanitizeFilename(title)
	if len(safeTitle) > 60 {
		safeTitle = safeTitle[:60]
	}
	if safeTitle == "" {
		safeTitle = "Facebook_Photo"
	}

	_ = os.MkdirAll(targetDir, 0755)

	var downloadedPaths []string
	var totalBytes int64

	for idx, imgURL := range imgURLs {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		imgReq, iErr := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
		if iErr != nil {
			continue
		}
		imgReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
		imgReq.Header.Set("Referer", "https://www.facebook.com/")
		if cookiesEnabled {
			for _, ck := range parseCookiesForURL(imgURL) {
				imgReq.AddCookie(ck)
			}
		}
		imgResp, gErr := client.Do(imgReq)
		if gErr != nil {
			continue
		}

		if imgResp.StatusCode < 200 || imgResp.StatusCode >= 300 {
			imgResp.Body.Close()
			continue
		}

		ext := ".jpg"
		ctype := strings.ToLower(imgResp.Header.Get("Content-Type"))
		if strings.Contains(ctype, "png") {
			ext = ".png"
		} else if strings.Contains(ctype, "webp") {
			ext = ".webp"
		}

		var filename string
		if len(imgURLs) == 1 {
			filename = fmt.Sprintf("%s [%s]%s", safeTitle, job.ID, ext)
		} else {
			filename = fmt.Sprintf("%s_%d [%s]%s", safeTitle, idx+1, job.ID, ext)
		}
		outPath := filepath.Join(targetDir, filename)

		outF, cErr := os.Create(outPath)
		if cErr != nil {
			imgResp.Body.Close()
			continue
		}

		written, cpErr := io.Copy(outF, imgResp.Body)
		outF.Close()
		imgResp.Body.Close()

		if cpErr == nil && written > 0 {
			downloadedPaths = append(downloadedPaths, outPath)
			totalBytes += written
		} else {
			_ = os.Remove(outPath)
		}
	}

	if len(downloadedPaths) == 0 {
		return "", nil, fmt.Errorf("không thể tải file ảnh từ Facebook CDN")
	}

	dlMu.Lock()
	job.Progress = 100
	job.Speed = ""
	job.ETA = "00:00"
	job.OutputBytes = totalBytes
	job.OutputBytesMeasured = true
	dlMu.Unlock()

	return downloadedPaths[0], downloadedPaths, nil
}

var (
	tikwmAPIEndpoint         = "https://www.tikwm.com/api/"
	reTikTokUniversalDataTag = regexp.MustCompile(`(?s)<script[^>]+id=["']__UNIVERSAL_DATA_FOR_REHYDRATION__["'][^>]*>(.*?)</script>`)
)

func isTikTokDomain(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "tiktok.com" || strings.HasSuffix(h, ".tiktok.com")
}

func isTikTokPhotoURLLikely(rawURL string) bool {
	if !isTikTokDomain(rawURL) {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(u.Path), "/photo/")
}

func extractTikTokSSRImages(htmlBody string) (title string, author string, imgURLs []string) {
	m := reTikTokUniversalDataTag.FindStringSubmatch(htmlBody)
	if len(m) < 2 {
		return "", "", nil
	}
	var root map[string]interface{}
	if err := json.Unmarshal([]byte(m[1]), &root); err != nil {
		return "", "", nil
	}
	seen := map[string]bool{}
	var walk func(v interface{})
	walk = func(v interface{}) {
		switch node := v.(type) {
		case map[string]interface{}:
			if desc, ok := node["desc"].(string); ok && title == "" && strings.TrimSpace(desc) != "" {
				title = strings.TrimSpace(desc)
			}
			if authMap, ok := node["author"].(map[string]interface{}); ok && author == "" {
				if uid, ok2 := authMap["uniqueId"].(string); ok2 && strings.TrimSpace(uid) != "" {
					author = strings.TrimSpace(uid)
				}
			}
			if ip, ok := node["imagePost"].(map[string]interface{}); ok {
				if imgs, ok2 := ip["images"].([]interface{}); ok2 {
					for _, rawImg := range imgs {
						im, ok3 := rawImg.(map[string]interface{})
						if !ok3 {
							continue
						}
						iu, ok4 := im["imageURL"].(map[string]interface{})
						if !ok4 {
							continue
						}
						ul, ok5 := iu["urlList"].([]interface{})
						if !ok5 {
							continue
						}
						for _, rawU := range ul {
							s, _ := rawU.(string)
							s = strings.TrimSpace(s)
							if s != "" && (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) && !seen[s] {
								seen[s] = true
								imgURLs = append(imgURLs, s)
								break
							}
						}
					}
				}
			}
			for _, child := range node {
				walk(child)
			}
		case []interface{}:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(root)
	return title, author, imgURLs
}

func fetchTikWMPhotoAlbum(ctx context.Context, client *http.Client, rawURL string) (title string, author string, imgURLs []string, err error) {
	ep := strings.TrimSpace(tikwmAPIEndpoint)
	if ep == "" {
		return "", "", nil, errors.New("tikwm endpoint disabled")
	}
	sep := "?"
	if strings.Contains(ep, "?") {
		sep = "&"
	}
	reqURL := ep + sep + "url=" + url.QueryEscape(rawURL) + "&hd=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", nil, fmt.Errorf("tikwm HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", "", nil, err
	}
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			ID     string   `json:"id"`
			Title  string   `json:"title"`
			Images []string `json:"images"`
			Author struct {
				UniqueID string `json:"unique_id"`
				Nickname string `json:"nickname"`
			} `json:"author"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", "", nil, err
	}
	if parsed.Code != 0 {
		return "", "", nil, fmt.Errorf("tikwm code %d: %s", parsed.Code, parsed.Msg)
	}
	seen := map[string]bool{}
	for _, uStr := range parsed.Data.Images {
		uStr = strings.TrimSpace(uStr)
		if uStr != "" && (strings.HasPrefix(uStr, "https://") || strings.HasPrefix(uStr, "http://")) && !seen[uStr] {
			seen[uStr] = true
			imgURLs = append(imgURLs, uStr)
		}
	}
	return strings.TrimSpace(parsed.Data.Title), strings.TrimSpace(parsed.Data.Author.UniqueID), imgURLs, nil
}

// tryDownloadTikTokPhotoPost extracts and downloads all slides from a TikTok Photo / Slideshow post
// (direct SSR HTML first, then TikWM JSON fallback), saving into stagingDir for Videos/Images classification.
func tryDownloadTikTokPhotoPost(ctx context.Context, rawURL, stagingDir string, job *DownloadJob) (string, []string, error) {
	if !isTikTokDomain(rawURL) {
		return "", nil, errors.New("not a TikTok URL")
	}
	client := &http.Client{
		Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return validatePublicDownloadHost(req.Context(), req.URL.String())
		},
	}

	var title, author string
	var imgURLs []string

	// 1. Direct TikTok SSR HTML extraction (with optional user cookies)
	dlMu.Lock()
	cookiesEnabled := dlConfig.CookiesEnabled
	dlMu.Unlock()
	if req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil); rErr == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
		req.Header.Set("Accept-Language", "vi,en;q=0.9")
		if cookiesEnabled {
			for _, ck := range parseCookiesForURL(rawURL) {
				req.AddCookie(ck)
			}
		}
		if resp, dErr := client.Do(req); dErr == nil {
			htmlBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
			resp.Body.Close()
			title, author, imgURLs = extractTikTokSSRImages(string(htmlBytes))
		}
	}

	// 2. Fallback to TikWM lightweight JSON extractor when TikTok serves JS-only shell HTML
	if len(imgURLs) == 0 {
		t2, a2, imgs2, fErr := fetchTikWMPhotoAlbum(ctx, client, rawURL)
		if fErr == nil && len(imgs2) > 0 {
			if title == "" {
				title = t2
			}
			if author == "" {
				author = a2
			}
			imgURLs = imgs2
		}
	}

	if len(imgURLs) == 0 {
		return "", nil, errors.New("không tìm thấy ảnh nào trong bài TikTok này (bài có thể riêng tư hoặc là video)")
	}
	if len(imgURLs) > 35 {
		imgURLs = imgURLs[:35]
	}

	// Build clean readable base filename
	nameParts := []string{}
	if author != "" {
		nameParts = append(nameParts, author)
	}
	if title != "" {
		tClean := title
		if len(tClean) > 60 {
			tClean = tClean[:60]
		}
		nameParts = append(nameParts, tClean)
	}
	baseLabel := sanitizeDownloadFilename(strings.Join(nameParts, "_"))
	if baseLabel == "" {
		baseLabel = "TikTok_Photo"
	}

	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return "", nil, err
	}

	var downloaded []string
	var totalBytes int64
	const maxSlideBytes = 30 * 1024 * 1024

	for idx, imgU := range imgURLs {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		if !strings.HasPrefix(tikwmAPIEndpoint, "http://127.0.0.1") {
			if err := validatePublicDownloadHost(ctx, imgU); err != nil {
				continue
			}
		}
		iReq, iErr := http.NewRequestWithContext(ctx, http.MethodGet, imgU, nil)
		if iErr != nil {
			continue
		}
		iReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		iReq.Header.Set("Referer", "https://www.tiktok.com/")
		iResp, gErr := client.Do(iReq)
		if gErr != nil {
			continue
		}
		if iResp.StatusCode < 200 || iResp.StatusCode >= 300 {
			iResp.Body.Close()
			continue
		}
		ext := ".jpg"
		ctype := strings.ToLower(iResp.Header.Get("Content-Type"))
		switch {
		case strings.Contains(ctype, "png"):
			ext = ".png"
		case strings.Contains(ctype, "webp"):
			ext = ".webp"
		case strings.Contains(ctype, "gif"):
			ext = ".gif"
		case strings.Contains(ctype, "heic"):
			ext = ".heic"
		}
		var filename string
		if len(imgURLs) == 1 {
			filename = fmt.Sprintf("%s [%s]%s", baseLabel, job.ID, ext)
		} else {
			filename = fmt.Sprintf("%s_%02d [%s]%s", baseLabel, idx+1, job.ID, ext)
		}
		outPath := filepath.Join(stagingDir, filename)
		f, cErr := os.Create(outPath)
		if cErr != nil {
			iResp.Body.Close()
			continue
		}
		n, cpErr := io.Copy(f, io.LimitReader(iResp.Body, maxSlideBytes+1))
		clErr := f.Close()
		iResp.Body.Close()
		if cpErr == nil && clErr == nil && n > 0 && n <= maxSlideBytes {
			downloaded = append(downloaded, outPath)
			totalBytes += n
		} else {
			_ = os.Remove(outPath)
		}
	}

	if len(downloaded) == 0 {
		return "", nil, errors.New("không tải được tệp ảnh từ TikTok CDN")
	}

	dlMu.Lock()
	job.Progress = 100
	job.Speed = ""
	job.ETA = "00:00"
	job.OutputBytes = totalBytes
	job.OutputBytesMeasured = true
	dlMu.Unlock()

	return downloaded[0], downloaded, nil
}

// normalizeDownloadOutputStructure ensures OutputStructure always resolves to a valid policy,
// defaulting to "media_type" (Videos / Images / Audio / Files) for clean organization.
func normalizeDownloadOutputStructure(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "media_type", "media_type_extractor", "media_type_date", "extractor", "date", "extractor_date", "flat":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "media_type"
	}
}

// classifyMediaDownloadFolder maps a downloaded file path to Videos, Images, Audio, or Files.
func classifyMediaDownloadFolder(filePath string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filePath))) {
	case ".mp4", ".mkv", ".webm", ".mov", ".avi", ".m4v", ".flv", ".ts", ".wmv", ".3gp", ".mpeg", ".mpg":
		return "Videos"
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".heic", ".heif", ".avif", ".tiff", ".tif", ".svg":
		return "Images"
	case ".mp3", ".m4a", ".flac", ".wav", ".ogg", ".opus", ".aac", ".wma":
		return "Audio"
	default:
		return "Files"
	}
}

func mediaFolderLabel(folder string) (icon string, label string) {
	switch folder {
	case "Videos":
		return "🎬", "Video"
	case "Images":
		return "🖼️", "Ảnh"
	case "Audio":
		return "🎵", "Âm thanh"
	default:
		return "📄", "Tệp"
	}
}

func isDirectImageURLLikely(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	ext := strings.ToLower(filepath.Ext(u.Path))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".heic", ".heif", ".avif", ".tiff", ".tif", ".svg":
		return true
	default:
		return false
	}
}

func inferDownloadExtractorFolder(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "Direct"
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case strings.Contains(h, "youtube.com") || strings.Contains(h, "youtu.be"):
		return "YouTube"
	case strings.Contains(h, "tiktok.com"):
		return "TikTok"
	case strings.Contains(h, "facebook.com") || strings.Contains(h, "fb.watch") || strings.Contains(h, "fb.com") || strings.Contains(h, "fbcdn.net"):
		return "Facebook"
	case strings.Contains(h, "instagram.com") || strings.Contains(h, "cdninstagram.com"):
		return "Instagram"
	case strings.Contains(h, "twitter.com") || strings.Contains(h, "x.com") || strings.Contains(h, "twimg.com"):
		return "X"
	case strings.Contains(h, "threads.net"):
		return "Threads"
	case strings.Contains(h, "pinterest.com") || strings.Contains(h, "pinimg.com"):
		return "Pinterest"
	case strings.Contains(h, "reddit.com") || strings.Contains(h, "redd.it"):
		return "Reddit"
	default:
		return "Direct"
	}
}

func sanitizeDownloadFilename(name string) string {
	name = strings.TrimSpace(filepath.Base(name))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, ". _")
	if len(name) > 120 {
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		if len(base) > 100 {
			base = base[:100]
		}
		name = base + ext
	}
	return name
}

// tryDownloadDirectImageURL streams direct image URLs (Content-Type: image/*) cleanly into stagingDir.
func tryDownloadDirectImageURL(ctx context.Context, rawURL, stagingDir string, job *DownloadJob) (string, []string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", nil, errors.New("invalid image URL")
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return errors.New("too many redirects")
			}
			return validatePublicDownloadHost(req.Context(), req.URL.String())
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	ctype := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.HasPrefix(ctype, "image/") {
		return "", nil, fmt.Errorf("not an image content-type: %s", ctype)
	}

	ext := ""
	switch {
	case strings.Contains(ctype, "jpeg") || strings.Contains(ctype, "jpg"):
		ext = ".jpg"
	case strings.Contains(ctype, "png"):
		ext = ".png"
	case strings.Contains(ctype, "webp"):
		ext = ".webp"
	case strings.Contains(ctype, "gif"):
		ext = ".gif"
	case strings.Contains(ctype, "avif"):
		ext = ".avif"
	case strings.Contains(ctype, "heic") || strings.Contains(ctype, "heif"):
		ext = ".heic"
	case strings.Contains(ctype, "bmp"):
		ext = ".bmp"
	case strings.Contains(ctype, "svg"):
		ext = ".svg"
	default:
		if uExt := strings.ToLower(filepath.Ext(u.Path)); uExt != "" && len(uExt) <= 6 {
			ext = uExt
		} else {
			ext = ".jpg"
		}
	}

	baseName := sanitizeDownloadFilename(filepath.Base(u.Path))
	if baseName == "" || baseName == "/" || baseName == "." {
		baseName = fmt.Sprintf("image_%s%s", job.ID, ext)
	} else {
		curExt := strings.ToLower(filepath.Ext(baseName))
		if classifyMediaDownloadFolder(baseName) != "Images" || curExt == "" {
			baseName = strings.TrimSuffix(baseName, curExt) + ext
		}
	}
	if err := os.MkdirAll(stagingDir, 0755); err != nil {
		return "", nil, err
	}
	outPath := filepath.Join(stagingDir, baseName)
	f, err := os.Create(outPath)
	if err != nil {
		return "", nil, err
	}
	const maxDirectImageBytes = 100 * 1024 * 1024
	written, cpErr := io.Copy(f, io.LimitReader(resp.Body, maxDirectImageBytes+1))
	clErr := f.Close()
	if cpErr != nil || clErr != nil || written == 0 || written > maxDirectImageBytes {
		_ = os.Remove(outPath)
		return "", nil, errors.New("direct image download failed or exceeded 100MB limit")
	}

	dlMu.Lock()
	job.Progress = 100
	job.Speed = ""
	job.ETA = "00:00"
	job.OutputBytes = written
	job.OutputBytesMeasured = true
	dlMu.Unlock()

	return outPath, []string{outPath}, nil
}

func moveFileSafe(src, dst string, overwrite bool) (string, error) {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return dst, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return src, err
	}
	finalDst := dst
	if !overwrite {
		if _, err := os.Stat(finalDst); err == nil {
			ext := filepath.Ext(dst)
			base := strings.TrimSuffix(dst, ext)
			for i := 2; i <= 999; i++ {
				cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
				if _, sErr := os.Stat(cand); os.IsNotExist(sErr) {
					finalDst = cand
					break
				}
			}
		}
	} else {
		_ = os.Remove(finalDst)
	}
	if err := os.Rename(src, finalDst); err == nil {
		return finalDst, nil
	}
	// Cross-filesystem fallback
	in, err := os.Open(src)
	if err != nil {
		return src, err
	}
	out, err := os.Create(finalDst)
	if err != nil {
		in.Close()
		return src, err
	}
	_, cpErr := io.Copy(out, in)
	in.Close()
	clErr := out.Close()
	if cpErr != nil || clErr != nil {
		_ = os.Remove(finalDst)
		return src, fmt.Errorf("move copy failed: %v", cpErr)
	}
	_ = os.Remove(src)
	return finalDst, nil
}

// classifyAndOrganizeDownloadOutputs moves completed download artifacts into the configured folder structure
// (default "media_type": <outDir>/Videos/, <outDir>/Images/, <outDir>/Audio/, <outDir>/Files/) via atomic os.Rename.
func classifyAndOrganizeDownloadOutputs(outDir, rawStructure, existingPolicy, rawURL string, paths []string) (string, []string) {
	structure := normalizeDownloadOutputStructure(rawStructure)
	overwrite := strings.EqualFold(strings.TrimSpace(existingPolicy), "overwrite")
	cleanOut := filepath.Clean(outDir)
	today := time.Now().Format("2006-01-02")

	var finalPaths []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}

		mediaFolder := classifyMediaDownloadFolder(p)
		parentName := filepath.Base(filepath.Dir(p))
		extractorName := ""
		// Preserve yt-dlp's real %(extractor_key)s folder when staged under .tmp-<id>/<Extractor>/
		if parentName != "" && parentName != "." && !strings.HasPrefix(parentName, ".tmp-") &&
			filepath.Clean(filepath.Dir(p)) != cleanOut &&
			parentName != "Videos" && parentName != "Images" && parentName != "Audio" && parentName != "Files" {
			extractorName = parentName
		}
		if extractorName == "" {
			extractorName = inferDownloadExtractorFolder(rawURL)
		}

		inTmpDir := strings.Contains(filepath.ToSlash(p), "/.tmp-")
		var destDir string
		switch structure {
		case "media_type":
			destDir = filepath.Join(cleanOut, mediaFolder)
		case "media_type_extractor":
			destDir = filepath.Join(cleanOut, mediaFolder, extractorName)
		case "media_type_date":
			destDir = filepath.Join(cleanOut, mediaFolder, today)
		case "extractor":
			if !inTmpDir {
				finalPaths = append(finalPaths, p)
				continue
			}
			destDir = filepath.Join(cleanOut, extractorName)
		case "date":
			if !inTmpDir {
				finalPaths = append(finalPaths, p)
				continue
			}
			destDir = filepath.Join(cleanOut, today)
		case "extractor_date":
			if !inTmpDir {
				finalPaths = append(finalPaths, p)
				continue
			}
			destDir = filepath.Join(cleanOut, extractorName, today)
		case "flat":
			destDir = cleanOut
		default:
			destDir = filepath.Join(cleanOut, mediaFolder)
		}

		destPath := filepath.Join(destDir, filepath.Base(p))
		moved, mErr := moveFileSafe(p, destPath, overwrite)
		if mErr != nil {
			finalPaths = append(finalPaths, p)
		} else {
			finalPaths = append(finalPaths, moved)
		}
	}

	mainOut := ""
	if len(finalPaths) > 0 {
		mainOut = finalPaths[0]
	}
	return mainOut, finalPaths
}

func fmtBytesHuman(b int64) string {
	if b >= 1024*1024*1024 {
		return fmt.Sprintf("%.2f GB", float64(b)/(1024*1024*1024))
	}
	if b >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(b)/(1024*1024))
	}
	if b >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024)
	}
	return fmt.Sprintf("%d B", b)
}

func validateDownloaderOutputDir(raw string) (string, error) {
	dir := strings.TrimSpace(raw)
	if dir == "" || strings.Contains(dir, ":") || strings.Contains(dir, "\\") || !strings.HasPrefix(dir, "/") {
		return "", fmt.Errorf("Thư mục lưu phải là đường dẫn Linux hợp lệ bắt đầu bằng /mnt/ hoặc /overlay/")
	}
	clean := filepath.ToSlash(filepath.Clean(dir))
	if strings.Contains(clean, "..") {
		return "", fmt.Errorf("Đường dẫn không hợp lệ")
	}
	for _, prefix := range []string{"/mnt", "/overlay/downloads", "/tmp"} {
		if clean == prefix || strings.HasPrefix(clean, prefix+"/") {
			return clean, nil
		}
	}
	return "", fmt.Errorf("Thư mục lưu chỉ cho phép nằm trong /mnt/... hoặc /overlay/downloads/...")
}

func computeNextScheduleRunMs(s *ScheduledDownload, from time.Time) int64 {
	hh, mm := 3, 0
	if parts := strings.SplitN(strings.TrimSpace(s.Time), ":", 2); len(parts) == 2 {
		if h, err := strconv.Atoi(parts[0]); err == nil && h >= 0 && h <= 23 {
			hh = h
		}
		if m, err := strconv.Atoi(parts[1]); err == nil && m >= 0 && m <= 59 {
			mm = m
		}
	}
	candidate := time.Date(from.Year(), from.Month(), from.Day(), hh, mm, 0, 0, from.Location())
	switch strings.ToLower(strings.TrimSpace(s.Recurrence)) {
	case "once":
		if !candidate.After(from) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		return candidate.UnixMilli()
	case "weekly":
		wd := time.Weekday(s.Weekday % 7)
		if wd < 0 {
			wd = 0
		}
		daysAhead := (int(wd) - int(candidate.Weekday()) + 7) % 7
		candidate = candidate.AddDate(0, 0, daysAhead)
		if !candidate.After(from) {
			candidate = candidate.AddDate(0, 0, 7)
		}
		return candidate.UnixMilli()
	case "monthly":
		dom := s.DayOfMonth
		if dom < 1 || dom > 31 {
			dom = 1
		}
		year, month := from.Year(), from.Month()
		clampDay := func(y int, m time.Month, d int) int {
			last := time.Date(y, m+1, 0, 0, 0, 0, 0, from.Location()).Day()
			if d > last {
				return last
			}
			return d
		}
		candidate = time.Date(year, month, clampDay(year, month, dom), hh, mm, 0, 0, from.Location())
		if !candidate.After(from) {
			nextMonth := time.Date(year, month, 1, 0, 0, 0, 0, from.Location()).AddDate(0, 1, 0)
			candidate = time.Date(nextMonth.Year(), nextMonth.Month(), clampDay(nextMonth.Year(), nextMonth.Month(), dom), hh, mm, 0, 0, from.Location())
		}
		return candidate.UnixMilli()
	default: // "daily"
		if !candidate.After(from) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		return candidate.UnixMilli()
	}
}

func enqueueR3pJob(rawURL, source, chatID, quality string, force bool) (*DownloadJob, bool, error) {
	return enqueueR3pJobWithDir(rawURL, source, chatID, quality, force, "")
}

func enqueueR3pJobWithDir(rawURL, source, chatID, quality string, force bool, customDir string) (*DownloadJob, bool, error) {
	u := strings.TrimRight(strings.TrimSpace(rawURL), ".,;:!?)>\"'")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, false, fmt.Errorf("URL phải bắt đầu bằng http:// hoặc https://")
	}
	if err := validateDownloadURL(u); err != nil {
		return nil, false, fmt.Errorf("URL không được phép (%s)", err.Error())
	}
	dlMu.Lock()
	defer dlMu.Unlock()

	outDir := dlConfig.OutputDirectory
	if strings.TrimSpace(customDir) != "" {
		if cleanCustom, dirErr := validateDownloaderOutputDir(strings.TrimSpace(customDir)); dirErr == nil {
			outDir = cleanCustom
		}
	}

	if dlConfig.DownloadSettings.DuplicateUrlPolicy == "skip_pending" && !force {
		for _, existing := range dlQueue {
			if existing.URL == u && (existing.RuntimeStatus == "QUEUED" || existing.RuntimeStatus == "RUNNING") {
				return existing, true, nil
			}
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	job := &DownloadJob{
		ID:              randHex(6),
		URL:             u,
		Source:          source,
		TelegramChatID:  chatID,
		OutputDirectory: outDir,
		Quality:         strings.TrimSpace(quality),
		CreatedAt:       nowStr,
		ReceivedAt:      nowStr,
		RuntimeStatus:   "QUEUED",
		Force:           force,
	}
	dlQueue = append([]*DownloadJob{job}, dlQueue...)
	if len(dlQueue) > 100 {
		dlQueue = dlQueue[:100]
	}
	saveDownloaderQueue()

	dlTelegramLog = append([]TelegramRouteLogEntry{{
		ID:         "log_" + job.ID,
		UpdateID:   time.Now().Unix(),
		ChatID:     chatID,
		URL:        u,
		Decision:   "ACCEPTED",
		Reason:     "Queued on R3P Local Downloader",
		JobID:      job.ID,
		JobStatus:  "QUEUED",
		ReceivedAt: nowStr,
	}}, dlTelegramLog...)
	if len(dlTelegramLog) > 64 {
		dlTelegramLog = dlTelegramLog[:64]
	}

	return job, false, nil
}

func downloadWorkerLoop() {
	for {
		time.Sleep(3 * time.Second)
		dlMu.Lock()
		maxJobs := dlConfig.DownloadSettings.MaxConcurrentJobs
		if maxJobs < 1 {
			maxJobs = 1
		} else if maxJobs > 4 {
			maxJobs = 4
		}
		activeCount := len(dlActiveCmds)
		var nextJob *DownloadJob
		if activeCount < maxJobs {
			// Pick oldest QUEUED job (FIFO).
			for i := len(dlQueue) - 1; i >= 0; i-- {
				if dlQueue[i].RuntimeStatus == "QUEUED" {
					nextJob = dlQueue[i]
					break
				}
			}
		}
		now := time.Now()
		nowMs := now.UnixMilli()
		for _, s := range dlSchedules {
			if s.Enabled && s.NextRunAt > 0 && nowMs >= s.NextRunAt {
				if strings.EqualFold(strings.TrimSpace(s.Recurrence), "once") {
					s.Enabled = false
					s.NextRunAt = 0
				} else {
					s.NextRunAt = computeNextScheduleRunMs(s, now)
				}
				s.LastRunAt = now.UTC().Format(time.RFC3339)
				s.LastRunStatus = "QUEUED"
				saveDownloaderSchedules()
				schedID := s.ID
				schedURL := s.URL
				schedDir := s.OutputDirectory
				go func(sid, su, sd string) {
					job, _, qErr := enqueueR3pJobWithDir(su, "schedule", "", "", false, sd)
					dlMu.Lock()
					for _, item := range dlSchedules {
						if item.ID == sid {
							if qErr != nil {
								item.LastRunStatus = "ERROR: " + qErr.Error()
							} else if job != nil {
								item.LastJobID = job.ID
								item.LastRunStatus = "QUEUED"
							}
							saveDownloaderSchedules()
							break
						}
					}
					dlMu.Unlock()
				}(schedID, schedURL, schedDir)
			}
		}
		dlMu.Unlock()

		if nextJob != nil {
			startDownloadJob(nextJob)
		}
	}
}

var urlExtractRegex = regexp.MustCompile(`https?://[^\s<>"']+`)

var dlTgAISem = make(chan struct{}, 2)

func waitTelegramPollBackoff(d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-dlTgWakeCh:
	case <-timer.C:
	}
}

func setTgPollState(state, lastErr string, errCode int, markPoll, markSuccess bool) {
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	dlMu.Lock()
	dlTgState = state
	dlTgLastErr = lastErr
	dlTgLastErrCode = errCode
	if markPoll {
		dlTgLastPollAt = nowStr
	}
	if markSuccess {
		dlTgLastSuccessAt = nowStr
	}
	dlMu.Unlock()
}

func r3pTelegramPollerLoop() {
	client := newTelegramHTTPClient(32 * time.Second)
	webhookClearedToken := ""

	for {
		dlMu.Lock()
		enabled := dlConfig.TelegramEnabled
		tok := strings.TrimSpace(dlConfig.TelegramBotToken)
		offset := dlConfig.TelegramUpdateOffset
		dlMu.Unlock()

		if tok == "" {
			webhookClearedToken = ""
			setTgPollState("unconfigured", "", 0, false, false)
			telegramDownloader.updatePollStatus(false, "Chưa cấu hình Telegram Bot Token.")
			waitTelegramPollBackoff(4 * time.Second)
			continue
		}
		if !enabled {
			setTgPollState("disabled", "", 0, false, false)
			telegramDownloader.updatePollStatus(false, "Polling Telegram đang tạm tắt.")
			waitTelegramPollBackoff(4 * time.Second)
			continue
		}

		// Clear any legacy webhook once per active token so getUpdates works immediately.
		if webhookClearedToken != tok {
			if err := ensureTelegramWebhookDeleted(tok); err != nil {
				log.Printf("Telegram webhook check warning: %s", sanitizeTelegramError(tok, err))
			} else {
				webhookClearedToken = tok
			}
			dlMu.Lock()
			needBotUser := dlBotUsername == ""
			dlMu.Unlock()
			if needBotUser {
				_ = checkTelegramToken(tok)
			}
		}

		ctx, cancel := context.WithCancel(context.Background())
		dlMu.Lock()
		dlTgPollCancel = cancel
		dlMu.Unlock()

		pollURL := fmt.Sprintf(
			"https://api.telegram.org/bot%s/getUpdates?timeout=15&limit=20&offset=%d&allowed_updates=%%5B%%22message%%22%%2C%%22channel_post%%22%%5D",
			tok, offset,
		)
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if reqErr != nil {
			cancel()
			dlMu.Lock()
			dlTgPollCancel = nil
			dlMu.Unlock()
			safeErr := sanitizeTelegramError(tok, reqErr)
			setTgPollState("error", safeErr, 0, true, false)
			telegramDownloader.updatePollStatus(false, safeErr)
			waitTelegramPollBackoff(5 * time.Second)
			continue
		}

		resp, err := client.Do(req)
		wasCanceled := ctx.Err() == context.Canceled
		cancel()
		dlMu.Lock()
		dlTgPollCancel = nil
		dlMu.Unlock()

		if err != nil {
			client.CloseIdleConnections()
			if wasCanceled {
				continue
			}
			errMsg := sanitizeTelegramError(tok, err)
			setTgPollState("error", errMsg, 0, true, false)
			telegramDownloader.updatePollStatus(false, errMsg)
			waitTelegramPollBackoff(5 * time.Second)
			continue
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			client.CloseIdleConnections()
			errMsg := sanitizeTelegramError(tok, readErr)
			setTgPollState("error", errMsg, 0, true, false)
			telegramDownloader.updatePollStatus(false, errMsg)
			waitTelegramPollBackoff(5 * time.Second)
			continue
		}

		var data struct {
			OK          bool             `json:"ok"`
			ErrorCode   int              `json:"error_code"`
			Description string           `json:"description"`
			Result      []telegramUpdate `json:"result"`
		}
		if decErr := json.Unmarshal(bodyBytes, &data); decErr != nil {
			client.CloseIdleConnections()
			errMsg := fmt.Sprintf("Telegram JSON decode error (HTTP %d): %v", resp.StatusCode, decErr)
			setTgPollState("error", errMsg, resp.StatusCode, true, false)
			telegramDownloader.updatePollStatus(false, errMsg)
			waitTelegramPollBackoff(5 * time.Second)
			continue
		}

		if !data.OK || resp.StatusCode >= 300 {
			client.CloseIdleConnections()
			state := "error"
			errMsg := data.Description
			if errMsg == "" {
				errMsg = fmt.Sprintf("HTTP %d", resp.StatusCode)
			}
			switch data.ErrorCode {
			case 409:
				state = "conflict"
				errMsg = fmt.Sprintf("HTTP 409 Conflict: %s — Có tiến trình hoặc instance bot khác đang gọi getUpdates với cùng Bot Token này.", data.Description)
				webhookClearedToken = ""
			case 401:
				state = "auth_error"
				errMsg = fmt.Sprintf("HTTP 401 Unauthorized: Bot Token không hợp lệ (%s)", data.Description)
			default:
				if data.ErrorCode != 0 {
					errMsg = fmt.Sprintf("Telegram HTTP %d (%d): %s", resp.StatusCode, data.ErrorCode, data.Description)
				}
			}
			setTgPollState(state, errMsg, data.ErrorCode, true, false)
			telegramDownloader.updatePollStatus(false, errMsg)
			if data.ErrorCode == 409 {
				waitTelegramPollBackoff(6 * time.Second)
			} else {
				waitTelegramPollBackoff(5 * time.Second)
			}
			continue
		}

		setTgPollState("polling", "", 0, true, true)
		telegramDownloader.updatePollStatus(true, "")

		for _, upd := range data.Result {
			dlMu.Lock()
			if dlConfig.TelegramBotToken != tok {
				dlMu.Unlock()
				break
			}
			if upd.UpdateID >= dlConfig.TelegramUpdateOffset {
				dlConfig.TelegramUpdateOffset = upd.UpdateID + 1
				saveDownloaderConfig()
			}
			allowedChat := strings.TrimSpace(dlConfig.TelegramAllowedChatId)
			dlMu.Unlock()

			msg := upd.Message
			if msg == nil {
				msg = upd.ChannelPost
			}
			if msg == nil {
				continue
			}

			chatStr := strings.TrimSpace(msg.Chat.ID.String())
			hasAttachment := len(msg.Photo) > 0 || (msg.Document != nil && msg.Document.FileID != "")
			text := strings.TrimSpace(strings.TrimSpace(msg.Text) + "\n" + strings.TrimSpace(msg.Caption))
			analysis := analyzeTelegramMessage(text)
			if analysis.Route == TelegramRouteIgnore && !hasAttachment {
				continue
			}

			if analysis.Route == TelegramRouteHelp {
				appendTelegramRouteLog(TelegramRouteLogEntry{
					ID:        fmt.Sprintf("help_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000),
					UpdateID:  upd.UpdateID,
					ChatID:    chatStr,
					URL:       truncateLogText(analysis.CleanText, 120),
					Decision:  "HELP",
					Reason:    "Lệnh hướng dẫn /start hoặc /id",
					JobStatus: "REPLIED",
				})
				_ = sendR3pTelegramMsg(chatStr, fmt.Sprintf(
					"🤖 R3P Mini Lab & Root AI Bot sẵn sàng!\nChat ID của bạn: %s\n• Gửi URL (Video/TikTok Photo/Facebook Photo/Ảnh trực tiếp) -> Tự tải & phân loại vào /mnt/sda1/Share/Downloads/{Videos,Images}.\n• Gửi ảnh/tài liệu -> Tự lưu & gắn thẻ vào /mnt/sda1/Share/Inbox.\n• Gửi `/sum <url>` -> Tóm tắt bài viết & lưu Markdown vào /mnt/sda1/Share/Notes.\n• Gửi câu hỏi bất kỳ hoặc `!<lệnh>` -> Trợ lý AI Root (Gemini chính + DeepSeek dự phòng).",
					chatStr,
				))
				continue
			}

			if allowedChat == "" || !isAllowedTelegramChat(allowedChat, chatStr) {
				reason := "Chat ID chưa được cấp quyền: " + chatStr
				if allowedChat == "" {
					reason = "Chưa cấu hình Allowed Chat ID — từ chối mọi yêu cầu ngoài /id"
				}
				appendTelegramRouteLog(TelegramRouteLogEntry{
					ID:        fmt.Sprintf("rej_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000),
					UpdateID:  upd.UpdateID,
					ChatID:    chatStr,
					URL:       truncateLogText(analysis.CleanText, 120),
					Decision:  "REJECTED",
					Reason:    reason,
					JobStatus: "BLOCKED",
				})
				continue
			}

			// Handle incoming Telegram Photo / Document attachments -> save to /mnt/sda1/Share/Inbox + Gemini auto-tagging
			if hasAttachment {
				var fileID, fileName, mimeType string
				isPhoto := false
				if len(msg.Photo) > 0 {
					best := msg.Photo[len(msg.Photo)-1]
					fileID = best.FileID
					fileName = "telegram_photo.jpg"
					mimeType = "image/jpeg"
					isPhoto = true
				} else if msg.Document != nil {
					fileID = msg.Document.FileID
					fileName = msg.Document.FileName
					mimeType = msg.Document.MimeType
				}
				logID := fmt.Sprintf("media_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000)
				appendTelegramRouteLog(TelegramRouteLogEntry{
					ID:        logID,
					UpdateID:  upd.UpdateID,
					ChatID:    chatStr,
					URL:       truncateLogText(fileName, 120),
					Decision:  "MEDIA_INBOX",
					Reason:    "Nhận ảnh/tệp đính kèm -> Lưu /mnt/sda1/Share/Inbox & gắn thẻ AI",
					JobStatus: "PROCESSING",
				})
				select {
				case dlTgAISem <- struct{}{}:
					go func(lid, botTok, cid, fid, fname, mime, capText string, photo bool) {
						defer func() { <-dlTgAISem }()
						sendR3pTelegramChatAction(cid, "typing")
						reply := processTelegramIncomingAttachment(botTok, cid, fid, fname, mime, capText, photo)
						if strings.TrimSpace(reply) != "" {
							_ = sendR3pTelegramMsg(cid, reply)
						}
						updateTelegramRouteLogEntry(lid, "REPLIED", "Đã xử lý tệp đính kèm", 0)
					}(logID, tok, chatStr, fileID, fileName, mimeType, strings.TrimSpace(msg.Caption), isPhoto)
				default:
					_ = sendR3pTelegramMsg(chatStr, "⏳ Bot đang bận xử lý tệp trước, bạn gửi lại sau ít giây nhé.")
				}
				continue
			}

			// Quick AI Image Generate (/draw, /ve) & Edit latest photo (/edit, /sua) via Nano Banana (disabled by default)
			lowerTrim := strings.ToLower(strings.TrimSpace(text))
			if strings.HasPrefix(lowerTrim, "/draw ") || strings.HasPrefix(lowerTrim, "/ve ") ||
				strings.HasPrefix(lowerTrim, "/edit ") || strings.HasPrefix(lowerTrim, "/sua ") {
				if !loadAIConfig().ImageEditEnabled {
					_ = sendR3pTelegramMsg(chatStr, "ℹ️ Tính năng chỉnh sửa/tạo ảnh AI hiện đang tạm tắt trong cài đặt Trợ Lý AI.")
					continue
				}
				isEditCmd := strings.HasPrefix(lowerTrim, "/edit ") || strings.HasPrefix(lowerTrim, "/sua ")
				promptText := strings.TrimSpace(text[strings.IndexByte(text, ' ')+1:])
				logID := fmt.Sprintf("img_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000)
				appendTelegramRouteLog(TelegramRouteLogEntry{
					ID:        logID,
					UpdateID:  upd.UpdateID,
					ChatID:    chatStr,
					URL:       truncateLogText(promptText, 120),
					Decision:  "AI_IMAGE",
					Reason:    "Nano Banana AI sửa/tạo ảnh -> /mnt/sda1/Share/Downloads/Images/AI_Edited",
					JobStatus: "PROCESSING",
				})
				select {
				case dlTgAISem <- struct{}{}:
					go func(lid, cid, pr string, editMode bool) {
						defer func() { <-dlTgAISem }()
						cfg := loadAIConfig()
						actionWord := "tạo ảnh"
						var inputs []string
						if editMode {
							actionWord = "chỉnh sửa ảnh gần nhất"
							inputs = []string{"latest"}
						}
						_ = sendR3pTelegramMsg(cid, fmt.Sprintf("🍌 Đang %s bằng %s...", actionWord, formatImageModelLabel(cfg.ImageModel)))
						sendR3pTelegramChatAction(cid, "upload_photo")
						res, iErr := editOrGenerateImageAndSave(pr, inputs, "")
						if iErr != nil {
							_ = sendR3pTelegramMsg(cid, "❌ Lỗi xử lý ảnh AI: "+iErr.Error())
							updateTelegramRouteLogEntry(lid, "ERROR", iErr.Error(), 0)
							return
						}
						tgCap := fmt.Sprintf("%s\n✨ %s\n💾 /mnt/sda1/%s (%s)", res.ModelLabel, pr, res.RelPath, fmtBytesHuman(res.SizeBytes))
						if _, sErr := sendTelegramSingleFile(cid, res.SavedPath, "photo", tgCap, false, 0); sErr != nil {
							_ = sendR3pTelegramMsg(cid, fmt.Sprintf("✅ Đã lưu tại `/mnt/sda1/%s`, lỗi gửi Telegram: %v", res.RelPath, sErr))
						}
						updateTelegramRouteLogEntry(lid, "REPLIED", "Đã tạo/sửa ảnh & gửi Telegram", 0)
					}(logID, chatStr, promptText, isEditCmd)
				default:
					_ = sendR3pTelegramMsg(chatStr, "⏳ AI đang xử lý ảnh khác, bạn thử lại sau ít giây nhé.")
				}
				continue
			}

			// Quick web article summarizer: /sum <url> or /tomtat <url>
			if strings.HasPrefix(lowerTrim, "/sum ") || strings.HasPrefix(lowerTrim, "/tomtat ") {
				targetURL := strings.TrimSpace(text[strings.IndexByte(text, ' ')+1:])
				logID := fmt.Sprintf("sum_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000)
				appendTelegramRouteLog(TelegramRouteLogEntry{
					ID:        logID,
					UpdateID:  upd.UpdateID,
					ChatID:    chatStr,
					URL:       truncateLogText(targetURL, 120),
					Decision:  "AI_SUMMARIZE",
					Reason:    "Lệnh tóm tắt bài viết /sum -> lưu Markdown vào /mnt/sda1/Share/Notes",
					JobStatus: "PROCESSING",
				})
				select {
				case dlTgAISem <- struct{}{}:
					go func(lid, cid, u string) {
						defer func() { <-dlTgAISem }()
						sendR3pTelegramChatAction(cid, "typing")
						entry, summary, sErr := summarizeWebURLAndSave(u)
						if sErr != nil {
							_ = sendR3pTelegramMsg(cid, "❌ Không tóm tắt được URL: "+sErr.Error())
							updateTelegramRouteLogEntry(lid, "ERROR", sErr.Error(), 0)
							return
						}
						msgOut := fmt.Sprintf("📝 **%s**\n\n%s\n\n💾 Đã lưu ghi chú: `/mnt/sda1/%s`", entry.Title, summary, entry.RelPath)
						_ = sendR3pTelegramMsg(cid, msgOut)
						updateTelegramRouteLogEntry(lid, "REPLIED", "Đã tóm tắt & lưu Markdown", 0)
					}(logID, chatStr, targetURL)
				default:
					_ = sendR3pTelegramMsg(chatStr, "⏳ AI đang bận, bạn thử lại lệnh /sum sau ít giây nhé.")
				}
				continue
			}

			switch analysis.Route {
			case TelegramRouteDownloader:
				urls := analysis.URLs
				if len(urls) > 10 {
					urls = urls[:10]
				}
				for _, u := range urls {
					job, dup, qErr := enqueueR3pJob(u, "telegram", chatStr, "", false)
					if qErr != nil {
						appendTelegramRouteLog(TelegramRouteLogEntry{
							ID:        fmt.Sprintf("dlerr_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000),
							UpdateID:  upd.UpdateID,
							ChatID:    chatStr,
							URL:       u,
							Decision:  "DOWNLOAD_ERROR",
							Reason:    "Phân tích: chỉ có URL -> Downloader lỗi: " + qErr.Error(),
							JobStatus: "ERROR",
						})
						_ = sendR3pTelegramMsg(chatStr, "❌ Lỗi: "+qErr.Error())
					} else if dup {
						appendTelegramRouteLog(TelegramRouteLogEntry{
							ID:        fmt.Sprintf("dup_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000),
							UpdateID:  upd.UpdateID,
							ChatID:    chatStr,
							URL:       u,
							Decision:  "DUPLICATE",
							Reason:    "Phân tích: chỉ có URL -> Đã có trong hàng đợi Downloader",
							JobID:     job.ID,
							JobStatus: job.RuntimeStatus,
						})
						_ = sendR3pTelegramMsg(chatStr, fmt.Sprintf("ℹ️ [R3P] URL này đã có trong hàng đợi (#%s):\n%s", job.ID, u))
					} else {
						updateTelegramRouteLogEntry("log_"+job.ID, "", "Phân tích: chỉ có URL -> Downloader (yt-dlp)", upd.UpdateID)
						_ = sendR3pTelegramMsg(chatStr, fmt.Sprintf("📥 [R3P Downloader] Đã nhận URL, đang tải về ổ cứng USB 3.0 (#%s):\n%s", job.ID, u))
					}
				}

			case TelegramRouteAI:
				logID := fmt.Sprintf("ai_%d_%d", upd.UpdateID, time.Now().UnixNano()%10000)
				appendTelegramRouteLog(TelegramRouteLogEntry{
					ID:        logID,
					UpdateID:  upd.UpdateID,
					ChatID:    chatStr,
					URL:       truncateLogText(analysis.CleanText, 120),
					Decision:  "AI_AGENT",
					Reason:    "Phân tích: tin nhắn thường (" + analysis.Reason + ") -> Module AI",
					JobStatus: "PROCESSING",
				})
				select {
				case dlTgAISem <- struct{}{}:
					go func(lid, msgText, cid, reason string) {
						defer func() { <-dlTgAISem }()
						sendR3pTelegramChatAction(cid, "typing")
						aiReply := processTelegramAIChat(msgText, cid)
						if strings.TrimSpace(aiReply) == "" {
							updateTelegramRouteLogEntry(lid, "DONE", "AI hoàn tất (không có nội dung trả lời)", 0)
							return
						}
						if sErr := sendR3pTelegramMsg(cid, aiReply); sErr != nil {
							dlMu.Lock()
							botTok := dlConfig.TelegramBotToken
							dlMu.Unlock()
							errText := "Gửi phản hồi AI thất bại: " + sanitizeTelegramError(botTok, sErr)
							updateTelegramRouteLogEntry(lid, "SEND_ERROR", errText, 0)
							dlMu.Lock()
							dlTgLastErr = errText
							dlMu.Unlock()
						} else {
							updateTelegramRouteLogEntry(lid, "REPLIED", "Phân tích: tin nhắn thường ("+reason+") -> Đã trả lời AI", 0)
						}
					}(logID, analysis.CleanText, chatStr, analysis.Reason)
				default:
					updateTelegramRouteLogEntry(logID, "BUSY", "Hệ thống AI đang xử lý tối đa 2 yêu cầu song song, vui lòng thử lại sau.", 0)
					_ = sendR3pTelegramMsg(chatStr, "⏳ AI đang bận xử lý yêu cầu trước đó, vui lòng gửi lại sau vài giây.")
				}
			}
		}
	}
}

// ─── Authenticated REST API v1 Handlers (/api/v1/download/*) ─────────────────

// handleDownloadJobs handles GET (list), POST (enqueue), and DELETE (clear finished) at /api/v1/download/jobs.
func handleDownloadJobs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		dlMu.Lock()
		jobs := make([]map[string]interface{}, 0, len(dlQueue))
		for _, j := range dlQueue {
			st := j.RuntimeStatus
			if st == "" {
				st = "QUEUED"
			}
			jobs = append(jobs, map[string]interface{}{
				"id":          j.ID,
				"url":         j.URL,
				"source":      j.Source,
				"quality":     j.Quality,
				"status":      st,
				"progress":    j.Progress,
				"speed":       j.Speed,
				"eta":         j.ETA,
				"outputPath":  j.OutputPath,
				"outputBytes": j.OutputBytes,
				"error":       j.Error,
				"createdAt":   j.CreatedAt,
				"finishedAt":  j.FinishedAt,
			})
		}
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"jobs":        jobs,
			"total":       len(jobs),
			"max_entries": 100,
		})

	case http.MethodPost:
		var body struct {
			URL     string `json:"url"`
			Quality string `json:"quality"`
			Force   bool   `json:"force"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Dữ liệu yêu cầu không hợp lệ")
			return
		}
		job, dup, err := enqueueR3pJob(body.URL, "dashboard", "", body.Quality, body.Force)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, true, map[string]interface{}{
			"duplicate": dup,
			"job": map[string]interface{}{
				"id":      job.ID,
				"url":     job.URL,
				"quality": job.Quality,
				"status":  job.RuntimeStatus,
			},
		})

	case http.MethodDelete:
		dlMu.Lock()
		kept := make([]*DownloadJob, 0, len(dlQueue))
		removed := 0
		for _, j := range dlQueue {
			if !isTerminalDownloadJob(j.RuntimeStatus) {
				kept = append(kept, j)
			} else {
				removed++
			}
		}
		dlQueue = kept
		saveDownloaderQueue()
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"deleted": true, "count": removed})

	default:
		w.Header().Set("Allow", "GET, POST, DELETE, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// handleDownloadJobItem handles DELETE /api/v1/download/jobs/{id} and POST /api/v1/download/jobs/{id}/retry.
func handleDownloadJobItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/download/jobs/")
	if rest == "" {
		writeJSON(w, http.StatusNotFound, false, "job id required")
		return
	}

	if strings.HasSuffix(rest, "/retry") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(rest, "/retry")
		dlMu.Lock()
		found := false
		alreadyRunning := false
		for _, j := range dlQueue {
			if j.ID == id {
				if j.RuntimeStatus == "RUNNING" || dlActiveCmds[j.ID] != nil {
					alreadyRunning = true
					found = true
					break
				}
				j.RuntimeStatus = "QUEUED"
				j.Error = ""
				j.Progress = 0
				j.Speed = ""
				j.ETA = ""
				saveDownloaderQueue()
				found = true
				break
			}
		}
		dlMu.Unlock()
		if !found {
			writeJSON(w, http.StatusNotFound, false, "Job không tồn tại")
			return
		}
		if alreadyRunning {
			writeJSON(w, http.StatusConflict, false, "Job đang chạy, không thể thử lại lúc này")
			return
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"retried": true, "id": id})
		return
	}

	if r.Method == http.MethodDelete && !strings.Contains(rest, "/") {
		id := rest
		targetURL := r.URL.Query().Get("url")
		dlMu.Lock()
		kept := make([]*DownloadJob, 0, len(dlQueue))
		removed := 0
		for _, j := range dlQueue {
			if j.ID == id || (targetURL != "" && j.URL == targetURL) {
				if cancel, ok := dlActiveCmds[j.ID]; ok {
					cancel()
				}
				removed++
				continue
			}
			kept = append(kept, j)
		}
		dlQueue = kept
		saveDownloaderQueue()
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"deleted": true, "id": id, "count": removed})
		return
	}

	writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
}

// handleDownloadDebug handles GET (inspect) and POST (auto-fix & resync) at /api/v1/download/debug.
func handleDownloadDebug(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}

	autoSync := r.Method == http.MethodPost
	syncR3pDownloaderSettings()

	if autoSync {
		dlMu.Lock()
		tok := strings.TrimSpace(dlConfig.TelegramBotToken)
		dlMu.Unlock()
		if tok != "" {
			_ = ensureTelegramWebhookDeleted(tok)
		}
		wakeUnifiedTelegramPoller(true)
	}

	ytVer, _ := getYtDlpVer()
	lanIP := getRouterLanIP()
	dlMu.Lock()
	cfg := dlConfig
	dlMu.Unlock()

	storage := downloaderOutputStorageStatus(cfg.OutputDirectory)
	tools := checkDownloaderSystemTools()
	hasFfmpeg := false
	for _, t := range tools {
		if t["id"] == "ffmpeg" && t["installed"] == true {
			hasFfmpeg = true
			break
		}
	}

	var tgCheck map[string]interface{}
	webhookURL := ""
	webhookErr := ""
	if strings.TrimSpace(cfg.TelegramBotToken) != "" {
		tgCheck = checkTelegramToken(cfg.TelegramBotToken)
		if hURL, hErr := getTelegramWebhookInfo(cfg.TelegramBotToken); hErr != nil {
			webhookErr = sanitizeTelegramError(cfg.TelegramBotToken, hErr)
		} else {
			webhookURL = hURL
		}
	}

	_ = os.MkdirAll(cfg.OutputDirectory, 0755)
	testFile := filepath.Join(cfg.OutputDirectory, ".write_test")
	writeOK := false
	if err := os.WriteFile(testFile, []byte("ok"), 0644); err == nil {
		_ = os.Remove(testFile)
		writeOK = true
	}

	dlMu.Lock()
	tgTokTail := ""
	if len(dlConfig.TelegramBotToken) >= 4 {
		tgTokTail = dlConfig.TelegramBotToken[len(dlConfig.TelegramBotToken)-4:]
	}
	tgState := dlTgState
	tgLastErr := dlTgLastErr
	tgErrCode := dlTgLastErrCode
	tgLastPollAt := dlTgLastPollAt
	tgLastSuccessAt := dlTgLastSuccessAt
	if webhookURL == "" {
		webhookURL = dlTgWebhookURL
	}
	botUser := dlBotUsername
	maxLogs := len(dlTelegramLog)
	if maxLogs > 20 {
		maxLogs = 20
	}
	recentLogs := append([]TelegramRouteLogEntry{}, dlTelegramLog[:maxLogs]...)
	dlMu.Unlock()

	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"timestamp":                time.Now().Format("2006-01-02 15:04:05"),
		"lan_ip":                   lanIP,
		"http_port":                80,
		"https_port":               8443,
		"service_online":           true,
		"service_url":              fmt.Sprintf("https://%s:8443/downloads", lanIP),
		"output_dir":               cfg.OutputDirectory,
		"output_dir_writable":      writeOK,
		"storage":                  storage,
		"yt_dlp_version":           ytVer,
		"ffmpeg_installed":         hasFfmpeg,
		"tools":                    tools,
		"telegram_enabled":         cfg.TelegramEnabled,
		"telegram_token_set":       len(cfg.TelegramBotToken) > 10,
		"telegram_token_last4":     tgTokTail,
		"telegram_chat_id":         cfg.TelegramAllowedChatId,
		"telegram_bot_username":    botUser,
		"telegram_polling_state":   tgState,
		"telegram_last_error":      tgLastErr,
		"telegram_last_error_code": tgErrCode,
		"telegram_last_poll_at":    tgLastPollAt,
		"telegram_last_success_at": tgLastSuccessAt,
		"telegram_webhook_url":     webhookURL,
		"telegram_webhook_error":   webhookErr,
		"telegram_update_offset":   cfg.TelegramUpdateOffset,
		"telegram_check":           tgCheck,
		"telegram_logs":            recentLogs,
		"message":                  "Đã kiểm tra và đồng bộ thông số R3P Local Downloader (HTTPS/HTTP, Telegram Polling, Thư mục USB và yt-dlp)!",
	})
}

// handleDownloadConfig handles GET and PUT at /api/v1/download/config.
func handleDownloadConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, true, publicDownloaderConfig())
	case http.MethodPut:
		var body struct {
			OutputDirectory  *string                 `json:"outputDirectory"`
			DownloadSettings *DownloadPolicySettings `json:"downloadSettings"`
			UrlRetentionDays *int                    `json:"urlRetentionDays"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Dữ liệu cấu hình không hợp lệ")
			return
		}
		dlMu.Lock()
		if body.OutputDirectory != nil {
			cleanDir, dirErr := validateDownloaderOutputDir(*body.OutputDirectory)
			if dirErr != nil {
				dlMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, dirErr.Error())
				return
			}
			_ = os.MkdirAll(cleanDir, 0755)
			dlConfig.OutputDirectory = cleanDir
		}
		if body.DownloadSettings != nil {
			s := *body.DownloadSettings
			s.OutputStructure = normalizeDownloadOutputStructure(s.OutputStructure)
			if strings.Contains(s.FilenameTemplate, "..") {
				s.FilenameTemplate = strings.ReplaceAll(s.FilenameTemplate, "..", "")
			}
			if s.MaxConcurrentJobs < 1 {
				s.MaxConcurrentJobs = 1
			} else if s.MaxConcurrentJobs > 4 {
				s.MaxConcurrentJobs = 4
			}
			if s.FragmentConcurrency < 1 {
				s.FragmentConcurrency = 1
			} else if s.FragmentConcurrency > 8 {
				s.FragmentConcurrency = 8
			}
			if s.RetryLimit < 0 {
				s.RetryLimit = 0
			} else if s.RetryLimit > 10 {
				s.RetryLimit = 10
			}
			if s.JobTimeoutMinutes < 1 {
				s.JobTimeoutMinutes = 30
			} else if s.JobTimeoutMinutes > 180 {
				s.JobTimeoutMinutes = 180
			}
			if s.SocketTimeoutSeconds < 5 {
				s.SocketTimeoutSeconds = 5
			} else if s.SocketTimeoutSeconds > 120 {
				s.SocketTimeoutSeconds = 120
			}
			dlConfig.DownloadSettings = s
		}
		if body.UrlRetentionDays != nil {
			ret := *body.UrlRetentionDays
			if ret < 1 {
				ret = 1
			} else if ret > 365 {
				ret = 365
			}
			dlConfig.UrlRetentionDays = ret
		}
		dlConfig.SettingsRevision++
		saveDownloaderConfig()
		dlMu.Unlock()
		syncR3pDownloaderSettings()
		writeJSON(w, http.StatusOK, true, publicDownloaderConfig())
	default:
		w.Header().Set("Allow", "GET, PUT, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// handleDownloadTelegramLog handles GET and DELETE at /api/v1/download/telegram/log.
func handleDownloadTelegramLog(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		dlMu.Lock()
		entries := append([]TelegramRouteLogEntry{}, dlTelegramLog...)
		dlMu.Unlock()
		if entries == nil {
			entries = []TelegramRouteLogEntry{}
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"entries":     entries,
			"total":       len(entries),
			"max_entries": 64,
		})
	case http.MethodDelete:
		dlMu.Lock()
		dlTelegramLog = nil
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"deleted": true})
	default:
		w.Header().Set("Allow", "GET, DELETE, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// handleDownloadTelegramTest sends a test message through the configured local Telegram bot.
func handleDownloadTelegramTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		ChatID string `json:"chatId"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	chatID := strings.TrimSpace(body.ChatID)
	if chatID == "" {
		dlMu.Lock()
		fields := strings.FieldsFunc(dlConfig.TelegramAllowedChatId, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '|' })
		if len(fields) > 0 {
			chatID = fields[0]
		}
		dlMu.Unlock()
	}
	if chatID == "" {
		writeJSON(w, http.StatusBadRequest, false, "Chưa cấu hình Chat ID Telegram hợp lệ.")
		return
	}
	if err := sendR3pTelegramMsg(chatID, "✅ Tin nhắn thử từ R3P Home Server OS! Kênh gửi Telegram hoạt động bình thường."); err != nil {
		writeJSON(w, http.StatusBadRequest, false, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{"sent": true, "chat_id": chatID})
}

// handleDownloadTelegramCheck checks bot token reachability via Telegram getMe.
func handleDownloadTelegramCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
	tok := strings.TrimSpace(body.Token)
	if tok == "" {
		dlMu.Lock()
		tok = dlConfig.TelegramBotToken
		dlMu.Unlock()
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{"telegram": checkTelegramToken(tok)})
}

// handleDownloadTelegramAnalyze previews how the Telegram message analyzer classifies input text.
func handleDownloadTelegramAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"analysis": analyzeTelegramMessage(body.Text),
	})
}

// handleDownloadSchedules handles GET and POST /api/v1/download/schedules.
func handleDownloadSchedules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		dlMu.Lock()
		list := append([]*ScheduledDownload{}, dlSchedules...)
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"schedules": list})
	case http.MethodPost:
		var body ScheduledDownload
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		body.URL = strings.TrimSpace(body.URL)
		if err := validateDownloadURL(body.URL); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "URL lịch tải không hợp lệ: "+err.Error())
			return
		}
		dlMu.Lock()
		if body.ID == "" {
			body.ID = randHex(8)
		}
		body.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		if body.OutputDirectory == "" {
			body.OutputDirectory = dlConfig.OutputDirectory
		} else {
			cleanDir, dirErr := validateDownloaderOutputDir(body.OutputDirectory)
			if dirErr != nil {
				dlMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, dirErr.Error())
				return
			}
			body.OutputDirectory = cleanDir
		}
		if body.NextRunAt == 0 {
			body.NextRunAt = computeNextScheduleRunMs(&body, time.Now())
		}
		dlSchedules = append([]*ScheduledDownload{&body}, dlSchedules...)
		saveDownloaderSchedules()
		dlMu.Unlock()
		writeJSON(w, http.StatusCreated, true, map[string]interface{}{"id": body.ID, "schedule": body})
	default:
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// handleDownloadScheduleItem handles POST /api/v1/download/schedules/{id}/toggle and DELETE /api/v1/download/schedules/{id}.
func handleDownloadScheduleItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/download/schedules/")
	if rest == "" {
		writeJSON(w, http.StatusNotFound, false, "schedule id required")
		return
	}
	if strings.HasSuffix(rest, "/toggle") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(rest, "/toggle")
		dlMu.Lock()
		defer dlMu.Unlock()
		for _, s := range dlSchedules {
			if s.ID == id {
				s.Enabled = !s.Enabled
				saveDownloaderSchedules()
				writeJSON(w, http.StatusOK, true, map[string]interface{}{"enabled": s.Enabled, "schedule": s})
				return
			}
		}
		writeJSON(w, http.StatusNotFound, false, "Schedule not found")
		return
	}
	if r.Method == http.MethodDelete && !strings.Contains(rest, "/") {
		id := rest
		dlMu.Lock()
		found := false
		var next []*ScheduledDownload
		for _, s := range dlSchedules {
			if s.ID != id {
				next = append(next, s)
			} else {
				found = true
			}
		}
		if found {
			dlSchedules = next
			saveDownloaderSchedules()
		}
		dlMu.Unlock()
		if !found {
			writeJSON(w, http.StatusNotFound, false, "Schedule not found")
			return
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"deleted": true, "id": id})
		return
	}
	writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
}

// ─── Netscape Cookie Support for Non-Public Links (Facebook/TikTok/YouTube) ─

const maxDownloaderCookieBytes = 256 * 1024

// validateNetscapeCookies validates and normalizes a Netscape HTTP cookie file.
// Returns the normalized file contents, number of cookie entries, and unique domains.
func validateNetscapeCookies(raw string) (string, int, []string, error) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	norm = strings.TrimSpace(norm)
	if norm == "" {
		return "", 0, nil, fmt.Errorf("nội dung cookie trống")
	}
	if len(norm) > maxDownloaderCookieBytes {
		return "", 0, nil, fmt.Errorf("file cookie vượt quá giới hạn 256 KB")
	}

	var outLines []string
	outLines = append(outLines, "# Netscape HTTP Cookie File")
	domainSeen := make(map[string]bool)
	var domains []string
	count := 0

	for _, rawLine := range strings.Split(norm, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 7 {
			return "", 0, nil, fmt.Errorf("định dạng cookie không hợp lệ (cần chuẩn Netscape 7 cột phân tách bằng TAB)")
		}
		dom := strings.TrimSpace(strings.TrimPrefix(fields[0], "#HttpOnly_"))
		name := strings.TrimSpace(fields[5])
		if dom == "" || name == "" {
			continue
		}
		outLines = append(outLines, line)
		count++
		cleanDom := strings.TrimPrefix(strings.ToLower(dom), ".")
		if !domainSeen[cleanDom] {
			domainSeen[cleanDom] = true
			domains = append(domains, cleanDom)
		}
	}
	if count == 0 {
		return "", 0, nil, fmt.Errorf("không tìm thấy dòng cookie hợp lệ nào")
	}
	sort.Strings(domains)
	return strings.Join(outLines, "\n") + "\n", count, domains, nil
}

func downloaderCookiesStatus() (bool, int, []string) {
	b, err := os.ReadFile(downloaderCookiesFile)
	if err != nil || len(b) == 0 {
		return false, 0, []string{}
	}
	_, count, domains, vErr := validateNetscapeCookies(string(b))
	if vErr != nil || count == 0 {
		return false, 0, []string{}
	}
	return true, count, domains
}

func parseCookiesForURL(rawURL string) []*http.Cookie {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	b, err := os.ReadFile(downloaderCookiesFile)
	if err != nil {
		return nil
	}
	now := time.Now().Unix()
	var cookies []*http.Cookie
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_")) {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 7 {
			continue
		}
		dom := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(fields[0], "#HttpOnly_")))
		cleanDom := strings.TrimPrefix(dom, ".")
		if host != cleanDom && !strings.HasSuffix(host, "."+cleanDom) {
			continue
		}
		if exp, pErr := strconv.ParseInt(strings.TrimSpace(fields[4]), 10, 64); pErr == nil && exp > 0 && exp < now {
			continue
		}
		cookies = append(cookies, &http.Cookie{
			Name:  strings.TrimSpace(fields[5]),
			Value: fields[6],
		})
	}
	return cookies
}

// handleDownloadCookies handles GET, PUT, and DELETE at /api/v1/download/cookies.
func handleDownloadCookies(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		dlMu.Lock()
		enabled := dlConfig.CookiesEnabled
		dlMu.Unlock()
		configured, count, domains := downloaderCookiesStatus()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"cookiesEnabled":    enabled,
			"cookiesConfigured": configured,
			"cookiesCount":      count,
			"cookiesDomains":    domains,
		})
	case http.MethodPut:
		var body struct {
			CookiesEnabled *bool   `json:"cookiesEnabled"`
			CookiesText    *string `json:"cookiesText"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, maxDownloaderCookieBytes+4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Dữ liệu cookie không hợp lệ")
			return
		}
		if body.CookiesText != nil && strings.TrimSpace(*body.CookiesText) != "" {
			normalized, count, domains, vErr := validateNetscapeCookies(*body.CookiesText)
			if vErr != nil {
				writeJSON(w, http.StatusBadRequest, false, vErr.Error())
				return
			}
			_ = os.MkdirAll(filepath.Dir(downloaderCookiesFile), 0755)
			if err := atomicWriteFile(downloaderCookiesFile, []byte(normalized), 0600); err != nil {
				writeJSON(w, http.StatusInternalServerError, false, "Không thể lưu file cookie: "+err.Error())
				return
			}
			dlMu.Lock()
			if body.CookiesEnabled != nil {
				dlConfig.CookiesEnabled = *body.CookiesEnabled
			} else {
				dlConfig.CookiesEnabled = true
			}
			dlConfig.SettingsRevision++
			saveDownloaderConfig()
			enabled := dlConfig.CookiesEnabled
			dlMu.Unlock()
			writeJSON(w, http.StatusOK, true, map[string]interface{}{
				"cookiesEnabled":    enabled,
				"cookiesConfigured": true,
				"cookiesCount":      count,
				"cookiesDomains":    domains,
				"message":           fmt.Sprintf("Đã lưu %d cookie cho %d domain!", count, len(domains)),
			})
			return
		}
		if body.CookiesEnabled != nil {
			dlMu.Lock()
			dlConfig.CookiesEnabled = *body.CookiesEnabled
			dlConfig.SettingsRevision++
			saveDownloaderConfig()
			dlMu.Unlock()
		}
		configured, count, domains := downloaderCookiesStatus()
		dlMu.Lock()
		enabled := dlConfig.CookiesEnabled
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"cookiesEnabled":    enabled,
			"cookiesConfigured": configured,
			"cookiesCount":      count,
			"cookiesDomains":    domains,
		})
	case http.MethodDelete:
		_ = os.Remove(downloaderCookiesFile)
		dlMu.Lock()
		dlConfig.CookiesEnabled = false
		dlConfig.SettingsRevision++
		saveDownloaderConfig()
		dlMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"cookiesEnabled":    false,
			"cookiesConfigured": false,
			"cookiesCount":      0,
			"cookiesDomains":    []string{},
			"message":           "Đã xóa toàn bộ cookie của Downloader.",
		})
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}
