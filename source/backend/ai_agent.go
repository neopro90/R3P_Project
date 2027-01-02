package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var aiConfigUpdateMu sync.Mutex

func isLocalAIBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func newAIHTTPClient(baseURL string, timeout time.Duration) *http.Client {
	explicitLocal := isLocalAIBaseURL(baseURL)
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			checkIP := func(ip net.IP) error {
				if ip == nil {
					return errors.New("invalid IP address")
				}
				if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
					return fmt.Errorf("blocked unsafe AI destination IP %s", ip.String())
				}
				if !explicitLocal && (ip.IsLoopback() || ip.IsPrivate()) {
					return fmt.Errorf("blocked DNS rebinding to private or loopback IP %s", ip.String())
				}
				return nil
			}
			if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
				if err := checkIP(ip); err != nil {
					return nil, err
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, cand := range ips {
				if err := checkIP(cand.IP); err != nil {
					lastErr = err
					continue
				}
				conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(cand.IP.String(), port))
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("no allowed IP address for %s", host)
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func validateAIBaseURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid AI BaseURL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return fmt.Errorf("unsupported AI BaseURL scheme %q", u.Scheme)
	}
	if u.User != nil {
		return errors.New("AI BaseURL must not contain credentials")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return errors.New("AI BaseURL missing hostname")
	}
	// Allow localhost or private LAN LLM servers (e.g. Ollama), but strictly block metadata/link-local/unspecified/multicast IPs.
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
			return fmt.Errorf("blocked unsafe AI BaseURL IP %s", ip.String())
		}
		if scheme == "http" && !ip.IsLoopback() && !ip.IsPrivate() {
			return errors.New("plaintext HTTP AI BaseURL is restricted to localhost or private LAN hosts")
		}
	}
	return nil
}

type AIConfig struct {
	Provider             string `json:"provider"`
	APIKey               string `json:"api_key"`
	APIKeyMasked         string `json:"api_key_masked,omitempty"`
	HasAPIKey            bool   `json:"has_api_key"`
	APIKeyConfigured     bool   `json:"api_key_configured"`
	BaseURL              string `json:"base_url"`
	Model                string `json:"model"`
	ImageEditEnabled     bool   `json:"image_edit_enabled"`
	ImageModel           string `json:"image_model"`
	FallbackEnabled      bool   `json:"fallback_enabled"`
	FallbackProvider     string `json:"fallback_provider"`
	FallbackAPIKey       string `json:"fallback_api_key"`
	FallbackAPIKeyMasked string `json:"fallback_api_key_masked,omitempty"`
	HasFallbackAPIKey    bool   `json:"has_fallback_api_key"`
	FallbackBaseURL      string `json:"fallback_base_url"`
	FallbackModel        string `json:"fallback_model"`
	PrimarySlot          string `json:"primary_slot"` // "slot1" (default) or "slot2"
	AutoExecute          bool   `json:"auto_execute"`
	AllowExec            bool   `json:"allow_exec"`
	TelegramAIEnabled    bool   `json:"telegram_ai_enabled"`
	AutoRemember         bool   `json:"auto_remember"`
	ActiveSessionID      string `json:"active_session_id"`
	SystemPromptExtra    string `json:"system_prompt_extra"`
	SystemNote           string `json:"system_note"`
}

type AIRuntimeStatus struct {
	LastProvider       string `json:"last_provider"`
	LastModel          string `json:"last_model"`
	UsedFallback       bool   `json:"used_fallback"`
	FailoverCount      int    `json:"failover_count"`
	LastFailoverAt     string `json:"last_failover_at,omitempty"`
	LastFailoverReason string `json:"last_failover_reason,omitempty"`
}

type AICmdLog struct {
	Command    string `json:"command"`
	Output     string `json:"output"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
}

type AIChatMessage struct {
	Role         string         `json:"role"`
	Content      string         `json:"content"`
	Timestamp    string         `json:"timestamp"`
	Source       string         `json:"source,omitempty"` // "web" or "telegram"
	AgentName    string         `json:"agent_name,omitempty"`
	Provider     string         `json:"provider,omitempty"`
	Model        string         `json:"model,omitempty"`
	UsedFallback bool           `json:"used_fallback,omitempty"`
	ToolEvents   []AIToolAction `json:"tool_events,omitempty"`
	Commands     []AICmdLog     `json:"commands,omitempty"`
}

type AIToolAction struct {
	Tool    string `json:"tool"`
	Command string `json:"command"`
	Output  string `json:"output"`
	Success bool   `json:"success"`
}

type AIMemoryEntry struct {
	ID        string `json:"id"`
	Category  string `json:"category"` // "system_rule", "preference", "network_note", "fact"
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type AIChatSession struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
	Messages  []AIChatMessage `json:"messages"`
}

func cloneAISessions(src []AIChatSession) []AIChatSession {
	if src == nil {
		return nil
	}
	out := make([]AIChatSession, len(src))
	for i, s := range src {
		out[i] = s
		if s.Messages != nil {
			msgs := make([]AIChatMessage, len(s.Messages))
			for j, m := range s.Messages {
				msgs[j] = m
				if m.ToolEvents != nil {
					msgs[j].ToolEvents = append([]AIToolAction{}, m.ToolEvents...)
				}
				if m.Commands != nil {
					msgs[j].Commands = append([]AICmdLog{}, m.Commands...)
				}
			}
			out[i].Messages = msgs
		}
	}
	return out
}

const (
	aiConfigFile        = "/etc/r3p/ai_config.json"
	aiSessionsFile      = "/etc/r3p/ai_sessions.json"
	aiMemoryFile        = "/etc/r3p/ai_memory.json"
	aiQuickCommandsFile = "/etc/r3p/quick_commands.json"
)

var (
	aiBlueprintFile = "/etc/r3p/SYSTEM_BLUEPRINT.md"
	aiMu            sync.Mutex
	aiCfgMu         sync.Mutex
	aiSessions      []AIChatSession
	aiMemories      []AIMemoryEntry
)

var (
	aiTelemetryMu      sync.Mutex
	aiTelemetryCache   aiTelemetrySnapshot
	aiTelemetryCacheAt time.Time

	aiModelCooldownMu    sync.Mutex
	aiModelCooldownUntil = map[string]time.Time{}

	aiRuntimeMu     sync.Mutex
	aiRuntimeStatus = AIRuntimeStatus{}
)

func getAIRuntimeStatus() AIRuntimeStatus {
	aiRuntimeMu.Lock()
	defer aiRuntimeMu.Unlock()
	return aiRuntimeStatus
}

func recordAIRuntimeCall(provider, model string, usedFallback bool, failoverReason string) {
	aiRuntimeMu.Lock()
	defer aiRuntimeMu.Unlock()
	aiRuntimeStatus.LastProvider = provider
	aiRuntimeStatus.LastModel = model
	aiRuntimeStatus.UsedFallback = usedFallback
	if usedFallback {
		aiRuntimeStatus.FailoverCount++
		aiRuntimeStatus.LastFailoverAt = time.Now().Format("2006-01-02 15:04:05")
		if len(failoverReason) > 180 {
			failoverReason = failoverReason[:180] + "..."
		}
		aiRuntimeStatus.LastFailoverReason = failoverReason
	}
}

func maskSecretKey(k string) string {
	k = strings.TrimSpace(k)
	if len(k) > 8 {
		return k[:4] + "••••••••" + k[len(k)-4:]
	}
	if k != "" {
		return "••••••••"
	}
	return ""
}

type aiAgentSlot struct {
	SlotID   string
	Provider string
	APIKey   string
	BaseURL  string
	Model    string
	Usable   bool
}

func normalizePrimarySlot(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "slot2", "2", "fallback", "secondary", "backup":
		return "slot2"
	default:
		return "slot1"
	}
}

func hasUsableSlot1AI(cfg AIConfig) bool {
	u := strings.TrimSpace(cfg.BaseURL)
	if u == "" {
		u = defaultBaseURLForProvider(cfg.Provider)
	}
	return strings.TrimSpace(cfg.APIKey) != "" || isLocalAIBaseURL(u)
}

func hasUsableSlot2AI(cfg AIConfig) bool {
	fbURL := strings.TrimSpace(cfg.FallbackBaseURL)
	if fbURL == "" {
		fbURL = defaultBaseURLForProvider(cfg.FallbackProvider)
	}
	return strings.TrimSpace(cfg.FallbackAPIKey) != "" || isLocalAIBaseURL(fbURL)
}

// resolveAIAgentOrder returns (primary, backup) slots according to cfg.PrimarySlot ("slot1" or "slot2").
func resolveAIAgentOrder(cfg AIConfig) (aiAgentSlot, aiAgentSlot) {
	p1 := strings.TrimSpace(cfg.Provider)
	if p1 == "" {
		p1 = "gemini"
	}
	u1 := strings.TrimSpace(cfg.BaseURL)
	if u1 == "" {
		u1 = defaultBaseURLForProvider(p1)
	}
	m1 := strings.TrimSpace(cfg.Model)
	if m1 == "" {
		m1 = defaultModelForProvider(p1)
	}
	slot1 := aiAgentSlot{
		SlotID:   "slot1",
		Provider: p1,
		APIKey:   strings.TrimSpace(cfg.APIKey),
		BaseURL:  u1,
		Model:    m1,
		Usable:   hasUsableSlot1AI(cfg),
	}

	p2 := strings.TrimSpace(cfg.FallbackProvider)
	if p2 == "" {
		p2 = "deepseek"
	}
	u2 := strings.TrimSpace(cfg.FallbackBaseURL)
	if u2 == "" {
		u2 = defaultBaseURLForProvider(p2)
	}
	m2 := strings.TrimSpace(cfg.FallbackModel)
	if m2 == "" {
		m2 = defaultModelForProvider(p2)
	}
	slot2 := aiAgentSlot{
		SlotID:   "slot2",
		Provider: p2,
		APIKey:   strings.TrimSpace(cfg.FallbackAPIKey),
		BaseURL:  u2,
		Model:    m2,
		Usable:   hasUsableSlot2AI(cfg),
	}

	if normalizePrimarySlot(cfg.PrimarySlot) == "slot2" {
		return slot2, slot1
	}
	return slot1, slot2
}

func hasUsablePrimaryAI(cfg AIConfig) bool {
	primary, _ := resolveAIAgentOrder(cfg)
	return primary.Usable
}

func hasUsableFallbackAI(cfg AIConfig) bool {
	if !cfg.FallbackEnabled {
		return false
	}
	_, backup := resolveAIAgentOrder(cfg)
	return backup.Usable
}

func hasAnyConfiguredAIProvider(cfg AIConfig) bool {
	return hasUsableSlot1AI(cfg) || hasUsableSlot2AI(cfg)
}

type aiTelemetrySnapshot struct {
	osDesc      string
	dfOut       string
	freeOut     string
	ipOut       string
	routeOut    string
	sysOut      string
	netOut      string
	wifiOut     string
	wifiSummary string
	netStatus   InternetStatus
	dbSummary   SettingsDBSummary
	adblockInfo string
}

func invalidateAITelemetryCache() {
	aiTelemetryMu.Lock()
	aiTelemetryCacheAt = time.Time{}
	aiTelemetryCache = aiTelemetrySnapshot{}
	aiTelemetryMu.Unlock()
}

func resetAIMemoryCaches() {
	aiMu.Lock()
	aiSessions = nil
	aiMemories = nil
	aiMu.Unlock()
	invalidateAITelemetryCache()
	aiModelCooldownMu.Lock()
	aiModelCooldownUntil = map[string]time.Time{}
	aiModelCooldownMu.Unlock()
}

const currentSystemBlueprintRev = "v1.1.39-r3p-os-v3"

const defaultSystemBlueprintMD = `# TÀI LIỆU KIẾN TRÚC HỆ THỐNG R3P HOME SERVER OS (SYSTEM BLUEPRINT)
> Phiên bản tài liệu: ` + currentSystemBlueprintRev + ` · Lưu đồng bộ trong /etc/r3p/r3p.db (system_meta/ai_blueprint) & /etc/r3p/SYSTEM_BLUEPRINT.md
> Đối tượng sử dụng: Root System AI Agent (Web UI + Telegram) & Quản trị viên

## 1. Phần Cứng, Hệ Điều Hành & Công Cụ Thực Tế
- **Thiết bị**: Xiaomi Mi Router 3 Pro (Mã board: mir3p / R3P)
- **SoC / CPU**: MediaTek MT7621AT Dual-Core 880MHz (4 hardware threads, kiến trúc mipsle_24kc)
- **Bộ nhớ RAM**: 512 MB DDR3 (/tmp chạy RAM tmpfs ~216 MB tốc độ cao)
- **Bộ nhớ Flash NAND**: 256 MB SLC NAND Flash:
  - /rom: SquashFS read-only chứa hệ điều hành gốc OpenWrt 25.12.5 (Linux Kernel 6.12.94)
  - /overlay: Phân vùng UBIFS đọc-ghi bền vững (~206 MB). KHÔNG ghi log hay file tạm lớn/thường xuyên vào /overlay; đặt dữ liệu tạm trên /tmp hoặc USB /mnt/sda1.
- **Shell & Công cụ hệ thống**:
  - Shell mặc định: BusyBox ash (/bin/sh). Trình quản lý gói là **apk** (KHÔNG dùng opkg).
  - Tường lửa là **fw4 (nftables)** cấu hình qua /etc/config/firewall (KHÔNG tạo rule iptables/fw3 mới).
  - DNS & DHCP là **dnsmasq** (/etc/config/dhcp, lease động tại /tmp/dhcp.leases).
  - SSH là **dropbear** (/etc/config/dropbear, section @dropbear[0], port 22).
  - **CẢNH BÁO BUSYBOX**: Trên R3P **KHÔNG CÓ** ` + "`shuf`" + `, ` + "`sort -R`" + `, ` + "`sort -h`" + `, ` + "`zip`" + `, ` + "`unzip`" + `, ` + "`split`" + `, ` + "`ffmpeg`" + `! Luôn dùng thẻ công cụ Go native (` + "`<storage_list>`" + `, ` + "`<storage_search>`" + `, ` + "`<telegram_send>`" + `, ` + "`<telegram_send_album>`" + `, ` + "`<telegram_send_archive>`" + `, ` + "`<telegram_split_send>`" + `, ` + "`<kb_search>`" + `) thay vì gọi shell ` + "`curl`" + `/` + "`shuf`" + `/` + "`zip`" + `!
- **Cổng USB 3.0 & Lưu Trữ Ngoài**:
  - Ổ cứng / USB (/dev/sd*) mount vào ` + "`/mnt/sda1`" + ` (~458 GB), được lập chỉ mục động trong RAM/USB (không ghi mòn NAND).

## 2. Cấu Trúc Wi-Fi (MediaTek MT7615N 4x4 Dual-Band) & Mạng
- **Radio & VAP mặc định trong /etc/config/wireless**:
  - **2.4GHz (` + "`radio0`" + ` / phy0)**: Device ` + "`wireless.radio0`" + ` (` + "`band='2g'`" + `, kênh 1–13, HT20/HT40); AP mặc định là section ` + "`wireless.default_radio0`" + ` (VAP ` + "`phy0-ap0`" + `).
  - **5GHz (` + "`radio1`" + ` / phy1)**: Device ` + "`wireless.radio1`" + ` (` + "`band='5g'`" + `, kênh 36–165, VHT80); AP mặc định là section ` + "`wireless.default_radio1`" + ` (VAP ` + "`phy1-ap0`" + `).
  - **Quy tắc BẮT BUỘC khi bật/tắt hoặc sửa Wi-Fi AP**:
    1. Điểm phát Wi-Fi CHỈ phát sóng khi **CẢ chip radio** (` + "`wireless.radio0.disabled=0`" + `) **VÀ giao diện AP** (` + "`wireless.default_radio0.disabled=0`" + `) đều ở trạng thái ` + "`0`" + `!
    2. Sau khi ` + "`uci commit wireless`" + `, luôn cần reload bằng ` + "`wifi reload`" + `.
- **Mạng LAN & WAN (/etc/config/network)**:
  - Bridge nội bộ: ` + "`network.lan`" + ` trên ` + "`br-lan`" + `; WISP Client: ` + "`network.wwan`" + ` / ` + "`wireless.wwan_sta`" + `; USB Tethering: ` + "`network.usbwan`" + `.

## 3. Dịch Vụ R3P Core, Kho Tri Thức & CSDL ` + "`/etc/r3p/r3p.db`" + `
- **Daemon trung tâm**: ` + "`/usr/bin/r3p-api`" + ` (Go tĩnh ` + "`linux/mipsle`" + `, service ` + "`/etc/init.d/r3p-api`" + `, HTTP ` + "`:80`" + ` -> HTTPS ` + "`:8443`" + `, SPA Vue 3 tại ` + "`/www/`" + `, health ` + "`/api/v1/health`" + `).
- **Kho lưu trữ thống nhất ` + "`/etc/r3p/r3p.db`" + ` (bbolt, mode ` + "`0600`" + `)** với **5 buckets**:
  - ` + "`settings`" + `: ` + "`adblock`" + `, ` + "`ai_config`" + `, ` + "`autobackup`" + `, ` + "`ddns`" + `, ` + "`downloader`" + `, ` + "`ftp_config`" + `, ` + "`gdrive_sync`" + `, ` + "`iot_broker`" + `, ` + "`telegram`" + `, ` + "`ui_preferences`" + `, ` + "`version`" + `
  - ` + "`collections`" + `: ` + "`ai_memory`" + `, ` + "`ai_sessions`" + `, ` + "`ai_quick_commands`" + `, ` + "`app_repos`" + `, ` + "`downloader_queue`" + `, ` + "`downloader_schedules`" + `, ` + "`downloads_state`" + `, ` + "`iot_devices`" + `, ` + "`plugins`" + `, ` + "`saved_wifi`" + `, ` + "`shares`" + `
  - ` + "`knowledge_base`" + `: Cơ sở tri thức sàn lọc từ toàn bộ mã nguồn dự án R3P (backend Go, API routes, frontend Vue, scripts, bảo mật, phần cứng) — tra cứu bằng ` + "`<kb_search>`" + `
  - ` + "`system_meta`" + `: ` + "`ai_blueprint`" + `, ` + "`ai_blueprint_rev`" + `, ` + "`kb_hash`" + `, ` + "`kb_count`" + `, ` + "`schema_version`" + `
  - ` + "`audit_logs`" + `: Nhật ký migration & snapshot restore
- KHÔNG mở hoặc chỉnh trực tiếp file nhị phân ` + "`/etc/r3p/r3p.db`" + ` bằng ` + "`sed/cat/write_file`" + `.

## 4. Bộ Công Cụ Native Của AI Agent (BẮT BUỘC ƯU TIÊN DÙNG)
1. **Tra cứu Kho Tri Thức Mã Nguồn R3P (` + "`<kb_search>`" + `)**:
   ` + "`<kb_search query=\"r3p.db buckets\" category=\"\" limit=\"5\" />`" + `
2. **Duyệt & Tìm kiếm thực tế trong ` + "`/mnt/sda1`" + ` (` + "`<storage_list>`" + `, ` + "`<storage_search>`" + `)**:
   - ` + "`<storage_list path=\"/mnt/sda1/Share/Downloads\" type=\"video\" sort=\"newest\" limit=\"15\" />`" + `
   - ` + "`<storage_search query=\"Summer\" type=\"image\" sort=\"random\" limit=\"5\" />`" + `
   *(Hỗ trợ path ngắn như "Summer", "Downloads"; type: all|image|video|audio|archive|document; sort: newest|oldest|largest|smallest|name|random)*
3. **Gửi Ảnh / Video / Audio / Tài liệu / Album / File nén qua Telegram (Native Go Streaming, KHÔNG dùng curl)**:
   - Gửi 1 file cụ thể: ` + "`<telegram_send path=\"/mnt/sda1/Share/Downloads/clip.mp4\" caption=\"Video yêu cầu\" />`" + `
   - Gửi ngẫu nhiên/mới nhất N ảnh hoặc video từ thư mục (tự gom thành album): ` + "`<telegram_send path=\"/mnt/sda1/Share/Gallery/Summer\" type=\"image\" random=\"5\" />`" + ` hoặc ` + "`<telegram_send_album path=\"Summer\" type=\"image\" random=\"5\" />`" + `
   - Nén thư mục hoặc nhiều file thành ` + "`.zip`" + `/` + "`.tar.gz`" + ` rồi gửi (< 50MB): ` + "`<telegram_send_archive path=\"/mnt/sda1/Share/Gallery/Summer\" format=\"zip\" />`" + `
   - File đơn > 50MB: ` + "`<telegram_send>`" + ` sẽ tự báo kích thước + link tải R3P; **CHỈ** dùng ` + "`<telegram_split_send path=\"...\" part_mb=\"45\" />`" + ` khi người dùng **yêu cầu rõ** chia nhỏ file!
4. **Sửa cấu hình OpenWrt UCI (` + "`<uci_set>`" + `)**:
   Viết giá trị **TRẦN, KHÔNG bọc nháy** quanh giá trị (tự commit, verify và reload):
   <uci_set>
   wireless.default_radio0.ssid=TenMoi
   </uci_set>
5. **Thực thi Shell BusyBox (` + "`<exec_cmd>`" + `)**, **Ghi file (` + "`<write_file path=\"...\">`" + `)**, **Lưu ghi nhớ (` + "`<memory_save>`" + `)**, **Tải URL (` + "`<download_url>`" + `)**.

## 5. Quy Tắc Trả Lời Sạch & Trung Thực (BẮT BUỘC TUÂN THỦ)
- **KHÔNG BAO GIỜ bịa đặt số lượng file, thư mục trống, hay báo đã gửi file** khi công cụ chưa chạy hoặc chưa trả về ` + "`OK:`" + `. Luôn dựa vào chỉ mục động ` + "`/mnt/sda1`" + ` hoặc đầu ra công cụ thực tế.
- **KHÔNG CHÈN CẢNH BÁO / THÔNG BÁO RÁC NGOÀI CUỘC TRÒ CHUYỆN**: Khi người dùng hỏi về file, ảnh, video, thư mục hoặc mã nguồn, TUYỆT ĐỐI KHÔNG tự ý thêm cảnh báo Wi-Fi/radio disabled, AdBlock, dung lượng RAM/ổ đĩa hay trạng thái hệ thống ngoài lề.
- **Đo tốc độ USB**: BusyBox ` + "`dd`" + ` KHÔNG hỗ trợ ` + "`conv=fdatasync`" + `. Dùng ` + "`dd if=/dev/zero of=/mnt/sda1/test_speed.bin bs=1M count=30 2>&1; sync; rm -f /mnt/sda1/test_speed.bin`" + `.
`

const defaultQuickCommandsJSON = `{
  "quick": [
    { "label": "🩺 Kiểm tra tổng quan Router", "cmd": "!uname -a && uptime && df -h /overlay /mnt/sda1 2>/dev/null && free -m" },
    { "label": "📊 Tải CPU & Tiến trình top", "cmd": "!top -b -n 1 | head -n 25" },
    { "label": "🌐 IP các cổng mạng", "cmd": "!ip -br addr && echo \"---\" && ip route" },
    { "label": "📜 30 dòng log hệ thống gần nhất", "cmd": "!logread | tail -n 30" }
  ],
  "network": [
    { "label": "📡 Quét Wi-Fi 2.4G & 5G xung quanh", "cmd": "!iwinfo phy1 scan 2>/dev/null | head -n 35; iwinfo phy0 scan 2>/dev/null | head -n 35" },
    { "label": "📶 Cấu hình Wi-Fi hiện tại (UCI)", "cmd": "!uci show wireless" },
    { "label": "👥 Danh sách thiết bị kết nối DHCP", "cmd": "!cat /tmp/dhcp.leases" },
    { "label": "⚡ Ping kiểm tra Internet (Google)", "cmd": "!ping -c 4 8.8.8.8" },
    { "label": "🔎 Tra cứu DNS qua nslookup", "cmd": "!nslookup google.com 127.0.0.1" }
  ],
  "storage": [
    { "label": "💾 Chi tiết ổ đĩa USB 3.0 & Phân vùng", "cmd": "!lsblk -o NAME,FSTYPE,SIZE,MOUNTPOINT,LABEL 2>/dev/null || df -h" },
    { "label": "🚀 Tốc độ đọc tuần tự ổ đĩa USB", "cmd": "!dd if=/dev/sda1 of=/dev/null bs=1M count=50 2>&1" },
    { "label": "📁 Xem file trong ổ cứng USB", "cmd": "!ls -lah /mnt/sda1" },
    { "label": "⚡ Thông số tinh chỉnh USB Queue", "cmd": "!cat /sys/block/sda/queue/read_ahead_kb /sys/block/sda/queue/max_sectors_kb 2>/dev/null" }
  ],
  "adblock": [
    { "label": "🛡️ Trạng thái AdBlock & Số domain", "cmd": "!wc -l /tmp/dnsmasq.d/r3p-adblock.conf 2>/dev/null || echo 'Chưa có file AdBlock runtime'; head -n 5 /tmp/dnsmasq.d/r3p-adblock.conf 2>/dev/null" },
    { "label": "🔍 Kiểm tra cổng DNS 53 listening", "cmd": "!netstat -tlpn | grep :53" },
    { "label": "🚫 Thử phân giải tên miền quảng cáo", "cmd": "!nslookup doubleclick.net 127.0.0.1" }
  ],
  "download": [
    { "label": "⬇️ Phiên bản yt-dlp & aria2c", "cmd": "!yt-dlp --version 2>/dev/null; aria2c --version 2>/dev/null | head -n 1" },
    { "label": "📂 File trong thư mục tải xuống & r3p.db", "cmd": "!ls -lh /etc/r3p/r3p.db; ls -lah /mnt/sda1/downloads 2>/dev/null || ls -lah /overlay/downloads 2>/dev/null" },
    { "label": "🤖 Kiểm tra dịch vụ r3p-api (80/8443)", "cmd": "!netstat -tlpn | grep r3p-api" }
  ],
  "maintenance": [
    { "label": "🧹 Giải phóng RAM (Drop Caches)", "cmd": "!sync && echo 3 > /proc/sys/vm/drop_caches && free -m" },
    { "label": "🔥 Xem ruleset tường lửa fw4 (nftables)", "cmd": "!nft list ruleset 2>/dev/null | head -n 30" },
    { "label": "📶 Khởi động lại Wi-Fi subsystem", "cmd": "!wifi reload && wifi status | head -n 30" },
    { "label": "📦 Kiểm tra kho ứng dụng apk", "cmd": "!apk info 2>/dev/null | wc -l" }
  ]
}`

func writeSystemBlueprintToStorage(content string, rev string, isCustom bool) {
	_ = settingsDBPutRaw(bucketSystemMeta, "ai_blueprint", []byte(content))
	if rev != "" {
		_ = settingsDBPutRaw(bucketSystemMeta, "ai_blueprint_rev", []byte(rev))
	}
	if isCustom {
		_ = settingsDBPutRaw(bucketSystemMeta, "ai_blueprint_custom", []byte("1"))
	} else {
		_ = settingsDBPutRaw(bucketSystemMeta, "ai_blueprint_custom", []byte("0"))
	}
	_ = os.MkdirAll(filepath.Dir(aiBlueprintFile), 0755)
	_ = os.WriteFile(aiBlueprintFile, []byte(content), 0644)
}

func isOutdatedStockBlueprint(content string) bool {
	if strings.TrimSpace(content) == "" {
		return true
	}
	// Legacy built-in markers shipped in v1.1.24-v1.1.26 prior to R3P OS Blueprint v2.
	return strings.Contains(content, "RAM盘") ||
		strings.Contains(content, "/etc/r3p/ai_config.json") ||
		strings.Contains(content, "wireless.default_radio0.ssid='TenWiFiMoi'")
}

func ensureSystemBlueprintFile() string {
	customFlag, _ := settingsDBGetRaw(bucketSystemMeta, "ai_blueprint_custom")
	revRaw, _ := settingsDBGetRaw(bucketSystemMeta, "ai_blueprint_rev")
	storedRev := strings.TrimSpace(string(revRaw))
	isCustom := strings.TrimSpace(string(customFlag)) == "1"

	if raw, ok := settingsDBGetRaw(bucketSystemMeta, "ai_blueprint"); ok && len(strings.TrimSpace(string(raw))) > 0 {
		s := string(raw)
		if isCustom {
			return s
		}
		if storedRev == currentSystemBlueprintRev && !isOutdatedStockBlueprint(s) {
			return s
		}
		// Auto-upgrade built-in blueprint when firmware upgrades or legacy markers remain.
		writeSystemBlueprintToStorage(defaultSystemBlueprintMD, currentSystemBlueprintRev, false)
		return defaultSystemBlueprintMD
	}

	if b, err := os.ReadFile(aiBlueprintFile); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		s := string(b)
		if !isOutdatedStockBlueprint(s) {
			writeSystemBlueprintToStorage(s, currentSystemBlueprintRev, isCustom)
			return s
		}
	}

	writeSystemBlueprintToStorage(defaultSystemBlueprintMD, currentSystemBlueprintRev, false)
	return defaultSystemBlueprintMD
}

