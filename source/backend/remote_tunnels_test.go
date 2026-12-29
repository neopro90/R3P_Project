package main

import "testing"

func TestParseWireGuardDump(t *testing.T) {
	dump := "wg0\tPRIV_HIDDEN\tSRV_PUB_KEY_12345\t51820\toff\n" +
		"wg0\tCLI_PUB_AAA\t(none)\t14.169.1.2:51234\t10.0.0.2/32\t1700000950\t1048576\t2097152\t25\n" +
		"wg0\tCLI_PUB_BBB\t(none)\t(none)\t10.0.0.3/32\t0\t0\t0\toff\n"

	names := map[string]string{
		"CLI_PUB_AAA": "Galaxy S24",
	}
	ifaces := parseWireGuardDump(dump, names, 1700001000)
	if len(ifaces) != 1 {
		t.Fatalf("expected 1 interface, got %d", len(ifaces))
	}
	wg0 := ifaces[0]
	if wg0.Name != "wg0" || wg0.ListenPort != 51820 || wg0.PublicKey != "SRV_PUB_KEY_12345" {
		t.Fatalf("unexpected interface header: %+v", wg0)
	}
	if wg0.TotalRx != 1048576 || wg0.TotalTx != 2097152 {
		t.Fatalf("unexpected totals: rx=%d tx=%d", wg0.TotalRx, wg0.TotalTx)
	}
	if len(wg0.Peers) != 2 {
		t.Fatalf("expected 2 peers, got %d", len(wg0.Peers))
	}
	if wg0.Peers[0].Name != "Galaxy S24" || !wg0.Peers[0].Online || wg0.Peers[0].Endpoint != "14.169.1.2:51234" {
		t.Fatalf("unexpected peer 0: %+v", wg0.Peers[0])
	}
	if wg0.Peers[1].Online || wg0.Peers[1].Endpoint != "" || wg0.Peers[1].PersistentKeepalive != "" {
		t.Fatalf("unexpected peer 1: %+v", wg0.Peers[1])
	}
}

func TestPickNextWireGuardIP(t *testing.T) {
	uci := "network.cfg1.allowed_ips='10.0.0.2/32'\nnetwork.cfg2.allowed_ips='10.0.0.3/32'\n"
	next := pickNextWireGuardIP(uci)
	if next != "10.0.0.4/32" {
		t.Fatalf("expected 10.0.0.4/32, got %s", next)
	}
}

func TestParseCloudflaredIngress(t *testing.T) {
	yml := `
tunnel: 11111111-2222-3333-4444-555555555555
credentials-file: /etc/cloudflared/secret.json
ingress:
  - hostname: nas.example.com
    service: https://localhost:8443
  - service: http_status:404
`
	tid, rules := parseCloudflaredIngress(yml)
	if tid != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected tunnel id: %q", tid)
	}
	if len(rules) != 2 || rules[0].Hostname != "nas.example.com" || rules[0].Service != "https://localhost:8443" {
		t.Fatalf("unexpected ingress rules: %+v", rules)
	}
}

func TestParseTailscaleStatusJSON(t *testing.T) {
	raw := `{
		"BackendState": "Running",
		"Self": {
			"HostName": "R3P-Router",
			"DNSName": "r3p-router.tail123.ts.net.",
			"TailscaleIPs": ["100.64.0.1"],
			"RxBytes": 100,
			"TxBytes": 200
		},
		"Peer": {
			"nodekey:abc": {
				"HostName": "pixel-phone",
				"DNSName": "pixel-phone.tail123.ts.net.",
				"TailscaleIPs": ["100.64.0.2"],
				"OS": "android",
				"Online": true,
				"Relay": "sin",
				"CurAddr": "1.2.3.4:41641",
				"RxBytes": 5000,
				"TxBytes": 8000,
				"LastSeen": "2026-12-29T15:00:00Z"
			}
		}
	}`
	st, err := parseTailscaleStatusJSON(raw)
	if err != nil {
		t.Fatalf("parseTailscaleStatusJSON failed: %v", err)
	}
	if st.BackendState != "Running" || st.TotalRx != 5100 || st.TotalTx != 8200 || len(st.Peers) != 1 {
		t.Fatalf("unexpected tailscale status: %+v", st)
	}
	if st.Peers[0].HostName != "pixel-phone" || !st.Peers[0].Online || st.Peers[0].OS != "android" {
		t.Fatalf("unexpected tailscale peer: %+v", st.Peers[0])
	}
}

func TestNormalizeAndStripDSMLToolCalls(t *testing.T) {
	raw := "Để tôi kiểm tra:\n< |  | DSML |  | calls>\n< |  | DSML |  | invoke name=\"exec_cmd\">\n< |  | DSML |  | parameter name=\"cmd\">wg show</ |  | DSML |  | parameter>\n</ |  | DSML |  | invoke>\n< |  | DSML |  | invoke name=\"r3p_status\">\n< |  | DSML |  | parameter name=\"scope\">vpn</ |  | DSML |  | parameter>\n</ |  | DSML |  | invoke>\n</ |  | DSML |  | calls>\nXong."
	norm := normalizeDSMLToolCalls(raw)
	if norm == raw || !containsStr(norm, "<exec_cmd>wg show</exec_cmd>") || !containsStr(norm, "<r3p_status>vpn</r3p_status>") {
		t.Fatalf("expected DSML to normalize to <exec_cmd> and <r3p_status>, got: %q", norm)
	}
	cleaned := stripAllAIToolTags(norm)
	if containsStr(cleaned, "DSML") || containsStr(cleaned, "exec_cmd") || containsStr(cleaned, "r3p_status") {
		t.Fatalf("expected all DSML and XML tags stripped, got: %q", cleaned)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexStr(s, sub) >= 0)
}

func indexStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
