package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

func gdriveDirectionLabelVI(dir string) string {
	switch strings.ToLower(strings.TrimSpace(dir)) {
	case "two_way":
		return "two_way (Hai chiều: Cloud <-> Router)"
	case "download_only":
		return "download_only (Chỉ tải xuống: Cloud -> Router)"
	case "upload_only":
		return "upload_only (Chỉ tải lên: Router -> Cloud)"
	default:
		return defaultIfEmpty(strings.TrimSpace(dir), "two_way (Hai chiều)")
	}
}

func parseGDriveDirectionInput(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	v = strings.Trim(v, `"'`)
	folded := foldVietnameseText(v)
	switch {
	case v == "two_way" || v == "twoway" || v == "2way" || v == "2_way" ||
		strings.Contains(folded, "hai chieu") || strings.Contains(folded, "2 chieu"):
		return "two_way", nil
	case v == "download_only" || v == "download" || v == "cloud_to_local" ||
		strings.Contains(folded, "chi tai xuong") || strings.Contains(folded, "tai xuong") ||
		strings.Contains(folded, "1 chieu tai"):
		return "download_only", nil
	case v == "upload_only" || v == "upload" || v == "local_to_cloud" ||
		strings.Contains(folded, "chi tai len") || strings.Contains(folded, "tai len"):
		return "upload_only", nil
	default:
		return "", fmt.Errorf("hướng đồng bộ không hợp lệ %q (chỉ hỗ trợ: two_way, download_only, upload_only)", raw)
	}
}

func parseBoolSetting(raw string) (bool, error) {
	v := strings.ToLower(strings.TrimSpace(strings.Trim(raw, `"'`)))
	folded := foldVietnameseText(v)
	switch v {
	case "1", "true", "yes", "on", "enable", "enabled":
		return true, nil
	case "0", "false", "no", "off", "disable", "disabled":
		return false, nil
	}
	if folded == "bat" || folded == "mo" || folded == "co" {
		return true, nil
	}
	if folded == "tat" || folded == "dong" || folded == "khong" {
		return false, nil
	}
	return false, fmt.Errorf("giá trị boolean không hợp lệ: %q (dùng true/false)", raw)
}

func formatGDriveLiveStatus() string {
	gdriveConfigLock.RLock()
	hasRefresh := strings.TrimSpace(currentGDriveCfg.RefreshToken) != ""
	cfg := publicGDriveConfig(currentGDriveCfg)
	gdriveConfigLock.RUnlock()

	dir := cfg.Direction
	if dir == "" {
		dir = "two_way"
	}
	var sb strings.Builder
	sb.WriteString("## Google Drive Cloud Sync (r3p.db -> settings/gdrive_sync)\n")
	fmt.Fprintf(&sb, "- Bật tự động: %v | Đang đồng bộ: %v\n", cfg.Enabled, cfg.IsSyncing)
	fmt.Fprintf(&sb, "- Hướng đồng bộ: %s\n", gdriveDirectionLabelVI(dir))
	fmt.Fprintf(&sb, "- Chu kỳ tự động: %d phút (0 = chỉ chạy thủ công)\n", cfg.IntervalMinutes)
	fmt.Fprintf(&sb, "- Xác thực OAuth: mode=%s | has_refresh_token=%v\n", defaultIfEmpty(cfg.TokenAuthMode, "chưa cấu hình"), hasRefresh)
	fmt.Fprintf(&sb, "- Lần đồng bộ gần nhất: %s | Trạng thái: %s | Tổng tệp đã đồng bộ: %d\n",
		defaultIfEmpty(cfg.LastSyncTime, "chưa chạy"), defaultIfEmpty(cfg.LastStatus, "idle"), cfg.FilesSynced)
	if strings.TrimSpace(cfg.LastRefreshError) != "" {
		fmt.Fprintf(&sb, "- Lỗi refresh token gần nhất: %s\n", cfg.LastRefreshError)
	}
	if len(cfg.Folders) > 0 {
		sb.WriteString("- Thư mục đồng bộ:\n")
		for i, f := range cfg.Folders {
			fmt.Fprintf(&sb, "  %d. %s (enabled=%v): %s <-> DriveFolderID=%s\n",
				i+1, defaultIfEmpty(f.Name, f.ID), f.Enabled, f.LocalDir, f.DriveFolderID)
		}
	} else {
		fmt.Fprintf(&sb, "- Thư mục mặc định: %s <-> DriveFolderID=%s\n", cfg.LocalDir, cfg.DriveFolderID)
	}
	if len(cfg.LastLog) > 0 {
		start := len(cfg.LastLog) - 3
		if start < 0 {
			start = 0
		}
		sb.WriteString("- Nhật ký gần nhất:\n")
		for _, ln := range cfg.LastLog[start:] {
			fmt.Fprintf(&sb, "  %s\n", ln)
		}
	}
	return strings.TrimSpace(sb.String())
}

func formatDownloaderLiveStatus() string {
	dlMu.Lock()
	outDir := dlConfig.OutputDirectory
	outStruct := normalizeDownloadOutputStructure(dlConfig.DownloadSettings.OutputStructure)
	vq := defaultIfEmpty(dlConfig.DownloadSettings.VideoQuality, "best")
	tgOn := dlConfig.TelegramEnabled
	ckOn := dlConfig.CookiesEnabled
	var running, queued, completed, failed int
	for _, j := range dlQueue {
		switch j.RuntimeStatus {
		case "RUNNING", "DOWNLOADING":
			running++
		case "QUEUED":
			queued++
		case "COMPLETED":
			completed++
		case "FAILED":
			failed++
		}
	}
	dlMu.Unlock()

	var sb strings.Builder
	sb.WriteString("## Downloader & Telegram URL Bot (r3p.db -> settings/downloader)\n")
	fmt.Fprintf(&sb, "- Thư mục đầu ra: %s\n", outDir)
	fmt.Fprintf(&sb, "- Phân loại thư mục con (output_structure): %s\n", outStruct)
	fmt.Fprintf(&sb, "- Chất lượng video mặc định: %s | Telegram Bot Polling: %v | Cookies: %v\n", vq, tgOn, ckOn)
	fmt.Fprintf(&sb, "- Hàng đợi job: running=%d, queued=%d, completed=%d, failed=%d\n", running, queued, completed, failed)
	return strings.TrimSpace(sb.String())
}