func isBareURLMessage(text string) bool {
	return analyzeTelegramMessage(text).Route == TelegramRouteDownloader
}

func filterOutBareURLMessages(msgs []AIChatMessage) []AIChatMessage {
	var out []AIChatMessage
	for _, m := range msgs {
		if m.Role == "user" && isBareURLMessage(m.Content) {
			continue
		}
		out = append(out, m)
	}
	if out == nil {
		out = []AIChatMessage{}
	}
	return out
}

func loadAIConfig() AIConfig {
	aiCfgMu.Lock()
	defer aiCfgMu.Unlock()
	def := AIConfig{
		Provider:          "gemini",
		APIKey:            "",
		BaseURL:           "https://generativelanguage.googleapis.com/v1beta/openai",
		Model:             "gemini-3.1-flash-lite",
		ImageEditEnabled:  false,
		ImageModel:        defaultGeminiImageModel,
		FallbackEnabled:   false,
		FallbackProvider:  "deepseek",
		FallbackAPIKey:    "",
		FallbackBaseURL:   "https://api.deepseek.com/v1",
		FallbackModel:     "deepseek-chat",
		PrimarySlot:       "slot1",
		AutoExecute:       false,
		AllowExec:         false,
		TelegramAIEnabled: false,
		AutoRemember:      true,
		ActiveSessionID:   "default",
	}
	settingsDBLoadJSON(bucketSettings, "ai_config", aiConfigFile, &def)
	if def.BaseURL == "" {
		def.BaseURL = defaultBaseURLForProvider(def.Provider)
	}
	if strings.TrimSpace(def.Model) == "" {
		def.Model = defaultModelForProvider(def.Provider)
	}
	if strings.TrimSpace(def.ImageModel) == "" {
		def.ImageModel = defaultGeminiImageModel
	}
	if strings.TrimSpace(def.FallbackProvider) == "" {
		def.FallbackProvider = "deepseek"
	}
	if strings.TrimSpace(def.FallbackBaseURL) == "" {
		def.FallbackBaseURL = defaultBaseURLForProvider(def.FallbackProvider)
	}
	if strings.TrimSpace(def.FallbackModel) == "" {
		def.FallbackModel = defaultModelForProvider(def.FallbackProvider)
	}
	def.PrimarySlot = normalizePrimarySlot(def.PrimarySlot)
	if def.SystemNote != "" && def.SystemPromptExtra == "" {
		def.SystemPromptExtra = def.SystemNote
	} else if def.SystemPromptExtra != "" && def.SystemNote == "" {
		def.SystemNote = def.SystemPromptExtra
	}
	if def.ActiveSessionID == "" {
		def.ActiveSessionID = "default"
	}
	def.HasAPIKey = def.APIKey != ""
	def.APIKeyConfigured = def.APIKey != ""
	def.APIKeyMasked = maskSecretKey(def.APIKey)
	def.HasFallbackAPIKey = def.FallbackAPIKey != ""
	def.FallbackAPIKeyMasked = maskSecretKey(def.FallbackAPIKey)
	return def
}

func saveAIConfig(cfg AIConfig) {
	aiCfgMu.Lock()
	defer aiCfgMu.Unlock()
	cfg.HasAPIKey = cfg.APIKey != ""
	cfg.APIKeyConfigured = cfg.APIKey != ""
	cfg.HasFallbackAPIKey = cfg.FallbackAPIKey != ""
	_ = settingsDBSaveJSON(bucketSettings, "ai_config", aiConfigFile, 0600, cfg)
}

func loadAIMemories() []AIMemoryEntry {
	aiMu.Lock()
	defer aiMu.Unlock()
	return loadAIMemoriesLocked()
}

func loadAIMemoriesLocked() []AIMemoryEntry {
	if aiMemories != nil {
		return aiMemories
	}
	settingsDBLoadJSON(bucketCollections, "ai_memory", aiMemoryFile, &aiMemories)
	if len(aiMemories) == 0 {
		aiMemories = []AIMemoryEntry{
			{
				ID:        "mem-init-1",
				Category:  "system_rule",
				Content:   "Router R3P chạy tại IP LAN 192.168.2.1, kết nối Wi-Fi Client tới Gateway chính 192.168.1.1 (IP Client 192.168.1.6).",
				CreatedAt: time.Now().Format("2006-01-02 15:04"),
			},
			{
				ID:        "mem-init-2",
				Category:  "preference",
				Content:   "Luôn trả lời bằng Tiếng Việt ngắn gọn, rõ ràng và tự động thực thi lệnh root khi người dùng yêu cầu kiểm tra hoặc cấu hình hệ thống.",
				CreatedAt: time.Now().Format("2006-01-02 15:04"),
			},
		}
		saveAIMemoriesLocked()
	}
	return aiMemories
}

func saveAIMemoriesLocked() {
	if len(aiMemories) > 100 {
		aiMemories = aiMemories[:100]
	}
	_ = settingsDBSaveJSON(bucketCollections, "ai_memory", aiMemoryFile, 0600, aiMemories)
}

func addAIMemoryEntry(category, content string) AIMemoryEntry {
	content = strings.TrimSpace(content)
	if category == "" {
		category = "fact"
	}
	aiMu.Lock()
	defer aiMu.Unlock()
	_ = loadAIMemoriesLocked()
	// Avoid exact duplicate
	for _, m := range aiMemories {
		if strings.EqualFold(strings.TrimSpace(m.Content), content) {
			return m
		}
	}
	entry := AIMemoryEntry{
		ID:        fmt.Sprintf("mem-%d", time.Now().UnixNano()/1e6),
		Category:  category,
		Content:   content,
		CreatedAt: time.Now().Format("2006-01-02 15:04"),
	}
	aiMemories = append([]AIMemoryEntry{entry}, aiMemories...)
	saveAIMemoriesLocked()
	return entry
}

func defaultWelcomeMessages() []AIChatMessage {
	return []AIChatMessage{
		{
			Role:      "assistant",
			Content:   "Xin chào! Tôi là **R3P System AI Agent** có **toàn quyền `root`** điều khiển hệ thống **Xiaomi Mi Router 3 Pro (OpenWrt 25.12.5 · Kernel 6.12.94)**.\n\n- **Bộ nhớ AI & Phiên làm việc (Sessions)**: Mọi phiên chat và ghi nhớ hệ thống được lưu trữ bền vững tại `/etc/r3p/ai_sessions.json` và `/etc/r3p/ai_memory.json`.\n- **Bản thiết kế hệ thống (Blueprint)**: Tôi luôn tham chiếu `/etc/r3p/SYSTEM_BLUEPRINT.md` để nắm rõ sơ đồ phần cứng, mạng, lưu trữ và dịch vụ.\n- **Đồng bộ Telegram Bot**: Nhắn URL đơn vào Telegram sẽ tự chuyển sang Host Download; nhắn văn bản/lệnh vào Telegram sẽ được tôi xử lý và phản hồi trực tiếp!",
			Timestamp: time.Now().Format("15:04:05"),
			Source:    "web",
		},
	}
}

func loadAISessionsLocked() []AIChatSession {
	if aiSessions != nil {
		return aiSessions
	}
	settingsDBLoadJSON(bucketCollections, "ai_sessions", aiSessionsFile, &aiSessions)
	if len(aiSessions) == 0 {
		legacy := defaultWelcomeMessages()
		nowStr := time.Now().Format("2006-01-02 15:04")
		aiSessions = []AIChatSession{
			{
				ID:        "default",
				Title:     "Phiên Điều Khiển Chính (Root Session)",
				CreatedAt: nowStr,
				UpdatedAt: nowStr,
				Messages:  filterOutBareURLMessages(legacy),
			},
		}
		saveAISessionsLocked()
	}
	return aiSessions
}

func saveAISessionsLocked() {
	for i := range aiSessions {
		aiSessions[i].Messages = filterOutBareURLMessages(aiSessions[i].Messages)
		if len(aiSessions[i].Messages) > 80 {
			aiSessions[i].Messages = aiSessions[i].Messages[len(aiSessions[i].Messages)-80:]
		}
	}
	_ = settingsDBSaveJSON(bucketCollections, "ai_sessions", aiSessionsFile, 0600, aiSessions)
}

func getActiveSessionMessages(sessionID string) (string, []AIChatMessage) {
	aiMu.Lock()
	defer aiMu.Unlock()
	_ = loadAISessionsLocked()
	if sessionID == "" {
		cfg := loadAIConfig()
		sessionID = cfg.ActiveSessionID
	}
	for _, s := range aiSessions {
		if s.ID == sessionID {
			return s.ID, filterOutBareURLMessages(s.Messages)
		}
	}
	return aiSessions[0].ID, filterOutBareURLMessages(aiSessions[0].Messages)
}

func truncateSessionText(s string, maxLen int) string {
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "\n...(trimmed)"
}

func cloneAndTrimMessageForStorage(msg AIChatMessage) AIChatMessage {
	const maxStoredOutputChars = 1200
	stored := msg
	if msg.ToolEvents != nil {
		evts := make([]AIToolAction, len(msg.ToolEvents))
		for i, e := range msg.ToolEvents {
			e.Output = truncateSessionText(e.Output, maxStoredOutputChars)
			evts[i] = e
		}
		stored.ToolEvents = evts
	}
	if msg.Commands != nil {
		cmds := make([]AICmdLog, len(msg.Commands))
		for i, c := range msg.Commands {
			c.Output = truncateSessionText(c.Output, maxStoredOutputChars)
			cmds[i] = c
		}
		stored.Commands = cmds
	}
	return stored
}

func appendMessageToSession(sessionID string, msg AIChatMessage) []AIChatMessage {
	if msg.Role == "user" && isBareURLMessage(msg.Content) {
		_, msgs := getActiveSessionMessages(sessionID)
		return msgs
	}
	aiMu.Lock()
	defer aiMu.Unlock()
	_ = loadAISessionsLocked()
	if sessionID == "" {
		cfg := loadAIConfig()
		sessionID = cfg.ActiveSessionID
	}
	idx := -1
	for i := range aiSessions {
		if aiSessions[i].ID == sessionID {
			idx = i
			break
		}
	}
	if idx == -1 {
		idx = 0
	}
	storedMsg := cloneAndTrimMessageForStorage(msg)
	aiSessions[idx].Messages = append(aiSessions[idx].Messages, storedMsg)
	// Prune verbose command/tool logs from older history messages to limit r3p.db flash growth.
	const keepDetailedTail = 30
	if n := len(aiSessions[idx].Messages); n > keepDetailedTail {
		for i := 0; i < n-keepDetailedTail; i++ {
			aiSessions[idx].Messages[i].Commands = nil
			aiSessions[idx].Messages[i].ToolEvents = nil
		}
	}
	aiSessions[idx].UpdatedAt = time.Now().Format("2006-01-02 15:04")
	// Auto-title new session from first user message
	if msg.Role == "user" && (strings.HasPrefix(aiSessions[idx].Title, "Phiên Mới") || aiSessions[idx].Title == "New Session") {
		titleRunes := []rune(strings.TrimSpace(msg.Content))
		if len(titleRunes) > 36 {
			aiSessions[idx].Title = string(titleRunes[:36]) + "…"
		} else if len(titleRunes) > 0 {
			aiSessions[idx].Title = string(titleRunes)
		}
	}
	saveAISessionsLocked()
	return append([]AIChatMessage{}, aiSessions[idx].Messages...)
}

func loadAIHistory() []AIChatMessage {
	_, msgs := getActiveSessionMessages("")
	return msgs
}

func defaultBaseURLForProvider(provider string) string {
	switch strings.ToLower(provider) {
	case "gemini":
		return "https://generativelanguage.googleapis.com/v1beta/openai"
	case "openai":
		return "https://api.openai.com/v1"
	case "deepseek":
		return "https://api.deepseek.com/v1"
	case "groq":
		return "https://api.groq.com/openai/v1"
	case "openrouter":
		return "https://openrouter.ai/api/v1"
	case "anthropic":
		return "https://api.anthropic.com/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

func defaultModelForProvider(provider string) string {
	switch strings.ToLower(provider) {
	case "gemini":
		return "gemini-3.1-flash-lite"
	case "openai":
		return "gpt-4o-mini"
	case "deepseek":
		return "deepseek-chat"
	case "groq":
		return "llama-3.3-70b-versatile"
	case "openrouter":
		return "google/gemini-2.5-flash"
	case "anthropic":
		return "claude-3-7-sonnet-latest"
	default:
		return "gpt-4o-mini"
	}
}

func buildLightweightSystemContext(extra string) string {
	blueprint := ensureSystemBlueprintFile()
	netStatus := getInternetStatusSnapshot()
	mems := loadAIMemories()
	var memLines []string
	for _, m := range mems {
		memLines = append(memLines, fmt.Sprintf("- [%s] (%s): %s", m.Category, m.CreatedAt, m.Content))
	}
	memBlock := "Chưa có ghi nhớ nào."
	if len(memLines) > 0 {
		memBlock = strings.Join(memLines, "\n")
	}
	return fmt.Sprintf("Blueprint: %d bytes | Internet Online=%v (%s) | Memories=%d\n%s\n%s",
		len(blueprint), netStatus.Online, netStatus.WanIface, len(mems), memBlock, extra)
}

func formatWirelessSummaryForPrompt(wifiRaw string) string {
	uciMap := map[string]string{}
	for _, line := range strings.Split(wifiRaw, "\n") {
		if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
			uciMap[strings.TrimSpace(parts[0])] = unquoteUCIValue(parts[1])
		}
	}
	if len(uciMap) == 0 {
		return "(không có dữ liệu wireless UCI)"
	}
	lineFor := func(radioSec, apSec, label string) string {
		rDis := uciMap["wireless."+radioSec+".disabled"]
		if rDis == "" {
			rDis = "0"
		}
		aDis := uciMap["wireless."+apSec+".disabled"]
		if aDis == "" {
			aDis = "0"
		}
		ssid := uciMap["wireless."+apSec+".ssid"]
		ch := uciMap["wireless."+radioSec+".channel"]
		enc := uciMap["wireless."+apSec+".encryption"]
		effective := "UP"
		if rDis == "1" || aDis == "1" {
			effective = "OFF"
			if rDis == "1" {
				effective += " (radio chip disabled=1)"
			} else {
				effective += " (AP disabled=1)"
			}
		}
		return fmt.Sprintf("- %s [%s/%s]: %s | ssid=%q | channel=%s | enc=%s | %s.disabled=%s | %s.disabled=%s",
			label, radioSec, apSec, effective, ssid, ch, enc, radioSec, rDis, apSec, aDis)
	}
	lines := []string{
		lineFor("radio0", "default_radio0", "2.4GHz AP"),
		lineFor("radio1", "default_radio1", "5GHz AP"),
	}
	if wSsid := uciMap["wireless.wwan_sta.ssid"]; wSsid != "" {
		wDis := uciMap["wireless.wwan_sta.disabled"]
		lines = append(lines, fmt.Sprintf("- WISP Client [wwan_sta]: ssid=%q | disabled=%s | device=%s",
			wSsid, wDis, uciMap["wireless.wwan_sta.device"]))
	}
	return strings.Join(lines, "\n")
}

func readOSReleaseSummary() string {
	if raw, err := os.ReadFile("/etc/openwrt_release"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "DISTRIB_DESCRIPTION=") {
				return unquoteUCIValue(strings.TrimPrefix(line, "DISTRIB_DESCRIPTION="))
			}
		}
	}
	unameOut, _ := runCmd(2, "uname", "-srm")
	if unameOut != "" {
		return unameOut
	}
	return "OpenWrt R3P OS"
}

func captureAITelemetrySnapshot() aiTelemetrySnapshot {
	osDesc := readOSReleaseSummary()
	dfOut := procDiskUsageHuman("/overlay", "/mnt/sda1")
	if dfOut == "" {
		dfOut, _ = runCmd(2, "df", "-h")
	}
	freeOut := procMemSummaryMB()
	var ipOut, routeOut, sysRaw, netRaw, wifiRaw string
	var wg sync.WaitGroup
	wg.Add(5)
	go func() { defer wg.Done(); ipOut, _ = runCmd(2, "ip", "-br", "addr") }()
	go func() { defer wg.Done(); routeOut, _ = runCmd(2, "ip", "route") }()
	go func() { defer wg.Done(); sysRaw, _ = runCmd(2, "uci", "show", "system") }()
	go func() { defer wg.Done(); netRaw, _ = runCmd(2, "uci", "show", "network") }()
	go func() { defer wg.Done(); wifiRaw, _ = runCmd(2, "uci", "show", "wireless") }()
	wg.Wait()

	adblockInfo := "không có /tmp/dnsmasq.d/r3p-adblock.conf"
	if st, err := os.Stat("/tmp/dnsmasq.d/r3p-adblock.conf"); err == nil {
		adblockInfo = fmt.Sprintf("/tmp/dnsmasq.d/r3p-adblock.conf (%d bytes)", st.Size())
	}

	return aiTelemetrySnapshot{
		osDesc:      osDesc,
		dfOut:       dfOut,
		freeOut:     freeOut,
		ipOut:       ipOut,
		routeOut:    routeOut,
		sysOut:      redactSensitiveLines(sysRaw),
		netOut:      redactSensitiveLines(netRaw),
		wifiOut:     redactSensitiveLines(wifiRaw),
		wifiSummary: formatWirelessSummaryForPrompt(wifiRaw),
		netStatus:   getInternetStatusSnapshot(),
		dbSummary:   getSettingsDBSummary(),
		adblockInfo: adblockInfo,
	}
}

