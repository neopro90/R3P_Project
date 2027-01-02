package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupDownloaderTestEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	dlMu.Lock()
	origCfgFile := downloaderConfigFile
	origQueueFile := downloaderQueueFile
	origSchedFile := downloaderSchedulesFile
	origCfg := dlConfig
	origQueue := dlQueue
	origSched := dlSchedules
	origLogs := dlTelegramLog

	downloaderConfigFile = filepath.Join(dir, "downloader.json")
	downloaderQueueFile = filepath.Join(dir, "downloader-queue.json")
	downloaderSchedulesFile = filepath.Join(dir, "downloader-schedules.json")
	dlConfig = defaultDownloaderConfig()
	dlConfig.OutputDirectory = filepath.Join(dir, "downloads")
	dlQueue = []*DownloadJob{}
	dlSchedules = []*ScheduledDownload{}
	dlTelegramLog = []TelegramRouteLogEntry{}
	dlMu.Unlock()

	t.Setenv("R3P_TELEGRAM_CONFIG", filepath.Join(dir, "telegram.json"))

	t.Cleanup(func() {
		dlMu.Lock()
		downloaderConfigFile = origCfgFile
		downloaderQueueFile = origQueueFile
		downloaderSchedulesFile = origSchedFile
		dlConfig = origCfg
		dlQueue = origQueue
		dlSchedules = origSched
		dlTelegramLog = origLogs
		dlMu.Unlock()
	})
	return dir
}

func TestLoadOrMigrateDownloaderConfigPreservesUserSettings(t *testing.T) {
	dir := setupDownloaderTestEnv(t)

	legacyPath := filepath.Join(dir, "local-downloader.json")
	targetPath := filepath.Join(dir, "downloader.json")
	legacyJSON := `{
  "schemaVersion": 2,
  "systemId": "local-host-r3p-linux",
  "telegramBotToken": "123456789:TEST_SYNTHETIC_BOT_TOKEN_VALUE",
  "telegramEnabled": true,
  "telegramAllowedChatId": "99887766",
  "outputDirectory": "/mnt/sda1/media-archive",
  "workerName": "DESKTOP-TESTPC",
  "downloadSettings": {
    "videoQuality": "1080p",
    "maxConcurrentJobs": 2
  }
}`
	if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}

	cfg := loadOrMigrateDownloaderConfig(targetPath, []string{legacyPath})
	if cfg.SystemID != "r3p-local-downloader" {
		t.Fatalf("SystemID = %q, want r3p-local-downloader", cfg.SystemID)
	}
	if cfg.WorkerName != "R3P-Local-Downloader" {
		t.Fatalf("WorkerName = %q, want R3P-Local-Downloader", cfg.WorkerName)
	}
	if cfg.OutputDirectory != "/mnt/sda1/media-archive" {
		t.Fatalf("OutputDirectory = %q, want preserved /mnt/sda1/media-archive", cfg.OutputDirectory)
	}
	if cfg.TelegramBotToken != "123456789:TEST_SYNTHETIC_BOT_TOKEN_VALUE" || !cfg.TelegramEnabled || cfg.TelegramAllowedChatId != "99887766" {
		t.Fatalf("Telegram settings lost during migration: %+v", cfg)
	}
	if cfg.DownloadSettings.VideoQuality != "1080p" || cfg.DownloadSettings.MaxConcurrentJobs != 2 {
		t.Fatalf("DownloadSettings lost during migration: %+v", cfg.DownloadSettings)
	}
	if _, err := os.Stat(targetPath); err != nil {
		t.Fatalf("migrated config was not written to %s: %v", targetPath, err)
	}
}

