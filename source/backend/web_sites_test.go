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
		"routePrefix": "/app",
		"proxyTarget": upstream.URL,
	})
	pReq := httptest.NewRequest(http.MethodPost, "/api/v1/sites", bytes.NewReader(proxyPayload))
	pRec := httptest.NewRecorder()
	handleWebSites(pRec, pReq)
	if pRec.Code != http.StatusCreated {
		t.Fatalf("create proxy site status=%d body=%s", pRec.Code, pRec.Body.String())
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

	// Proxy site hit (StripPrefix true)
	xHit := httptest.NewRequest(http.MethodGet, "/app/hello", nil)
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