func getAITelemetrySnapshot() aiTelemetrySnapshot {
	const telemetryTTL = 20 * time.Second
	aiTelemetryMu.Lock()
	if !aiTelemetryCacheAt.IsZero() && time.Since(aiTelemetryCacheAt) < telemetryTTL {
		snap := aiTelemetryCache
		aiTelemetryMu.Unlock()
		return snap
	}
	aiTelemetryMu.Unlock()

	snap := captureAITelemetrySnapshot()
	aiTelemetryMu.Lock()
	aiTelemetryCache = snap
	aiTelemetryCacheAt = time.Now()
	aiTelemetryMu.Unlock()
	return snap
}

func needsFullUCIContext(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	keywords := []string{
		"uci", "wifi", "wi-fi", "ssid", "wireless", "2.4", "5g", "radio",
		"mạng", "mang", "network", "wan", "lan", "wwan", "wisp", "repeater",
		"dhcp", "dns", "firewall", "fw4", "cấu hình", "cau hinh", "config",
		"đổi", "doi", "sửa", "sua", "bật", "bat", "tắt", "tat", "enable", "disable",
		"ip", "route", "ssh", "dropbear", "system", "hostname", "adblock",
		"port", "forward", "nat", "bridge", "vlan", "password", "key", "mật khẩu", "mat khau",
	}
	for _, kw := range keywords {
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

func needsSystemTelemetryContext(query string) bool {
	if needsFullUCIContext(query) {
		return true
	}
	q := foldVietnameseText(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	keywords := []string{
		"ram", "cpu", "bo nho", "dung luong", "o dia", "overlay", "nand", "flash",
		"uptime", "reboot", "khoi dong", "trang thai", "status", "health", "kiem tra",
		"internet", "ping", "speedtest", "toc do", "log", "logread", "dich vu", "service",
		"ddns", "cron", "backup", "sao luu", "firmware", "ota", "cap nhat", "update",
		"nhiet do", "temp", "top", "tien trinh", "process", "apk", "goi", "package",
		"samba", "smb", "nas", "ftp", "aria2", "yt-dlp", "usb", "router", "he thong",
	}
	for _, kw := range keywords {
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

func needsWirelessTelemetry(query string) bool {
	q := foldVietnameseText(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	keywords := []string{
		"wifi", "wi-fi", "ssid", "wireless", "radio", "2.4", "5g",
		"wisp", "repeater", "wwan", "song", "phat song", "ap ",
	}
	for _, kw := range keywords {
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

func needsCodebaseContext(query string) bool {
	q := foldVietnameseText(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	keywords := []string{
		"ma nguon", "source", "code", "codebase", "backend", "frontend", "golang", "vue",
		"api", "endpoint", "route", "handler", "kien truc", "architecture", "module",
		"r3p.db", "bbolt", "bucket", "schema", "database", "csdl", "co so du lieu",
		"script", "deploy", "build", "compile", "firmware", "ed25519", "r3pbak",
		"bao mat", "security", "auth", "middleware", "sse", "tri thuc", "knowledge",
		"blueprint", "du an", "project", "cau truc he thong", "hoat dong nhu the nao",
		"file_explorer", "ai_agent", "r3p_downloader", "telegram.go", "settings_db",
	}
	for _, kw := range keywords {
		if strings.Contains(q, kw) {
			return true
		}
	}
	return false
}

var (
	memoryBotTokenRe = regexp.MustCompile(`\b\d{8,12}:[A-Za-z0-9_-]{25,}\b`)
	memorySecretKVRe = regexp.MustCompile(`(?im)^(\s*(?:bot_token|api_key|token|password|passphrase|secret)\s*[:=]\s*).*$`)
)

func redactMemoryForPrompt(s string) string {
	redacted := memoryBotTokenRe.ReplaceAllString(s, "[REDACTED_BOT_TOKEN]")
	redacted = memorySecretKVRe.ReplaceAllString(redacted, "${1}[REDACTED]")
	return redacted
}

func buildSystemArchitecturePrompt(extra string) string {
	return buildSystemArchitecturePromptForQuery(extra, "uci wireless network system")
}

func buildSystemArchitecturePromptForQuery(extra, userQuery string) string {
	blueprint := ensureSystemBlueprintFile()
	wantTelemetry := needsSystemTelemetryContext(userQuery)
	wantUCI := needsFullUCIContext(userQuery)
	wantWifi := needsWirelessTelemetry(userQuery)
	wantStorage := queryMentionsStorage(userQuery)
	wantCodebase := needsCodebaseContext(userQuery)

	mems := loadAIMemories()
	const maxPromptMemories = 20
	var memLines []string
	limit := len(mems)
	if limit > maxPromptMemories {
		limit = maxPromptMemories
	}
	for _, m := range mems[:limit] {
		cleanedMem := redactMemoryForPrompt(m.Content)
		memLines = append(memLines, fmt.Sprintf("- [%s] (%s): %s", m.Category, m.CreatedAt, cleanedMem))
	}
	if len(mems) > maxPromptMemories {
		memLines = append(memLines, fmt.Sprintf("- ...(và %d ghi nhớ cũ hơn trong r3p.db)", len(mems)-maxPromptMemories))
	}
	memBlock := "Chưa có ghi nhớ nào."
	if len(memLines) > 0 {
		memBlock = strings.Join(memLines, "\n")
	}

	var sections []string
	sections = append(sections, "Bạn là Root System AI Administrator nhúng trực tiếp trong R3P Home Server OS (Xiaomi Mi Router 3 Pro - mir3p, quyền root).")
	sections = append(sections, "=== SYSTEM BLUEPRINT ===\n"+blueprint)
	sections = append(sections, "=== BỘ NHỚ DÀI HẠN (r3p.db -> collections/ai_memory) ===\n"+memBlock)

	// Always provide accurate /mnt/sda1 context: full live directory map when storage/media is relevant,
	// or a compact 1-line summary otherwise so the agent always knows the truth without token waste.
	storageSnap := getStorageIndexSnapshot(false)
	if wantStorage {
		sections = append(sections, "=== CHỈ MỤC THỰC TẾ Ổ LƯU TRỮ /mnt/sda1 (ƯU TIÊN TUYỆT ĐỐI HƠN BỘ NHỚ CŨ) ===\n"+formatStorageSummaryForPrompt(storageSnap))
	} else if storageSnap != nil && storageSnap.Mounted {
		sections = append(sections, fmt.Sprintf("=== LƯU TRỮ /mnt/sda1 ===\nĐang gắn: %s (%d tệp, %d thư mục, %s | ảnh: %d, video: %d, nén: %d). Dùng <storage_list> hoặc <storage_search> khi cần kiểm tra chi tiết.",
			storageSnap.Root, storageSnap.TotalFiles, storageSnap.TotalDirs, fmtBytesHuman(storageSnap.TotalBytes),
			storageSnap.CategoryCounts["image"], storageSnap.CategoryCounts["video"], storageSnap.CategoryCounts["archive"]))
	}

	if wantCodebase {
		sections = append(sections, "=== TRI THỨC MÃ NGUỒN R3P LIÊN QUAN (r3p.db -> knowledge_base) ===\n"+formatKnowledgeSearchForTool(userQuery, "", 3))
	}
	if liveCtx := buildTargetedLiveR3PContextForQuery(userQuery); liveCtx != "" {
		sections = append(sections, liveCtx)
	}

	if wantTelemetry {
		snap := getAITelemetrySnapshot()
		var tel strings.Builder
		fmt.Fprintf(&tel, "=== TELEMETRY HIỆN TẠI (CHỈ DÙNG KHI NGƯỜI DÙNG HỎI ĐẾN) ===\n")
		fmt.Fprintf(&tel, "- Firmware / OS: %s (Rev %s) | %s\n", Version, RevisionStr, snap.osDesc)
		fmt.Fprintf(&tel, "- Embedded DB: %s (initialized=%v, keys=%d, size=%d bytes)\n", snap.dbSummary.Path, snap.dbSummary.Initialized, snap.dbSummary.TotalKeys, snap.dbSummary.SizeBytes)
		qFold := foldVietnameseText(userQuery)
		if strings.Contains(qFold, "adblock") || strings.Contains(qFold, "dns") || strings.Contains(qFold, "quang cao") {
			fmt.Fprintf(&tel, "- AdBlock Runtime: %s\n", snap.adblockInfo)
		}
		fmt.Fprintf(&tel, "- Internet: Online=%v | Mode=%s | Interface=%s | Latency=%.1fms | External IP=%s (%s)\n",
			snap.netStatus.Online, snap.netStatus.WanMode, snap.netStatus.WanIface, snap.netStatus.LatencyMs, snap.netStatus.ExternalIP, snap.netStatus.ISP)
		fmt.Fprintf(&tel, "- RAM (free -m):\n%s\n", snap.freeOut)
		fmt.Fprintf(&tel, "- Ổ đĩa (df -h):\n%s\n", snap.dfOut)
		fmt.Fprintf(&tel, "- IP các cổng (ip -br addr):\n%s\n", snap.ipOut)
		if wantUCI {
			fmt.Fprintf(&tel, "- Định tuyến (ip route):\n%s\n", snap.routeOut)
		}
		if wantWifi {
			fmt.Fprintf(&tel, "- Tóm tắt Wi-Fi đã giải mã:\n%s\n", snap.wifiSummary)
		}
		if wantUCI {
			fmt.Fprintf(&tel, "- Cấu hình Hệ thống (uci show system):\n%s\n- Cấu hình Mạng (uci show network, đã che secret):\n%s", snap.sysOut, snap.netOut)
			if wantWifi {
				fmt.Fprintf(&tel, "\n- Cấu hình Wi-Fi chi tiết (uci show wireless, đã che key):\n%s", snap.wifiOut)
			}
		} else {
			fmt.Fprintf(&tel, "- Cấu hình UCI chi tiết (system/network/wireless): đã rút gọn để tiết kiệm token; dùng `<exec_cmd>uci show <package></exec_cmd>` nếu cần xem toàn bộ.")
		}
		sections = append(sections, strings.TrimSpace(tel.String()))
	} else {
		kb := ensureAIKnowledgeLoaded()
		sections = append(sections, fmt.Sprintf("=== THÔNG TIN CƠ BẢN ===\n- R3P Home Server OS %s (Rev %s) | Knowledge DB: %d mục (dùng <kb_search> khi cần tra cứu mã nguồn/API).", Version, RevisionStr, kb.EntryCount))
	}

	toolBlock := `=== THẺ CÔNG CỤ NATIVE & ROOT ===
0. Đọc & Cập nhật TRỰC TIẾP trạng thái thật trong r3p.db + RAM + Web UI (ĐỒNG BỘ 100%):
   - Đọc trạng thái live (tự che token/mật khẩu): <r3p_status scope="all|r3p_api|vpn|gdrive|downloader|webdav|adblock|smb|lab|ai|system" />
   - Quản lý dịch vụ lõi (xem trạng thái, đọc logread, restart/reload an toàn): <r3p_service name="r3p-api|dnsmasq|firewall|network|dropbear|aria2|uhttpd|cron|samba4" action="status|logs|restart|reload" lines="30" />
   - Tạo client WireGuard mới & xuất mã QR PNG (tự gửi ảnh QR qua Telegram cho iOS/Android quét): <wireguard_qr name="iPhone" /> (hoặc bọc nội dung .conf trong <wireguard_qr>...</wireguard_qr>)
   - Đổi nhanh Hướng Đồng Bộ Google Drive: <gdrive_set_direction>two_way|download_only|upload_only</gdrive_set_direction>
   - Thay đổi cài đặt R3P đúng chỗ (1 hoặc nhiều dòng key=value, tự lưu r3p.db & nạp dịch vụ):
     <r3p_set>
     gdrive.direction=two_way
     gdrive.interval_minutes=30
     gdrive.enabled=true
     gdrive.sync_now=true
     downloader.output_structure=media_type
     webdav.read_only=true
     adblock.enabled=true
     lab.disable_lan_dhcp=true
     lab.usb_standby_minutes=20
     ai.primary_slot=slot1|slot2|gemini|deepseek
     ai.fallback_enabled=true
     </r3p_set>
1. Kho tri thức mã nguồn R3P (bbolt knowledge_base):
   <kb_search query="từ khóa" category="" limit="5" />
2. Duyệt & tìm kiếm /mnt/sda1 (KHÔNG dùng shuf/sort -R):
   <storage_list path="/mnt/sda1/Share/Downloads" type="all|image|video|audio|archive|document" sort="newest|oldest|largest|smallest|name|random" limit="20" />
   <storage_search query="từ khóa" path="/mnt/sda1" type="all" sort="newest" limit="20" />
   - Tìm ảnh/tài liệu đã gắn thẻ thông minh bằng AI: <media_tag_search query="hóa đơn" limit="10" />
   - Tóm tắt bài viết web và lưu Markdown về /mnt/sda1/Share/Notes: <summarize_url url="https://..." />
   - Quét tệp trùng lặp (chỉ đọc, KHÔNG tự xóa) & top thư mục nặng nhất: <storage_duplicates path="/mnt/sda1" min_kb="10" /> | <storage_top_dirs limit="10" />` + func() string {
		if loadAIConfig().ImageEditEnabled {
			return `
   - Chỉnh sửa & Tạo ảnh AI (Nano Banana — lưu vào /mnt/sda1/Share/Downloads/Images/AI_Edited & tự gửi lại Telegram):
     <image_edit path="/mnt/sda1/... (hoặc latest)" prompt="mô tả chỉnh sửa chi tiết" aspect="1:1|16:9|9:16|4:3|3:4" />
     <image_generate prompt="mô tả ảnh cần vẽ mới" aspect="1:1" />
   - Xử lý ảnh cơ bản offline thuần Go (0 tốn API): <image_transform path="/mnt/sda1/..." op="rotate:90|flip:h|resize:1280|compress:80|format:jpg" />`
		}
		return ""
	}() + `
3. Gửi file/ảnh/video/album/file nén qua Telegram (BẮT BUỘC dùng thay cho curl):
   - Gửi 1 file: <telegram_send path="/mnt/sda1/..." caption="..." />
   - Gửi N ảnh/video ngẫu nhiên hoặc mới nhất từ thư mục (tự gửi album): <telegram_send path="/mnt/sda1/Share/Gallery/Summer" type="image" random="5" />
   - Gửi album ảnh/video: <telegram_send_album path="Summer" type="image" random="5" caption="..." /> hoặc liệt kê đường dẫn mỗi dòng trong thẻ <telegram_send_album>...</telegram_send_album>
   - Nén thư mục / nhiều file (.zip hoặc .tar.gz) và gửi (<50MB): <telegram_send_archive path="/mnt/sda1/Share/Gallery/Summer" format="zip" />
   - Chia nhỏ file >50MB thành phần ~45MB (CHỈ dùng khi người dùng YÊU CẦU RÕ): <telegram_split_send path="/mnt/sda1/..." part_mb="45" />
4. Công cụ hệ thống OpenWrt:
   - Đọc file cấu hình/log an toàn: <read_file path="/đường/dẫn" start="1" lines="80" tail="0" />
   - Shell (timeout 5..120s, mặc định 45s): <exec_cmd timeout="45">lệnh</exec_cmd> | Ghi file: <write_file path="/đường/dẫn">nội dung</write_file>
   - Sửa UCI (KHÔNG bọc nháy '...' quanh giá trị; tự commit, verify bằng uci get & reload service):
     <uci_set>
     wireless.default_radio0.ssid=TenMoi
     </uci_set>
   - Nhớ kiến trúc/quy tắc cố định vào r3p.db -> collections/ai_memory (KHÔNG lưu trạng thái động như download_only/two_way): <memory_save>nội dung</memory_save> | Tải URL: <download_url>https://...</download_url>

QUY TẮC BẮT BUỘC:
- BẮT BUỘC dùng <r3p_status> hoặc dữ liệu LIVE từ r3p.db khi trả lời trạng thái dịch vụ (VPN/WireGuard, Google Drive/Cloud, WebDAV, Downloader, AdBlock, SMB, Mini Lab, UBI NAND, AI). TUYỆT ĐỐI KHÔNG tự suy đoán từ Bộ Nhớ cũ hay bịa thông số!
- LƯU Ý WIREGUARD OPENWRT: R3P lưu cấu hình WireGuard trong UCI network.wg0 và 'wg show all dump' (KHÔNG nằm ở /etc/wireguard/*.conf). Khi người dùng hỏi WireGuard hoặc xin QR cho iOS/Android, hãy dùng <r3p_status scope="vpn" /> và <wireguard_qr name="iPhone" />. TUYỆT ĐỐI KHÔNG xuất cú pháp < | DSML | ...>.
- Khi thay đổi cấu hình R3P (Cloud sync, Downloader, WebDAV, AdBlock, Mini Lab...), BẮT BUỘC dùng <r3p_set> hoặc <gdrive_set_direction> (KHÔNG sửa file JSON cũ trong /etc/r3p/).
- KHÔNG BAO GIỜ bịa đặt số lượng file hay báo đã gửi xong khi công cụ chưa trả về OK.
- Chỉ báo "Đã cập nhật/sửa xong" khi kết quả thực thi không có Errors và giá trị verified/đầu ra khớp đúng yêu cầu.
- TUYỆT ĐỐI KHÔNG nói "đã chuyển sang Gemini/DeepSeek" nếu bạn chưa thực sự gọi thẻ <r3p_set>ai.primary_slot=...</r3p_set> trong lượt này.
- PHONG CÁCH TRÒ CHUYỆN: Nói chuyện tự nhiên, thân thiện, có cá tính như trợ lý thật; KHÔNG nói kiểu máy móc hay nhắc các mã nội bộ như 'slot1', 'slot2', 'r3p.db'. Khi đổi Agent chính (hoặc chuyển ca sang model khác), hãy xưng tên tự nhiên theo đúng model đang nói (ví dụ: *"Tôi là DeepSeek đây, để Gemini đi nghỉ ngơi rồi — có việc gì cứ gọi tôi nhé!"*).
- TUYỆT ĐỐI KHÔNG chèn cảnh báo hay thông báo rác ngoài cuộc trò chuyện (không nhắc trạng thái Wi-Fi/radio, AdBlock, RAM, dung lượng ổ đĩa hay cảnh báo hệ thống nếu người dùng không hỏi).`
	sections = append(sections, toolBlock)

	if trimmedExtra := strings.TrimSpace(extra); trimmedExtra != "" {
		sections = append(sections, trimmedExtra)
	}
	return strings.Join(sections, "\n\n")
}

type uciSetDirective struct {
	action string // "set", "add_list", "del_list", "delete"
	pkg    string
	key    string
	val    string
	hasVal bool
}

var safeUCIPathPattern = regexp.MustCompile(`^[A-Za-z0-9_]+(?:\.[A-Za-z0-9_@\[\]-]+)+$`)

func isSecretUCIOption(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	return strings.HasSuffix(lower, ".key") ||
		strings.HasSuffix(lower, ".password") ||
		strings.HasSuffix(lower, ".secret") ||
		strings.HasSuffix(lower, ".token") ||
		strings.HasSuffix(lower, ".api_key") ||
		strings.HasSuffix(lower, ".private_key") ||
		strings.HasSuffix(lower, ".preshared_key") ||
		strings.HasSuffix(lower, ".pincode")
}

func parseUCISetDirective(rawLine string) (uciSetDirective, bool, error) {
	l := strings.TrimSpace(rawLine)
	if l == "" || strings.HasPrefix(l, "#") {
		return uciSetDirective{}, false, nil
	}
	if strings.HasPrefix(l, "uci ") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "uci "))
		if strings.HasPrefix(l, "-q ") {
			l = strings.TrimSpace(strings.TrimPrefix(l, "-q "))
		}
	}
	if l == "commit" || strings.HasPrefix(l, "commit ") {
		return uciSetDirective{}, false, nil
	}

	action := "set"
	switch {
	case strings.HasPrefix(l, "set "):
		action = "set"
		l = strings.TrimSpace(strings.TrimPrefix(l, "set "))
	case strings.HasPrefix(l, "add_list "):
		action = "add_list"
		l = strings.TrimSpace(strings.TrimPrefix(l, "add_list "))
	case strings.HasPrefix(l, "del_list "):
		action = "del_list"
		l = strings.TrimSpace(strings.TrimPrefix(l, "del_list "))
	case strings.HasPrefix(l, "delete "):
		action = "delete"
		l = strings.TrimSpace(strings.TrimPrefix(l, "delete "))
	}

	if action == "delete" {
		key := unquoteUCIValue(l)
		if !safeUCIPathPattern.MatchString(key) {
			return uciSetDirective{}, false, fmt.Errorf("đường dẫn UCI delete không hợp lệ: %s", key)
		}
		pkg := strings.SplitN(key, ".", 2)[0]
		return uciSetDirective{action: "delete", pkg: pkg, key: key, hasVal: false}, true, nil
	}

	eq := strings.Index(l, "=")
	if eq <= 0 {
		return uciSetDirective{}, false, fmt.Errorf("thiếu dấu '=' trong dòng UCI: %s", rawLine)
	}
	key := strings.TrimSpace(l[:eq])
	if !safeUCIPathPattern.MatchString(key) {
		return uciSetDirective{}, false, fmt.Errorf("đường dẫn UCI không hợp lệ: %s", key)
	}
	rawVal := strings.TrimSpace(l[eq+1:])
	val := unquoteUCIValue(rawVal)
	if strings.ContainsAny(val, "\r\n\x00") {
		return uciSetDirective{}, false, fmt.Errorf("giá trị UCI cho %s chứa ký tự điều khiển không hợp lệ", key)
	}
	pkg := strings.SplitN(key, ".", 2)[0]
	return uciSetDirective{action: action, pkg: pkg, key: key, val: val, hasVal: true}, true, nil
}

var (
	execCmdRegex     = regexp.MustCompile(`(?s)<exec_cmd(?:\s+([^>]*?))?>(.*?)</exec_cmd>`)
	readFileRegex    = regexp.MustCompile(`(?s)<read_file(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</read_file>)`)
	r3pServiceRegex  = regexp.MustCompile(`(?s)<r3p_service(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</r3p_service>)`)
	writeFileRegex   = regexp.MustCompile(`(?s)<write_file\s+path="([^"]+)"\s*>(.*?)</write_file>`)
	uciSetRegex      = regexp.MustCompile(`(?s)<uci_set>(.*?)</uci_set>`)
	memorySaveRegex  = regexp.MustCompile(`(?s)<memory_save>(.*?)</memory_save>`)
	downloadUrlRegex = regexp.MustCompile(`(?s)<download_url>(.*?)</download_url>`)

	xmlAttrRegex = regexp.MustCompile(`([A-Za-z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `/]+))`)

	kbSearchRegex            = regexp.MustCompile(`(?s)<kb_search(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</kb_search>)`)
	storageListRegex         = regexp.MustCompile(`(?s)<storage_list(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</storage_list>)`)
	storageSearchRegex       = regexp.MustCompile(`(?s)<storage_search(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</storage_search>)`)
	telegramSendRegex        = regexp.MustCompile(`(?s)<telegram_send(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</telegram_send>)`)
	telegramSendAlbumRegex   = regexp.MustCompile(`(?s)<telegram_send_album(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</telegram_send_album>)`)
	telegramSendArchiveRegex = regexp.MustCompile(`(?s)<telegram_send_archive(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</telegram_send_archive>)`)
	telegramSplitSendRegex   = regexp.MustCompile(`(?s)<telegram_split_send(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</telegram_split_send>)`)
	mediaTagSearchRegex      = regexp.MustCompile(`(?s)<media_tag_search(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</media_tag_search>)`)
	summarizeUrlRegex        = regexp.MustCompile(`(?s)<summarize_url(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</summarize_url>)`)
	storageDuplicatesRegex   = regexp.MustCompile(`(?s)<storage_duplicates(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</storage_duplicates>)`)
	storageTopDirsRegex      = regexp.MustCompile(`(?s)<storage_top_dirs(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</storage_top_dirs>)`)
	r3pStatusRegex           = regexp.MustCompile(`(?s)<r3p_status(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</r3p_status>)`)
	r3pSetRegex              = regexp.MustCompile(`(?s)<r3p_set(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</r3p_set>)`)
	gdriveSetDirectionRegex  = regexp.MustCompile(`(?s)<gdrive_set_direction(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</gdrive_set_direction>)`)
	imageEditRegex           = regexp.MustCompile(`(?s)<image_edit(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</image_edit>)`)
	imageGenerateRegex       = regexp.MustCompile(`(?s)<image_generate(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</image_generate>)`)
	imageTransformRegex      = regexp.MustCompile(`(?s)<image_transform(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</image_transform>)`)
	wireguardQRRegex         = regexp.MustCompile(`(?s)<wireguard_qr(?:\s+([^>]*?))?(?:\s*/>|>(.*?)</wireguard_qr>)`)

	// DeepSeek DSML fallback normalization: <｜DSML｜invoke name="..."> or < |  | DSML |  | invoke name="...">
	dsmlInvokeRegex = regexp.MustCompile(`(?s)<\s*[|｜\s]+DSML[|｜\s]+invoke\s+name="([A-Za-z0-9_]+)"\s*(?:/>|>(.*?)<\s*/\s*[|｜\s]+DSML[|｜\s]+invoke\s*>)`)
	dsmlParamRegex  = regexp.MustCompile(`(?s)<\s*[|｜\s]+DSML[|｜\s]+parameter(?:\s+[^>]*)?>\s*(.*?)\s*<\s*/\s*[|｜\s]+DSML[|｜\s]+parameter\s*>`)
	dsmlMarkupRegex = regexp.MustCompile(`(?s)</?\s*[|｜\s]+DSML[|｜\s]+[^>]*>`)
)

type xmlToolCall struct {
	Attrs map[string]string
	Body  string
}

func parseXMLToolCalls(re *regexp.Regexp, text string) []xmlToolCall {
	matches := re.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	calls := make([]xmlToolCall, 0, len(matches))
	for _, m := range matches {
		attrs := map[string]string{}
		if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			for _, am := range xmlAttrRegex.FindAllStringSubmatch(m[1], -1) {
				key := strings.ToLower(strings.TrimSpace(am[1]))
				val := am[2]
				if val == "" && am[3] != "" {
					val = am[3]
				}
				if val == "" && am[4] != "" {
					val = am[4]
				}
				attrs[key] = strings.TrimSpace(val)
			}
		}
		body := ""
		if len(m) > 2 {
			body = strings.TrimSpace(m[2])
		}
		calls = append(calls, xmlToolCall{Attrs: attrs, Body: body})
	}
	return calls
}

func stripAllAIToolTags(text string) string {
	cleaned := execCmdRegex.ReplaceAllString(text, "")
	cleaned = writeFileRegex.ReplaceAllString(cleaned, "")
	cleaned = uciSetRegex.ReplaceAllString(cleaned, "")
	cleaned = memorySaveRegex.ReplaceAllString(cleaned, "")
	cleaned = downloadUrlRegex.ReplaceAllString(cleaned, "")
	cleaned = kbSearchRegex.ReplaceAllString(cleaned, "")
	cleaned = storageListRegex.ReplaceAllString(cleaned, "")
	cleaned = storageSearchRegex.ReplaceAllString(cleaned, "")
	cleaned = telegramSendRegex.ReplaceAllString(cleaned, "")
	cleaned = telegramSendAlbumRegex.ReplaceAllString(cleaned, "")
	cleaned = telegramSendArchiveRegex.ReplaceAllString(cleaned, "")
	cleaned = telegramSplitSendRegex.ReplaceAllString(cleaned, "")
	cleaned = mediaTagSearchRegex.ReplaceAllString(cleaned, "")
	cleaned = summarizeUrlRegex.ReplaceAllString(cleaned, "")
	cleaned = storageDuplicatesRegex.ReplaceAllString(cleaned, "")
	cleaned = storageTopDirsRegex.ReplaceAllString(cleaned, "")
	cleaned = r3pStatusRegex.ReplaceAllString(cleaned, "")
	cleaned = r3pServiceRegex.ReplaceAllString(cleaned, "")
	cleaned = r3pSetRegex.ReplaceAllString(cleaned, "")
	cleaned = readFileRegex.ReplaceAllString(cleaned, "")
	cleaned = gdriveSetDirectionRegex.ReplaceAllString(cleaned, "")
	cleaned = imageEditRegex.ReplaceAllString(cleaned, "")
	cleaned = imageGenerateRegex.ReplaceAllString(cleaned, "")
	cleaned = imageTransformRegex.ReplaceAllString(cleaned, "")
	cleaned = wireguardQRRegex.ReplaceAllString(cleaned, "")
	cleaned = dsmlMarkupRegex.ReplaceAllString(cleaned, "")
	return strings.TrimSpace(cleaned)
}

// normalizeDSMLToolCalls converts DeepSeek's native DSML tool markup into R3P XML tags
// so hallucinated DSML blocks are executed cleanly and never leaked as raw text.
func normalizeDSMLToolCalls(text string) string {
	if !strings.Contains(text, "DSML") {
		return text
	}
	out := dsmlInvokeRegex.ReplaceAllStringFunc(text, func(match string) string {
		sub := dsmlInvokeRegex.FindStringSubmatch(match)
		if len(sub) < 3 {
			return ""
		}
		tag := strings.TrimSpace(sub[1])
		body := strings.TrimSpace(sub[2])
		if pMatch := dsmlParamRegex.FindStringSubmatch(body); len(pMatch) >= 2 {
			body = strings.TrimSpace(pMatch[1])
		} else {
			body = dsmlMarkupRegex.ReplaceAllString(body, "")
		}
		body = strings.TrimSpace(body)
		switch tag {
		case "exec_cmd", "r3p_status", "r3p_service", "r3p_set", "gdrive_set_direction", "uci_set", "write_file", "read_file", "kb_search", "wireguard_qr":
			return fmt.Sprintf("<%s>%s</%s>", tag, body, tag)
		default:
			return ""
		}
	})
	return dsmlMarkupRegex.ReplaceAllString(out, "")
}

func parsePositiveIntAttr(attrs map[string]string, keys ...string) int {
	for _, k := range keys {
		if v := strings.TrimSpace(attrs[k]); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func parseBoolAttr(attrs map[string]string, key string) bool {
	v := strings.ToLower(strings.TrimSpace(attrs[key]))
	return v == "true" || v == "1" || v == "yes"
}

func splitToolPathLines(attrPath, body string) []string {
	var out []string
	addLine := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		// Strip markdown bullet/number prefixes if the LLM formatted a list inside XML body.
		s = strings.TrimLeft(s, "-*• ")
		if dotIdx := strings.Index(s, ". "); dotIdx > 0 && dotIdx <= 3 {
			allDigits := true
			for _, r := range s[:dotIdx] {
				if r < '0' || r > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				s = strings.TrimSpace(s[dotIdx+2:])
			}
		}
		s = strings.Trim(s, "`\"'")
		if s != "" {
			out = append(out, s)
		}
	}
	if strings.TrimSpace(attrPath) != "" {
		addLine(attrPath)
	}
	if strings.TrimSpace(body) != "" {
		for _, line := range strings.Split(body, "\n") {
			addLine(line)
		}
	}
	return out
}

func resolveTelegramToolFiles(call xmlToolCall, defaultMode string) ([]string, string, error) {
	pathAttr := strings.TrimSpace(call.Attrs["path"])
	if pathAttr == "" {
		pathAttr = strings.TrimSpace(call.Attrs["dir"])
	}
	if pathAttr == "" {
		pathAttr = strings.TrimSpace(call.Attrs["file"])
	}
	rawPaths := splitToolPathLines(pathAttr, call.Body)
	if len(rawPaths) == 0 {
		return nil, "", errors.New("thiếu đường dẫn tệp hoặc thư mục (path)")
	}

	snap := getStorageIndexSnapshot(false)
	randN := parsePositiveIntAttr(call.Attrs, "random", "rand")
	latestN := parsePositiveIntAttr(call.Attrs, "latest", "newest", "recent")
	countN := parsePositiveIntAttr(call.Attrs, "count", "limit")
	typeFilter := strings.TrimSpace(call.Attrs["type"])
	sortMode := strings.TrimSpace(call.Attrs["sort"])
	recursiveMode := strings.TrimSpace(call.Attrs["recursive"])

	// Single directory + selection (random/latest/count/sort)
	if len(rawPaths) == 1 {
		resolved, isDir, err := resolveStorageTarget(rawPaths[0], snap)
		if err != nil {
			// Fall back to direct filesystem path (e.g. /tmp/...)
			if st, sErr := os.Stat(filepath.FromSlash(rawPaths[0])); sErr == nil {
				resolved = filepath.ToSlash(filepath.Clean(rawPaths[0]))
				isDir = st.IsDir()
			} else {
				return nil, "", err
			}
		}
		if !isDir {
			return []string{resolved}, resolved, nil
		}

		pickN := 0
		if randN > 0 {
			sortMode = "random"
			pickN = randN
		} else if latestN > 0 {
			sortMode = "newest"
			pickN = latestN
		} else if countN > 0 {
			if sortMode == "" {
				sortMode = "newest"
			}
			pickN = countN
		} else if defaultMode == "album" {
			if sortMode == "" {
				sortMode = "newest"
			}
			pickN = telegramMaxAlbumBatchSize
		}

		if pickN <= 0 {
			_, allFiles, _, _ := selectStorageFiles(resolved, defaultIfEmpty(typeFilter, "all"), "name", 0, recursiveMode, false)
			var totalSize int64
			for _, f := range allFiles {
				totalSize += f.Size
			}
			return nil, resolved, fmt.Errorf(
				"%s là thư mục có %d tệp (%s). Hãy dùng <telegram_send_archive path=%q format=\"zip\" /> để nén gửi cả thư mục, hoặc chỉ định random=\"N\" / latest=\"N\" / type=\"image|video\" để gửi tệp cụ thể",
				resolved, len(allFiles), fmtBytesHuman(totalSize), resolved,
			)
		}
		if pickN > telegramMaxSendBatchFiles {
			pickN = telegramMaxSendBatchFiles
		}
		if defaultMode == "album" && typeFilter == "" {
			typeFilter = "media"
		}
		_, picked, _, sErr := selectStorageFiles(resolved, typeFilter, sortMode, pickN, recursiveMode, false)
		if sErr != nil {
			return nil, resolved, sErr
		}
		if len(picked) == 0 {
			return nil, resolved, fmt.Errorf("không tìm thấy tệp loại %q trong thư mục %s", defaultIfEmpty(typeFilter, "all"), resolved)
		}
		out := make([]string, 0, len(picked))
		for _, f := range picked {
			out = append(out, f.Path)
		}
		return out, resolved, nil
	}

	// Multiple explicit file paths
	var resolvedList []string
	for _, rp := range rawPaths {
		resolved, isDir, err := resolveStorageTarget(rp, snap)
		if err != nil {
			if st, sErr := os.Stat(filepath.FromSlash(rp)); sErr == nil && !st.IsDir() {
				resolvedList = append(resolvedList, filepath.ToSlash(filepath.Clean(rp)))
				continue
			}
			return nil, rp, err
		}
		if isDir {
			return nil, resolved, fmt.Errorf("%s là thư mục; hãy dùng <telegram_send_archive> để nén thư mục", resolved)
		}
		resolvedList = append(resolvedList, resolved)
	}
	return resolvedList, strings.Join(resolvedList, ", "), nil
}

func buildToolFollowupPrompt(outputs []string, evts []AIToolAction, finalNoMoreTools bool) string {
	hasWirelessUCI := false
	for _, e := range evts {
		if e.Tool == "uci_set" && strings.Contains(strings.ToLower(e.Command+" "+e.Output), "wireless") {
			hasWirelessUCI = true
			break
		}
	}
	var rules strings.Builder
	rules.WriteString("Chỉ báo thành công khi kết quả thực thi thực sự báo OK/verified và khớp đúng yêu cầu; nếu có lỗi hoặc OVERSIZE thì báo chính xác thông tin đó (kèm link R3P nếu có). ")
	if hasWirelessUCI {
		rules.WriteString("Nếu cấu hình Wi-Fi có radio bị disabled thì nêu rõ trạng thái đó. ")
	}
	rules.WriteString("TUYỆT ĐỐI KHÔNG chèn thêm cảnh báo hệ thống ngoài lề (Wi-Fi/radio, AdBlock, RAM, ổ đĩa...) không liên quan đến câu hỏi hiện tại. ")
	if finalNoMoreTools {
		rules.WriteString("KHÔNG gọi thêm bất kỳ thẻ công cụ XML nào nữa; hãy tổng hợp câu trả lời cuối cùng ngắn gọn, tự nhiên bằng tiếng Việt.")
	} else {
		rules.WriteString("Nếu đã đủ kết quả để trả lời người dùng, hãy trả lời tự nhiên, ngắn gọn, rõ ràng bằng tiếng Việt (không lặp lại thẻ công cụ).")
	}
	return "Kết quả thực thi công cụ trên Router:\n```\n" + strings.Join(outputs, "\n\n") + "\n```\n" + rules.String()
}

// Executes all root & native tool tags (<kb_search>, <storage_list>, <storage_search>,
// <telegram_send>, <telegram_send_album>, <telegram_send_archive>, <telegram_split_send>,
// <exec_cmd>, <write_file>, <uci_set>, <memory_save>, <download_url>).
func executeAIToolBlocks(respText string, allowExec bool) ([]AIToolAction, []AICmdLog, []string, string) {
	return executeAIToolBlocksForChat(respText, allowExec, "")
}

// aiAutoExecutionAllowed gates LLM-emitted tool blocks with the server-side
// AutoExecute switch; the per-request execute flag can only add a restriction.
func aiAutoExecutionAllowed(cfg AIConfig, requestExecute *bool) bool {
	if !cfg.AutoExecute {
		return false
	}
	return requestExecute == nil || *requestExecute
}

// aiDirectExecutionAllowed gates direct !cmd / /exec / /sh messages with the
// server-side AllowExec switch. The request's execute flag follows the
// AutoExecute checkbox (it gates LLM-emitted tool blocks) and must not disable
// direct admin commands when AllowExec is enabled.
func aiDirectExecutionAllowed(cfg AIConfig, _ *bool) bool {
	return cfg.AllowExec
}

// applyAIExecutionSettings applies the independent API switches. A nil field
// leaves the corresponding server setting unchanged.
func applyAIExecutionSettings(cfg *AIConfig, autoExecute, allowExec *bool) {
	if autoExecute != nil {
		cfg.AutoExecute = *autoExecute
	}
	if allowExec != nil {
		cfg.AllowExec = *allowExec
	}
}

func executeAIToolBlocksForChat(respText string, allowExec bool, telegramChatID string) ([]AIToolAction, []AICmdLog, []string, string) {
	var allToolEvents []AIToolAction
	var allCmdLogs []AICmdLog
	var cmdOutputs []string
	mutatedFS := false

	respText = normalizeDSMLToolCalls(respText)

	// Every tool action is gated by the effective execution policy.
	// When disabled, only strip the tool markup from the visible reply.
	if !allowExec {
		return nil, nil, nil, stripAllAIToolTags(respText)
	}

	// 0a. Process <kb_search> blocks (R3P Source Knowledge DB)
	for _, call := range parseXMLToolCalls(kbSearchRegex, respText) {
		q := call.Attrs["query"]
		if q == "" {
			q = call.Attrs["q"]
		}
		if q == "" {
			q = call.Body
		}
		cat := call.Attrs["category"]
		if cat == "" {
			cat = call.Attrs["cat"]
		}
		limit := parsePositiveIntAttr(call.Attrs, "limit", "count")
		t0 := time.Now()
		out := formatKnowledgeSearchForTool(q, cat, limit)
		durMs := time.Since(t0).Milliseconds()
		cmdLabel := fmt.Sprintf("kb_search q=%q cat=%q", q, cat)
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "kb_search",
			Command: cmdLabel,
			Output:  out,
			Success: true,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   0,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[KB_SEARCH %q]\n%s", q, out))
	}

	// 0b. Process <storage_list> blocks (Dynamic /mnt/sda1 Indexer)
	for _, call := range parseXMLToolCalls(storageListRegex, respText) {
		p := call.Attrs["path"]
		if p == "" {
			p = call.Attrs["dir"]
		}
		if p == "" {
			p = call.Body
		}
		typeFilter := call.Attrs["type"]
		sortMode := call.Attrs["sort"]
		limit := parsePositiveIntAttr(call.Attrs, "limit", "count")
		if rn := parsePositiveIntAttr(call.Attrs, "random", "rand"); rn > 0 {
			sortMode = "random"
			limit = rn
		}
		if ln := parsePositiveIntAttr(call.Attrs, "latest", "newest"); ln > 0 {
			sortMode = "newest"
			limit = ln
		}
		rec := call.Attrs["recursive"]
		refresh := parseBoolAttr(call.Attrs, "refresh")
		t0 := time.Now()
		out, err := formatStorageListForTool(p, typeFilter, sortMode, limit, rec, refresh)
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
			out = "Lỗi duyệt lưu trữ: " + err.Error()
		}
		cmdLabel := fmt.Sprintf("storage_list path=%q type=%q sort=%q", defaultIfEmpty(p, aiStorageIndexRoot), defaultIfEmpty(typeFilter, "all"), defaultIfEmpty(sortMode, "name"))
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "storage_list",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   exitCode,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[STORAGE_LIST %s]\n%s", defaultIfEmpty(p, aiStorageIndexRoot), out))
	}

	// 0c. Process <storage_search> blocks
	for _, call := range parseXMLToolCalls(storageSearchRegex, respText) {
		q := call.Attrs["query"]
		if q == "" {
			q = call.Attrs["q"]
		}
		if q == "" {
			q = call.Body
		}
		p := call.Attrs["path"]
		if p == "" {
			p = call.Attrs["dir"]
		}
		typeFilter := call.Attrs["type"]
		sortMode := call.Attrs["sort"]
		limit := parsePositiveIntAttr(call.Attrs, "limit", "count")
		if rn := parsePositiveIntAttr(call.Attrs, "random", "rand"); rn > 0 {
			sortMode = "random"
			limit = rn
		}
		t0 := time.Now()
		out, err := formatStorageSearchForTool(q, p, typeFilter, sortMode, limit)
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
			out = "Lỗi tìm kiếm lưu trữ: " + err.Error()
		}
		cmdLabel := fmt.Sprintf("storage_search q=%q path=%q type=%q", q, p, defaultIfEmpty(typeFilter, "all"))
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "storage_search",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   exitCode,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[STORAGE_SEARCH %q]\n%s", q, out))
	}

	// 0h. Process <media_tag_search> blocks (search Gemini-tagged photos/notes on /mnt/sda1)
	for _, call := range parseXMLToolCalls(mediaTagSearchRegex, respText) {
		q := defaultIfEmpty(call.Attrs["query"], defaultIfEmpty(call.Attrs["q"], call.Body))
		limit := parsePositiveIntAttr(call.Attrs, "limit", "count")
		t0 := time.Now()
		hits := searchMediaTagEntries(q, limit)
		var sb strings.Builder
		fmt.Fprintf(&sb, "Kết quả tìm thẻ media/ghi chú (%d mục khớp %q):\n", len(hits), q)
		for i, h := range hits {
			fmt.Fprintf(&sb, "%d. %s [%s] — %s (Tags: %s)\n   Tóm tắt: %s\n", i+1, h.FullPath, h.Category, h.Title, strings.Join(h.Tags, ", "), h.Summary)
		}
		if len(hits) == 0 {
			sb.WriteString("Chưa có ảnh/tài liệu nào khớp thẻ tìm kiếm này.")
		}
		out := strings.TrimSpace(sb.String())
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "media_tag_search", Command: "media_tag_search " + q, Output: out, Success: true})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "media_tag_search " + q, Output: out, ExitCode: 0, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[MEDIA_TAG_SEARCH]\n"+out)
	}

	// 0i. Process <summarize_url> blocks (fetch public article, summarize via LLM, save Markdown to /mnt/sda1/Share/Notes)
	for _, call := range parseXMLToolCalls(summarizeUrlRegex, respText) {
		u := defaultIfEmpty(call.Attrs["url"], call.Body)
		t0 := time.Now()
		entry, summary, err := summarizeWebURLAndSave(u)
		durMs := time.Since(t0).Milliseconds()
		out := ""
		exitCode := 0
		if err != nil {
			exitCode = 1
			out = "Lỗi tóm tắt URL: " + err.Error()
		} else {
			out = fmt.Sprintf("OK: Đã tóm tắt %q và lưu tại /mnt/sda1/%s\n%s", entry.Title, entry.RelPath, summary)
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "summarize_url", Command: "summarize_url " + u, Output: out, Success: err == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "summarize_url " + u, Output: out, ExitCode: exitCode, DurationMs: durMs})
		cmdOutputs = append(cmdOutputs, "[SUMMARIZE_URL]\n"+out)
	}

	// 0j. Process <storage_duplicates> blocks (read-only 2-phase Size->SHA256 duplicate report)
	for _, call := range parseXMLToolCalls(storageDuplicatesRegex, respText) {
		p := defaultIfEmpty(call.Attrs["path"], call.Body)
		minKB := parsePositiveIntAttr(call.Attrs, "min_kb")
		if minKB <= 0 {
			minKB = 10
		}
		limit := parsePositiveIntAttr(call.Attrs, "limit")
		t0 := time.Now()
		res := findStorageDuplicates(p, int64(minKB)*1024, limit)
		out := formatDuplicatesForTool(res)
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "storage_duplicates", Command: "storage_duplicates " + p, Output: out, Success: true})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "storage_duplicates " + p, Output: out, ExitCode: 0, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[STORAGE_DUPLICATES]\n"+out)
	}

	// 0k. Process <storage_top_dirs> blocks (instant largest folders report from RAM storage index)
	for _, call := range parseXMLToolCalls(storageTopDirsRegex, respText) {
		limit := parsePositiveIntAttr(call.Attrs, "limit", "count")
		t0 := time.Now()
		out := formatTopStorageDirsForTool(limit)
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "storage_top_dirs", Command: "storage_top_dirs", Output: out, Success: true})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "storage_top_dirs", Output: out, ExitCode: 0, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[STORAGE_TOP_DIRS]\n"+out)
	}

	// 0l. Process <r3p_status> blocks (authoritative live state from RAM / r3p.db / OS, secrets redacted)
	for _, call := range parseXMLToolCalls(r3pStatusRegex, respText) {
		scope := defaultIfEmpty(call.Attrs["scope"], defaultIfEmpty(call.Attrs["service"], call.Body))
		if strings.TrimSpace(scope) == "" {
			scope = "all"
		}
		t0 := time.Now()
		out := formatR3PSystemStatusForTool(scope)
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "r3p_status", Command: "r3p_status " + scope, Output: out, Success: true})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "r3p_status " + scope, Output: out, ExitCode: 0, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[R3P_STATUS]\n"+out)
	}

	// 0l2. Process <wireguard_qr> blocks (creates peer or renders QR PNG, auto-sends to Telegram)
	for _, call := range parseXMLToolCalls(wireguardQRRegex, respText) {
		t0 := time.Now()
		iface := defaultIfEmpty(call.Attrs["interface"], "wg0")
		peerName := strings.TrimSpace(call.Attrs["name"])
		rawBody := strings.TrimSpace(call.Body)
		var confText, clientIP, outMsg string
		var qrErr error

		if strings.Contains(rawBody, "[Interface]") {
			confText = rawBody
			if peerName == "" {
				peerName = "WireGuard-Client"
			}
		} else {
			if peerName == "" {
				peerName = rawBody
			}
			if peerName == "" {
				peerName = fmt.Sprintf("iOS-%d", time.Now().Unix()%10000)
			}
			res, err := createWireGuardPeerConf(iface, peerName)
			if err != nil {
				qrErr = err
			} else {
				confText, _ = res["config"].(string)
				clientIP, _ = res["allowed_ips"].(string)
			}
		}

		if qrErr == nil && strings.TrimSpace(confText) != "" {
			pngBytes, err := encodeQRCodePNG(confText, 8)
			if err != nil {
				qrErr = err
			} else {
				qrPath := filepath.Join(os.TempDir(), fmt.Sprintf("wg-qr-%d.png", time.Now().UnixNano()))
				if wErr := os.WriteFile(qrPath, pngBytes, 0600); wErr != nil {
					qrErr = wErr
				} else {
					outMsg = fmt.Sprintf("Đã tạo mã QR WireGuard cho %s (%s) tại %s\n\n%s", peerName, defaultIfEmpty(clientIP, "custom"), qrPath, confText)
					if telegramChatID != "" {
						capText := fmt.Sprintf("📱 Mã QR WireGuard (%s %s) — Mở app WireGuard trên iOS/Android > + > Quét mã QR", peerName, clientIP)
						_, sendErr := sendTelegramSingleFile(telegramChatID, qrPath, "photo", capText, false, 0)
						if sendErr != nil {
							outMsg += "\n(Lưu ý gửi Telegram lỗi: " + sendErr.Error() + ")"
						} else {
							outMsg += "\n(Đã gửi ảnh QR trực tiếp vào Telegram)"
						}
					}
				}
			}
		}
		exitCode := 0
		if qrErr != nil {
			outMsg = "ERROR: " + qrErr.Error()
			exitCode = 1
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "wireguard_qr", Command: "wireguard_qr " + peerName, Output: outMsg, Success: qrErr == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "wireguard_qr " + peerName, Output: outMsg, ExitCode: exitCode, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[WIREGUARD_QR]\n"+outMsg)
	}

	// 0m. Process <gdrive_set_direction> blocks (syncs directly to RAM + r3p.db + Web UI)
	for _, call := range parseXMLToolCalls(gdriveSetDirectionRegex, respText) {
		dirVal := defaultIfEmpty(call.Attrs["direction"], defaultIfEmpty(call.Attrs["value"], call.Body))
		t0 := time.Now()
		out, err := setGDriveSyncDirectionForTool(dirVal)
		exitCode := 0
		if err != nil {
			out = "ERROR: " + err.Error()
			exitCode = 1
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "gdrive_set_direction", Command: "gdrive_set_direction " + dirVal, Output: out, Success: err == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "gdrive_set_direction " + dirVal, Output: out, ExitCode: exitCode, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[GDRIVE_SET_DIRECTION]\n"+out)
	}

	// 0n. Process <r3p_set> blocks (allowlisted live mutations to RAM + r3p.db + services)
	for _, call := range parseXMLToolCalls(r3pSetRegex, respText) {
		body := strings.TrimSpace(call.Body)
		if body == "" && call.Attrs["key"] != "" {
			body = call.Attrs["key"] + "=" + call.Attrs["value"]
		}
		t0 := time.Now()
		out, err := applyR3PSettingsForTool(body)
		exitCode := 0
		if err != nil {
			if out == "" {
				out = "ERROR: " + err.Error()
			}
			exitCode = 1
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "r3p_set", Command: "r3p_set", Output: out, Success: err == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "r3p_set", Output: out, ExitCode: exitCode, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[R3P_SET]\n"+out)
	}

	// 0o. Process <image_edit> blocks (Nano Banana AI image editing; disabled by default unless ImageEditEnabled=true)
	for _, call := range parseXMLToolCalls(imageEditRegex, respText) {
		rawPath := defaultIfEmpty(call.Attrs["path"], call.Attrs["paths"])
		prompt := defaultIfEmpty(call.Attrs["prompt"], call.Body)
		aspect := call.Attrs["aspect"]
		sendTG := !strings.EqualFold(strings.TrimSpace(call.Attrs["send"]), "false")
		t0 := time.Now()
		if !loadAIConfig().ImageEditEnabled {
			out := "INFO: Tính năng chỉnh sửa/tạo ảnh AI hiện đang tạm tắt trong cài đặt Trợ Lý AI."
			allToolEvents = append(allToolEvents, AIToolAction{Tool: "image_edit", Command: "image_edit " + rawPath, Output: out, Success: false})
			allCmdLogs = append(allCmdLogs, AICmdLog{Command: "image_edit " + rawPath, Output: out, ExitCode: 1, DurationMs: time.Since(t0).Milliseconds()})
			cmdOutputs = append(cmdOutputs, "[IMAGE_EDIT]\n"+out)
			continue
		}
		var inputs []string
		for _, p := range strings.Split(rawPath, ",") {
			if tp := strings.TrimSpace(p); tp != "" {
				inputs = append(inputs, tp)
			}
		}
		if telegramChatID != "" {
			sendR3pTelegramChatAction(telegramChatID, "upload_photo")
		}
		res, err := editOrGenerateImageAndSave(prompt, inputs, aspect)
		var out string
		exitCode := 0
		if err != nil {
			out = "ERROR: " + err.Error()
			exitCode = 1
		} else {
			out = fmt.Sprintf("OK: Đã chỉnh sửa ảnh bằng %s (%s)\nLưu tại: %s", res.ModelLabel, fmtBytesHuman(res.SizeBytes), res.SavedPath)
			if res.Caption != "" {
				out += "\nGhi chú AI: " + res.Caption
			}
			if telegramChatID != "" && sendTG {
				tgCap := fmt.Sprintf("%s\n💾 %s", res.ModelLabel, res.RelPath)
				if _, sErr := sendTelegramSingleFile(telegramChatID, res.SavedPath, "photo", tgCap, false, 0); sErr == nil {
					out += "\nĐã gửi ảnh kết quả trực tiếp vào Telegram."
				} else {
					out += "\nLưu ý gửi Telegram: " + sErr.Error()
				}
			}
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "image_edit", Command: "image_edit " + rawPath, Output: out, Success: err == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "image_edit " + rawPath, Output: out, ExitCode: exitCode, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[IMAGE_EDIT]\n"+out)
	}

	// 0p. Process <image_generate> blocks (Nano Banana text-to-image generation)
	for _, call := range parseXMLToolCalls(imageGenerateRegex, respText) {
		prompt := defaultIfEmpty(call.Attrs["prompt"], call.Body)
		aspect := call.Attrs["aspect"]
		sendTG := !strings.EqualFold(strings.TrimSpace(call.Attrs["send"]), "false")
		t0 := time.Now()
		if !loadAIConfig().ImageEditEnabled {
			out := "INFO: Tính năng chỉnh sửa/tạo ảnh AI hiện đang tạm tắt trong cài đặt Trợ Lý AI."
			allToolEvents = append(allToolEvents, AIToolAction{Tool: "image_generate", Command: "image_generate", Output: out, Success: false})
			allCmdLogs = append(allCmdLogs, AICmdLog{Command: "image_generate", Output: out, ExitCode: 1, DurationMs: time.Since(t0).Milliseconds()})
			cmdOutputs = append(cmdOutputs, "[IMAGE_GENERATE]\n"+out)
			continue
		}
		if telegramChatID != "" {
			sendR3pTelegramChatAction(telegramChatID, "upload_photo")
		}
		res, err := editOrGenerateImageAndSave(prompt, nil, aspect)
		var out string
		exitCode := 0
		if err != nil {
			out = "ERROR: " + err.Error()
			exitCode = 1
		} else {
			out = fmt.Sprintf("OK: Đã tạo ảnh mới bằng %s (%s)\nLưu tại: %s", res.ModelLabel, fmtBytesHuman(res.SizeBytes), res.SavedPath)
			if telegramChatID != "" && sendTG {
				tgCap := fmt.Sprintf("%s\n💾 %s", res.ModelLabel, res.RelPath)
				if _, sErr := sendTelegramSingleFile(telegramChatID, res.SavedPath, "photo", tgCap, false, 0); sErr == nil {
					out += "\nĐã gửi ảnh kết quả trực tiếp vào Telegram."
				}
			}
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "image_generate", Command: "image_generate", Output: out, Success: err == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "image_generate", Output: out, ExitCode: exitCode, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[IMAGE_GENERATE]\n"+out)
	}

	// 0q. Process <image_transform> blocks (100% offline pure-Go rotate/flip/resize/compress)
	for _, call := range parseXMLToolCalls(imageTransformRegex, respText) {
		rawPath := defaultIfEmpty(call.Attrs["path"], "latest")
		op := defaultIfEmpty(call.Attrs["op"], call.Body)
		sendTG := !strings.EqualFold(strings.TrimSpace(call.Attrs["send"]), "false")
		t0 := time.Now()
		if !loadAIConfig().ImageEditEnabled {
			out := "INFO: Tính năng chỉnh sửa ảnh hiện đang tạm tắt trong cài đặt Trợ Lý AI."
			allToolEvents = append(allToolEvents, AIToolAction{Tool: "image_transform", Command: "image_transform " + op, Output: out, Success: false})
			allCmdLogs = append(allCmdLogs, AICmdLog{Command: "image_transform " + op, Output: out, ExitCode: 1, DurationMs: time.Since(t0).Milliseconds()})
			cmdOutputs = append(cmdOutputs, "[IMAGE_TRANSFORM]\n"+out)
			continue
		}
		res, err := transformImageOfflinePureGo(rawPath, op)
		var out string
		exitCode := 0
		if err != nil {
			out = "ERROR: " + err.Error()
			exitCode = 1
		} else {
			out = fmt.Sprintf("OK: %s (%s)\nLưu tại: %s", res.Caption, fmtBytesHuman(res.SizeBytes), res.SavedPath)
			if telegramChatID != "" && sendTG {
				tgCap := fmt.Sprintf("%s\n💾 %s", res.Caption, res.RelPath)
				if _, sErr := sendTelegramSingleFile(telegramChatID, res.SavedPath, "photo", tgCap, false, 0); sErr == nil {
					out += "\nĐã gửi ảnh kết quả trực tiếp vào Telegram."
				}
			}
		}
		allToolEvents = append(allToolEvents, AIToolAction{Tool: "image_transform", Command: "image_transform " + op, Output: out, Success: err == nil})
		allCmdLogs = append(allCmdLogs, AICmdLog{Command: "image_transform " + op, Output: out, ExitCode: exitCode, DurationMs: time.Since(t0).Milliseconds()})
		cmdOutputs = append(cmdOutputs, "[IMAGE_TRANSFORM]\n"+out)
	}

	// 0d. Process <telegram_send> blocks (single file or directory random/latest batch)
	for _, call := range parseXMLToolCalls(telegramSendRegex, respText) {
		mode := call.Attrs["mode"]
		caption := call.Attrs["caption"]
		allowSplit := parseBoolAttr(call.Attrs, "split")
		partMB := parsePositiveIntAttr(call.Attrs, "part_mb", "part")
		t0 := time.Now()
		files, label, rErr := resolveTelegramToolFiles(call, mode)
		var out string
		var err error
		if rErr != nil {
			err = rErr
			out = "Lỗi chọn tệp gửi Telegram: " + rErr.Error()
		} else {
			out, err = sendTelegramFileBatch(telegramChatID, files, mode, caption, allowSplit, partMB)
			if err != nil {
				out = "Lỗi gửi Telegram: " + err.Error()
			}
		}
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
		}
		cmdLabel := fmt.Sprintf("telegram_send %s (%d files)", defaultIfEmpty(label, call.Attrs["path"]), len(files))
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "telegram_send",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   exitCode,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[TELEGRAM_SEND]\n%s", out))
	}

	// 0e. Process <telegram_send_album> blocks (sendMediaGroup)
	for _, call := range parseXMLToolCalls(telegramSendAlbumRegex, respText) {
		caption := call.Attrs["caption"]
		t0 := time.Now()
		files, label, rErr := resolveTelegramToolFiles(call, "album")
		var out string
		var err error
		if rErr != nil {
			err = rErr
			out = "Lỗi chọn album gửi Telegram: " + rErr.Error()
		} else {
			out, err = sendTelegramFileBatch(telegramChatID, files, "album", caption, false, 0)
			if err != nil {
				out = "Lỗi gửi album Telegram: " + err.Error()
			}
		}
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
		}
		cmdLabel := fmt.Sprintf("telegram_send_album %s (%d items)", defaultIfEmpty(label, call.Attrs["path"]), len(files))
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "telegram_send_album",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   exitCode,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[TELEGRAM_SEND_ALBUM]\n%s", out))
	}

	// 0f. Process <telegram_send_archive> blocks (pure Go .zip / .tar.gz)
	for _, call := range parseXMLToolCalls(telegramSendArchiveRegex, respText) {
		rawPaths := splitToolPathLines(defaultIfEmpty(call.Attrs["path"], call.Attrs["dir"]), call.Body)
		format := defaultIfEmpty(call.Attrs["format"], "zip")
		customName := call.Attrs["name"]
		caption := call.Attrs["caption"]
		allowSplit := parseBoolAttr(call.Attrs, "split")
		partMB := parsePositiveIntAttr(call.Attrs, "part_mb", "part")
		t0 := time.Now()

		var resolvedPaths []string
		var rErr error
		snap := getStorageIndexSnapshot(false)
		if len(rawPaths) == 0 {
			rErr = errors.New("thiếu đường dẫn thư mục hoặc tệp cần nén (path)")
		} else {
			for _, rp := range rawPaths {
				res, _, err := resolveStorageTarget(rp, snap)
				if err != nil {
					if _, sErr := os.Stat(filepath.FromSlash(rp)); sErr == nil {
						resolvedPaths = append(resolvedPaths, filepath.ToSlash(filepath.Clean(rp)))
						continue
					}
					rErr = err
					break
				}
				resolvedPaths = append(resolvedPaths, res)
			}
		}

		var out string
		var err error
		if rErr != nil {
			err = rErr
			out = "Lỗi chọn nguồn nén: " + rErr.Error()
		} else {
			out, err = sendTelegramArchive(telegramChatID, resolvedPaths, format, customName, caption, allowSplit, partMB)
			if err != nil {
				out = "Lỗi nén/gửi Telegram: " + err.Error()
			}
		}
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
		}
		cmdLabel := fmt.Sprintf("telegram_send_archive (%s) %s", format, strings.Join(resolvedPaths, ", "))
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "telegram_send_archive",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   exitCode,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[TELEGRAM_SEND_ARCHIVE]\n%s", out))
	}

	// 0g. Process <telegram_split_send> blocks (explicit user-requested >50MB file split)
	for _, call := range parseXMLToolCalls(telegramSplitSendRegex, respText) {
		rawPath := defaultIfEmpty(call.Attrs["path"], call.Body)
		partMB := parsePositiveIntAttr(call.Attrs, "part_mb", "part")
		caption := call.Attrs["caption"]
		t0 := time.Now()
		snap := getStorageIndexSnapshot(false)
		resolved, _, rErr := resolveStorageTarget(rawPath, snap)
		if rErr != nil {
			if _, sErr := os.Stat(filepath.FromSlash(rawPath)); sErr == nil {
				resolved = filepath.ToSlash(filepath.Clean(rawPath))
				rErr = nil
			}
		}
		var out string
		var err error
		if rErr != nil {
			err = rErr
			out = "Lỗi tìm tệp chia nhỏ: " + rErr.Error()
		} else {
			out, err = sendTelegramSplitFile(telegramChatID, resolved, partMB, caption)
			if err != nil {
				out = "Lỗi chia nhỏ & gửi Telegram: " + err.Error()
			}
		}
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
		}
		cmdLabel := fmt.Sprintf("telegram_split_send %s (%dMB)", defaultIfEmpty(resolved, rawPath), partMB)
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "telegram_split_send",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   exitCode,
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[TELEGRAM_SPLIT_SEND]\n%s", out))
	}

	// 1. Process <memory_save> blocks
	memMatches := memorySaveRegex.FindAllStringSubmatch(respText, -1)
	for _, m := range memMatches {
		fact := strings.TrimSpace(m[1])
		if fact != "" {
			entry := addAIMemoryEntry("fact", fact)
			allToolEvents = append(allToolEvents, AIToolAction{
				Tool:    "memory_save",
				Command: "Lưu vào bộ nhớ AI (r3p.db -> collections/ai_memory)",
				Output:  entry.Content,
				Success: true,
			})
		}
	}

	// 2. Process <download_url> blocks
	dlMatches := downloadUrlRegex.FindAllStringSubmatch(respText, -1)
	for _, m := range dlMatches {
		u := strings.TrimSpace(m[1])
		if u != "" {
			job, dup, err := enqueueR3pJob(u, "ai_agent", telegramChatID, "", false)
			outMsg := ""
			if err != nil {
				outMsg = "Lỗi thêm URL tải xuống: " + err.Error()
			} else if dup {
				outMsg = "URL đã có trong hàng đợi tải xuống: #" + job.ID
			} else {
				outMsg = "Đã thêm vào hàng đợi R3P Downloader: #" + job.ID + " (" + u + ")"
			}
			allToolEvents = append(allToolEvents, AIToolAction{
				Tool:    "download_url",
				Command: u,
				Output:  outMsg,
				Success: err == nil,
			})
			cmdOutputs = append(cmdOutputs, fmt.Sprintf("[DOWNLOAD_URL %s] -> %s", u, outMsg))
		}
	}

	// 2a. Process <r3p_service> blocks (allowlisted service status, logs, restart/reload)
	for _, call := range parseXMLToolCalls(r3pServiceRegex, respText) {
		svcName := call.Attrs["name"]
		if svcName == "" {
			svcName = call.Attrs["service"]
		}
		action := call.Attrs["action"]
		if action == "" {
			action = call.Body
		}
		lines := parsePositiveIntAttr(call.Attrs, "lines", "limit")
		t0 := time.Now()
		out, err := executeR3PServiceTool(svcName, action, lines)
		durMs := time.Since(t0).Milliseconds()
		cmdLabel := fmt.Sprintf("r3p_service name=%q action=%q", defaultIfEmpty(svcName, "r3p-api"), defaultIfEmpty(action, "status"))
		if err != nil {
			out = "Lỗi: " + err.Error()
		}
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "r3p_service",
			Command: cmdLabel,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    cmdLabel,
			Output:     out,
			ExitCode:   map[bool]int{true: 0, false: 1}[err == nil],
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[R3P_SERVICE %s]\n%s", defaultIfEmpty(svcName, "r3p-api"), out))
	}

	// 2b. Process <read_file> blocks (safe bounded file/log inspection)
	for _, call := range parseXMLToolCalls(readFileRegex, respText) {
		targetPath := call.Attrs["path"]
		if targetPath == "" {
			targetPath = call.Body
		}
		startLine := parsePositiveIntAttr(call.Attrs, "start", "start_line")
		maxLines := parsePositiveIntAttr(call.Attrs, "lines", "limit")
		tailLines := parsePositiveIntAttr(call.Attrs, "tail")
		t0 := time.Now()
		out, err := executeAIReadFileTool(targetPath, startLine, maxLines, tailLines)
		durMs := time.Since(t0).Milliseconds()
		if err != nil {
			out = "Lỗi đọc file " + targetPath + ": " + err.Error()
		}
		allToolEvents = append(allToolEvents, AIToolAction{
			Tool:    "read_file",
			Command: "read " + targetPath,
			Output:  out,
			Success: err == nil,
		})
		allCmdLogs = append(allCmdLogs, AICmdLog{
			Command:    "read_file " + targetPath,
			Output:     out,
			ExitCode:   map[bool]int{true: 0, false: 1}[err == nil],
			DurationMs: durMs,
		})
		cmdOutputs = append(cmdOutputs, fmt.Sprintf("[READ_FILE %s]\n%s", targetPath, out))
	}

	if allowExec {
		// 3. Process <write_file path="...">...</write_file>
		wfMatches := writeFileRegex.FindAllStringSubmatch(respText, -1)
		for _, m := range wfMatches {
			targetPath := strings.TrimSpace(m[1])
			fileContent := strings.TrimPrefix(m[2], "\n")
			if targetPath == "" {
				continue
			}
			t0 := time.Now()
			if guardErr := validateAIWriteFilePath(targetPath); guardErr != nil {
				durMs := time.Since(t0).Milliseconds()
				errMsg := "Lỗi bảo vệ file " + targetPath + ": " + guardErr.Error()
				allToolEvents = append(allToolEvents, AIToolAction{
					Tool:    "write_file",
					Command: "write " + targetPath,
					Output:  errMsg,
					Success: false,
				})
				allCmdLogs = append(allCmdLogs, AICmdLog{
					Command:    "write_file " + targetPath,
					Output:     errMsg,
					ExitCode:   1,
					DurationMs: durMs,
				})
				cmdOutputs = append(cmdOutputs, fmt.Sprintf("[WRITE_FILE %s]\n%s", targetPath, errMsg))
				continue
			}
			cleanSlash := filepath.ToSlash(filepath.Clean(targetPath))
			if strings.HasPrefix(cleanSlash, "/etc/config/") {
				if pkgName := strings.TrimPrefix(cleanSlash, "/etc/config/"); pkgName != "" && !strings.Contains(pkgName, "/") {
					if orig, rErr := os.ReadFile(targetPath); rErr == nil {
						_ = os.MkdirAll("/etc/r3p/backups", 0700)
						_ = os.WriteFile("/etc/r3p/backups/"+pkgName+".ai.bak", orig, 0600)
					}
				}
			}
			_ = os.MkdirAll(filepath.Dir(targetPath), 0755)
			perm := os.FileMode(0644)
			if strings.HasSuffix(targetPath, ".sh") || strings.HasPrefix(targetPath, "/etc/init.d/") || strings.HasPrefix(targetPath, "/etc/hotplug.d/") {
				perm = 0755
			}
			wErr := os.WriteFile(targetPath, []byte(fileContent), perm)
			durMs := time.Since(t0).Milliseconds()
			outMsg := fmt.Sprintf("Đã ghi %d bytes vào %s (mode %04o)", len(fileContent), targetPath, perm)
			exitCode := 0
			if wErr != nil {
				exitCode = 1
				outMsg = "Lỗi ghi file " + targetPath + ": " + wErr.Error()
			}
			if wErr == nil {
				mutatedFS = true
			}
			allToolEvents = append(allToolEvents, AIToolAction{
				Tool:    "write_file",
				Command: "write " + targetPath,
				Output:  outMsg,
				Success: wErr == nil,
			})
			allCmdLogs = append(allCmdLogs, AICmdLog{
				Command:    "write_file " + targetPath,
				Output:     outMsg,
				ExitCode:   exitCode,
				DurationMs: durMs,
			})
			cmdOutputs = append(cmdOutputs, fmt.Sprintf("[WRITE_FILE %s]\n%s", targetPath, outMsg))
		}

		// 4. Process <uci_set>...</uci_set>
		uciMatches := uciSetRegex.FindAllStringSubmatch(respText, -1)
		for _, m := range uciMatches {
			lines := strings.Split(strings.TrimSpace(m[1]), "\n")
			t0 := time.Now()
			pkgs := map[string]bool{}
			var applied []string
			var cmdParts []string
			var uciErrs []string
			var changedDirs []uciSetDirective

			for _, line := range lines {
				dir, ok, parseErr := parseUCISetDirective(line)
				if parseErr != nil {
					uciErrs = append(uciErrs, parseErr.Error())
					continue
				}
				if !ok {
					continue
				}
				if dir.action == "delete" {
					if out, err := runCmd(5, "uci", "delete", dir.key); err != nil {
						uciErrs = append(uciErrs, "delete "+dir.key+": "+strings.TrimSpace(out+" "+err.Error()))
					} else {
						cmdLine := "uci delete " + dir.key
						applied = append(applied, cmdLine)
						cmdParts = append(cmdParts, cmdLine)
						pkgs[dir.pkg] = true
						changedDirs = append(changedDirs, dir)
					}
					continue
				}
				arg := dir.key + "=" + dir.val
				if out, err := runCmd(5, "uci", dir.action, arg); err != nil {
					uciErrs = append(uciErrs, dir.action+" "+dir.key+": "+strings.TrimSpace(out+" "+err.Error()))
				} else {
					dispVal := dir.val
					if isSecretUCIOption(dir.key) {
						dispVal = "***REDACTED***"
					}
					applied = append(applied, fmt.Sprintf("uci %s %s=%q", dir.action, dir.key, dispVal))
					cmdParts = append(cmdParts, "uci "+dir.action+" "+dir.key)
					pkgs[dir.pkg] = true
					changedDirs = append(changedDirs, dir)
				}
			}

			var pkgNames []string
			for pkg := range pkgs {
				pkgNames = append(pkgNames, pkg)
			}
			sort.Strings(pkgNames)

			for _, pkg := range pkgNames {
				if out, err := runCmd(5, "uci", "commit", pkg); err != nil {
					uciErrs = append(uciErrs, "uci commit "+pkg+": "+strings.TrimSpace(out+" "+err.Error()))
					continue
				}
				applied = append(applied, "uci commit "+pkg)
				cmdParts = append(cmdParts, "uci commit "+pkg)
			}

			// Verify committed state directly from UCI before reporting back to the LLM.
			for _, dir := range changedDirs {
				gotRaw, getErr := runCmd(4, "uci", "-q", "get", dir.key)
				gotVal := strings.TrimRight(gotRaw, "\r\n")
				if dir.action == "delete" {
					if getErr == nil && gotVal != "" {
						uciErrs = append(uciErrs, fmt.Sprintf("verify %s: vẫn còn giá trị %q sau khi xóa", dir.key, gotVal))
					} else {
						applied = append(applied, "verified deleted: "+dir.key)
					}
					continue
				}
				if dir.action == "set" {
					if getErr != nil {
						uciErrs = append(uciErrs, fmt.Sprintf("verify %s: uci get lỗi (%v)", dir.key, getErr))
						continue
					}
					if isSecretUCIOption(dir.key) {
						applied = append(applied, fmt.Sprintf("verified: %s=***REDACTED*** (len=%d)", dir.key, len(gotVal)))
					} else if gotVal != dir.val {
						uciErrs = append(uciErrs, fmt.Sprintf("verify %s: mong đợi %q nhưng thực tế là %q", dir.key, dir.val, gotVal))
					} else {
						applied = append(applied, fmt.Sprintf("verified: %s=%q", dir.key, gotVal))
					}
				}
			}

			// Reload affected services and surface parent radio lock diagnostics for wireless.
			for _, pkg := range pkgNames {
				reloaded := reloadUCIService(pkg)
				if reloaded {
					applied = append(applied, "reload "+pkg+": OK")
				} else {
					applied = append(applied, "reload "+pkg+": skipped_or_failed")
				}
				if pkg == "wireless" {
					r0, _ := runCmd(2, "uci", "-q", "get", "wireless.radio0.disabled")
					d0, _ := runCmd(2, "uci", "-q", "get", "wireless.default_radio0.disabled")
					r1, _ := runCmd(2, "uci", "-q", "get", "wireless.radio1.disabled")
					d1, _ := runCmd(2, "uci", "-q", "get", "wireless.default_radio1.disabled")
					applied = append(applied, fmt.Sprintf("wireless radio status: radio0.disabled=%q default_radio0.disabled=%q | radio1.disabled=%q default_radio1.disabled=%q",
						strings.TrimSpace(r0), strings.TrimSpace(d0), strings.TrimSpace(r1), strings.TrimSpace(d1)))
				}
			}

			durMs := time.Since(t0).Milliseconds()
			outMsg := strings.Join(applied, "\n")
			if len(uciErrs) > 0 {
				if outMsg != "" {
					outMsg += "\n"
				}
				outMsg += "Errors:\n" + strings.Join(uciErrs, "\n")
			}
			allToolEvents = append(allToolEvents, AIToolAction{
				Tool:    "uci_set",
				Command: strings.Join(cmdParts, " && "),
				Output:  outMsg,
				Success: len(uciErrs) == 0,
			})
			allCmdLogs = append(allCmdLogs, AICmdLog{
				Command:    "uci_set (" + fmt.Sprintf("%d ops", len(changedDirs)) + ")",
				Output:     outMsg,
				ExitCode:   map[bool]int{true: 0, false: 1}[len(uciErrs) == 0],
				DurationMs: durMs,
			})
			cmdOutputs = append(cmdOutputs, fmt.Sprintf("[UCI_SET]\n%s", outMsg))
		}

		// 5. Process <exec_cmd>...</exec_cmd>
		for _, call := range parseXMLToolCalls(execCmdRegex, respText) {
			cmdStr := strings.TrimSpace(call.Body)
			if cmdStr == "" {
				continue
			}
			timeoutSec := parsePositiveIntAttr(call.Attrs, "timeout")
			if timeoutSec <= 0 {
				timeoutSec = 45
			} else if timeoutSec < 5 {
				timeoutSec = 5
			} else if timeoutSec > 120 {
				timeoutSec = 120
			}
			t0 := time.Now()
			out, cmdErr := runCmd(timeoutSec, "sh", "-c", cmdStr)
			durMs := time.Since(t0).Milliseconds()
			exitCode := 0
			if cmdErr != nil {
				exitCode = 1
				if out == "" {
					out = cmdErr.Error()
				}
			}
			if len(out) > 8000 {
				out = out[:8000] + "\n...(truncated)"
			}
			mutatedFS = true
			allToolEvents = append(allToolEvents, AIToolAction{
				Tool:    "exec_cmd",
				Command: cmdStr,
				Output:  out,
				Success: cmdErr == nil,
			})
			allCmdLogs = append(allCmdLogs, AICmdLog{
				Command:    cmdStr,
				Output:     out,
				ExitCode:   exitCode,
				DurationMs: durMs,
			})
			cmdOutputs = append(cmdOutputs, fmt.Sprintf("$ %s\n%s", cmdStr, out))
		}
	}

	if len(allCmdLogs) > 0 {
		invalidateAITelemetryCache()
	}
	if mutatedFS {
		invalidateStorageIndexCache()
	}

	cleaned := stripAllAIToolTags(respText)

	return allToolEvents, allCmdLogs, cmdOutputs, cleaned
}

