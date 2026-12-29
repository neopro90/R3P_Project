package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// WireGuardPeerInfo represents a single WireGuard peer's live telemetry and config.
type WireGuardPeerInfo struct {
	Name                string `json:"name"`
	PublicKey           string `json:"public_key"`
	Endpoint            string `json:"endpoint"`
	AllowedIPs          string `json:"allowed_ips"`
	LatestHandshake     int64  `json:"latest_handshake"`
	PersistentKeepalive string `json:"persistent_keepalive"`
	RxBytes             int64  `json:"rx_bytes"`
	TxBytes             int64  `json:"tx_bytes"`
	Online              bool   `json:"online"`
}

// WireGuardInterfaceInfo represents a WireGuard interface (e.g. wg0) and its peers.
type WireGuardInterfaceInfo struct {
	Name       string              `json:"name"`
	Up         bool                `json:"up"`
	PublicKey  string              `json:"public_key"`
	ListenPort int                 `json:"listen_port"`
	Addresses  []string            `json:"addresses"`
	TotalRx    int64               `json:"total_rx_bytes"`
	TotalTx    int64               `json:"total_tx_bytes"`
	Peers      []WireGuardPeerInfo `json:"peers"`
}

// CloudflaredIngressRule represents a non-secret ingress mapping from cloudflared config.
type CloudflaredIngressRule struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
}

// CloudflaredTunnelStatus represents auto-detected Cloudflare Tunnel status.
type CloudflaredTunnelStatus struct {
	Installed   bool                     `json:"installed"`
	Running     bool                     `json:"running"`
	Version     string                   `json:"version"`
	ServiceName string                   `json:"service_name"`
	ConfigPath  string                   `json:"config_path"`
	TunnelID    string                   `json:"tunnel_id"`
	Ingress     []CloudflaredIngressRule `json:"ingress"`
}

// TailscalePeerInfo represents a Tailscale peer node.
type TailscalePeerInfo struct {
	HostName string   `json:"hostname"`
	DNSName  string   `json:"dns_name"`
	IPs      []string `json:"ips"`
	OS       string   `json:"os"`
	Online   bool     `json:"online"`
	Relay    string   `json:"relay"`
	CurAddr  string   `json:"cur_addr"`
	RxBytes  int64    `json:"rx_bytes"`
	TxBytes  int64    `json:"tx_bytes"`
	LastSeen string   `json:"last_seen"`
}

// TailscaleTunnelStatus represents auto-detected Tailscale daemon & tailnet status.
type TailscaleTunnelStatus struct {
	Installed    bool                `json:"installed"`
	Running      bool                `json:"running"`
	BackendState string              `json:"backend_state"`
	HostName     string              `json:"hostname"`
	DNSName      string              `json:"dns_name"`
	SelfIPs      []string            `json:"self_ips"`
	TotalRx      int64               `json:"total_rx_bytes"`
	TotalTx      int64               `json:"total_tx_bytes"`
	Peers        []TailscalePeerInfo `json:"peers"`
}

// GET /api/v1/access/tunnels
func handleAccessTunnels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}

	wgStatus := collectWireGuardDetailedStatus()
	cfStatus := collectCloudflaredStatus()
	tsStatus := collectTailscaleStatus()

	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"timestamp":   time.Now().Unix(),
		"wireguard":   wgStatus,
		"cloudflared": cfStatus,
		"tailscale":   tsStatus,
	})
}