func formatWebDAVLiveStatus() string {
	cfg := loadWebDAVConfig()
	ra := collectRemoteAccessStatus()
	var sb strings.Builder
	sb.WriteString("## WebDAV Media Streaming (r3p.db -> settings/webdav_config)\n")
	fmt.Fprintf(&sb, "- Bật: %v | Chế độ Chỉ Đọc (read_only): %v | Đã đặt mật khẩu: %v\n", cfg.Enabled, cfg.ReadOnly, cfg.HasPassword)
	fmt.Fprintf(&sb, "- Thư mục gốc: %s | Tài khoản: %s | URL: %v\n", cfg.RootDir, cfg.Username, ra["webdav_url"])
	fmt.Fprintf(&sb, "- Truy cập từ xa: WireGuard=%v, Cloudflared=%v, Tailscale=%v\n",
		ra["wireguard_installed"], ra["cloudflared_installed"], ra["tailscale_installed"])
	return strings.TrimSpace(sb.String())
}

func formatVPNLiveStatus() string {
	wg := collectWireGuardDetailedStatus()
	cf := collectCloudflaredStatus()
	ts := collectTailscaleStatus()

	var sb strings.Builder
	sb.WriteString("## VPN & Remote Tunnels (LIVE từ kernel/UCI/wg show)\n")
	wgInstalled, _ := wg["installed"].(bool)
	wgTools, _ := wg["tools_installed"].(bool)
	wgIfaces, _ := wg["interfaces"].([]WireGuardInterfaceInfo)
	fmt.Fprintf(&sb, "- WireGuard: installed=%v | wg_cli=%v | interfaces=%d (Lưu ý OpenWrt: cấu hình nằm trong UCI `network.wg0`, KHÔNG phải /etc/wireguard/)\n",
		wgInstalled, wgTools, len(wgIfaces))
	for _, iface := range wgIfaces {
		fmt.Fprintf(&sb, "  * %s: up=%v | port=%d/UDP | addr=%s | pubkey=%s | total_rx=%d B | total_tx=%d B\n",
			iface.Name, iface.Up, iface.ListenPort, strings.Join(iface.Addresses, ","), iface.PublicKey, iface.TotalRx, iface.TotalTx)
		for _, p := range iface.Peers {
			fmt.Fprintf(&sb, "    - Peer %s: allowed_ips=%s | online=%v | endpoint=%s | rx=%d B | tx=%d B\n",
				p.Name, p.AllowedIPs, p.Online, defaultIfEmpty(p.Endpoint, "-"), p.RxBytes, p.TxBytes)
		}
	}
	fmt.Fprintf(&sb, "- Cloudflared: installed=%v | running=%v | tunnel_id=%s\n", cf.Installed, cf.Running, defaultIfEmpty(cf.TunnelID, "-"))
	fmt.Fprintf(&sb, "- Tailscale: installed=%v | running=%v | state=%s | peers=%d\n", ts.Installed, ts.Running, defaultIfEmpty(ts.BackendState, "-"), len(ts.Peers))
	return strings.TrimSpace(sb.String())
}

func formatAdBlockLiveStatus() string {
	cfg := loadAdblockConfig()
	var sb strings.Builder
	sb.WriteString("## AdBlock DNS Shield (r3p.db -> settings/adblock)\n")
	fmt.Fprintf(&sb, "- Bật: %v | Số tên miền chặn: %d | Chế độ: %s\n", cfg.Enabled, cfg.TotalBlocked, defaultIfEmpty(cfg.BlockMode, "zero_ip"))
	fmt.Fprintf(&sb, "- Force DNS (53): %v | DoH: %v (%s) | Tự cập nhật: %v | Rebuild gần nhất: %s\n",
		cfg.ForceDNS, cfg.DoHEnabled, defaultIfEmpty(cfg.DoHUpstream, "-"), cfg.AutoUpdate, defaultIfEmpty(cfg.LastRebuild, "-"))
	return strings.TrimSpace(sb.String())
}

func formatSMBLiveStatus() string {
	shares := loadNASShares()
	lanIP := defaultIfEmpty(getLANPrimaryIP(), "192.168.1.7")
	smbRunning := len(procFindPIDs("smbd")) > 0
	var sb strings.Builder
	sb.WriteString("## SMB / Samba 4 File Sharing (r3p.db -> collections/shares)\n")
	fmt.Fprintf(&sb, "- Dịch vụ smbd đang chạy: %v | Đường dẫn LAN: \\\\%s\\\n", smbRunning, lanIP)
	if len(shares) == 0 {
		sb.WriteString("- Chưa có thư mục chia sẻ SMB nào.\n")
	} else {
		for i, s := range shares {
			mode := "Đọc & Ghi"
			if s.ReadOnly {
				mode = "Chỉ Đọc"
			}
			fmt.Fprintf(&sb, "  %d. \\\\%s\\%s -> %s (%s, guest=%v)\n", i+1, lanIP, s.Name, s.Path, mode, s.GuestOk)
		}
	}
	return strings.TrimSpace(sb.String())
}

