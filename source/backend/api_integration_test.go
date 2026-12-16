package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func buildIntegrationTestMux(auth *authenticator) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", cors(handleHealth, "GET"))
	mux.HandleFunc("/api/v1/auth/session", cors(auth.handleSession, "GET", "POST", "DELETE"))
	mux.HandleFunc("/api/v1/nas", cors(handleNASOverview, "GET"))
	mux.HandleFunc("/api/v1/firewall/redirect", cors(handleFirewallRedirect, "POST", "PATCH", "DELETE"))
	mux.HandleFunc("/api/v1/firewall/rule", cors(handleFirewallRule, "POST", "PATCH", "DELETE"))
	mux.HandleFunc("/api/v1/config", cors(handleUCIConfig, "GET", "PUT"))
	return corsMiddleware(auth.middleware(mux))
}

func TestIntegrationAuthPipelineAcrossProtectedAPIs(t *testing.T) {
	auth := newAuthenticator("integration-secret-token")
	auth.shadowPath = ""
	handler := buildIntegrationTestMux(auth)

	// 1. Public health endpoint succeeds without credentials.
	healthRR := httptest.NewRecorder()
	handler.ServeHTTP(healthRR, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if healthRR.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/health = %d, want 200", healthRR.Code)
	}

	// 2. Protected NAS, Firewall, and UCI routes reject unauthenticated traffic.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/nas"},
		{http.MethodPost, "/api/v1/firewall/redirect"},
		{http.MethodGet, "/api/v1/config?file=network"},
	} {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(tc.method, tc.path, nil))
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without auth = %d, want 401", tc.method, tc.path, rr.Code)
		}
	}

	// 3. Login with valid token issues HttpOnly SameSite=Strict session cookie.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session", strings.NewReader(`{"token":"integration-secret-token"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRR := httptest.NewRecorder()
	handler.ServeHTTP(loginRR, loginReq)
	if loginRR.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200: %s", loginRR.Code, loginRR.Body.String())
	}
	cookies := loginRR.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected session cookie: %+v", cookies)
	}
	sessionCookie := cookies[0]

	// 4. Disallowed HTTP method on authenticated route returns 405 Method Not Allowed.
	badMethodReq := httptest.NewRequest(http.MethodDelete, "/api/v1/nas", nil)
	badMethodReq.AddCookie(sessionCookie)
	badMethodRR := httptest.NewRecorder()
	handler.ServeHTTP(badMethodRR, badMethodReq)
	if badMethodRR.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /api/v1/nas = %d, want 405", badMethodRR.Code)
	}

	// 5. Cross-origin request is rejected by CORS origin check with 403 and security headers are set.
	crossOriginReq := httptest.NewRequest(http.MethodGet, "/api/v1/nas", nil)
	crossOriginReq.Host = "192.168.1.7:8443"
	crossOriginReq.Header.Set("Origin", "https://evil.example:8443")
	crossOriginReq.AddCookie(sessionCookie)
	crossOriginRR := httptest.NewRecorder()
	handler.ServeHTTP(crossOriginRR, crossOriginReq)
	if crossOriginRR.Code != http.StatusForbidden {
		t.Fatalf("cross-origin request = %d, want 403", crossOriginRR.Code)
	}
	if crossOriginRR.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff security header on response")
	}

	// 6. Authenticated dry-run request on non-OpenWrt host returns clean 503 JSON without mutating host.
	if runtime.GOOS != "linux" {
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodGet, "/api/v1/nas", ""},
			{http.MethodPost, "/api/v1/firewall/redirect", `{"name":"web","proto":"tcp","src_dport":"8080","dest_ip":"192.168.1.10"}`},
			{http.MethodGet, "/api/v1/config?file=network", ""},
		} {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.AddCookie(sessionCookie)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusServiceUnavailable {
				t.Fatalf("%s %s on non-OpenWrt = %d, want 503: %s", tc.method, tc.path, rr.Code, rr.Body.String())
			}
			var payload map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil || payload["ok"] != false {
				t.Fatalf("expected structured JSON error on %s %s, got %q", tc.method, tc.path, rr.Body.String())
			}
		}
	}

	// 7. Logout revokes session immediately.
	logoutReq := httptest.NewRequest(http.MethodDelete, "/api/v1/auth/session", nil)
	logoutReq.AddCookie(sessionCookie)
	logoutRR := httptest.NewRecorder()
	handler.ServeHTTP(logoutRR, logoutReq)
	if logoutRR.Code != http.StatusOK {
		t.Fatalf("logout status = %d, want 200", logoutRR.Code)
	}
	afterLogout := httptest.NewRequest(http.MethodGet, "/api/v1/nas", nil)
	afterLogout.AddCookie(sessionCookie)
	afterLogoutRR := httptest.NewRecorder()
	handler.ServeHTTP(afterLogoutRR, afterLogout)
	if afterLogoutRR.Code != http.StatusUnauthorized {
		t.Fatalf("request after logout = %d, want 401", afterLogoutRR.Code)
	}
}

