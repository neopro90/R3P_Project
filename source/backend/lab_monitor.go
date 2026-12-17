package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const labMonitorConfigFile = "/etc/r3p/lab_monitor.json"

type UBINandHealth struct {
	Available        bool   `json:"available"`
	Status           string `json:"status"` // healthy, warning, unavailable
	BadPEBCount      int    `json:"bad_peb_count"`
	MaxEraseCount    int    `json:"max_erase_count"`
	AvailEraseBlocks int    `json:"avail_eraseblocks"`
	TotalEraseBlocks int    `json:"total_eraseblocks"`
	ReservedForBad   int    `json:"reserved_for_bad"`
}

type LabMonitorTarget struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`    // "http" or "tcp"
	Address          string `json:"address"` // e.g. "https://google.com" or "192.168.1.1:80"
	Enabled          bool   `json:"enabled"`
	Status           string `json:"status"` // up, down, pending
	LatencyMs        int64  `json:"latency_ms"`
	LastChecked      string `json:"last_checked,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	ConsecutiveFails int    `json:"consecutive_fails"`
	LastAlertAt      string `json:"last_alert_at,omitempty"`
}

type LabMonitorConfig struct {
	Enabled       bool               `json:"enabled"`
	IntervalSec   int                `json:"interval_sec"`
	CooldownMin   int                `json:"cooldown_min"`
	AlertTelegram bool               `json:"alert_telegram"`
	DigestEnabled bool               `json:"digest_enabled"`
	DigestHour    int                `json:"digest_hour"`
	Targets       []LabMonitorTarget `json:"targets"`
}

var (
	labMonMu           sync.Mutex
	labMonState        = map[string]*LabMonitorTarget{}
	labMonLastDigest   = ""
	labMonAlertLastMap = map[string]time.Time{}
	labMonAlertedDown  = map[string]bool{}
	ubiSysClassDir     = "/sys/class/ubi/ubi0"
)

func readSysInt(dir, name string) (int, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, false
	}
	return v, true
}

func readUBINandHealth() UBINandHealth {
	bad, okBad := readSysInt(ubiSysClassDir, "bad_peb_count")
	maxEC, okEC := readSysInt(ubiSysClassDir, "max_ec")
	avail, _ := readSysInt(ubiSysClassDir, "avail_eraseblocks")
	total, _ := readSysInt(ubiSysClassDir, "total_eraseblocks")
	resv, _ := readSysInt(ubiSysClassDir, "reserved_for_bad")
	if !okBad && !okEC {
		return UBINandHealth{Available: false, Status: "unavailable"}
	}
	st := "healthy"
	if bad >= 10 || (resv > 0 && bad >= resv/2) {
		st = "warning"
	}
	return UBINandHealth{
		Available:        true,
		Status:           st,
		BadPEBCount:      bad,
		MaxEraseCount:    maxEC,
		AvailEraseBlocks: avail,
		TotalEraseBlocks: total,
		ReservedForBad:   resv,
	}
}

func defaultLabMonitorConfig() LabMonitorConfig {
	return LabMonitorConfig{
		Enabled:       false,
		IntervalSec:   300,
		CooldownMin:   30,
		AlertTelegram: true,
		DigestEnabled: false,
		DigestHour:    8,
		Targets: []LabMonitorTarget{
			{ID: "gw-default", Name: "Gateway chính (192.168.1.1)", Type: "tcp", Address: "192.168.1.1:80", Enabled: true, Status: "pending"},
		},
	}
}