func formatMiniLabLiveStatus() string {
	ubi := readUBINandHealth()
	diag := collectMiniLabDiagnostics()
	mon := loadLabMonitorConfig()
	var sb strings.Builder
	sb.WriteString("## Mini Lab, UBI SLC NAND & Uptime Watchdog (r3p.db -> settings/lab_monitor_config)\n")
	if ubi.Available {
		fmt.Fprintf(&sb, "- UBI SLC NAND (/sys/class/ubi/ubi0): %s | Bad PEB=%d | Max Erase Count=%d | Total PEB=%d | Reserved=%d\n",
			strings.ToUpper(ubi.Status), ubi.BadPEBCount, ubi.MaxEraseCount, ubi.TotalEraseBlocks, ubi.ReservedForBad)
	} else {
		sb.WriteString("- UBI SLC NAND: unavailable\n")
	}
	fmt.Fprintf(&sb, "- LAN IP: %v | DHCP LAN đã tắt (ignore=1): %v | Xung đột DHCP trong log: %v\n",
		diag["lan_ip"], diag["dhcp_lan_ignored"], diag["dhcp_conflict_detected"])
	fmt.Fprintf(&sb, "- Wi-Fi radios tất cả tắt: %v | USB 3.0 Standby: enabled=%v (%v phút)\n",
		diag["wifi_radios_off"], diag["usb_standby_enabled"], diag["usb_standby_minutes"])
	fmt.Fprintf(&sb, "- Uptime Watchdog: enabled=%v (mỗi %ds, cooldown %dp, Telegram alert=%v) | Báo cáo hằng ngày: enabled=%v (%02d:00)\n",
		mon.Enabled, mon.IntervalSec, mon.CooldownMin, mon.AlertTelegram, mon.DigestEnabled, mon.DigestHour)
	for i, t := range mon.Targets {
		fmt.Fprintf(&sb, "  %d. [%s] %s (%s://%s) — %dms (checked=%s)\n",
			i+1, strings.ToUpper(t.Status), t.Name, t.Type, t.Address, t.LatencyMs, defaultIfEmpty(t.LastChecked, "chưa chạy"))
	}
	return strings.TrimSpace(sb.String())
}

func formatAILiveStatus() string {
	cfg := loadAIConfig()
	rt := getAIRuntimeStatus()
	primary, backup := resolveAIAgentOrder(cfg)
	slot1Role := "CHÍNH"
	slot2Role := "DỰ PHÒNG"
	if normalizePrimarySlot(cfg.PrimarySlot) == "slot2" {
		slot1Role = "DỰ PHÒNG"
		slot2Role = "CHÍNH"
	}
	var sb strings.Builder
	sb.WriteString("## AI Agent & Auto-Failover (r3p.db -> settings/ai_config)\n")
	fmt.Fprintf(&sb, "- Agent Chính đang chỉ định (primary_slot=%s): %s (%s) | has_key=%v\n",
		primary.SlotID, primary.Provider, primary.Model, primary.Usable)
	fmt.Fprintf(&sb, "- Agent Dự Phòng (%s, Auto-Failover enabled=%v): %s (%s) | has_key=%v\n",
		backup.SlotID, cfg.FallbackEnabled, backup.Provider, backup.Model, backup.Usable)
	fmt.Fprintf(&sb, "- Chi tiết 2 slot: slot1[%s]=%s/%s (has_key=%v) | slot2[%s]=%s/%s (has_key=%v)\n",
		slot1Role, cfg.Provider, cfg.Model, cfg.HasAPIKey,
		slot2Role, cfg.FallbackProvider, cfg.FallbackModel, cfg.HasFallbackAPIKey)
	fmt.Fprintf(&sb, "- Chỉnh sửa/Tạo ảnh AI: enabled=%v | model=%s\n", cfg.ImageEditEnabled, formatImageModelLabel(cfg.ImageModel))
	fmt.Fprintf(&sb, "- Quyền thực thi: allow_exec=%v | auto_execute=%v | telegram_ai_enabled=%v\n",
		cfg.AllowExec, cfg.AutoExecute, cfg.TelegramAIEnabled)
	fmt.Fprintf(&sb, "- Runtime: last_provider=%s | last_model=%s | used_fallback=%v | failover_count=%d\n",
		defaultIfEmpty(rt.LastProvider, "-"), defaultIfEmpty(rt.LastModel, "-"), rt.UsedFallback, rt.FailoverCount)
	return strings.TrimSpace(sb.String())
}

func formatR3PAPILiveStatus() string {
	cfg := loadAIConfig()
	var sb strings.Builder
	sb.WriteString("## R3P Core Daemon (/usr/bin/r3p-api & /etc/r3p/r3p.db)\n")
	fmt.Fprintf(&sb, "- Phiên bản: %s (Rev %s) | Arch: %s/%s\n", Version, RevisionStr, runtime.GOOS, runtime.GOARCH)
	if info, err := os.Stat("/usr/bin/r3p-api"); err == nil {
		fmt.Fprintf(&sb, "- Binary /usr/bin/r3p-api: %d bytes (mode %04o)\n", info.Size(), info.Mode().Perm())
	} else {
		sb.WriteString("- Binary /usr/bin/r3p-api: không tìm thấy trên host hiện tại\n")
	}
	if dbInfo, err := os.Stat("/etc/r3p/r3p.db"); err == nil {
		fmt.Fprintf(&sb, "- Database /etc/r3p/r3p.db: %d bytes\n", dbInfo.Size())
	}
	if pids := procFindPIDs("r3p-api"); len(pids) > 0 {
		fmt.Fprintf(&sb, "- Tiến trình đang chạy: PID=%s\n", strings.Join(pids, " "))
	} else {
		sb.WriteString("- Tiến trình đang chạy: không phát hiện PID r3p-api\n")
	}
	if ports := procListeningPortsSummary(); ports != "" {
		fmt.Fprintf(&sb, "- Cổng đang lắng nghe (TCP LISTEN):\n%s\n", ports)
	}
	fmt.Fprintf(&sb, "- Quyền AI Agent: auto_execute=%v | allow_exec=%v | telegram_ai=%v | exec_timeout=45s(max 120s) | max_turns=10\n",
		cfg.AutoExecute, cfg.AllowExec, cfg.TelegramAIEnabled)
	return strings.TrimSpace(sb.String())
}

var allowedR3PServices = map[string]bool{
	"r3p-api":  true,
	"dnsmasq":  true,
	"firewall": true,
	"network":  true,
	"dropbear": true,
	"aria2":    true,
	"uhttpd":   true,
	"cron":     true,
	"sysntpd":  true,
	"adblock":  true,
	"samba4":   true,
	"smbd":     true,
}