func TestIntegrationNASVolumeParsingDeduplicationAndPercent(t *testing.T) {
	// Realistic Xiaomi Mi Router 3 Pro OpenWrt `df -k` output with:
	// - read-only /rom listed first at 100%
	// - duplicate /overlay (/dev/ubi0_1 and overlayfs:/overlay)
	// - /mnt/sda1 with ~847.6 MB used on a 458.4 GB drive (0.1806%)
	// - /dev (must be filtered out)
	sampleDF := strings.Join([]string{
		"Filesystem           1K-blocks      Used Available Use% Mounted on",
		"/dev/root                 6912      6912         0 100% /rom",
		"tmpfs                   221184     10416    210768   5% /tmp",
		"/dev/ubi0_1             211708     46832    160256  22% /overlay",
		"overlayfs:/overlay      211708     46832    160256  22% /",
		"tmpfs                      512         0       512   0% /dev",
		"/dev/sda1            480644800    867964 479760452   0% /mnt/sda1",
	}, "\n")

	vols := parseNASVolumesFromDF(sampleDF)
	if len(vols) != 4 {
		t.Fatalf("parsed %d volumes, want 4 (deduped /overlay and skipped /dev): %+v", len(vols), vols)
	}

	// Verify strict priority order: /mnt/sda1 -> /overlay -> /tmp -> /rom
	wantOrder := []string{"/mnt/sda1", "/overlay", "/tmp", "/rom"}
	for i, wantMP := range wantOrder {
		if vols[i].MountPoint != wantMP {
			t.Fatalf("vols[%d].MountPoint = %q, want %q (all=%+v)", i, vols[i].MountPoint, wantMP, vols)
		}
	}

	// Verify USB /mnt/sda1 reports accurate non-zero percentage (~0.1806%)
	if math.Abs(vols[0].Percent-0.18058) > 0.001 {
		t.Fatalf("/mnt/sda1 percent = %f, want ~0.18058", vols[0].Percent)
	}
	if !strings.Contains(vols[0].Label, "USB 3.0") {
		t.Fatalf("/mnt/sda1 label = %q, want USB 3.0 label", vols[0].Label)
	}

	// Verify tiny non-zero file (4 KB on 500 GB drive) clamps to >= 0.01% rather than 0%.
	tinyDF := "Filesystem 1K-blocks Used Available Use% Mounted on\n/dev/sda1 500000000 4 499999996 0% /mnt/sda1\n"
	tinyVols := parseNASVolumesFromDF(tinyDF)
	if len(tinyVols) != 1 || tinyVols[0].Percent != 0.01 {
		t.Fatalf("tiny non-zero USB volume = %+v, want percent=0.01", tinyVols)
	}

	// Verify roundStoragePercent edge cases used by /api/v1/usb/disks.
	if got := roundStoragePercent(0.18058, 867964); got != 0.18 {
		t.Fatalf("roundStoragePercent(0.18058, 867964) = %v, want 0.18", got)
	}
	if got := roundStoragePercent(0.0001, 4); got != 0.01 {
		t.Fatalf("roundStoragePercent(0.0001, 4) = %v, want 0.01", got)
	}
	if got := roundStoragePercent(0, 0); got != 0 {
		t.Fatalf("roundStoragePercent(0, 0) = %v, want 0", got)
	}
	if got := roundStoragePercent(150, 100); got != 100 {
		t.Fatalf("roundStoragePercent(150, 100) = %v, want 100", got)
	}
}