func loadLabMonitorConfig() LabMonitorConfig {
	labMonMu.Lock()
	defer labMonMu.Unlock()
	cfg := defaultLabMonitorConfig()
	settingsDBLoadJSON(bucketSettings, "lab_monitor_config", labMonitorConfigFile, &cfg)
	if cfg.IntervalSec < 60 {
		cfg.IntervalSec = 60
	}
	if cfg.IntervalSec > 86400 {
		cfg.IntervalSec = 86400
	}
	if cfg.CooldownMin < 5 {
		cfg.CooldownMin = 5
	}
	if cfg.DigestHour < 0 || cfg.DigestHour > 23 {
		cfg.DigestHour = 8
	}
	// Overlay live runtime statuses from memory
	for i := range cfg.Targets {
		if cfg.Targets[i].ID == "" {
			cfg.Targets[i].ID = "tgt_" + randHex(4)
		}
		if st, ok := labMonState[cfg.Targets[i].ID]; ok {
			cfg.Targets[i].Status = st.Status
			cfg.Targets[i].LatencyMs = st.LatencyMs
			cfg.Targets[i].LastChecked = st.LastChecked
			cfg.Targets[i].LastError = st.LastError
			cfg.Targets[i].ConsecutiveFails = st.ConsecutiveFails
			cfg.Targets[i].LastAlertAt = st.LastAlertAt
		} else if cfg.Targets[i].Status == "" {
			cfg.Targets[i].Status = "pending"
		}
	}
	return cfg
}

func saveLabMonitorConfig(cfg LabMonitorConfig) error {
	labMonMu.Lock()
	defer labMonMu.Unlock()
	// Strip transient fields before saving to avoid pointless writes
	clean := cfg
	clean.Targets = make([]LabMonitorTarget, len(cfg.Targets))
	for i, t := range cfg.Targets {
		if t.ID == "" {
			t.ID = "tgt_" + randHex(4)
		}
		clean.Targets[i] = LabMonitorTarget{
			ID:      t.ID,
			Name:    strings.TrimSpace(t.Name),
			Type:    strings.ToLower(strings.TrimSpace(t.Type)),
			Address: strings.TrimSpace(t.Address),
			Enabled: t.Enabled,
		}
	}
	return settingsDBSaveJSON(bucketSettings, "lab_monitor_config", labMonitorConfigFile, 0600, clean)
}

func validateLabTarget(t LabMonitorTarget) error {
	name := strings.TrimSpace(t.Name)
	addr := strings.TrimSpace(t.Address)
	kind := strings.ToLower(strings.TrimSpace(t.Type))
	if name == "" || len(name) > 80 {
		return errors.New("tên mục tiêu giám sát không hợp lệ")
	}
	if kind != "tcp" && kind != "http" {
		return errors.New("loại kiểm tra phải là 'tcp' hoặc 'http'")
	}
	if kind == "http" {
		u, err := url.Parse(addr)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return fmt.Errorf("URL không hợp lệ: %q", addr)
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast()) {
			return fmt.Errorf("IP bị chặn: %s", ip.String())
		}
		return nil
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("địa chỉ TCP phải có dạng host:port (ví dụ 192.168.1.1:80), nhận %q", addr)
	}
	p, pErr := strconv.Atoi(portStr)
	if pErr != nil || p < 1 || p > 65535 {
		return fmt.Errorf("cổng TCP không hợp lệ: %q", portStr)
	}
	return nil
}