// executeR3PServiceTool provides structured status, log inspection, and controlled restart/reload
// for allowlisted core services (including r3p-api) without requiring raw root shell commands.
func executeR3PServiceTool(rawName, rawAction string, lines int) (string, error) {
	svc := strings.ToLower(strings.TrimSpace(strings.Trim(rawName, `"'`)))
	if svc == "" {
		svc = "r3p-api"
	}
	if svc == "r3p_api" {
		svc = "r3p-api"
	}
	if !allowedR3PServices[svc] {
		return "", fmt.Errorf("dịch vụ %q không nằm trong danh sách cho phép của <r3p_service> (hỗ trợ: r3p-api, dnsmasq, firewall, network, dropbear, aria2, uhttpd, cron, sysntpd, adblock, samba4)", svc)
	}
	action := strings.ToLower(strings.TrimSpace(strings.Trim(rawAction, `"'`)))
	if action == "" {
		action = "status"
	}
	if lines <= 0 {
		lines = 30
	}
	if lines > 100 {
		lines = 100
	}

	switch action {
	case "status":
		if svc == "r3p-api" {
			return formatR3PAPILiveStatus(), nil
		}
		out, err := runCmd(8, "/etc/init.d/"+svc, "status")
		pids := procFindPIDs(svc)
		msg := fmt.Sprintf("Service %s status: %s", svc, defaultIfEmpty(strings.TrimSpace(out), "unknown"))
		if len(pids) > 0 {
			msg += fmt.Sprintf(" (PID=%s)", strings.Join(pids, " "))
		}
		if err != nil && strings.TrimSpace(out) == "" {
			return msg, err
		}
		return msg, nil

	case "logs", "log":
		cmd := fmt.Sprintf("logread 2>/dev/null | grep -i %s | tail -n %d", svc, lines)
		out, err := runCmd(8, "sh", "-c", cmd)
		if err != nil && strings.TrimSpace(out) == "" {
			return "", fmt.Errorf("không thể đọc log cho %s: %v", svc, err)
		}
		if strings.TrimSpace(out) == "" {
			return fmt.Sprintf("Không có dòng log nào khớp %q trong logread gần đây.", svc), nil
		}
		return fmt.Sprintf("[%s logs (last %d)]\n%s", svc, lines, strings.TrimSpace(out)), nil

	case "restart", "reload":
		if svc == "r3p-api" {
			_ = syncSettingsDB()
			go func() {
				time.Sleep(1200 * time.Millisecond)
				_ = syncSettingsDB()
				_ = closeSettingsDB()
				_, _ = runCmd(10, "/etc/init.d/r3p-api", action)
			}()
			return fmt.Sprintf("OK: Đã đồng bộ r3p.db và lên lịch %s dịch vụ r3p-api sau 1.2 giây.", action), nil
		}
		out, err := runCmd(15, "/etc/init.d/"+svc, action)
		if err != nil {
			return strings.TrimSpace(out), fmt.Errorf("lỗi %s %s: %v (%s)", action, svc, err, strings.TrimSpace(out))
		}
		return fmt.Sprintf("OK: Đã %s dịch vụ %s. %s", action, svc, strings.TrimSpace(out)), nil

	default:
		return "", fmt.Errorf("action %q không hợp lệ (hỗ trợ: status, logs, restart, reload)", action)
	}
}

func formatSystemCoreLiveStatus() string {
	uptimeStr := "n/a"
	if fields := strings.Fields(readFile("/proc/uptime")); len(fields) > 0 {
		if sec, err := strconv.ParseFloat(fields[0], 64); err == nil {
			d := int(sec) / 86400
			h := (int(sec) % 86400) / 3600
			m := (int(sec) % 3600) / 60
			uptimeStr = fmt.Sprintf("%dd %dh %dm", d, h, m)
		}
	}
	loadStr := strings.TrimSpace(readFile("/proc/loadavg"))
	if f := strings.Fields(loadStr); len(f) >= 3 {
		loadStr = strings.Join(f[:3], " ")
	}
	var sb strings.Builder
	sb.WriteString("## Hệ thống R3P Home Server OS\n")
	fmt.Fprintf(&sb, "- Phiên bản: %s (Rev %s) | Uptime: %s | Load: %s\n", Version, RevisionStr, uptimeStr, defaultIfEmpty(loadStr, "n/a"))
	if df := procDiskUsageHuman("/overlay", "/mnt/sda1"); df != "" {
		fmt.Fprintf(&sb, "- Dung lượng ổ đĩa:\n%s\n", df)
	} else if df, err := runCmd(2, "sh", "-c", "df -h /overlay /mnt/sda1 2>/dev/null"); err == nil && strings.TrimSpace(df) != "" {
		fmt.Fprintf(&sb, "- Dung lượng ổ đĩa:\n%s\n", strings.TrimSpace(df))
	}
	if freeOut := procMemSummaryMB(); freeOut != "" {
		fmt.Fprintf(&sb, "- Bộ nhớ RAM:\n%s\n", freeOut)
	}
	return strings.TrimSpace(sb.String())
}

var (
	r3pStatusAllCacheMu  sync.Mutex
	r3pStatusAllCacheVal string
	r3pStatusAllCacheAt  time.Time
)