func collectWireGuardDetailedStatus() map[string]interface{} {
	wgTools := hasBinary("wg")
	kernelLoaded := false
	if _, err := os.Stat("/sys/module/wireguard"); err == nil {
		kernelLoaded = true
	}

	peerNames := loadWireGuardUCIPeerNames()
	var ifaces []WireGuardInterfaceInfo

	if wgTools {
		if dump, err := runCmd(2, "wg", "show", "all", "dump"); err == nil && strings.TrimSpace(dump) != "" {
			ifaces = parseWireGuardDump(dump, peerNames, time.Now().Unix())
		}
	}

	// Enrich with interface UP state and IPv4/IPv6 addresses
	for i := range ifaces {
		ifaces[i].Up = true
		ifaces[i].Addresses = getInterfaceAddresses(ifaces[i].Name)
	}

	// If UCI defines wireguard interfaces that are currently down, include them too
	uciIfaces := loadWireGuardUCIInterfaces()
	seen := map[string]bool{}
	for _, iface := range ifaces {
		seen[iface.Name] = true
	}
	for _, u := range uciIfaces {
		if !seen[u.Name] {
			ifaces = append(ifaces, u)
		}
	}

	configured := len(ifaces) > 0
	installed := wgTools || kernelLoaded || configured

	return map[string]interface{}{
		"installed":       installed,
		"tools_installed": wgTools,
		"kernel_loaded":   kernelLoaded,
		"configured":      configured,
		"interfaces":      ifaces,
	}
}

// parseWireGuardDump parses `wg show all dump` tab-separated output.
func parseWireGuardDump(dump string, peerNames map[string]string, nowUnix int64) []WireGuardInterfaceInfo {
	ifaceMap := map[string]*WireGuardInterfaceInfo{}
	var order []string

	for _, rawLine := range strings.Split(dump, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		ifaceName := strings.TrimSpace(fields[0])
		if ifaceName == "" {
			continue
		}

		// Interface line: iface, private_key, public_key, listen_port, fwmark (5 fields)
		if len(fields) == 5 {
			port, _ := strconv.Atoi(strings.TrimSpace(fields[3]))
			if _, ok := ifaceMap[ifaceName]; !ok {
				ifaceMap[ifaceName] = &WireGuardInterfaceInfo{
					Name:       ifaceName,
					PublicKey:  strings.TrimSpace(fields[2]),
					ListenPort: port,
					Peers:      []WireGuardPeerInfo{},
				}
				order = append(order, ifaceName)
			}
			continue
		}

		// Peer line: iface, public_key, preshared_key, endpoint, allowed_ips, latest_handshake, rx, tx, keepalive (9 fields)
		if len(fields) >= 9 {
			parent, ok := ifaceMap[ifaceName]
			if !ok {
				parent = &WireGuardInterfaceInfo{Name: ifaceName, Peers: []WireGuardPeerInfo{}}
				ifaceMap[ifaceName] = parent
				order = append(order, ifaceName)
			}
			pubKey := strings.TrimSpace(fields[1])
			endpoint := strings.TrimSpace(fields[3])
			if endpoint == "(none)" {
				endpoint = ""
			}
			allowedIPs := strings.TrimSpace(fields[4])
			handshake, _ := strconv.ParseInt(strings.TrimSpace(fields[5]), 10, 64)
			rx, _ := strconv.ParseInt(strings.TrimSpace(fields[6]), 10, 64)
			tx, _ := strconv.ParseInt(strings.TrimSpace(fields[7]), 10, 64)
			keepalive := strings.TrimSpace(fields[8])
			if keepalive == "off" {
				keepalive = ""
			}

			name := ""
			if peerNames != nil {
				name = peerNames[pubKey]
			}
			if name == "" && len(pubKey) >= 8 {
				name = "Peer " + pubKey[:8]
			}

			online := handshake > 0 && (nowUnix-handshake) <= 180

			parent.TotalRx += rx
			parent.TotalTx += tx
			parent.Peers = append(parent.Peers, WireGuardPeerInfo{
				Name:                name,
				PublicKey:           pubKey,
				Endpoint:            endpoint,
				AllowedIPs:          allowedIPs,
				LatestHandshake:     handshake,
				PersistentKeepalive: keepalive,
				RxBytes:             rx,
				TxBytes:             tx,
				Online:              online,
			})
		}
	}

	out := make([]WireGuardInterfaceInfo, 0, len(order))
	for _, name := range order {
		out = append(out, *ifaceMap[name])
	}
	return out
}