func probeLabTarget(t LabMonitorTarget) (up bool, latencyMs int64, errMsg string) {
	start := time.Now()
	kind := strings.ToLower(strings.TrimSpace(t.Type))
	if kind == "http" {
		client := &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		}
		resp, err := client.Get(t.Address)
		latencyMs = time.Since(start).Milliseconds()
		if err != nil {
			return false, latencyMs, err.Error()
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode >= 500 {
			return false, latencyMs, fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return true, latencyMs, ""
	}
	conn, err := net.DialTimeout("tcp", t.Address, 4*time.Second)
	latencyMs = time.Since(start).Milliseconds()
	if err != nil {
		return false, latencyMs, err.Error()
	}
	_ = conn.Close()
	return true, latencyMs, ""
}

func sendLabTelegramAlert(text string) {
	dlMu.Lock()
	chatID := strings.TrimSpace(dlConfig.TelegramAllowedChatId)
	tok := strings.TrimSpace(dlConfig.TelegramBotToken)
	dlMu.Unlock()
	if tok == "" || chatID == "" {
		return
	}
	// If multiple chat IDs are configured, notify the primary (first) operator chat ID.
	firstChat := strings.TrimSpace(strings.Split(chatID, ",")[0])
	if firstChat != "" {
		_ = sendR3pTelegramMsg(firstChat, text)
	}
}

func runLabMonitorPass(cfg LabMonitorConfig) []LabMonitorTarget {
	now := time.Now()
	cooldown := time.Duration(cfg.CooldownMin) * time.Minute
	updated := make([]LabMonitorTarget, len(cfg.Targets))

	for i, tgt := range cfg.Targets {
		updated[i] = tgt
		if !tgt.Enabled {
			continue
		}
		up, ms, errMsg := probeLabTarget(tgt)
		labMonMu.Lock()
		st, ok := labMonState[tgt.ID]
		if !ok {
			st = &LabMonitorTarget{ID: tgt.ID}
			labMonState[tgt.ID] = st
		}
		st.LatencyMs = ms
		st.LastChecked = now.Format("2006-01-02 15:04:05")
		st.LastError = errMsg
		var alertMsg string
		if up {
			wasDown := labMonAlertedDown[tgt.ID]
			st.Status = "up"
			st.ConsecutiveFails = 0
			if wasDown {
				labMonAlertedDown[tgt.ID] = false
				if cfg.AlertTelegram {
					alertMsg = fmt.Sprintf("✅ [R3P Mini Lab] %s (%s) đã hoạt động trở lại (%dms).", tgt.Name, tgt.Address, ms)
				}
			}
		} else {
			st.Status = "down"
			st.ConsecutiveFails++
			// Require 2 consecutive failures + cooldown before alerting to avoid false-positive storms.
			if cfg.AlertTelegram && st.ConsecutiveFails >= 2 {
				lastSent := labMonAlertLastMap[tgt.ID]
				if lastSent.IsZero() || now.Sub(lastSent) >= cooldown {
					labMonAlertLastMap[tgt.ID] = now
					labMonAlertedDown[tgt.ID] = true
					st.LastAlertAt = now.Format("2006-01-02 15:04:05")
					alertMsg = fmt.Sprintf("⚠️ [R3P Mini Lab] Mất kết nối %s (%s)\nLỗi: %s\n(Đã thử %d lần liên tiếp)", tgt.Name, tgt.Address, errMsg, st.ConsecutiveFails)
				}
			}
		}
		updated[i].Status = st.Status
		updated[i].LatencyMs = st.LatencyMs
		updated[i].LastChecked = st.LastChecked
		updated[i].LastError = st.LastError
		updated[i].ConsecutiveFails = st.ConsecutiveFails
		updated[i].LastAlertAt = st.LastAlertAt
		labMonMu.Unlock()

		if alertMsg != "" {
			sendLabTelegramAlert(alertMsg)
		}
	}
	return updated
}

func buildLabHealthDigest() string {
	uptimeSec := 0.0
	if fields := strings.Fields(readFile("/proc/uptime")); len(fields) > 0 {
		uptimeSec, _ = strconv.ParseFloat(fields[0], 64)
	}
	days := int(uptimeSec) / 86400
	hours := (int(uptimeSec) % 86400) / 3600

	dfOut, _ := runCmd(4, "df", "-k")
	vols := parseNASVolumesFromDF(dfOut)
	usbLine := "Chưa gắn USB"
	nandLine := "—"
	for _, v := range vols {
		if strings.HasPrefix(v.MountPoint, "/mnt/sd") {
			usbLine = fmt.Sprintf("%.2f%% (%.1f MB / %.1f GB)", v.Percent, float64(v.UsedKB)/1024, float64(v.TotalKB)/(1024*1024))
		} else if v.MountPoint == "/overlay" {
			nandLine = fmt.Sprintf("%.0f%% (trống %.1f MB)", v.Percent, float64(v.AvailKB)/1024)
		}
	}
	ubi := readUBINandHealth()
	ubiLine := "Không khả dụng"
	if ubi.Available {
		ubiLine = fmt.Sprintf("%s (bad_peb=%d, max_ec=%d)", ubi.Status, ubi.BadPEBCount, ubi.MaxEraseCount)
	}
	cfg := loadLabMonitorConfig()
	upCnt, downCnt := 0, 0
	for _, t := range cfg.Targets {
		if !t.Enabled {
			continue
		}
		if t.Status == "up" {
			upCnt++
		} else if t.Status == "down" {
			downCnt++
		}
	}
	aiStat := getAIRuntimeStatus()
	return fmt.Sprintf(
		"📊 **Báo cáo Sức khỏe R3P Mini Lab (%s)**\n"+
			"• Uptime: %dd %dh | Phiên bản: %s\n"+
			"• NAND `/overlay`: %s\n"+
			"• UBI Flash: %s\n"+
			"• USB `/mnt/sda1`: %s\n"+
			"• Giám sát Uptime: %d UP / %d DOWN\n"+
			"• AI Failover count: %d (API gần nhất: %s)",
		time.Now().Format("02/01/2006 15:04"),
		days, hours, Version,
		nandLine, ubiLine, usbLine,
		upCnt, downCnt,
		aiStat.FailoverCount, defaultIfEmpty(aiStat.LastProvider, "chưa gọi"),
	)
}

func startLabMonitorLoop() {
	go func() {
		time.Sleep(25 * time.Second)
		for {
			cfg := loadLabMonitorConfig()
			if cfg.Enabled && len(cfg.Targets) > 0 {
				runLabMonitorPass(cfg)
			}
			if cfg.DigestEnabled {
				now := time.Now()
				today := now.Format("2006-01-02")
				if now.Hour() == cfg.DigestHour {
					labMonMu.Lock()
					already := labMonLastDigest == today
					if !already {
						labMonLastDigest = today
					}
					labMonMu.Unlock()
					if !already {
						sendLabTelegramAlert(buildLabHealthDigest())
					}
				}
			}
			sleepSec := cfg.IntervalSec
			if sleepSec < 60 {
				sleepSec = 60
			}
			time.Sleep(time.Duration(sleepSec) * time.Second)
		}
	}()
}

func collectMiniLabDiagnostics() map[string]interface{} {
	dhcpIgnore, _ := runCmd(2, "uci", "-q", "get", "dhcp.lan.ignore")
	dhcpIgnored := strings.TrimSpace(dhcpIgnore) == "1"

	logTail, _ := runCmd(3, "sh", "-c", "logread 2>/dev/null | tail -n 150 | grep -c 'already running DHCP-server' || true")
	dhcpConflict := strings.TrimSpace(logTail) != "" && strings.TrimSpace(logTail) != "0"

	wifiDisabled := true
	if wOut, err := runCmd(3, "uci", "show", "wireless"); err == nil {
		if strings.Contains(wOut, "disabled='0'") || strings.Contains(wOut, "disabled=0") {
			wifiDisabled = false
		}
	}

	abCfg := loadAdblockConfig()
	adblockOn := abCfg.Enabled
	adblockRules := abCfg.TotalBlocked
	if adblockRules <= 0 {
		const abConfPath = "/tmp/dnsmasq.d/r3p-adblock.conf"
		if _, err := os.Stat(abConfPath); err == nil {
			if wcOut, wErr := runCmd(2, "wc", "-l", abConfPath); wErr == nil {
				if f := strings.Fields(wcOut); len(f) > 0 {
					if n, _ := strconv.Atoi(f[0]); n > 1 {
						adblockRules = (n - 1) / 2
					}
				}
			}
		}
	}

	minsStr, _ := runCmd(2, "uci", "-q", "get", "hd-idle.@hd-idle[0].idle_time_interval")
	enabledStr, _ := runCmd(2, "uci", "-q", "get", "hd-idle.@hd-idle[0].enabled")
	standbyMins, _ := strconv.Atoi(strings.TrimSpace(minsStr))
	if standbyMins <= 0 {
		standbyMins = 10
	}
	standbyEnabled := strings.TrimSpace(enabledStr) != "0" && strings.TrimSpace(enabledStr) != ""

	lanIP := getLANPrimaryIP()
	if lanIP == "" {
		lanIP = "192.168.1.7"
	}

	return map[string]interface{}{
		"lan_ip":                 lanIP,
		"dhcp_lan_ignored":       dhcpIgnored,
		"dhcp_conflict_detected": dhcpConflict,
		"wifi_radios_off":        wifiDisabled,
		"adblock_enabled":        adblockOn,
		"adblock_rules":          adblockRules,
		"usb_standby_enabled":    standbyEnabled,
		"usb_standby_minutes":    standbyMins,
		"dns_setup_hint":         fmt.Sprintf("Trỏ DNS thiết bị về %s (DNS phụ 1.1.1.1) để chặn quảng cáo toàn mạng LAN.", lanIP),
	}
}

// GET /api/v1/lab/status
func handleLabStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"ubi_health":  readUBINandHealth(),
		"diagnostics": collectMiniLabDiagnostics(),
		"monitor":     loadLabMonitorConfig(),
		"ai_runtime":  getAIRuntimeStatus(),
	})
}