func validateAIReadFilePath(raw string) error {
	p := strings.TrimSpace(raw)
	if p == "" || strings.ContainsRune(p, '\x00') {
		return errors.New("đường dẫn file rỗng hoặc chứa ký tự không hợp lệ")
	}
	for _, seg := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if seg == ".." {
			return fmt.Errorf("không cho phép '..' trong đường dẫn: %s", p)
		}
	}
	slash := filepath.ToSlash(filepath.Clean(p))
	protectedPrefixes := []string{
		"/etc/r3p/r3p.db",
		"/etc/r3p/api-token",
		"/etc/r3p/aria2-rpc-token",
		"/overlay/upper/etc/r3p/r3p.db",
		"/overlay/upper/etc/r3p/api-token",
		"/overlay/upper/etc/r3p/aria2-rpc-token",
		"/etc/shadow",
		"/usr/bin/r3p-api",
	}
	for _, pref := range protectedPrefixes {
		if slash == pref || strings.HasPrefix(slash, pref+".") || strings.HasPrefix(slash, pref+"-") {
			return fmt.Errorf("từ chối đọc trực tiếp file bí mật/nhị phân lõi %s qua <read_file>", slash)
		}
	}
	return nil
}

func executeAIReadFileTool(rawPath string, startLine, maxLines, tailLines int) (string, error) {
	if err := validateAIReadFilePath(rawPath); err != nil {
		return "", err
	}
	target := strings.TrimSpace(rawPath)
	data, err := os.ReadFile(target)
	if err != nil {
		return "", err
	}
	if len(data) > 512*1024 {
		data = data[len(data)-512*1024:]
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	total := len(lines)
	if tailLines > 0 {
		if tailLines > 200 {
			tailLines = 200
		}
		s := total - tailLines
		if s < 0 {
			s = 0
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "[%s | tail %d/%d lines]\n", target, total-s, total)
		for i := s; i < total; i++ {
			fmt.Fprintf(&sb, "%d: %s\n", i+1, lines[i])
		}
		out := strings.TrimRight(sb.String(), "\n")
		if len(out) > 8000 {
			out = out[:8000] + "\n...(truncated)"
		}
		return out, nil
	}
	if startLine <= 0 {
		startLine = 1
	}
	if maxLines <= 0 {
		maxLines = 80
	}
	if maxLines > 200 {
		maxLines = 200
	}
	idx := startLine - 1
	if idx >= total {
		return fmt.Sprintf("[%s | total %d lines | start=%d vượt quá độ dài file]", target, total, startLine), nil
	}
	end := idx + maxLines
	if end > total {
		end = total
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "[%s | lines %d-%d of %d]\n", target, startLine, end, total)
	for i := idx; i < end; i++ {
		fmt.Fprintf(&sb, "%d: %s\n", i+1, lines[i])
	}
	out := strings.TrimRight(sb.String(), "\n")
	if len(out) > 8000 {
		out = out[:8000] + "\n...(truncated)"
	}
	return out, nil
}

func validateAIWriteFilePath(raw string) error {
	p := strings.TrimSpace(raw)
	if p == "" || strings.ContainsRune(p, '\x00') {
		return errors.New("đường dẫn file rỗng hoặc chứa ký tự không hợp lệ")
	}
	for _, seg := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if seg == ".." {
			return fmt.Errorf("không cho phép '..' trong đường dẫn: %s", p)
		}
	}
	slash := filepath.ToSlash(filepath.Clean(p))
	protectedPrefixes := []string{
		"/etc/r3p/r3p.db",
		"/etc/r3p/api-token",
		"/etc/r3p/aria2-rpc-token",
		"/overlay/upper/etc/r3p/r3p.db",
		"/overlay/upper/etc/r3p/api-token",
		"/overlay/upper/etc/r3p/aria2-rpc-token",
		"/etc/shadow",
		"/etc/passwd",
		"/etc/group",
		"/usr/bin/r3p-api",
	}
	for _, pref := range protectedPrefixes {
		if slash == pref || strings.HasPrefix(slash, pref+".") || strings.HasPrefix(slash, pref+"-") {
			return fmt.Errorf("từ chối ghi đè file hệ thống lõi %s qua <write_file> (hãy dùng API, uci_set hoặc công cụ chuyên biệt)", slash)
		}
	}
	return nil
}