func getInterfaceAddresses(iface string) []string {
	out, err := runCmd(2, "sh", "-c", fmt.Sprintf("ip -o addr show dev %s 2>/dev/null | awk '/inet/{print $4}'", shellSingleQuote(iface)))
	if err != nil {
		return nil
	}
	return strings.Fields(out)
}

func loadWireGuardUCIPeerNames() map[string]string {
	names := map[string]string{}
	out, err := runCmd(2, "uci", "-q", "show", "network")
	if err != nil {
		return names
	}
	// Group by section id: network.cfgXXXX.public_key / .description
	secDesc := map[string]string{}
	secPub := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := line[:eq]
		val := strings.Trim(line[eq+1:], "'\"")
		parts := strings.Split(key, ".")
		if len(parts) != 3 {
			continue
		}
		sec, opt := parts[1], parts[2]
		switch opt {
		case "description":
			secDesc[sec] = val
		case "public_key":
			secPub[sec] = val
		}
	}
	for sec, pub := range secPub {
		if pub != "" && secDesc[sec] != "" {
			names[pub] = secDesc[sec]
		}
	}
	return names
}

func loadWireGuardUCIInterfaces() []WireGuardInterfaceInfo {
	out, err := runCmd(2, "uci", "-q", "show", "network")
	if err != nil {
		return nil
	}
	var ifaces []WireGuardInterfaceInfo
	sections := map[string]map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := line[:eq]
		val := strings.Trim(line[eq+1:], "'\"")
		parts := strings.Split(key, ".")
		if len(parts) == 2 && val == "interface" {
			if _, ok := sections[parts[1]]; !ok {
				sections[parts[1]] = map[string]string{}
			}
		} else if len(parts) == 3 {
			if _, ok := sections[parts[1]]; !ok {
				sections[parts[1]] = map[string]string{}
			}
			sections[parts[1]][parts[2]] = val
		}
	}
	for name, opts := range sections {
		if opts["proto"] == "wireguard" {
			port, _ := strconv.Atoi(opts["listen_port"])
			var addrs []string
			if opts["addresses"] != "" {
				addrs = strings.Fields(opts["addresses"])
			}
			ifaces = append(ifaces, WireGuardInterfaceInfo{
				Name:       name,
				Up:         false,
				ListenPort: port,
				Addresses:  addrs,
				Peers:      []WireGuardPeerInfo{},
			})
		}
	}
	sort.Slice(ifaces, func(i, j int) bool { return ifaces[i].Name < ifaces[j].Name })
	return ifaces
}

// POST /api/v1/access/tunnels/wireguard/toggle
func handleWireGuardToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	if !requireOpenWrt(w) {
		return
	}
	var body struct {
		Interface string `json:"interface"`
		Action    string `json:"action"` // "up" or "down"
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
		return
	}
	iface := strings.TrimSpace(body.Interface)
	if iface == "" {
		iface = "wg0"
	}
	if !isValidInterfaceName(iface) {
		writeJSON(w, http.StatusBadRequest, false, "invalid interface name")
		return
	}
	cmd := "ifup"
	if strings.EqualFold(body.Action, "down") {
		cmd = "ifdown"
	}
	out, err := runCmd(5, cmd, iface)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, fmt.Sprintf("%s %s failed: %v (%s)", cmd, iface, err, strings.TrimSpace(out)))
		return
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"interface": iface,
		"action":    cmd,
	})
}