func TestResolveJobVideoQualityAndMountSubdir(t *testing.T) {
	if got := resolveJobVideoQuality("720p", "best"); got != "720p" {
		t.Fatalf("resolveJobVideoQuality(720p, best) = %q, want 720p", got)
	}
	if got := resolveJobVideoQuality("", "audio"); got != "audio" {
		t.Fatalf("resolveJobVideoQuality('', audio) = %q, want audio", got)
	}
	if got := resolveJobVideoQuality("invalid", ""); got != "best" {
		t.Fatalf("resolveJobVideoQuality(invalid, '') = %q, want best", got)
	}

	m, p := resolveMountAndSubdir("/mnt/sda1/videos")
	if m != "/mnt/sda1" || p != "videos" {
		t.Fatalf("resolveMountAndSubdir(/mnt/sda1/videos) = (%q, %q)", m, p)
	}
	m2, p2 := resolveMountAndSubdir("/mnt/sda1/downloads")
	if m2 != "/mnt/sda1" || p2 != "downloads" {
		t.Fatalf("resolveMountAndSubdir(/mnt/sda1/downloads) = (%q, %q)", m2, p2)
	}
}

func TestBuildYtDlpCommandArgsAndFallback(t *testing.T) {
	job := &DownloadJob{URL: "https://youtube.com/shorts/EPOmzoHA2GM"}
	cfg := DownloaderConfig{FfmpegPath: "/usr/bin/ffmpeg"}
	settings := DownloadPolicySettings{
		FragmentConcurrency:  16,
		RetryLimit:           3,
		SocketTimeoutSeconds: 15,
	}

	// 1. With ffmpeg: mux format + thread cap + fragment cap <= 4
	argsFF := strings.Join(buildYtDlpCommandArgs(job, cfg, settings, "/tmp", "/mnt/sda1", "%(title)s.%(ext)s", "best", true, false), " ")
	if !strings.Contains(argsFF, "--format bv*+ba/b") ||
		!strings.Contains(argsFF, "--postprocessor-args ffmpeg:-threads 2") ||
		!strings.Contains(argsFF, "--concurrent-fragments 4") {
		t.Fatalf("unexpected ffmpeg args: %s", argsFF)
	}

	// 2. Fallback mode without ffmpeg: relaxed client + b/best format
	argsFB := strings.Join(buildYtDlpCommandArgs(job, cfg, settings, "/tmp", "/mnt/sda1", "%(title)s.%(ext)s", "best", false, true), " ")
	if !strings.Contains(argsFB, "youtube:player_client=android_vr,ios,web") ||
		!strings.Contains(argsFB, "--format b/best") {
		t.Fatalf("unexpected fallback args: %s", argsFB)
	}

	if !isYtDlpFormatUnavailableError([]string{"ERROR: [youtube] EPOmzoHA2GM: Requested format is not available."}) {
		t.Fatal("expected isYtDlpFormatUnavailableError to detect format unavailable message")
	}
}