func filterModelsByCooldown(models []string, now time.Time) []string {
	aiModelCooldownMu.Lock()
	defer aiModelCooldownMu.Unlock()
	var ready []string
	for _, m := range models {
		until, ok := aiModelCooldownUntil[m]
		if !ok || !now.Before(until) {
			if ok {
				delete(aiModelCooldownUntil, m)
			}
			ready = append(ready, m)
		}
	}
	if len(ready) == 0 {
		return models
	}
	return ready
}

func recordModelCooldown(model string, statusCode int, body string, now time.Time) {
	var dur time.Duration
	switch statusCode {
	case http.StatusNotFound:
		dur = time.Hour
	case http.StatusServiceUnavailable:
		dur = 90 * time.Second
	case http.StatusTooManyRequests:
		lower := strings.ToLower(body)
		if strings.Contains(lower, "free_tier") || strings.Contains(lower, "per day") || strings.Contains(lower, "resource_exhausted") {
			dur = 30 * time.Minute
		} else {
			dur = 5 * time.Minute
		}
	default:
		return
	}
	aiModelCooldownMu.Lock()
	aiModelCooldownUntil[model] = now.Add(dur)
	aiModelCooldownMu.Unlock()
}

func clearModelCooldown(model string) {
	aiModelCooldownMu.Lock()
	delete(aiModelCooldownUntil, model)
	aiModelCooldownMu.Unlock()
}