// POST /api/v1/access/tunnels/wireguard/peer  (add client & return .conf)
// DELETE /api/v1/access/tunnels/wireguard/peer (remove client by public_key)
func handleWireGuardPeer(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	switch r.Method {
	case http.MethodPost:
		if !hasBinary("wg") {
			writeJSON(w, http.StatusBadRequest, false, "wireguard-tools (wg) chưa được cài đặt")
			return
		}
		var body struct {
			Interface string `json:"interface"`
			Name      string `json:"name"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		iface := strings.TrimSpace(body.Interface)
		if iface == "" {
			iface = "wg0"
		}
		if !isValidInterfaceName(iface) {
			writeJSON(w, http.StatusBadRequest, false, "invalid interface name")
			return
		}
		peerName := strings.TrimSpace(body.Name)
		if peerName == "" {
			peerName = fmt.Sprintf("Client-%d", time.Now().Unix()%10000)
		}

		res, err := createWireGuardPeerConf(iface, peerName)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, false, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, true, res)

	case http.MethodDelete:
		var body struct {
			Interface string `json:"interface"`
			PublicKey string `json:"public_key"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		iface := strings.TrimSpace(body.Interface)
		if iface == "" {
			iface = "wg0"
		}
		pubKey := strings.TrimSpace(body.PublicKey)
		if !isValidInterfaceName(iface) || pubKey == "" || len(pubKey) > 64 {
			writeJSON(w, http.StatusBadRequest, false, "invalid parameters")
			return
		}

		// Remove from live wg0 if present, and remove matching UCI wireguard_<iface> section
		if hasBinary("wg") {
			_, _ = runCmd(3, "wg", "set", iface, "peer", pubKey, "remove")
		}
		uciOut, _ := runCmd(2, "uci", "-q", "show", "network")
		for _, line := range strings.Split(uciOut, "\n") {
			line = strings.TrimSpace(line)
			if strings.Contains(line, ".public_key=") && strings.Contains(line, pubKey) {
				parts := strings.Split(line, ".")
				if len(parts) >= 2 {
					sec := parts[1]
					_, _ = runCmd(2, "uci", "-q", "delete", "network."+sec)
				}
			}
		}
		_, _ = runCmd(2, "uci", "commit", "network")

		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"deleted":    true,
			"public_key": pubKey,
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

func pickNextWireGuardIP(uciShowOutput string) string {
	used := map[int]bool{1: true}
	for _, line := range strings.Split(uciShowOutput, "\n") {
		if !strings.Contains(line, "allowed_ips") {
			continue
		}
		idx := strings.Index(line, "10.0.0.")
		if idx < 0 {
			continue
		}
		rest := line[idx+len("10.0.0."):]
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end > 0 {
			if n, err := strconv.Atoi(rest[:end]); err == nil {
				used[n] = true
			}
		}
	}
	for host := 2; host <= 250; host++ {
		if !used[host] {
			return fmt.Sprintf("10.0.0.%d/32", host)
		}
	}
	return "10.0.0.251/32"
}

func createWireGuardPeerConf(iface, peerName string) (map[string]interface{}, error) {
	cliPrivOut, err := runCmd(2, "wg", "genkey")
	if err != nil || strings.TrimSpace(cliPrivOut) == "" {
		return nil, fmt.Errorf("không thể tạo khóa WireGuard")
	}
	cliPriv := strings.TrimSpace(cliPrivOut)
	cliPubOut, err := runCmd(2, "sh", "-c", fmt.Sprintf("printf '%%s' %s | wg pubkey", shellSingleQuote(cliPriv)))
	if err != nil || strings.TrimSpace(cliPubOut) == "" {
		return nil, fmt.Errorf("không thể tính public key")
	}
	cliPub := strings.TrimSpace(cliPubOut)

	usedOut, _ := runCmd(2, "uci", "-q", "show", "network")
	clientIP := pickNextWireGuardIP(usedOut)

	script := fmt.Sprintf(
		"uci add network wireguard_%s >/dev/null && "+
			"uci set network.@wireguard_%s[-1].description=%s && "+
			"uci set network.@wireguard_%s[-1].public_key=%s && "+
			"uci add_list network.@wireguard_%s[-1].allowed_ips=%s && "+
			"uci set network.@wireguard_%s[-1].route_allowed_ips='1' && "+
			"uci set network.@wireguard_%s[-1].persistent_keepalive='25' && "+
			"uci commit network && "+
			"(wg set %s peer %s allowed-ips %s persistent-keepalive 25 2>/dev/null || ifup %s)",
		iface,
		iface, shellSingleQuote(peerName),
		iface, shellSingleQuote(cliPub),
		iface, shellSingleQuote(clientIP),
		iface,
		iface,
		iface, shellSingleQuote(cliPub), shellSingleQuote(clientIP), iface,
	)
	if out, err := runCmd(5, "sh", "-c", script); err != nil {
		return nil, fmt.Errorf("lỗi thêm peer: %v (%s)", err, strings.TrimSpace(out))
	}

	srvPub := ""
	if out, err := runCmd(2, "wg", "show", iface, "public-key"); err == nil {
		srvPub = strings.TrimSpace(out)
	}
	listenPort := "51820"
	if out, err := runCmd(2, "wg", "show", iface, "listen-port"); err == nil && strings.TrimSpace(out) != "" {
		listenPort = strings.TrimSpace(out)
	}

	endpointHost := ""
	ddns := loadDDNSConfig()
	if ddns.Enabled && strings.TrimSpace(ddns.Domain) != "" {
		dom := strings.TrimSpace(ddns.Domain)
		if strings.EqualFold(ddns.Provider, "duckdns") && !strings.Contains(dom, ".") {
			dom += ".duckdns.org"
		}
		endpointHost = dom
	} else if ddns.LastIP != "" {
		endpointHost = ddns.LastIP
	} else if pubIP := fetchPublicIPv4(); pubIP != "" {
		endpointHost = pubIP
	} else {
		endpointHost = defaultIfEmpty(getLANPrimaryIP(), "192.168.1.7")
	}

	clientConf := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s\nDNS = 1.1.1.1\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 10.0.0.0/24, 192.168.1.0/24\nEndpoint = %s:%s\nPersistentKeepalive = 25\n",
		cliPriv, clientIP, srvPub, endpointHost, listenPort)

	qrDataURL := ""
	if pngBytes, qErr := encodeQRCodePNG(clientConf, 8); qErr == nil {
		qrDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	}

	return map[string]interface{}{
		"name":        peerName,
		"public_key":  cliPub,
		"allowed_ips": clientIP,
		"config":      clientConf,
		"qr_data_url": qrDataURL,
	}, nil
}

// POST /api/v1/access/tunnels/wireguard/qr
func handleWireGuardQR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	var body struct {
		Config string `json:"config"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
		return
	}
	cfg := strings.TrimSpace(body.Config)
	if cfg == "" {
		writeJSON(w, http.StatusBadRequest, false, "empty config")
		return
	}
	pngBytes, err := encodeQRCodePNG(cfg, 8)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"qr_data_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes),
	})
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func isValidInterfaceName(name string) bool {
	if name == "" || len(name) > 15 {
		return false
	}
	for _, c := range name {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func collectCloudflaredStatus() CloudflaredTunnelStatus {
	st := CloudflaredTunnelStatus{
		Installed: hasBinary("cloudflared"),
		Ingress:   []CloudflaredIngressRule{},
	}
	if !st.Installed {
		return st
	}
	if ver, err := runCmd(2, "cloudflared", "--version"); err == nil {
		st.Version = strings.TrimSpace(strings.Split(ver, "\n")[0])
	}
	if pid, err := runCmd(2, "pidof", "cloudflared"); err == nil && strings.TrimSpace(pid) != "" {
		st.Running = true
	}
	if _, err := os.Stat("/etc/init.d/cloudflared"); err == nil {
		st.ServiceName = "cloudflared"
	}

	for _, candidate := range []string{"/etc/cloudflared/config.yml", "/etc/r3p/cloudflared.yml", "/root/.cloudflared/config.yml"} {
		if data, err := os.ReadFile(candidate); err == nil {
			st.ConfigPath = candidate
			st.TunnelID, st.Ingress = parseCloudflaredIngress(string(data))
			break
		}
	}
	return st
}

// parseCloudflaredIngress extracts tunnel ID and non-secret ingress rules from config.yml.
func parseCloudflaredIngress(yamlText string) (string, []CloudflaredIngressRule) {
	tunnelID := ""
	rules := []CloudflaredIngressRule{}
	var current *CloudflaredIngressRule
	inIngress := false

	for _, raw := range strings.Split(yamlText, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "tunnel:") {
			tunnelID = strings.TrimSpace(strings.TrimPrefix(line, "tunnel:"))
			continue
		}
		if strings.HasPrefix(line, "ingress:") {
			inIngress = true
			continue
		}
		if !inIngress {
			continue
		}
		if strings.HasPrefix(line, "- ") {
			if current != nil && (current.Hostname != "" || current.Service != "") {
				rules = append(rules, *current)
			}
			current = &CloudflaredIngressRule{}
			line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
		}
		if current == nil {
			continue
		}
		if strings.HasPrefix(line, "hostname:") {
			current.Hostname = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "hostname:")), "\"'")
		} else if strings.HasPrefix(line, "service:") {
			current.Service = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "service:")), "\"'")
		}
	}
	if current != nil && (current.Hostname != "" || current.Service != "") {
		rules = append(rules, *current)
	}
	return tunnelID, rules
}

func collectTailscaleStatus() TailscaleTunnelStatus {
	st := TailscaleTunnelStatus{
		Installed: hasBinary("tailscale") || hasBinary("tailscaled"),
		SelfIPs:   []string{},
		Peers:     []TailscalePeerInfo{},
	}
	if !st.Installed {
		return st
	}
	if pid, err := runCmd(2, "pidof", "tailscaled"); err == nil && strings.TrimSpace(pid) != "" {
		st.Running = true
	}
	if hasBinary("tailscale") {
		if out, err := runCmd(3, "tailscale", "status", "--json"); err == nil && strings.TrimSpace(out) != "" {
			if parsed, err := parseTailscaleStatusJSON(out); err == nil {
				parsed.Installed = true
				parsed.Running = st.Running || parsed.BackendState == "Running"
				return parsed
			}
		}
	}
	return st
}

// parseTailscaleStatusJSON parses `tailscale status --json` into TailscaleTunnelStatus.
func parseTailscaleStatusJSON(rawJSON string) (TailscaleTunnelStatus, error) {
	var raw struct {
		BackendState string `json:"BackendState"`
		Self         struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
			RxBytes      int64    `json:"RxBytes"`
			TxBytes      int64    `json:"TxBytes"`
		} `json:"Self"`
		Peer map[string]struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			TailscaleIPs []string `json:"TailscaleIPs"`
			OS           string   `json:"OS"`
			Online       bool     `json:"Online"`
			Relay        string   `json:"Relay"`
			CurAddr      string   `json:"CurAddr"`
			RxBytes      int64    `json:"RxBytes"`
			TxBytes      int64    `json:"TxBytes"`
			LastSeen     string   `json:"LastSeen"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &raw); err != nil {
		return TailscaleTunnelStatus{}, err
	}

	st := TailscaleTunnelStatus{
		BackendState: raw.BackendState,
		HostName:     raw.Self.HostName,
		DNSName:      strings.TrimSuffix(raw.Self.DNSName, "."),
		SelfIPs:      raw.Self.TailscaleIPs,
		TotalRx:      raw.Self.RxBytes,
		TotalTx:      raw.Self.TxBytes,
		Peers:        make([]TailscalePeerInfo, 0, len(raw.Peer)),
	}
	for _, p := range raw.Peer {
		st.TotalRx += p.RxBytes
		st.TotalTx += p.TxBytes
		st.Peers = append(st.Peers, TailscalePeerInfo{
			HostName: p.HostName,
			DNSName:  strings.TrimSuffix(p.DNSName, "."),
			IPs:      p.TailscaleIPs,
			OS:       p.OS,
			Online:   p.Online,
			Relay:    p.Relay,
			CurAddr:  p.CurAddr,
			RxBytes:  p.RxBytes,
			TxBytes:  p.TxBytes,
			LastSeen: p.LastSeen,
		})
	}
	sort.Slice(st.Peers, func(i, j int) bool {
		if st.Peers[i].Online != st.Peers[j].Online {
			return st.Peers[i].Online
		}
		return st.Peers[i].HostName < st.Peers[j].HostName
	})
	return st, nil
}