// formatR3PSystemStatusForTool reads authoritative live state from RAM / r3p.db / OS with all secrets redacted.
func formatR3PSystemStatusForTool(rawScope string) string {
	scope := strings.ToLower(strings.TrimSpace(strings.Trim(rawScope, `"'`)))
	if scope == "" {
		scope = "all"
	}
	folded := foldVietnameseText(scope)

	switch {
	case scope == "gdrive" || scope == "drive" || scope == "cloud" || scope == "gdrive_sync" ||
		strings.Contains(folded, "drive") || strings.Contains(folded, "cloud") || strings.Contains(folded, "dong bo"):
		return formatGDriveLiveStatus()
	case scope == "downloader" || scope == "dl" || scope == "download" || strings.Contains(folded, "tai"):
		return formatDownloaderLiveStatus()
	case scope == "webdav" || scope == "dav":
		return formatWebDAVLiveStatus()
	case scope == "adblock" || scope == "dns" || strings.Contains(folded, "quang cao"):
		return formatAdBlockLiveStatus()
	case scope == "smb" || scope == "samba" || scope == "nas" || strings.Contains(folded, "chia se"):
		return formatSMBLiveStatus()
	case scope == "vpn" || scope == "wireguard" || scope == "wg" || scope == "tunnel" || scope == "tailscale" || scope == "cloudflared":
		return formatVPNLiveStatus()
	case scope == "lab" || scope == "minilab" || scope == "nand" || scope == "ubi" || scope == "monitor" || scope == "uptime":
		return formatMiniLabLiveStatus()
	case scope == "ai" || scope == "llm" || scope == "failover" || scope == "deepseek":
		return formatAILiveStatus()
	case scope == "r3p_api" || scope == "r3p-api" || scope == "api" || scope == "daemon" || scope == "service":
		return formatR3PAPILiveStatus()
	case scope == "system" || scope == "sys" || scope == "hardware":
		return formatSystemCoreLiveStatus()
	default:
		r3pStatusAllCacheMu.Lock()
		if r3pStatusAllCacheVal != "" && time.Since(r3pStatusAllCacheAt) < 3*time.Second {
			cached := r3pStatusAllCacheVal
			r3pStatusAllCacheMu.Unlock()
			return cached
		}
		r3pStatusAllCacheMu.Unlock()

		parts := []string{
			formatSystemCoreLiveStatus(),
			formatR3PAPILiveStatus(),
			formatVPNLiveStatus(),
			formatGDriveLiveStatus(),
			formatDownloaderLiveStatus(),
			formatWebDAVLiveStatus(),
			formatSMBLiveStatus(),
			formatAdBlockLiveStatus(),
			formatMiniLabLiveStatus(),
			formatAILiveStatus(),
		}
		res := strings.Join(parts, "\n\n")
		r3pStatusAllCacheMu.Lock()
		r3pStatusAllCacheVal = res
		r3pStatusAllCacheAt = time.Now()
		r3pStatusAllCacheMu.Unlock()
		return res
	}
}

// setGDriveSyncDirectionForTool mutates Google Drive sync direction atomically in RAM + r3p.db.
func setGDriveSyncDirectionForTool(rawDir string) (string, error) {
	newDir, err := parseGDriveDirectionInput(rawDir)
	if err != nil {
		return "", err
	}
	gdriveConfigLock.Lock()
	oldDir := currentGDriveCfg.Direction
	if oldDir == "" {
		oldDir = "two_way"
	}
	currentGDriveCfg.Direction = newDir
	gdriveConfigLock.Unlock()

	if saveErr := saveGDriveConfigToFile(); saveErr != nil {
		return "", fmt.Errorf("không thể lưu hướng đồng bộ vào r3p.db: %w", saveErr)
	}
	appendGDriveLog(fmt.Sprintf("🤖 [AI Agent] Đã đổi Hướng Đồng Bộ: %s -> %s", oldDir, newDir))
	return fmt.Sprintf("OK: Đã cập nhật Hướng Đồng Bộ Google Drive trong r3p.db & Web UI: %s -> %s",
		gdriveDirectionLabelVI(oldDir), gdriveDirectionLabelVI(newDir)), nil
}