func TestIntegrationFirewallRedirectDryRunValidation(t *testing.T) {
	// Valid cases
	name, proto, srcPort, destIP, destPort, err := validateFirewallRedirectInput("Home Web", "", "8080", "192.168.1.50", "")
	if err != nil {
		t.Fatalf("expected valid redirect input, got err: %v", err)
	}
	if name != "Home Web" || proto != "tcp" || srcPort != "8080" || destIP != "192.168.1.50" || destPort != "8080" {
		t.Fatalf("unexpected normalized redirect fields: %q %q %q %q %q", name, proto, srcPort, destIP, destPort)
	}

	_, proto, srcPort, _, destPort, err = validateFirewallRedirectInput("Game Range", "TCP UDP", "30000-30010", "192.168.2.20", "30000-30010")
	if err != nil || proto != "tcp udp" || srcPort != "30000-30010" || destPort != "30000-30010" {
		t.Fatalf("expected valid port range redirect, got proto=%q err=%v", proto, err)
	}

	// Invalid / hostile cases
	badCases := []struct {
		desc     string
		name     string
		proto    string
		srcDport string
		destIP   string
		destPort string
	}{
		{"empty name", "", "tcp", "80", "192.168.1.2", "80"},
		{"newline injection in name", "ssh\noption target ACCEPT", "tcp", "22", "192.168.1.2", "22"},
		{"port out of range", "badport", "tcp", "70000", "192.168.1.2", "80"},
		{"shell metachar in port", "badport", "tcp", "80;id", "192.168.1.2", "80"},
		{"invalid dest IPv4", "badip", "tcp", "80", "999.1.1.1", "80"},
		{"IPv6 rejected for IPv4 DNAT", "v6ip", "tcp", "80", "::1", "80"},
		{"invalid proto", "badproto", "icmp", "80", "192.168.1.2", "80"},
		{"invalid dest port", "baddest", "tcp", "80", "192.168.1.2", "99999"},
	}
	for _, tc := range badCases {
		if _, _, _, _, _, err := validateFirewallRedirectInput(tc.name, tc.proto, tc.srcDport, tc.destIP, tc.destPort); err == nil {
			t.Errorf("case %q unexpectedly passed validation", tc.desc)
		}
	}
}

func TestIntegrationUCIConfigMaskUnmaskAndAllowlist(t *testing.T) {
	// Verify allowlist permits core UCI files and blocks traversal / sensitive system files.
	for _, okFile := range []string{"network", "wireless", "dhcp", "firewall", "system", "dropbear", "uhttpd"} {
		if !allowedConfigFiles[okFile] {
			t.Errorf("expected UCI file %q to be allowed", okFile)
		}
	}
	for _, badFile := range []string{"../shadow", "shadow", "passwd", "r3p", "network;id", ""} {
		if allowedConfigFiles[badFile] {
			t.Errorf("expected unsafe file %q to be rejected by allowedConfigFiles", badFile)
		}
	}

	existing := strings.Join([]string{
		"config wifi-iface 'default_radio0'",
		"\toption device 'radio0'",
		"\toption ssid 'R3P-5G'",
		"\toption encryption 'psk2'",
		"\toption key 'SuperSecretWifiKey123!'",
		"",
		"config interface 'wan'",
		"\toption proto 'pppoe'",
		"\toption username 'isp_user'",
		"\toption password 'IspSecretPass99'",
	}, "\n")

	masked := maskSensitiveUCIConfig(existing)
	if strings.Contains(masked, "SuperSecretWifiKey123!") || strings.Contains(masked, "IspSecretPass99") {
		t.Fatalf("sensitive secrets leaked in masked UCI config:\n%s", masked)
	}
	if !strings.Contains(masked, "option key '••••'") || !strings.Contains(masked, "option password '••••'") {
		t.Fatalf("expected masked placeholders in UCI config:\n%s", masked)
	}
	if !strings.Contains(masked, "option ssid 'R3P-5G'") {
		t.Fatalf("non-sensitive option should remain visible:\n%s", masked)
	}

	// Simulate user editing SSID while leaving masked Wi-Fi key untouched and changing PPPoE password.
	edited := strings.Replace(masked, "option ssid 'R3P-5G'", "option ssid 'R3P-Home-5G'", 1)
	edited = strings.Replace(edited, "option password '••••'", "option password 'NewIspPass2026'", 1)

	restored := unmaskSensitiveUCIConfig(edited, existing)
	if !strings.Contains(restored, "option ssid 'R3P-Home-5G'") {
		t.Fatalf("edited SSID missing after unmask:\n%s", restored)
	}
	if !strings.Contains(restored, "option key 'SuperSecretWifiKey123!'") {
		t.Fatalf("unchanged masked key was not restored:\n%s", restored)
	}
	if !strings.Contains(restored, "option password 'NewIspPass2026'") {
		t.Fatalf("explicitly updated password was overwritten:\n%s", restored)
	}
}