func TestDownloadJobsAndAnalyzeHandlers(t *testing.T) {
	_ = setupDownloaderTestEnv(t)

	// 1. Enqueue a job with explicit quality
	postBody := []byte(`{"url":"https://youtu.be/dQw4w9WgXcQ","quality":"1080p","force":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/download/jobs", bytes.NewReader(postBody))
	rec := httptest.NewRecorder()
	handleDownloadJobs(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /jobs status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var postResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Job struct {
				ID      string `json:"id"`
				URL     string `json:"url"`
				Quality string `json:"quality"`
				Status  string `json:"status"`
			} `json:"job"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &postResp); err != nil {
		t.Fatalf("decode POST /jobs: %v", err)
	}
	if !postResp.OK || postResp.Data.Job.Quality != "1080p" || postResp.Data.Job.Status != "QUEUED" {
		t.Fatalf("unexpected POST /jobs response: %+v", postResp)
	}

	// 2. Verify GET /jobs lists the queued job
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/download/jobs", nil)
	getRec := httptest.NewRecorder()
	handleDownloadJobs(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /jobs status = %d", getRec.Code)
	}
	var getResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Total int `json:"total"`
			Jobs  []struct {
				ID      string `json:"id"`
				Quality string `json:"quality"`
			} `json:"jobs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode GET /jobs: %v", err)
	}
	if !getResp.OK || getResp.Data.Total != 1 || getResp.Data.Jobs[0].Quality != "1080p" {
		t.Fatalf("unexpected GET /jobs response: %+v", getResp)
	}

	// 3. Delete individual job
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/download/jobs/"+postResp.Data.Job.ID, nil)
	delRec := httptest.NewRecorder()
	handleDownloadJobItem(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /jobs/{id} status = %d", delRec.Code)
	}

	// 4. Analyze endpoint routes URL -> downloader, plain question -> ai
	anaReq := httptest.NewRequest(http.MethodPost, "/api/v1/download/telegram/analyze", bytes.NewReader([]byte(`{"text":"https://www.tiktok.com/@user/video/123"}`)))
	anaRec := httptest.NewRecorder()
	handleDownloadTelegramAnalyze(anaRec, anaReq)
	if anaRec.Code != http.StatusOK {
		t.Fatalf("POST /telegram/analyze status = %d", anaRec.Code)
	}
	if !bytes.Contains(anaRec.Body.Bytes(), []byte(`"route":"downloader"`)) {
		t.Fatalf("expected downloader route, got: %s", anaRec.Body.String())
	}

	// 5. Debug endpoint reports local R3P runtime without legacy remote-device fields
	dbgReq := httptest.NewRequest(http.MethodGet, "/api/v1/download/debug", nil)
	dbgRec := httptest.NewRecorder()
	handleDownloadDebug(dbgRec, dbgReq)
	if dbgRec.Code != http.StatusOK {
		t.Fatalf("GET /debug status = %d, body = %s", dbgRec.Code, dbgRec.Body.String())
	}
	var dbgResp struct {
		OK   bool                   `json:"ok"`
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(dbgRec.Body.Bytes(), &dbgResp); err != nil {
		t.Fatalf("decode GET /debug: %v", err)
	}
	if !dbgResp.OK || dbgResp.Data["service_online"] != true {
		t.Fatalf("unexpected /debug response: %+v", dbgResp)
	}
	if _, hasOldPort := dbgResp.Data["port_8787"]; hasOldPort {
		t.Fatalf("/debug should not expose legacy port_8787 field")
	}
	if _, hasOldDevice := dbgResp.Data["device_url"]; hasOldDevice {
		t.Fatalf("/debug should not expose legacy device_url field")
	}
}

func TestDownloaderGuardsSSRFOutputDirRetryAndSchedules(t *testing.T) {
	_ = setupDownloaderTestEnv(t)

	// SSRF URL rejected cleanly
	for _, badURL := range []string{
		"http://127.0.0.1:8080/secret",
		"http://192.168.1.1/admin",
		"https://localhost/internal",
		"http://router.lan/api",
	} {
		if _, _, err := enqueueR3pJob(badURL, "dashboard", "", "", false); err == nil {
			t.Fatalf("expected SSRF URL %q to be rejected", badURL)
		}
	}

	// Output directory whitelist check
	for _, okDir := range []string{"/mnt/sda1/downloads", "/overlay/downloads", "/tmp/r3p-test"} {
		if _, err := validateDownloaderOutputDir(okDir); err != nil {
			t.Fatalf("expected outputDir %q to pass: %v", okDir, err)
		}
	}
	for _, badDir := range []string{"/etc/r3p", "/www", "/root", "/mnt/../etc", "relative/dir"} {
		if _, err := validateDownloaderOutputDir(badDir); err == nil {
			t.Fatalf("expected dangerous outputDir %q to be rejected", badDir)
		}
	}

	// Multi-ID Telegram validation accepts comma-separated numeric IDs and empty ID
	if err := validateTelegramConfig("123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-", "111111, -100222333"); err != nil {
		t.Fatalf("multi chat ID validation failed: %v", err)
	}
	if err := validateTelegramConfig("123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-", ""); err != nil {
		t.Fatalf("empty chat ID validation failed: %v", err)
	}

	// Schedule weekly next run calculation
	base := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC) // Saturday (Weekday 6)
	sched := &ScheduledDownload{Recurrence: "weekly", Time: "12:00", Weekday: int(time.Monday)}
	nextMs := computeNextScheduleRunMs(sched, base)
	nextTime := time.UnixMilli(nextMs).UTC()
	if nextTime.Weekday() != time.Monday || nextTime.Hour() != 12 {
		t.Fatalf("weekly schedule computed %v, want next Monday 12:00", nextTime)
	}

	// Running job retry returns 409 Conflict
	job, _, err := enqueueR3pJob("https://youtu.be/dQw4w9WgXcQ", "dashboard", "", "720p", false)
	if err != nil {
		t.Fatalf("enqueue valid job: %v", err)
	}
	dlMu.Lock()
	job.RuntimeStatus = "RUNNING"
	dlMu.Unlock()
	retryReq := httptest.NewRequest(http.MethodPost, "/api/v1/download/jobs/"+job.ID+"/retry", nil)
	retryRec := httptest.NewRecorder()
	handleDownloadJobItem(retryRec, retryReq)
	if retryRec.Code != http.StatusConflict {
		t.Fatalf("retry while running status = %d, want 409", retryRec.Code)
	}
}

func TestDownloaderCookies(t *testing.T) {
	dir := t.TempDir()
	origCfg := downloaderConfigFile
	origCookies := downloaderCookiesFile
	downloaderConfigFile = filepath.Join(dir, "downloader.json")
	downloaderCookiesFile = filepath.Join(dir, "downloader-cookies.txt")
	defer func() {
		downloaderConfigFile = origCfg
		downloaderCookiesFile = origCookies
	}()

	// Invalid Netscape format should be rejected
	badReq := httptest.NewRequest(http.MethodPut, "/api/v1/download/cookies", bytes.NewReader([]byte(`{"cookiesText":"invalid cookie line"}`)))
	badRec := httptest.NewRecorder()
	handleDownloadCookies(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid cookie format, got %d", badRec.Code)
	}

	// Valid Netscape cookie file (including #HttpOnly_ prefix)
	netscape := "# Netscape HTTP Cookie File\n" +
		".facebook.com\tTRUE\t/\tTRUE\t1999999999\tc_user\t1000012345\n" +
		"#HttpOnly_.facebook.com\tTRUE\t/\tTRUE\t1999999999\txs\tsecret_token\n" +
		".tiktok.com\tTRUE\t/\tTRUE\t1999999999\tsessionid\tabc\n"
	putBody, _ := json.Marshal(map[string]interface{}{"cookiesText": netscape})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/download/cookies", bytes.NewReader(putBody))
	putRec := httptest.NewRecorder()
	handleDownloadCookies(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT cookies status = %d body=%s", putRec.Code, putRec.Body.String())
	}

	// GET must never leak cookie values, only counts and domains
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/download/cookies", nil)
	getRec := httptest.NewRecorder()
	handleDownloadCookies(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET cookies status = %d", getRec.Code)
	}
	if bytes.Contains(getRec.Body.Bytes(), []byte("secret_token")) {
		t.Fatalf("GET cookies leaked raw cookie secret!")
	}
	if !bytes.Contains(getRec.Body.Bytes(), []byte("facebook.com")) {
		t.Fatalf("expected facebook.com in cookiesDomains, got %s", getRec.Body.String())
	}

	// parseCookiesForURL should match facebook.com and not example.com
	fbCookies := parseCookiesForURL("https://www.facebook.com/groups/123/posts/456")
	if len(fbCookies) != 2 {
		t.Fatalf("expected 2 facebook cookies, got %d", len(fbCookies))
	}
	otherCookies := parseCookiesForURL("https://example.com/video")
	if len(otherCookies) != 0 {
		t.Fatalf("expected 0 cookies for example.com, got %d", len(otherCookies))
	}

	// DELETE clears file and disables flag
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/download/cookies", nil)
	delRec := httptest.NewRecorder()
	handleDownloadCookies(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE cookies status = %d", delRec.Code)
	}
	if _, err := os.Stat(downloaderCookiesFile); !os.IsNotExist(err) {
		t.Fatalf("expected cookies file to be deleted")
	}
}