// applyR3PSettingsForTool parses key=value lines and updates authoritative R3P settings in RAM + r3p.db + live services.
// Never accepts or reveals secrets (passwords, API keys, OAuth tokens).
func applyR3PSettingsForTool(body string) (string, error) {
	lines := strings.Split(body, "\n")
	var results []string
	var errs []string

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			errs = append(errs, fmt.Sprintf("dòng không hợp lệ (cần dạng key=value): %q", line))
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:eq]))
		val := strings.TrimSpace(strings.Trim(line[eq+1:], `"'`))

		// Block secret fields unconditionally
		if strings.Contains(key, "password") || strings.Contains(key, "token") || strings.Contains(key, "secret") || strings.Contains(key, "api_key") {
			errs = append(errs, fmt.Sprintf("từ chối sửa trường bí mật %q qua tool AI (vui lòng đổi trên Web UI)", key))
			continue
		}

		switch key {
		case "gdrive.direction":
			msg, err := setGDriveSyncDirectionForTool(val)
			if err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, msg)
			}

		case "gdrive.enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			gdriveConfigLock.Lock()
			currentGDriveCfg.Enabled = b
			gdriveConfigLock.Unlock()
			if err := saveGDriveConfigToFile(); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: gdrive.enabled = %v (đã lưu r3p.db)", b))
			}

		case "gdrive.interval_minutes":
			mins, err := strconv.Atoi(val)
			if err != nil || mins < 0 || mins > 1440 {
				errs = append(errs, "gdrive.interval_minutes phải từ 0 đến 1440 phút")
				continue
			}
			gdriveConfigLock.Lock()
			currentGDriveCfg.IntervalMinutes = mins
			gdriveConfigLock.Unlock()
			if err := saveGDriveConfigToFile(); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: gdrive.interval_minutes = %d phút (đã lưu r3p.db)", mins))
			}

		case "gdrive.sync_now":
			b, err := parseBoolSetting(val)
			if err != nil || !b {
				errs = append(errs, "gdrive.sync_now cần giá trị true")
				continue
			}
			if gdriveSyncActive.Load() {
				results = append(results, "INFO: Google Drive đang trong tiến trình đồng bộ rồi.")
			} else {
				go runGDriveSyncNow()
				results = append(results, "OK: Đã kích hoạt đồng bộ Google Drive ngay lập tức.")
			}

		case "downloader.output_structure":
			v := strings.ToLower(strings.TrimSpace(val))
			switch v {
			case "media_type", "media_type_extractor", "media_type_date", "extractor", "date", "extractor_date", "flat":
				dlMu.Lock()
				dlConfig.DownloadSettings.OutputStructure = v
				saveDownloaderConfig()
				dlMu.Unlock()
				results = append(results, fmt.Sprintf("OK: downloader.output_structure = %s (đã lưu r3p.db)", v))
			default:
				errs = append(errs, fmt.Sprintf("downloader.output_structure không hợp lệ: %q (hỗ trợ: media_type, media_type_extractor, media_type_date, extractor, date, extractor_date, flat)", val))
			}

		case "downloader.output_directory":
			cleanDir, dirErr := validateDownloaderOutputDir(val)
			if dirErr != nil {
				errs = append(errs, dirErr.Error())
				continue
			}
			if runtime.GOOS == "linux" {
				if mkErr := os.MkdirAll(cleanDir, 0755); mkErr != nil {
					errs = append(errs, "không tạo được thư mục: "+mkErr.Error())
					continue
				}
			}
			dlMu.Lock()
			dlConfig.OutputDirectory = cleanDir
			saveDownloaderConfig()
			dlMu.Unlock()
			results = append(results, fmt.Sprintf("OK: downloader.output_directory = %s (đã lưu r3p.db)", cleanDir))

		case "downloader.video_quality":
			v := strings.ToLower(strings.TrimSpace(val))
			if v != "best" && v != "1080p" && v != "720p" && v != "audio" {
				errs = append(errs, "downloader.video_quality chỉ hỗ trợ: best, 1080p, 720p, audio")
				continue
			}
			dlMu.Lock()
			dlConfig.DownloadSettings.VideoQuality = v
			saveDownloaderConfig()
			dlMu.Unlock()
			results = append(results, fmt.Sprintf("OK: downloader.video_quality = %s", v))

		case "webdav.enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			cfg := loadWebDAVConfig()
			if b && strings.TrimSpace(cfg.Password) == "" {
				errs = append(errs, "không thể bật WebDAV khi chưa đặt mật khẩu (vui lòng đặt mật khẩu WebDAV trên Web UI -> Share & USB trước)")
				continue
			}
			cfg.Enabled = b
			if err := saveWebDAVConfig(cfg); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: webdav.enabled = %v (đã lưu r3p.db)", b))
			}

		case "webdav.read_only":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			cfg := loadWebDAVConfig()
			cfg.ReadOnly = b
			if err := saveWebDAVConfig(cfg); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: webdav.read_only = %v (đã lưu r3p.db)", b))
			}

		case "webdav.root_dir":
			if !isAllowedWebDAVRoot(val) {
				errs = append(errs, "webdav.root_dir chỉ cho phép trong /mnt/sda1 hoặc /overlay/share")
				continue
			}
			cfg := loadWebDAVConfig()
			cfg.RootDir = filepath.ToSlash(filepath.Clean(val))
			if err := saveWebDAVConfig(cfg); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: webdav.root_dir = %s (đã lưu r3p.db)", cfg.RootDir))
			}

		case "adblock.enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			cfg := loadAdblockConfig()
			cfg.Enabled = b
			saveAdblockConfig(cfg)
			if runtime.GOOS == "linux" {
				if _, aErr := applyAdblockRuntime(&cfg, false); aErr != nil {
					errs = append(errs, "lỗi nạp AdBlock runtime: "+aErr.Error())
					continue
				}
			}
			results = append(results, fmt.Sprintf("OK: adblock.enabled = %v (đã lưu r3p.db & nạp dnsmasq)", b))

		case "adblock.doh_enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			cfg := loadAdblockConfig()
			cfg.DoHEnabled = b
			saveAdblockConfig(cfg)
			if runtime.GOOS == "linux" {
				if _, aErr := applyAdblockRuntime(&cfg, false); aErr != nil {
					errs = append(errs, "lỗi nạp DoH runtime: "+aErr.Error())
					continue
				}
			}
			results = append(results, fmt.Sprintf("OK: adblock.doh_enabled = %v (đã lưu r3p.db)", b))

		case "lab.disable_lan_dhcp":
			b, err := parseBoolSetting(val)
			if err != nil || !b {
				errs = append(errs, "lab.disable_lan_dhcp cần giá trị true")
				continue
			}
			if runtime.GOOS != "linux" {
				errs = append(errs, "lab.disable_lan_dhcp chỉ chạy trên OpenWrt")
				continue
			}
			ops := [][]string{
				{"uci", "set", "dhcp.lan.ignore=1"},
				{"uci", "set", "dhcp.lan.dhcpv6=disabled"},
				{"uci", "set", "dhcp.lan.ra=disabled"},
				{"uci", "commit", "dhcp"},
			}
			failedOp := false
			for _, args := range ops {
				if out, cErr := runCmd(5, args[0], args[1:]...); cErr != nil {
					errs = append(errs, "lỗi UCI DHCP: "+out)
					failedOp = true
					break
				}
			}
			if !failedOp {
				_, _ = runCmd(8, "/etc/init.d/dnsmasq", "reload")
				_, _ = runCmd(8, "/etc/init.d/odhcpd", "reload")
				results = append(results, "OK: Đã tắt DHCP LAN trên R3P (giữ nguyên AdBlock DNS Shield) & reload dnsmasq/odhcpd.")
			}

		case "lab.usb_standby_minutes":
			mins, err := strconv.Atoi(val)
			if err != nil || mins < 0 || mins > 1440 {
				errs = append(errs, "lab.usb_standby_minutes phải từ 0 đến 1440")
				continue
			}
			if runtime.GOOS == "linux" {
				if mins == 0 {
					_, _ = runCmd(3, "uci", "set", "hd-idle.@hd-idle[0].enabled=0")
				} else {
					_, _ = runCmd(3, "uci", "set", "hd-idle.@hd-idle[0].enabled=1")
					_, _ = runCmd(3, "uci", "set", fmt.Sprintf("hd-idle.@hd-idle[0].idle_time_interval=%d", mins))
				}
				_, _ = runCmd(3, "uci", "commit", "hd-idle")
				_, _ = runCmd(5, "/etc/init.d/hd-idle", "restart")
			}
			results = append(results, fmt.Sprintf("OK: Đã cấu hình USB 3.0 Standby = %d phút (0 = tắt).", mins))

		case "lab.monitor_enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			cfg := loadLabMonitorConfig()
			cfg.Enabled = b
			if err := saveLabMonitorConfig(cfg); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: lab.monitor_enabled = %v", b))
			}

		case "lab.digest_enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			cfg := loadLabMonitorConfig()
			cfg.DigestEnabled = b
			if err := saveLabMonitorConfig(cfg); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: lab.digest_enabled = %v", b))
			}

		case "lab.digest_hour":
			hr, err := strconv.Atoi(val)
			if err != nil || hr < 0 || hr > 23 {
				errs = append(errs, "lab.digest_hour phải từ 0 đến 23")
				continue
			}
			cfg := loadLabMonitorConfig()
			cfg.DigestHour = hr
			if err := saveLabMonitorConfig(cfg); err != nil {
				errs = append(errs, err.Error())
			} else {
				results = append(results, fmt.Sprintf("OK: lab.digest_hour = %02d:00", hr))
			}

		case "lab.probe_now":
			b, err := parseBoolSetting(val)
			if err != nil || !b {
				errs = append(errs, "lab.probe_now cần giá trị true")
				continue
			}
			cfg := loadLabMonitorConfig()
			tgts := runLabMonitorPass(cfg)
			results = append(results, fmt.Sprintf("OK: Đã kiểm tra %d mục tiêu giám sát Uptime.", len(tgts)))

		case "ai.primary_slot", "ai.primary_agent":
			v := strings.ToLower(strings.TrimSpace(val))
			if v == "" {
				errs = append(errs, "ai.primary_slot không được rỗng (nhập slot1, slot2, hoặc tên provider như gemini/deepseek)")
				continue
			}
			aiConfigUpdateMu.Lock()
			cfg := loadAIConfig()
			targetSlot := ""
			switch v {
			case "slot1", "1", "primary":
				targetSlot = "slot1"
			case "slot2", "2", "fallback", "secondary", "backup":
				targetSlot = "slot2"
			default:
				p1 := strings.ToLower(strings.TrimSpace(cfg.Provider))
				p2 := strings.ToLower(strings.TrimSpace(cfg.FallbackProvider))
				m1 := strings.ToLower(strings.TrimSpace(cfg.Model))
				m2 := strings.ToLower(strings.TrimSpace(cfg.Model))
				_ = m2
				m2 = strings.ToLower(strings.TrimSpace(cfg.FallbackModel))
				switch {
				case p1 == v || strings.Contains(m1, v):
					targetSlot = "slot1"
				case p2 == v || strings.Contains(m2, v):
					targetSlot = "slot2"
				}
			}
			if targetSlot == "" {
				aiConfigUpdateMu.Unlock()
				errs = append(errs, fmt.Sprintf("không tìm thấy Agent khớp %q trong slot1 (%s/%s) hoặc slot2 (%s/%s)", val, cfg.Provider, cfg.Model, cfg.FallbackProvider, cfg.FallbackModel))
				continue
			}
			if targetSlot == "slot1" && !hasUsableSlot1AI(cfg) {
				aiConfigUpdateMu.Unlock()
				errs = append(errs, fmt.Sprintf("không thể đặt slot1 (%s) làm Agent chính vì chưa có API Key", cfg.Provider))
				continue
			}
			if targetSlot == "slot2" && !hasUsableSlot2AI(cfg) {
				aiConfigUpdateMu.Unlock()
				errs = append(errs, fmt.Sprintf("không thể đặt slot2 (%s) làm Agent chính vì chưa có API Key", cfg.FallbackProvider))
				continue
			}
			cfg.PrimarySlot = targetSlot
			saveAIConfig(cfg)
			primaryAfter, backupAfter := resolveAIAgentOrder(cfg)
			aiConfigUpdateMu.Unlock()
			_, pName := formatAIAgentIdentity(primaryAfter.Provider, primaryAfter.Model, false)
			_, bName := formatAIAgentIdentity(backupAfter.Provider, backupAfter.Model, false)
			results = append(results, fmt.Sprintf("OK: Đã chuyển %s làm Agent chính (%s) và %s sang dự phòng (%s). Hãy trả lời người dùng thật tự nhiên, dí dỏm theo đúng vai %s (không nhắc slot1/slot2 hay r3p.db), ví dụ: 'Tôi là %s đây, %s đi nghỉ ngơi rồi...'",
				pName, primaryAfter.SlotID, bName, backupAfter.SlotID, pName, pName, bName))

		case "ai.fallback_enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			aiConfigUpdateMu.Lock()
			cfg := loadAIConfig()
			cfg.FallbackEnabled = b
			saveAIConfig(cfg)
			aiConfigUpdateMu.Unlock()
			results = append(results, fmt.Sprintf("OK: ai.fallback_enabled = %v", b))

		case "ai.image_edit_enabled":
			b, err := parseBoolSetting(val)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			aiConfigUpdateMu.Lock()
			cfg := loadAIConfig()
			cfg.ImageEditEnabled = b
			saveAIConfig(cfg)
			aiConfigUpdateMu.Unlock()
			results = append(results, fmt.Sprintf("OK: ai.image_edit_enabled = %v", b))

		case "ai.image_model":
			if val == "" || len(val) > 80 || strings.ContainsAny(val, " \t\r\n/") {
				errs = append(errs, "ai.image_model không hợp lệ (vd: gemini-3.1-flash-image, gemini-2.5-flash-image, gemini-3-pro-image)")
				continue
			}
			aiConfigUpdateMu.Lock()
			cfg := loadAIConfig()
			cfg.ImageModel = val
			saveAIConfig(cfg)
			aiConfigUpdateMu.Unlock()
			results = append(results, fmt.Sprintf("OK: ai.image_model = %s (%s)", val, formatImageModelLabel(val)))

		default:
			errs = append(errs, fmt.Sprintf("khóa cấu hình không được hỗ trợ %q (hỗ trợ: gdrive.direction, gdrive.enabled, gdrive.interval_minutes, gdrive.sync_now, downloader.output_structure, downloader.output_directory, downloader.video_quality, webdav.enabled, webdav.read_only, webdav.root_dir, adblock.enabled, adblock.doh_enabled, lab.disable_lan_dhcp, lab.usb_standby_minutes, lab.monitor_enabled, lab.digest_enabled, lab.digest_hour, lab.probe_now, ai.fallback_enabled)", key))
		}
	}

	if len(results) == 0 && len(errs) == 0 {
		return "", errors.New("không có cặp key=value nào trong thẻ <r3p_set>")
	}
	var out strings.Builder
	for _, r := range results {
		out.WriteString(r + "\n")
	}
	if len(errs) > 0 {
		out.WriteString("Errors:\n")
		for _, e := range errs {
			out.WriteString("- " + e + "\n")
		}
		return strings.TrimSpace(out.String()), errors.New(strings.Join(errs, "; "))
	}
	return strings.TrimSpace(out.String()), nil
}

