package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWebSitesStaticAndProxy(t *testing.T) {
	dir := t.TempDir()
	sitesDir := filepath.Join(dir, "sites")
	origCfg := webSitesConfigFile
	origEnv := os.Getenv("R3P_WEB_SITES_DIR")
	webSitesConfigFile = filepath.Join(dir, "web-sites.json")
	_ = os.Setenv("R3P_WEB_SITES_DIR", sitesDir)
	webSitesMu.Lock()
	webSitesList = nil
	webSitesMu.Unlock()
	webSitesOnce = sync.Once{}
	defer func() {
		webSitesConfigFile = origCfg
		if origEnv == "" {
			_ = os.Unsetenv("R3P_WEB_SITES_DIR")
		} else {
			_ = os.Setenv("R3P_WEB_SITES_DIR", origEnv)
		}
	}()

	// 1. Create a static blog site
	createBody := `{"name":"my-blog","mode":"static","routePrefix":"/blog"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sites", bytes.NewReader([]byte(createBody)))
	rec := httptest.NewRecorder()
	handleWebSites(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create static site status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Verify starter index.html was created
	idxPath := filepath.Join(sitesDir, "my-blog", "public", "index.html")
	if _, err := os.Stat(idxPath); err != nil {
		t.Fatalf("expected starter index.html at %s: %v", idxPath, err)
	}

	// 2. Reject reserved routePrefix (/api)
	badReq := httptest.NewRequest(http.MethodPost, "/api/v1/sites", bytes.NewReader([]byte(`{"name":"bad","mode":"static","routePrefix":"/api/evil"}`)))
	badRec := httptest.NewRecorder()
	handleWebSites(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for reserved routePrefix, got %d", badRec.Code)
	}

	// 3. Create a proxy site pointing to a test httptest.Server
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	}))
	defer upstream.Close()

	proxyPayload, _ := json.Marshal(map[string]interface{}{
		"name":        "local-app",
		"mode":        "proxy",
		"domain":      "local-app.test",
		"proxyTarget": upstream.URL,
	})
	pReq := httptest.NewRequest(http.MethodPost, "/api/v1/sites", bytes.NewReader(proxyPayload))
	pRec := httptest.NewRecorder()
	handleWebSites(pRec, pReq)
	if pRec.Code != http.StatusCreated {
		t.Fatalf("create proxy site status=%d body=%s", pRec.Code, pRec.Body.String())
	}

	// A proxy entry must not be reachable through a route prefix.
	for _, badProxy := range []string{
		`{"name":"bad-proxy","mode":"proxy","routePrefix":"/badapp","proxyTarget":"` + upstream.URL + `"}`,
		`{"name":"bad-proxy2","mode":"proxy","proxyTarget":"` + upstream.URL + `"}`,
	} {
		badProxyReq := httptest.NewRequest(http.MethodPost, "/api/v1/sites", bytes.NewReader([]byte(badProxy)))
		badProxyRec := httptest.NewRecorder()
		handleWebSites(badProxyRec, badProxyReq)
		if badProxyRec.Code != http.StatusBadRequest {
			t.Fatalf("route-prefix/unscoped proxy status=%d, want 400; body=%s", badProxyRec.Code, badProxyRec.Body.String())
		}
	}

	// 4. Test middleware routing
	fallback := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("spa-fallback"))
	})
	handler := webSitesMiddleware(fallback)

	// Static site hit
	sHit := httptest.NewRequest(http.MethodGet, "/blog/", nil)
	sRec := httptest.NewRecorder()
	handler.ServeHTTP(sRec, sHit)
	if sRec.Code != http.StatusOK || !bytes.Contains(sRec.Body.Bytes(), []byte("my-blog")) {
		t.Fatalf("static site response code=%d body=%s", sRec.Code, sRec.Body.String())
	}
	if csp := sRec.Header().Get("Content-Security-Policy"); csp != staticSiteSandboxCSP ||
		!bytes.Contains([]byte(csp), []byte("sandbox")) || bytes.Contains([]byte(csp), []byte("allow-same-origin")) {
		t.Fatalf("static route-prefix site must be sandboxed without allow-same-origin, got CSP %q", csp)
	}

	// Domain-based proxy hit.
	xHit := httptest.NewRequest(http.MethodGet, "http://local-app.test/hello", nil)
	xRec := httptest.NewRecorder()
	handler.ServeHTTP(xRec, xHit)
	if xRec.Code != http.StatusOK || xRec.Body.String() != "proxied:/hello" {
		t.Fatalf("proxy site response code=%d body=%q", xRec.Code, xRec.Body.String())
	}

	// Unmatched path falls back to SPA
	fHit := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	fRec := httptest.NewRecorder()
	handler.ServeHTTP(fRec, fHit)
	if fRec.Body.String() != "spa-fallback" {
		t.Fatalf("expected spa-fallback, got %q", fRec.Body.String())
	}
}

func TestWebSitesStaticSymlinkEscapeBlocked(t *testing.T) {
	dir := t.TempDir()
	sitesDir := filepath.Join(dir, "sites")
	origCfg := webSitesConfigFile
	origEnv := os.Getenv("R3P_WEB_SITES_DIR")
	webSitesConfigFile = filepath.Join(dir, "web-sites.json")
	_ = os.Setenv("R3P_WEB_SITES_DIR", sitesDir)
	webSitesMu.Lock()
	webSitesList = nil
	webSitesMu.Unlock()
	webSitesOnce = sync.Once{}
	defer func() {
		webSitesConfigFile = origCfg
		if origEnv == "" {
			_ = os.Unsetenv("R3P_WEB_SITES_DIR")
		} else {
			_ = os.Setenv("R3P_WEB_SITES_DIR", origEnv)
		}
	}()

	createBody := `{"name":"link-site","mode":"static","routePrefix":"/link"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sites", bytes.NewReader([]byte(createBody)))
	rec := httptest.NewRecorder()
	handleWebSites(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create static site status=%d body=%s", rec.Code, rec.Body.String())
	}

	siteRoot := filepath.Join(sitesDir, "link-site", "public")
	outside := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(outside, []byte("SYMLINK_SENTINEL"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(siteRoot, "escape.txt")); err != nil {
		t.Skipf("symlink creation is not permitted on this platform: %v", err)
	}

	handler := webSitesMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	hit := httptest.NewRequest(http.MethodGet, "http://router.lan/link/escape.txt", nil)
	hitRec := httptest.NewRecorder()
	handler.ServeHTTP(hitRec, hit)
	if hitRec.Code == http.StatusOK && bytes.Contains(hitRec.Body.Bytes(), []byte("SYMLINK_SENTINEL")) {
		t.Fatalf("static site followed a symlink outside its root and leaked content")
	}
}