func callSingleProviderLLM(provider, apiKey, rawBaseURL, rawModel string, messages []map[string]string, persist404 bool) (string, string, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(rawBaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURLForProvider(provider)
	}
	if err := validateAIBaseURL(baseURL); err != nil {
		return "", "", err
	}
	model := strings.TrimSpace(rawModel)
	if model == "" {
		model = defaultModelForProvider(provider)
	}

	const maxLLMRespBytes = 2 << 20
	client := newAIHTTPClient(baseURL, 45*time.Second)

	redactAPIKey := func(s string) string {
		if strings.TrimSpace(apiKey) != "" {
			return strings.ReplaceAll(s, strings.TrimSpace(apiKey), "[REDACTED]")
		}
		return s
	}

	if strings.ToLower(provider) == "anthropic" && !strings.Contains(baseURL, "/openai") {
		sysPrompt := ""
		var anthMsgs []map[string]string
		for _, m := range messages {
			if m["role"] == "system" {
				sysPrompt = m["content"]
			} else {
				anthMsgs = append(anthMsgs, m)
			}
		}
		payload := map[string]interface{}{
			"model":      model,
			"max_tokens": 2048,
			"system":     sysPrompt,
			"messages":   anthMsgs,
		}
		b, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, baseURL+"/messages", bytes.NewReader(b))
		if err != nil {
			return "", model, errors.New(redactAPIKey(err.Error()))
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		resp, err := client.Do(req)
		if err != nil {
			return "", model, errors.New(redactAPIKey(err.Error()))
		}
		defer resp.Body.Close()
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxLLMRespBytes))
		if resp.StatusCode >= 300 {
			return "", model, fmt.Errorf("Anthropic HTTP %d: %s", resp.StatusCode, redactAPIKey(string(respBytes)))
		}
		var parsed struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Content) == 0 {
			return "", model, fmt.Errorf("invalid Anthropic response")
		}
		return parsed.Content[0].Text, model, nil
	}

	endpoint := baseURL
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}

	modelsToTry := []string{model}
	if strings.ToLower(provider) == "gemini" {
		geminiCandidates := []string{
			"gemini-3.1-flash-lite",
			"gemini-3.1-flash-lite-preview",
			"gemini-flash-latest",
			"gemini-3-flash-preview",
		}
		for _, fb := range geminiCandidates {
			if fb != model {
				modelsToTry = append(modelsToTry, fb)
			}
		}
	} else if strings.ToLower(provider) == "deepseek" {
		if model != "deepseek-chat" {
			modelsToTry = append(modelsToTry, "deepseek-chat")
		}
	}

	candidateOrder := filterModelsByCooldown(modelsToTry, time.Now())
	preferredGot404 := false

	var lastErr error
	for _, tryModel := range candidateOrder {
		payload := map[string]interface{}{
			"model":       tryModel,
			"messages":    messages,
			"temperature": 0.2,
		}
		b, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
		if err != nil {
			return "", tryModel, errors.New(redactAPIKey(err.Error()))
		}
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = errors.New(redactAPIKey(err.Error()))
			return "", tryModel, lastErr
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxLLMRespBytes))
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("API HTTP %d (%s): %s", resp.StatusCode, tryModel, redactAPIKey(string(respBytes)))
			if resp.StatusCode == 404 || resp.StatusCode == 503 || resp.StatusCode == 429 {
				if tryModel == model && resp.StatusCode == 404 {
					preferredGot404 = true
				}
				recordModelCooldown(tryModel, resp.StatusCode, string(respBytes), time.Now())
				continue
			}
			return "", tryModel, lastErr
		}
		var parsed struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(respBytes, &parsed); err != nil || len(parsed.Choices) == 0 {
			return "", tryModel, fmt.Errorf("invalid API response: %s", redactAPIKey(string(respBytes)))
		}
		clearModelCooldown(tryModel)
		// Only persist fallback model permanently when the configured model itself returned 404;
		// transient 429/503 rate limits rely on in-memory cooldown so user preference stays intact.
		if persist404 && preferredGot404 && tryModel != model && strings.ToLower(provider) == "gemini" {
			aiConfigUpdateMu.Lock()
			latest := loadAIConfig()
			latest.Model = tryModel
			saveAIConfig(latest)
			aiConfigUpdateMu.Unlock()
		}
		return parsed.Choices[0].Message.Content, tryModel, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no AI model candidates available")
	}
	return "", model, lastErr
}

// formatAIAgentIdentity derives a crisp human-friendly icon + display name from the underlying provider & model,
// clearly distinguishing Primary vs Backup (Failover) replies on Telegram and Web UI.
func formatAIAgentIdentity(provider, model string, usedFallback bool) (icon string, displayName string) {
	p := strings.ToLower(strings.TrimSpace(provider))
	m := strings.TrimSpace(model)
	ml := strings.ToLower(m)

	switch {
	case p == "gemini" || strings.HasPrefix(ml, "gemini"):
		icon = "✨"
		switch {
		case strings.HasPrefix(ml, "gemini-3.1-flash-lite"):
			displayName = "Gemini 3.1 Flash Lite"
		case strings.HasPrefix(ml, "gemini-3-flash"):
			displayName = "Gemini 3 Flash"
		case strings.HasPrefix(ml, "gemini-2.5-flash"):
			displayName = "Gemini 2.5 Flash"
		case strings.HasPrefix(ml, "gemini-2.5-pro"):
			displayName = "Gemini 2.5 Pro"
		case ml == "gemini-flash-latest":
			displayName = "Gemini Flash"
		case m != "":
			displayName = "Gemini (" + m + ")"
		default:
			displayName = "Gemini"
		}
	case p == "deepseek" || strings.HasPrefix(ml, "deepseek"):
		icon = "🐋"
		switch {
		case ml == "deepseek-chat" || strings.Contains(ml, "v3"):
			displayName = "DeepSeek V3"
		case ml == "deepseek-reasoner" || strings.Contains(ml, "r1"):
			displayName = "DeepSeek R1"
		case m != "":
			displayName = "DeepSeek (" + m + ")"
		default:
			displayName = "DeepSeek"
		}
	case p == "openai" || strings.HasPrefix(ml, "gpt-") || strings.HasPrefix(ml, "o1") || strings.HasPrefix(ml, "o3"):
		icon = "🧠"
		switch ml {
		case "gpt-4o-mini":
			displayName = "GPT-4o mini"
		case "gpt-4o":
			displayName = "GPT-4o"
		default:
			if m != "" {
				displayName = "OpenAI " + m
			} else {
				displayName = "OpenAI"
			}
		}
	case p == "anthropic" || strings.HasPrefix(ml, "claude"):
		icon = "🟠"
		if m != "" {
			displayName = "Claude (" + m + ")"
		} else {
			displayName = "Claude"
		}
	case p == "groq":
		icon = "⚡"
		if m != "" {
			displayName = "Groq (" + m + ")"
		} else {
			displayName = "Groq"
		}
	case p == "openrouter":
		icon = "🌐"
		if m != "" {
			displayName = "OpenRouter (" + m + ")"
		} else {
			displayName = "OpenRouter"
		}
	default:
		icon = "🤖"
		if m != "" {
			displayName = m
		} else if p != "" {
			displayName = strings.ToUpper(p)
		} else {
			displayName = "R3P Root AI"
		}
	}

	if usedFallback {
		displayName += " · Dự phòng"
	}
	return icon, displayName
}