// GET / PUT /api/v1/lab/monitor
func handleLabMonitorConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, true, loadLabMonitorConfig())
	case http.MethodPut:
		var body LabMonitorConfig
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		if len(body.Targets) > 20 {
			writeJSON(w, http.StatusBadRequest, false, "tối đa 20 mục tiêu giám sát để giữ nhẹ CPU/RAM")
			return
		}
		for i := range body.Targets {
			if err := validateLabTarget(body.Targets[i]); err != nil {
				writeJSON(w, http.StatusBadRequest, false, err.Error())
				return
			}
		}
		if body.IntervalSec < 60 {
			body.IntervalSec = 60
		}
		if body.CooldownMin < 5 {
			body.CooldownMin = 5
		}
		if err := saveLabMonitorConfig(body); err != nil {
			writeJSON(w, http.StatusInternalServerError, false, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, true, loadLabMonitorConfig())
	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// POST /api/v1/lab/optimize
func handleLabOptimize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		Action  string `json:"action"`
		Minutes int    `json:"minutes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
		return
	}
	switch strings.ToLower(strings.TrimSpace(body.Action)) {
	case "probe_now":
		cfg := loadLabMonitorConfig()
		targets := runLabMonitorPass(cfg)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"targets": targets,
			"message": fmt.Sprintf("Đã kiểm tra %d mục tiêu giám sát.", len(targets)),
		})
	case "send_digest_now":
		digest := buildLabHealthDigest()
		sendLabTelegramAlert(digest)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"digest":  digest,
			"message": "Đã gửi báo cáo sức khỏe Mini Lab qua Telegram!",
		})
	case "disable_lan_dhcp":
		if !requireOpenWrt(w) {
			return
		}
		ops := [][]string{
			{"uci", "set", "dhcp.lan.ignore=1"},
			{"uci", "set", "dhcp.lan.dhcpv6=disabled"},
			{"uci", "set", "dhcp.lan.ra=disabled"},
			{"uci", "commit", "dhcp"},
		}
		for _, args := range ops {
			if out, err := runCmd(5, args[0], args[1:]...); err != nil {
				writeJSON(w, http.StatusInternalServerError, false, "lỗi cập nhật DHCP UCI: "+out)
				return
			}
		}
		_, _ = runCmd(8, "/etc/init.d/dnsmasq", "reload")
		_, _ = runCmd(8, "/etc/init.d/odhcpd", "reload")
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"message":     "Đã tắt DHCP LAN trên R3P (giữ nguyên AdBlock DNS Shield), hết xung đột với modem chính!",
			"diagnostics": collectMiniLabDiagnostics(),
		})
	case "set_usb_standby":
		if !requireOpenWrt(w) {
			return
		}
		mins := body.Minutes
		if mins < 0 || mins > 1440 {
			mins = 20
		}
		if mins == 0 {
			_, _ = runCmd(3, "uci", "set", "hd-idle.@hd-idle[0].enabled=0")
		} else {
			_, _ = runCmd(3, "uci", "set", "hd-idle.@hd-idle[0].enabled=1")
			_, _ = runCmd(3, "uci", "set", fmt.Sprintf("hd-idle.@hd-idle[0].idle_time_interval=%d", mins))
		}
		_, _ = runCmd(3, "uci", "commit", "hd-idle")
		_, _ = runCmd(5, "/etc/init.d/hd-idle", "restart")
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"message":     fmt.Sprintf("Đã cấu hình USB Auto-Standby: %d phút.", mins),
			"diagnostics": collectMiniLabDiagnostics(),
		})
	default:
		writeJSON(w, http.StatusBadRequest, false, "unsupported optimize action")
	}
}