// buildTargetedLiveR3PContextForQuery returns authoritative live r3p.db status ONLY for services
// explicitly referenced by userQuery, preventing config hallucination while keeping unrelated replies clean.
func buildTargetedLiveR3PContextForQuery(userQuery string) string {
	q := foldVietnameseText(userQuery)
	if q == "" {
		return ""
	}
	var blocks []string
	added := map[string]bool{}
	add := func(key string, fn func() string) {
		if !added[key] {
			added[key] = true
			blocks = append(blocks, fn())
		}
	}

	if containsAnySubstr(q, "cloud", "gdrive", "google drive", "drive", "huong dong bo", "dong bo", "two_way", "download_only", "upload_only") {
		add("gdrive", formatGDriveLiveStatus)
	}
	if containsAnySubstr(q, "webdav", "/dav", "direct play", "stream") {
		add("webdav", formatWebDAVLiveStatus)
	}
	if containsAnySubstr(q, "downloader", "yt-dlp", "phan loai", "thu muc tai", "hang doi tai", "output_structure") {
		add("downloader", formatDownloaderLiveStatus)
	}
	if containsAnySubstr(q, "adblock", "chan quang cao", "dns shield", "doh") {
		add("adblock", formatAdBlockLiveStatus)
	}
	if containsAnySubstr(q, "samba", "smb", "chia se mang", "chia se lan") {
		add("smb", formatSMBLiveStatus)
	}
	if containsAnySubstr(q, "wireguard", "wg", "vpn", "tunnel", "tailscale", "cloudflared", "qr", "ios", "iphone", "4g") {
		add("vpn", formatVPNLiveStatus)
	}
	if containsAnySubstr(q, "mini lab", "minilab", "ubi", "nand", "bad peb", "watchdog", "uptime", "standby", "dhcp") {
		add("lab", formatMiniLabLiveStatus)
	}
	if containsAnySubstr(q, "deepseek", "gemini", "failover", "du phong", "api phu", "cau hinh ai", "agent chinh", "agent phu", "doi agent", "chuyen agent") {
		add("ai", formatAILiveStatus)
	}
	if containsAnySubstr(q, "r3p-api", "r3p_api", "daemon", "dich vu api", "r3p.db", "service") {
		add("r3p_api", formatR3PAPILiveStatus)
	}
	if len(blocks) == 0 {
		return ""
	}
	return "=== TRẠNG THÁI LIVE TỪ r3p.db (NGUỒN CHUẨN DUY NHẤT — ƯU TIÊN TUYỆT ĐỐI HƠN BỘ NHỚ CŨ) ===\n" + strings.Join(blocks, "\n\n")
}

func containsAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// detectDirectAgentSwitchTarget checks if a short imperative user message is explicitly
// commanding a Primary Agent switch (e.g. "gọi gemini ra đây", "chuyển sang deepseek", "/agent gemini").
// Questions and multi-topic sentences return "" so normal LLM chat handles them.
func detectDirectAgentSwitchTarget(userMsg string) string {
	trimmed := strings.TrimSpace(userMsg)
	if trimmed == "" || len([]rune(trimmed)) > 80 {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "/agent ") {
		arg := strings.TrimSpace(strings.TrimPrefix(lower, "/agent "))
		if arg != "" {
			return arg
		}
	}
	if strings.Contains(trimmed, "?") {
		return ""
	}
	folded := foldVietnameseText(trimmed)
	// Never intercept questions or analytical prompts
	if containsAnySubstr(folded, "tai sao", "vi sao", "sao lai", "the nao", "co the", "duoc khong", "la gi", "so sanh", "chinh anh", "chinh sua anh", "tao anh") {
		return ""
	}
	hasSwitchVerb := containsAnySubstr(folded,
		"goi ", "chuyen ", "doi ", "dung ", "dat ", "bat ", "nho ", "keu ", "switch ", "use ",
	)
	if !hasSwitchVerb {
		return ""
	}

	candidates := []string{"gemini", "deepseek", "openai", "anthropic", "claude", "groq", "openrouter", "slot1", "slot2"}
	matched := ""
	for _, c := range candidates {
		if strings.Contains(folded, c) {
			if matched != "" {
				// Mentioned multiple providers (ambiguous) -> let LLM handle it
				return ""
			}
			matched = c
		}
	}
	if matched == "claude" {
		matched = "anthropic"
	}
	return matched
}

// applyDirectAgentSwitchIfRequested deterministically switches primary_slot in r3p.db
// when the user issues an explicit switch/summon command, preventing LLM hallucination
// where the model claims "Đã chuyển" without emitting <r3p_set>.
func applyDirectAgentSwitchIfRequested(userMsg string) (switched bool, newPrimary aiAgentSlot, backup aiAgentSlot, errMsg string) {
	target := detectDirectAgentSwitchTarget(userMsg)
	if target == "" {
		return false, aiAgentSlot{}, aiAgentSlot{}, ""
	}
	out, err := applyR3PSettingsForTool("ai.primary_slot=" + target)
	if err != nil {
		// If the target isn't configured in either slot, let normal chat explain.
		_ = out
		return false, aiAgentSlot{}, aiAgentSlot{}, err.Error()
	}
	cfg := loadAIConfig()
	p, b := resolveAIAgentOrder(cfg)
	return true, p, b, ""
}