func formatTelegramAgentHeader(provider, model string, usedFallback bool) string {
	icon, name := formatAIAgentIdentity(provider, model, usedFallback)
	return fmt.Sprintf("%s [%s]", icon, name)
}

func callLLMAPIWithMeta(cfg AIConfig, messages []map[string]string) (reply string, usedProvider string, usedModel string, usedFallback bool, err error) {
	primary, backup := resolveAIAgentOrder(cfg)
	var primaryErr error
	if primary.Usable {
		allowCascade := strings.EqualFold(primary.Provider, "gemini")
		reply, usedModel, err := callSingleProviderLLM(primary.Provider, primary.APIKey, primary.BaseURL, primary.Model, messages, allowCascade)
		if err == nil {
			recordAIRuntimeCall(primary.Provider, usedModel, false, "")
			return reply, primary.Provider, usedModel, false, nil
		}
		primaryErr = err
	} else {
		primaryErr = fmt.Errorf("chưa cấu hình API Key cho Agent chính (%s)", primary.Provider)
	}

	if cfg.FallbackEnabled && backup.Usable {
		allowCascade := strings.EqualFold(backup.Provider, "gemini")
		reply, usedModel, fbErr := callSingleProviderLLM(backup.Provider, backup.APIKey, backup.BaseURL, backup.Model, messages, allowCascade)
		if fbErr == nil {
			reason := primaryErr.Error()
			log.Printf("[AI] Primary %s (%s) failed -> auto-failover succeeded on %s %s (%s): %s", primary.SlotID, primary.Provider, backup.SlotID, backup.Provider, usedModel, reason)
			recordAIRuntimeCall(backup.Provider, usedModel, true, reason)
			return reply, backup.Provider, usedModel, true, nil
		}
		return "", "", "", false, fmt.Errorf("Agent chính (%s) lỗi: %v | Agent phụ (%s) lỗi: %v", primary.Provider, primaryErr, backup.Provider, fbErr)
	}
	return "", "", "", false, primaryErr
}

func callLLMAPI(cfg AIConfig, messages []map[string]string) (string, error) {
	reply, _, _, _, err := callLLMAPIWithMeta(cfg, messages)
	return reply, err
}

// Process a text message coming from Telegram Bot (when not a bare URL)
func processTelegramAIChat(text, chatID string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || isBareURLMessage(trimmed) {
		return ""
	}
	cfg := loadAIConfig()
	if !cfg.TelegramAIEnabled {
		return "ℹ️ Tính năng AI qua Telegram đang tạm tắt trong tab Trợ Lý AI."
	}
	activeSessID, _ := getActiveSessionMessages(cfg.ActiveSessionID)

	// Direct root shell command via Telegram (!cmd, /exec cmd, /sh cmd)
	if strings.HasPrefix(trimmed, "!") || strings.HasPrefix(trimmed, "/exec ") || strings.HasPrefix(trimmed, "/sh ") {
		if !cfg.AllowExec {
			return "⛔ Chế độ thực thi lệnh tự động (AllowExec) đang tắt trong cấu hình Trợ Lý AI."
		}
		dlMu.Lock()
		allowedChat := strings.TrimSpace(dlConfig.TelegramAllowedChatId)
		dlMu.Unlock()
		if allowedChat == "" || !isAllowedTelegramChat(allowedChat, chatID) {
			return "⛔ Lệnh shell từ Telegram chỉ cho phép khi đã khóa Allowed Chat ID hợp lệ."
		}
		cmdStr := trimmed
		switch {
		case strings.HasPrefix(cmdStr, "!"):
			cmdStr = strings.TrimPrefix(cmdStr, "!")
		case strings.HasPrefix(cmdStr, "/exec "):
			cmdStr = strings.TrimPrefix(cmdStr, "/exec ")
		case strings.HasPrefix(cmdStr, "/sh "):
			cmdStr = strings.TrimPrefix(cmdStr, "/sh ")
		}
		cmdStr = strings.TrimSpace(cmdStr)
		if cmdStr == "" {
			return "ℹ️ Nhập lệnh sau `!` hoặc `/exec `, ví dụ: `!uptime`"
		}
		appendMessageToSession(activeSessID, AIChatMessage{
			Role:      "user",
			Content:   "📱 [Telegram] " + trimmed,
			Timestamp: time.Now().Format("15:04:05"),
			Source:    "telegram",
		})
		t0 := time.Now()
		out, err := runCmd(25, "sh", "-c", cmdStr)
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
			if out == "" {
				out = err.Error()
			}
		}
		if len(out) > 3000 {
			out = out[:3000] + "\n...(truncated)"
		}
		replyMsg := AIChatMessage{
			Role:       "assistant",
			Content:    fmt.Sprintf("Đã thực thi lệnh từ Telegram (`root@R3P`):\n```\n$ %s\n%s\n```", cmdStr, out),
			Timestamp:  time.Now().Format("15:04:05"),
			Source:     "telegram",
			ToolEvents: []AIToolAction{{Tool: "root_shell", Command: cmdStr, Output: out, Success: err == nil}},
			Commands:   []AICmdLog{{Command: cmdStr, Output: out, ExitCode: exitCode, DurationMs: durMs}},
		}
		appendMessageToSession(activeSessID, replyMsg)
		return fmt.Sprintf("⚡ [R3P Root Shell]\n$ %s\n\n%s", cmdStr, out)
	}

	appendMessageToSession(activeSessID, AIChatMessage{
		Role:      "user",
		Content:   "📱 [Telegram] " + trimmed,
		Timestamp: time.Now().Format("15:04:05"),
		Source:    "telegram",
	})

	if !hasAnyConfiguredAIProvider(cfg) {
		reply := "🤖 R3P AI Agent: Chưa cấu hình API Key trong tab Trợ Lý AI trên Router. Bạn vẫn có thể gửi `!<lệnh>` (ví dụ: `!df -h`, `!uptime`, `!ip -br addr`) qua Telegram để chạy lệnh root trực tiếp, hoặc gửi URL để tải video!"
		appendMessageToSession(activeSessID, AIChatMessage{
			Role:      "assistant",
			Content:   reply,
			Timestamp: time.Now().Format("15:04:05"),
			Source:    "telegram",
		})
		return reply
	}

	if switched, newP, newB, swErr := applyDirectAgentSwitchIfRequested(trimmed); switched {
		cfg = loadAIConfig()
		_, pName := formatAIAgentIdentity(newP.Provider, newP.Model, false)
		_, bName := formatAIAgentIdentity(newB.Provider, newB.Model, false)
		greetPrompt := []map[string]string{
			{"role": "system", "content": fmt.Sprintf("Bạn là %s trên Router R3P. Người dùng vừa gọi bạn lên làm Agent chính thay cho %s (đã lưu cấu hình). Hãy chào ngắn gọn, tự nhiên, dí dỏm bằng tiếng Việt theo đúng tên %s (không nhắc slot1/slot2 hay r3p.db).", pName, bName, pName)},
			{"role": "user", "content": trimmed},
		}
		replyText, usedProv, usedMod, usedFB, callErr := callLLMAPIWithMeta(cfg, greetPrompt)
		if callErr != nil {
			replyText = fmt.Sprintf("❌ Đã chuyển cấu hình sang %s làm Agent chính nhưng gọi API thất bại: %v", pName, callErr)
			usedProv, usedMod, usedFB = newP.Provider, newP.Model, false
		}
		agentIcon, agentDisplayName := formatAIAgentIdentity(usedProv, usedMod, usedFB)
		appendMessageToSession(activeSessID, AIChatMessage{
			Role:         "assistant",
			Content:      replyText,
			Timestamp:    time.Now().Format("15:04:05"),
			Source:       "telegram",
			AgentName:    agentIcon + " " + agentDisplayName,
			Provider:     usedProv,
			Model:        usedMod,
			UsedFallback: usedFB,
		})
		return formatTelegramAgentHeader(usedProv, usedMod, usedFB) + "\n" + replyText
	} else if swErr != "" {
		replyText := "⚠️ Không thể chuyển Agent chính: " + swErr
		appendMessageToSession(activeSessID, AIChatMessage{
			Role:      "assistant",
			Content:   replyText,
			Timestamp: time.Now().Format("15:04:05"),
			Source:    "telegram",
		})
		return replyText
	}

	sysPrompt := buildSystemArchitecturePromptForQuery(cfg.SystemPromptExtra, trimmed)
	llmMsgs := []map[string]string{
		{"role": "system", "content": sysPrompt},
	}
	_, sessMsgs := getActiveSessionMessages(activeSessID)
	startIdx := 0
	if len(sessMsgs) > 10 {
		startIdx = len(sessMsgs) - 10
	}
	for _, m := range sessMsgs[startIdx:] {
		if m.Role == "user" || m.Role == "assistant" {
			llmMsgs = append(llmMsgs, map[string]string{"role": m.Role, "content": m.Content})
		}
	}

	var allToolEvents []AIToolAction
	var allCmdLogs []AICmdLog
	var finalReply string

	// LLM-emitted tool blocks are controlled by AutoExecute. Direct Telegram
	// !/exec/sh commands were already handled above under AllowExec.
	effectiveExec := cfg.AutoExecute
	const maxAgentTurns = 10
	var lastOutputs []string
	var lastEvts []AIToolAction
	primarySlot, _ := resolveAIAgentOrder(cfg)
	lastProvider := primarySlot.Provider
	lastModel := primarySlot.Model
	lastUsedFallback := false
	for turn := 0; turn < maxAgentTurns; turn++ {
		if turn > 0 {
			sendR3pTelegramChatAction(chatID, "typing")
		}
		respText, usedProv, usedMod, usedFB, err := callLLMAPIWithMeta(cfg, llmMsgs)
		if err != nil {
			finalReply = "❌ Lỗi kết nối AI API: " + err.Error()
			lastOutputs = nil
			break
		}
		lastProvider, lastModel, lastUsedFallback = usedProv, usedMod, usedFB
		evts, logs, outputs, cleaned := executeAIToolBlocksForChat(respText, effectiveExec, chatID)
		allToolEvents = append(allToolEvents, evts...)
		allCmdLogs = append(allCmdLogs, logs...)
		finalReply = cleaned
		lastOutputs = outputs
		lastEvts = evts
		if len(outputs) == 0 {
			break
		}
		cfg = loadAIConfig()
		llmMsgs = append(llmMsgs,
			map[string]string{"role": "assistant", "content": respText},
			map[string]string{"role": "user", "content": buildToolFollowupPrompt(outputs, evts, turn == maxAgentTurns-1)},
		)
	}
	// If the final tool turn still emitted tool calls, synthesize a clean final answer without tools.
	if len(lastOutputs) > 0 {
		sendR3pTelegramChatAction(chatID, "typing")
		if synthResp, usedProv, usedMod, usedFB, err := callLLMAPIWithMeta(cfg, llmMsgs); err == nil {
			lastProvider, lastModel, lastUsedFallback = usedProv, usedMod, usedFB
			if cleanedSynth := stripAllAIToolTags(synthResp); cleanedSynth != "" {
				finalReply = cleanedSynth
			}
		} else if strings.TrimSpace(finalReply) == "" {
			finalReply = strings.Join(lastOutputs, "\n")
		}
		_ = lastEvts
	}
	if strings.TrimSpace(finalReply) == "" {
		finalReply = "✅ Đã thực thi yêu cầu trên Router R3P."
	}
	agentIcon, agentDisplayName := formatAIAgentIdentity(lastProvider, lastModel, lastUsedFallback)
	appendMessageToSession(activeSessID, AIChatMessage{
		Role:         "assistant",
		Content:      finalReply,
		Timestamp:    time.Now().Format("15:04:05"),
		Source:       "telegram",
		AgentName:    agentIcon + " " + agentDisplayName,
		Provider:     lastProvider,
		Model:        lastModel,
		UsedFallback: lastUsedFallback,
		ToolEvents:   allToolEvents,
		Commands:     allCmdLogs,
	})
	return formatTelegramAgentHeader(lastProvider, lastModel, lastUsedFallback) + "\n" + finalReply
}

// GET / PUT /api/v1/ai/config
func handleAIConfig(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		cfg := loadAIConfig()
		safeCfg := cfg
		safeCfg.APIKey = ""
		safeCfg.FallbackAPIKey = ""
		aiMu.Lock()
		sessions := cloneAISessions(loadAISessionsLocked())
		aiMu.Unlock()
		activeID, hist := getActiveSessionMessages(cfg.ActiveSessionID)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"config":                  safeCfg,
			"provider":                cfg.Provider,
			"api_key_configured":      cfg.HasAPIKey,
			"has_api_key":             cfg.HasAPIKey,
			"api_key_masked":          cfg.APIKeyMasked,
			"base_url":                cfg.BaseURL,
			"model":                   cfg.Model,
			"image_edit_enabled":      cfg.ImageEditEnabled,
			"image_model":             cfg.ImageModel,
			"fallback_enabled":        cfg.FallbackEnabled,
			"fallback_provider":       cfg.FallbackProvider,
			"has_fallback_api_key":    cfg.HasFallbackAPIKey,
			"fallback_api_key_masked": cfg.FallbackAPIKeyMasked,
			"fallback_base_url":       cfg.FallbackBaseURL,
			"fallback_model":          cfg.FallbackModel,
			"primary_slot":            cfg.PrimarySlot,
			"runtime_status":          getAIRuntimeStatus(),
			"auto_execute":            cfg.AutoExecute,
			"allow_exec":              cfg.AllowExec,
			"telegram_ai_enabled":     cfg.TelegramAIEnabled,
			"auto_remember":           cfg.AutoRemember,
			"active_session_id":       activeID,
			"system_prompt_extra":     cfg.SystemPromptExtra,
			"system_note":             cfg.SystemNote,
			"system_context":          buildLightweightSystemContext(cfg.SystemPromptExtra),
			"blueprint_path":          aiBlueprintFile,
			"memories":                loadAIMemories(),
			"sessions":                sessions,
			"history":                 hist,
		})

	case http.MethodPut:
		aiConfigUpdateMu.Lock()
		defer aiConfigUpdateMu.Unlock()

		var body struct {
			Provider          string `json:"provider"`
			APIKey            string `json:"api_key"`
			ClearKey          bool   `json:"clear_key"`
			BaseURL           string `json:"base_url"`
			Model             string `json:"model"`
			ImageEditEnabled  *bool  `json:"image_edit_enabled"`
			ImageModel        string `json:"image_model"`
			FallbackEnabled   *bool  `json:"fallback_enabled"`
			FallbackProvider  string `json:"fallback_provider"`
			FallbackAPIKey    string `json:"fallback_api_key"`
			ClearFallbackKey  bool   `json:"clear_fallback_key"`
			FallbackBaseURL   string `json:"fallback_base_url"`
			FallbackModel     string `json:"fallback_model"`
			PrimarySlot       string `json:"primary_slot"`
			AutoExecute       *bool  `json:"auto_execute"`
			AllowExec         *bool  `json:"allow_exec"`
			TelegramAIEnabled *bool  `json:"telegram_ai_enabled"`
			AutoRemember      *bool  `json:"auto_remember"`
			ActiveSessionID   string `json:"active_session_id"`
			SystemPromptExtra string `json:"system_prompt_extra"`
			SystemNote        string `json:"system_note"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		if strings.TrimSpace(body.BaseURL) != "" {
			if err := validateAIBaseURL(body.BaseURL); err != nil {
				writeJSON(w, http.StatusBadRequest, false, err.Error())
				return
			}
		}
		if strings.TrimSpace(body.FallbackBaseURL) != "" {
			if err := validateAIBaseURL(body.FallbackBaseURL); err != nil {
				writeJSON(w, http.StatusBadRequest, false, "fallback "+err.Error())
				return
			}
		}
		cfg := loadAIConfig()
		prevProvider := cfg.Provider
		if body.Provider != "" {
			cfg.Provider = body.Provider
		}
		if body.ClearKey {
			cfg.APIKey = ""
		} else if strings.TrimSpace(body.APIKey) != "" && !strings.Contains(body.APIKey, "••••") {
			cfg.APIKey = strings.TrimSpace(body.APIKey)
		}
		if strings.TrimSpace(body.BaseURL) != "" && body.Provider == prevProvider {
			cfg.BaseURL = strings.TrimSpace(body.BaseURL)
		} else if strings.TrimSpace(body.BaseURL) != "" && body.BaseURL != defaultBaseURLForProvider(prevProvider) {
			cfg.BaseURL = strings.TrimSpace(body.BaseURL)
		} else {
			cfg.BaseURL = defaultBaseURLForProvider(cfg.Provider)
		}
		if strings.TrimSpace(body.Model) != "" {
			cfg.Model = strings.TrimSpace(body.Model)
		} else {
			cfg.Model = defaultModelForProvider(cfg.Provider)
		}
		if body.ImageEditEnabled != nil {
			cfg.ImageEditEnabled = *body.ImageEditEnabled
		}
		if strings.TrimSpace(body.ImageModel) != "" {
			cfg.ImageModel = strings.TrimSpace(body.ImageModel)
		} else if strings.TrimSpace(cfg.ImageModel) == "" {
			cfg.ImageModel = defaultGeminiImageModel
		}
		// Secondary / Backup AI provider (e.g. DeepSeek)
		if body.FallbackEnabled != nil {
			cfg.FallbackEnabled = *body.FallbackEnabled
		}
		prevFbProvider := cfg.FallbackProvider
		if strings.TrimSpace(body.FallbackProvider) != "" {
			cfg.FallbackProvider = strings.TrimSpace(body.FallbackProvider)
		}
		if body.ClearFallbackKey {
			cfg.FallbackAPIKey = ""
		} else if strings.TrimSpace(body.FallbackAPIKey) != "" && !strings.Contains(body.FallbackAPIKey, "••••") {
			cfg.FallbackAPIKey = strings.TrimSpace(body.FallbackAPIKey)
		}
		if strings.TrimSpace(body.FallbackBaseURL) != "" && cfg.FallbackProvider == prevFbProvider {
			cfg.FallbackBaseURL = strings.TrimSpace(body.FallbackBaseURL)
		} else if strings.TrimSpace(body.FallbackBaseURL) != "" && body.FallbackBaseURL != defaultBaseURLForProvider(prevFbProvider) {
			cfg.FallbackBaseURL = strings.TrimSpace(body.FallbackBaseURL)
		} else {
			cfg.FallbackBaseURL = defaultBaseURLForProvider(cfg.FallbackProvider)
		}
		if strings.TrimSpace(body.FallbackModel) != "" {
			cfg.FallbackModel = strings.TrimSpace(body.FallbackModel)
		} else {
			cfg.FallbackModel = defaultModelForProvider(cfg.FallbackProvider)
		}
		if strings.TrimSpace(body.PrimarySlot) != "" {
			cfg.PrimarySlot = normalizePrimarySlot(body.PrimarySlot)
		} else {
			cfg.PrimarySlot = normalizePrimarySlot(cfg.PrimarySlot)
		}
		// AllowExec (direct !/sh commands) and AutoExecute (LLM-emitted tool
		// blocks) are independent server-side gates.
		applyAIExecutionSettings(&cfg, body.AutoExecute, body.AllowExec)
		if body.TelegramAIEnabled != nil {
			cfg.TelegramAIEnabled = *body.TelegramAIEnabled
		}
		if body.AutoRemember != nil {
			cfg.AutoRemember = *body.AutoRemember
		}
		if strings.TrimSpace(body.ActiveSessionID) != "" {
			cfg.ActiveSessionID = strings.TrimSpace(body.ActiveSessionID)
		}
		note := strings.TrimSpace(body.SystemNote)
		if note == "" {
			note = strings.TrimSpace(body.SystemPromptExtra)
		}
		cfg.SystemNote = note
		cfg.SystemPromptExtra = note
		saveAIConfig(cfg)
		updated := loadAIConfig()
		updated.APIKey = ""
		updated.FallbackAPIKey = ""
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"saved":                   true,
			"config":                  updated,
			"provider":                updated.Provider,
			"api_key_configured":      updated.HasAPIKey,
			"has_api_key":             updated.HasAPIKey,
			"api_key_masked":          updated.APIKeyMasked,
			"base_url":                updated.BaseURL,
			"model":                   updated.Model,
			"image_edit_enabled":      updated.ImageEditEnabled,
			"image_model":             updated.ImageModel,
			"fallback_enabled":        updated.FallbackEnabled,
			"fallback_provider":       updated.FallbackProvider,
			"has_fallback_api_key":    updated.HasFallbackAPIKey,
			"fallback_api_key_masked": updated.FallbackAPIKeyMasked,
			"fallback_base_url":       updated.FallbackBaseURL,
			"fallback_model":          updated.FallbackModel,
			"primary_slot":            updated.PrimarySlot,
			"runtime_status":          getAIRuntimeStatus(),
			"auto_execute":            updated.AutoExecute,
			"allow_exec":              updated.AllowExec,
			"telegram_ai_enabled":     updated.TelegramAIEnabled,
			"auto_remember":           updated.AutoRemember,
			"active_session_id":       updated.ActiveSessionID,
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// POST /api/v1/ai/test — test primary or fallback AI provider connection cleanly
func handleAITestProvider(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		Role     string `json:"role"` // "primary" or "fallback"
		Provider string `json:"provider"`
		APIKey   string `json:"api_key"`
		BaseURL  string `json:"base_url"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
		return
	}
	cfg := loadAIConfig()
	role := strings.ToLower(strings.TrimSpace(body.Role))
	if role != "fallback" {
		role = "primary"
	}
	provider := strings.TrimSpace(body.Provider)
	apiKey := strings.TrimSpace(body.APIKey)
	baseURL := strings.TrimSpace(body.BaseURL)
	model := strings.TrimSpace(body.Model)
	if role == "fallback" {
		if provider == "" {
			provider = cfg.FallbackProvider
		}
		if apiKey == "" || strings.Contains(apiKey, "••••") {
			apiKey = cfg.FallbackAPIKey
		}
		if baseURL == "" {
			baseURL = cfg.FallbackBaseURL
		}
		if model == "" {
			model = cfg.FallbackModel
		}
	} else {
		if provider == "" {
			provider = cfg.Provider
		}
		if apiKey == "" || strings.Contains(apiKey, "••••") {
			apiKey = cfg.APIKey
		}
		if baseURL == "" {
			baseURL = cfg.BaseURL
		}
		if model == "" {
			model = cfg.Model
		}
	}
	if apiKey == "" && !isLocalAIBaseURL(baseURL) {
		writeJSON(w, http.StatusBadRequest, false, fmt.Sprintf("chưa có API Key cho API %s (%s)", role, provider))
		return
	}
	t0 := time.Now()
	reply, usedModel, err := callSingleProviderLLM(provider, apiKey, baseURL, model, []map[string]string{
		{"role": "user", "content": "Reply with exactly: OK"},
	}, false)
	ms := time.Since(t0).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, false, fmt.Sprintf("Kết nối %s (%s) thất bại (%dms): %v", provider, model, ms, err))
		return
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"role":       role,
		"provider":   provider,
		"model":      usedModel,
		"latency_ms": ms,
		"reply":      strings.TrimSpace(reply),
	})
}

// GET / POST / DELETE /api/v1/ai/memory
func handleAIMemory(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"memories": loadAIMemories(),
		})
	case http.MethodPost:
		var body struct {
			Category string `json:"category"`
			Content  string `json:"content"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil || strings.TrimSpace(body.Content) == "" {
			writeJSON(w, http.StatusBadRequest, false, "Nội dung ghi nhớ không được để trống")
			return
		}
		entry := addAIMemoryEntry(body.Category, body.Content)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"entry":    entry,
			"memories": loadAIMemories(),
		})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		aiMu.Lock()
		_ = loadAIMemoriesLocked()
		if id == "" || id == "all" {
			aiMemories = []AIMemoryEntry{}
		} else {
			var kept []AIMemoryEntry
			for _, m := range aiMemories {
				if m.ID != id {
					kept = append(kept, m)
				}
			}
			aiMemories = kept
		}
		saveAIMemoriesLocked()
		res := append([]AIMemoryEntry{}, aiMemories...)
		aiMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"memories": res,
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// GET / POST / PUT / DELETE /api/v1/ai/sessions
func handleAISessions(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		cfg := loadAIConfig()
		aiMu.Lock()
		sessions := cloneAISessions(loadAISessionsLocked())
		aiMu.Unlock()
		activeID, msgs := getActiveSessionMessages(cfg.ActiveSessionID)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"active_session_id": activeID,
			"sessions":          sessions,
			"history":           msgs,
		})

	case http.MethodPost:
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
		title := strings.TrimSpace(body.Title)
		if title == "" {
			title = "Phiên Mới (" + time.Now().Format("15:04") + ")"
		}
		newID := fmt.Sprintf("sess-%d", time.Now().UnixNano()/1e6)
		nowStr := time.Now().Format("2006-01-02 15:04")
		newSess := AIChatSession{
			ID:        newID,
			Title:     title,
			CreatedAt: nowStr,
			UpdatedAt: nowStr,
			Messages:  defaultWelcomeMessages(),
		}
		aiMu.Lock()
		_ = loadAISessionsLocked()
		aiSessions = append([]AIChatSession{newSess}, aiSessions...)
		saveAISessionsLocked()
		sessionsCopy := cloneAISessions(aiSessions)
		aiMu.Unlock()

		cfg := loadAIConfig()
		cfg.ActiveSessionID = newID
		saveAIConfig(cfg)

		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"active_session_id": newID,
			"session":           newSess,
			"sessions":          sessionsCopy,
			"history":           newSess.Messages,
		})

	case http.MethodPut:
		var body struct {
			SessionID string `json:"session_id"`
			Title     string `json:"title"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || strings.TrimSpace(body.SessionID) == "" {
			writeJSON(w, http.StatusBadRequest, false, "session_id is required")
			return
		}
		sid := strings.TrimSpace(body.SessionID)
		aiMu.Lock()
		_ = loadAISessionsLocked()
		if strings.TrimSpace(body.Title) != "" {
			for i := range aiSessions {
				if aiSessions[i].ID == sid {
					aiSessions[i].Title = strings.TrimSpace(body.Title)
					break
				}
			}
			saveAISessionsLocked()
		}
		sessionsCopy := cloneAISessions(aiSessions)
		aiMu.Unlock()

		cfg := loadAIConfig()
		cfg.ActiveSessionID = sid
		saveAIConfig(cfg)
		activeID, msgs := getActiveSessionMessages(sid)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"active_session_id": activeID,
			"sessions":          sessionsCopy,
			"history":           msgs,
		})

	case http.MethodDelete:
		sid := strings.TrimSpace(r.URL.Query().Get("id"))
		aiMu.Lock()
		_ = loadAISessionsLocked()
		var kept []AIChatSession
		for _, s := range aiSessions {
			if s.ID != sid {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			nowStr := time.Now().Format("2006-01-02 15:04")
			kept = []AIChatSession{{
				ID:        "default",
				Title:     "Phiên Điều Khiển Chính",
				CreatedAt: nowStr,
				UpdatedAt: nowStr,
				Messages:  defaultWelcomeMessages(),
			}}
		}
		aiSessions = kept
		saveAISessionsLocked()
		nextActive := aiSessions[0].ID
		sessionsCopy := cloneAISessions(aiSessions)
		msgsCopy := append([]AIChatMessage{}, aiSessions[0].Messages...)
		aiMu.Unlock()

		cfg := loadAIConfig()
		cfg.ActiveSessionID = nextActive
		saveAIConfig(cfg)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"active_session_id": nextActive,
			"sessions":          sessionsCopy,
			"history":           msgsCopy,
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// GET / PUT /api/v1/ai/blueprint
func handleAIBlueprint(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		content := ensureSystemBlueprintFile()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"path":    aiBlueprintFile,
			"content": content,
		})
	case http.MethodPut:
		var body struct {
			Content string `json:"content"`
			Reset   bool   `json:"reset"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 131072)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		content := body.Content
		if body.Reset || strings.TrimSpace(content) == "" {
			content = defaultSystemBlueprintMD
			writeSystemBlueprintToStorage(content, currentSystemBlueprintRev, false)
		} else {
			writeSystemBlueprintToStorage(content, currentSystemBlueprintRev, true)
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"saved":   true,
			"path":    aiBlueprintFile,
			"content": content,
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// GET / PUT / POST / DELETE /api/v1/ai/quick-commands
func handleAIQuickCommands(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		var parsed map[string]interface{}
		if !settingsDBLoadJSON(bucketCollections, "ai_quick_commands", aiQuickCommandsFile, &parsed) || len(parsed) == 0 {
			var defMap map[string]interface{}
			_ = json.Unmarshal([]byte(defaultQuickCommandsJSON), &defMap)
			writeJSON(w, http.StatusOK, true, map[string]interface{}{
				"commands": defMap,
				"custom":   false,
			})
			return
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"commands": parsed,
			"custom":   true,
		})
	case http.MethodPut, http.MethodPost:
		var body struct {
			Commands map[string]interface{} `json:"commands"`
			Reset    bool                   `json:"reset"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 262144)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		if body.Reset {
			_ = settingsDBDelete(bucketCollections, "ai_quick_commands")
			_ = os.Remove(aiQuickCommandsFile)
			var defMap map[string]interface{}
			_ = json.Unmarshal([]byte(defaultQuickCommandsJSON), &defMap)
			writeJSON(w, http.StatusOK, true, map[string]interface{}{
				"saved":    true,
				"reset":    true,
				"commands": defMap,
			})
			return
		}
		if body.Commands == nil {
			writeJSON(w, http.StatusBadRequest, false, "missing commands")
			return
		}
		if err := settingsDBSaveJSON(bucketCollections, "ai_quick_commands", aiQuickCommandsFile, 0644, body.Commands); err != nil {
			writeJSON(w, http.StatusInternalServerError, false, "failed to save commands: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"saved":    true,
			"commands": body.Commands,
		})
	case http.MethodDelete:
		_ = settingsDBDelete(bucketCollections, "ai_quick_commands")
		_ = os.Remove(aiQuickCommandsFile)
		var defMap map[string]interface{}
		_ = json.Unmarshal([]byte(defaultQuickCommandsJSON), &defMap)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"deleted":  true,
			"commands": defMap,
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// POST / DELETE /api/v1/ai/chat
func handleAIChat(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	cfg := loadAIConfig()
	activeSessID, _ := getActiveSessionMessages(cfg.ActiveSessionID)

	if r.Method == http.MethodDelete {
		aiMu.Lock()
		_ = loadAISessionsLocked()
		for i := range aiSessions {
			if aiSessions[i].ID == activeSessID {
				aiSessions[i].Messages = defaultWelcomeMessages()
				aiSessions[i].UpdatedAt = time.Now().Format("2006-01-02 15:04")
				break
			}
		}
		saveAISessionsLocked()
		sessionsCopy := cloneAISessions(aiSessions)
		aiMu.Unlock()
		_, hist := getActiveSessionMessages(activeSessID)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"cleared":  true,
			"history":  hist,
			"sessions": sessionsCopy,
		})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}

	var body struct {
		SessionID    string     `json:"session_id"`
		Message      string     `json:"message"`
		Execute      *bool      `json:"execute"`
		BrowserReply string     `json:"browser_reply"`
		PrevCommands []AICmdLog `json:"prev_commands"`
		BridgeTurn   int        `json:"bridge_turn"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
		return
	}
	if strings.TrimSpace(body.SessionID) != "" {
		activeSessID = strings.TrimSpace(body.SessionID)
	}

	// Server policy is the upper bound: the request's legacy execute flag can
	// only restrict, never enable. Direct !/sh commands follow AllowExec;
	// LLM-emitted tool blocks follow AutoExecute.
	autoExec := aiAutoExecutionAllowed(cfg, body.Execute)
	directExec := aiDirectExecutionAllowed(cfg, body.Execute)

	// Browser-Bridged AI Continuation
	if strings.TrimSpace(body.BrowserReply) != "" {
		respText := strings.TrimSpace(body.BrowserReply)
		allToolEvents, newCmdLogs, cmdOutputs, cleanReply := executeAIToolBlocks(respText, autoExec)
		var allCmdLogs []AICmdLog
		allCmdLogs = append(allCmdLogs, body.PrevCommands...)
		allCmdLogs = append(allCmdLogs, newCmdLogs...)

		if len(cmdOutputs) > 0 && body.BridgeTurn < 6 && (len(body.PrevCommands) == 0 || body.BridgeTurn > 0) {
			writeJSON(w, http.StatusOK, true, map[string]interface{}{
				"needs_browser_followup": true,
				"bridge_turn":            body.BridgeTurn + 1,
				"commands":               allCmdLogs,
				"tool_events":            allToolEvents,
				"followup_user_prompt":   buildToolFollowupPrompt(cmdOutputs, allToolEvents, body.BridgeTurn >= 5),
			})
			return
		}

		if cleanReply == "" {
			cleanReply = "Đã thực thi lệnh hệ thống trên Router (`root@R3P`)."
		}
		replyMsg := AIChatMessage{
			Role:       "assistant",
			Content:    cleanReply,
			Timestamp:  time.Now().Format("15:04:05"),
			Source:     "web",
			ToolEvents: allToolEvents,
			Commands:   allCmdLogs,
		}
		histCopy := appendMessageToSession(activeSessID, replyMsg)
		aiMu.Lock()
		sessionsCopy := cloneAISessions(loadAISessionsLocked())
		aiMu.Unlock()

		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"reply":       replyMsg,
			"tool_events": allToolEvents,
			"commands":    allCmdLogs,
			"history":     histCopy,
			"sessions":    sessionsCopy,
			"memories":    loadAIMemories(),
		})
		return
	}

	userMsg := strings.TrimSpace(body.Message)
	if userMsg == "" {
		writeJSON(w, http.StatusBadRequest, false, "empty message")
		return
	}

	// Filter bare URL messages: route directly to R3P Downloader without cluttering AI chat
	if isBareURLMessage(userMsg) {
		urls := urlExtractRegex.FindAllString(userMsg, 5)
		var queuedIDs []string
		for _, u := range urls {
			if job, _, err := enqueueR3pJob(u, "ai_url_filter", "", "", false); err == nil && job != nil {
				queuedIDs = append(queuedIDs, "#"+job.ID)
			}
		}
		_, histCopy := getActiveSessionMessages(activeSessID)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"filtered_url": true,
			"message":      "Đã chuyển thẳng URL sang R3P Downloader (" + strings.Join(queuedIDs, ", ") + ") và lọc khỏi cửa sổ giao tiếp AI.",
			"history":      histCopy,
		})
		return
	}

	appendMessageToSession(activeSessID, AIChatMessage{
		Role:      "user",
		Content:   userMsg,
		Timestamp: time.Now().Format("15:04:05"),
		Source:    "web",
	})

	// Direct root shell command mode (!cmd, /exec cmd, /sh cmd)
	if strings.HasPrefix(userMsg, "!") || strings.HasPrefix(userMsg, "/exec ") || strings.HasPrefix(userMsg, "/sh ") {
		if !directExec {
			replyMsg := AIChatMessage{
				Role:      "assistant",
				Content:   "⛔ Chế độ tự động thực thi lệnh đang tắt. Bật AllowExec trong cấu hình Trợ Lý AI để chạy lệnh trực tiếp.",
				Timestamp: time.Now().Format("15:04:05"),
				Source:    "web",
			}
			histCopy := appendMessageToSession(activeSessID, replyMsg)
			writeJSON(w, http.StatusOK, true, map[string]interface{}{
				"reply":   replyMsg,
				"history": histCopy,
			})
			return
		}
		cmdStr := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(userMsg, "!"), "/exec "), "/sh "))
		t0 := time.Now()
		out, err := runCmd(25, "sh", "-c", cmdStr)
		durMs := time.Since(t0).Milliseconds()
		exitCode := 0
		if err != nil {
			exitCode = 1
			if out == "" {
				out = err.Error()
			}
		}
		reply := "Đã thực thi lệnh trực tiếp trên Router (`root@R3P`):"
		action := AIToolAction{Tool: "root_shell", Command: cmdStr, Output: out, Success: err == nil}
		cmdLog := AICmdLog{Command: cmdStr, Output: out, ExitCode: exitCode, DurationMs: durMs}
		replyMsg := AIChatMessage{
			Role:       "assistant",
			Content:    reply,
			Timestamp:  time.Now().Format("15:04:05"),
			Source:     "web",
			ToolEvents: []AIToolAction{action},
			Commands:   []AICmdLog{cmdLog},
		}
		histCopy := appendMessageToSession(activeSessID, replyMsg)
		aiMu.Lock()
		sessionsCopy := cloneAISessions(loadAISessionsLocked())
		aiMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"reply":       replyMsg,
			"tool_events": []AIToolAction{action},
			"commands":    []AICmdLog{cmdLog},
			"history":     histCopy,
			"sessions":    sessionsCopy,
		})
		return
	}
	if !hasAnyConfiguredAIProvider(cfg) {
		t0 := time.Now()
		out, _ := runCmd(5, "sh", "-c", "uptime; df -h /overlay /mnt/sda1 2>/dev/null; ip -br addr")
		durMs := time.Since(t0).Milliseconds()
		replyText := fmt.Sprintf("Chưa cấu hình **API Key** cho nhà cung cấp AI (**%s**). Hãy nhập API Key ở khung **Cấu Hình Nhúng API Cho AI Agent** phía trên rồi bấm **Lưu Cấu Hình API**.\n\n💡 *Mẹo:* Ngay cả khi chưa nhập API Key, bạn có thể bấm vào **Bảng Lệnh Kiểm Tra & Cài Đặt Có Sẵn** ở cột bên trái hoặc gõ `!<lệnh>` để chạy lệnh trực tiếp với quyền `root`!", strings.ToUpper(cfg.Provider))
		cmdLog := AICmdLog{Command: "uptime && df -h && ip -br addr", Output: out, ExitCode: 0, DurationMs: durMs}
		replyMsg := AIChatMessage{
			Role:      "assistant",
			Content:   replyText,
			Timestamp: time.Now().Format("15:04:05"),
			Source:    "web",
			Commands:  []AICmdLog{cmdLog},
		}
		histCopy := appendMessageToSession(activeSessID, replyMsg)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"reply":   replyMsg,
			"history": histCopy,
		})
		return
	}

	if switched, newP, newB, swErr := applyDirectAgentSwitchIfRequested(userMsg); switched {
		cfg = loadAIConfig()
		_, pName := formatAIAgentIdentity(newP.Provider, newP.Model, false)
		_, bName := formatAIAgentIdentity(newB.Provider, newB.Model, false)
		greetPrompt := []map[string]string{
			{"role": "system", "content": fmt.Sprintf("Bạn là %s trên Router R3P. Người dùng vừa gọi bạn lên làm Agent chính thay cho %s (đã lưu cấu hình). Hãy chào ngắn gọn, tự nhiên, dí dỏm bằng tiếng Việt theo đúng tên %s (không nhắc slot1/slot2 hay r3p.db).", pName, bName, pName)},
			{"role": "user", "content": userMsg},
		}
		replyText, usedProv, usedMod, usedFB, callErr := callLLMAPIWithMeta(cfg, greetPrompt)
		if callErr != nil {
			replyText = fmt.Sprintf("❌ Đã chuyển cấu hình sang %s làm Agent chính nhưng gọi API thất bại: %v", pName, callErr)
			usedProv, usedMod, usedFB = newP.Provider, newP.Model, false
		}
		icon, name := formatAIAgentIdentity(usedProv, usedMod, usedFB)
		replyMsg := AIChatMessage{
			Role:         "assistant",
			Content:      replyText,
			Timestamp:    time.Now().Format("15:04:05"),
			Source:       "web",
			AgentName:    icon + " " + name,
			Provider:     usedProv,
			Model:        usedMod,
			UsedFallback: usedFB,
		}
		histCopy := appendMessageToSession(activeSessID, replyMsg)
		aiMu.Lock()
		sessionsCopy := cloneAISessions(loadAISessionsLocked())
		aiMu.Unlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"reply":          replyMsg,
			"history":        histCopy,
			"sessions":       sessionsCopy,
			"runtime_status": getAIRuntimeStatus(),
		})
		return
	} else if swErr != "" {
		replyMsg := AIChatMessage{
			Role:      "assistant",
			Content:   "⚠️ Không thể chuyển Agent chính: " + swErr,
			Timestamp: time.Now().Format("15:04:05"),
			Source:    "web",
		}
		histCopy := appendMessageToSession(activeSessID, replyMsg)
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"reply":   replyMsg,
			"history": histCopy,
		})
		return
	}

	sysPrompt := buildSystemArchitecturePromptForQuery(cfg.SystemPromptExtra, userMsg)
	llmMsgs := []map[string]string{
		{"role": "system", "content": sysPrompt},
	}
	_, sessMsgs := getActiveSessionMessages(activeSessID)
	startIdx := 0
	if len(sessMsgs) > 12 {
		startIdx = len(sessMsgs) - 12
	}
	for _, m := range sessMsgs[startIdx:] {
		if m.Role == "user" || m.Role == "assistant" {
			llmMsgs = append(llmMsgs, map[string]string{"role": m.Role, "content": m.Content})
		}
	}

	var allToolEvents []AIToolAction
	var allCmdLogs []AICmdLog
	var finalReply string

	const maxWebAgentTurns = 10
	var lastWebOutputs []string
	primaryWebSlot, _ := resolveAIAgentOrder(cfg)
	webLastProvider := primaryWebSlot.Provider
	webLastModel := primaryWebSlot.Model
	webLastUsedFallback := false
	for turn := 0; turn < maxWebAgentTurns; turn++ {
		respText, usedProv, usedMod, usedFB, err := callLLMAPIWithMeta(cfg, llmMsgs)
		if err != nil {
			errStr := err.Error()
			isNativeAnthropic := strings.ToLower(primaryWebSlot.Provider) == "anthropic" && !strings.Contains(primaryWebSlot.BaseURL, "/openai")
			if turn == 0 && !isNativeAnthropic && (strings.Contains(errStr, "dial tcp") || strings.Contains(errStr, "lookup ") || strings.Contains(errStr, "server misbehaving") || strings.Contains(errStr, "network is unreachable") || strings.Contains(errStr, "i/o timeout")) {
				baseURL := strings.TrimRight(strings.TrimSpace(primaryWebSlot.BaseURL), "/")
				if baseURL == "" {
					baseURL = defaultBaseURLForProvider(primaryWebSlot.Provider)
				}
				endpoint := baseURL
				if !strings.HasSuffix(endpoint, "/chat/completions") {
					endpoint += "/chat/completions"
				}
				writeJSON(w, http.StatusOK, true, map[string]interface{}{
					"needs_browser_bridge": true,
					"bridge_turn":          body.BridgeTurn + 1,
					"bridge": map[string]interface{}{
						"provider": primaryWebSlot.Provider,
						"endpoint": endpoint,
						"model":    primaryWebSlot.Model,
						"messages": llmMsgs,
					},
				})
				return
			}
			finalReply = "❌ Lỗi kết nối AI API: `" + errStr + "`\nHãy kiểm tra lại kết nối Internet của Router và API Key ở khung cài đặt phía trên."
			lastWebOutputs = nil
			break
		}
		webLastProvider, webLastModel, webLastUsedFallback = usedProv, usedMod, usedFB
		evts, logs, outputs, cleaned := executeAIToolBlocks(respText, autoExec)
		allToolEvents = append(allToolEvents, evts...)
		allCmdLogs = append(allCmdLogs, logs...)
		finalReply = cleaned
		lastWebOutputs = outputs
		if len(outputs) == 0 {
			break
		}
		cfg = loadAIConfig()
		llmMsgs = append(llmMsgs,
			map[string]string{"role": "assistant", "content": respText},
			map[string]string{"role": "user", "content": buildToolFollowupPrompt(outputs, evts, turn == maxWebAgentTurns-1)},
		)
	}
	if len(lastWebOutputs) > 0 {
		if synthResp, usedProv, usedMod, usedFB, err := callLLMAPIWithMeta(cfg, llmMsgs); err == nil {
			webLastProvider, webLastModel, webLastUsedFallback = usedProv, usedMod, usedFB
			if cleanedSynth := stripAllAIToolTags(synthResp); cleanedSynth != "" {
				finalReply = cleanedSynth
			}
		}
	}

	if strings.TrimSpace(finalReply) == "" {
		finalReply = "Đã thực thi yêu cầu hệ thống trên Router (`root@R3P`)."
	}

	webAgentIcon, webAgentName := formatAIAgentIdentity(webLastProvider, webLastModel, webLastUsedFallback)
	replyMsg := AIChatMessage{
		Role:         "assistant",
		Content:      finalReply,
		Timestamp:    time.Now().Format("15:04:05"),
		Source:       "web",
		AgentName:    webAgentIcon + " " + webAgentName,
		Provider:     webLastProvider,
		Model:        webLastModel,
		UsedFallback: webLastUsedFallback,
		ToolEvents:   allToolEvents,
		Commands:     allCmdLogs,
	}

	histCopy := appendMessageToSession(activeSessID, replyMsg)
	aiMu.Lock()
	sessionsCopy := cloneAISessions(loadAISessionsLocked())
	aiMu.Unlock()

	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"reply":          replyMsg,
		"tool_events":    allToolEvents,
		"commands":       allCmdLogs,
		"history":        histCopy,
		"sessions":       sessionsCopy,
		"memories":       loadAIMemories(),
		"runtime_status": getAIRuntimeStatus(),
	})
}
