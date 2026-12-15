package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	posixpath "path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ─── Lightweight Web / Blog Host & Reverse Proxy (stored on /mnt/sda1/Data/sites) ───

var (
	webSitesConfigFile = "/etc/r3p/web-sites.json"
	webSitesRootBase   = "/mnt/sda1/Data/sites"

	webSitesMu   sync.RWMutex
	webSitesList []WebSiteEntry
	webSitesOnce sync.Once

	siteSlugRegex   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	siteDomainRegex = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?$`)
)

const staticSiteSandboxCSP = "sandbox allow-scripts allow-forms allow-popups allow-downloads"

func normalizeSiteDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	if domain == "" {
		return "", nil
	}
	if strings.Contains(domain, "..") || !siteDomainRegex.MatchString(domain) {
		return "", fmt.Errorf("invalid site domain")
	}
	return domain, nil
}

// WebSiteEntry describes a hosted static site/blog or a lightweight reverse-proxied app.
type WebSiteEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Mode        string `json:"mode"` // "static" | "proxy"
	RoutePrefix string `json:"routePrefix"`
	Domain      string `json:"domain,omitempty"`
	RootDir     string `json:"rootDir,omitempty"`
	ProxyTarget string `json:"proxyTarget,omitempty"`
	StripPrefix bool   `json:"stripPrefix"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

func defaultWebSitesBaseDir() string {
	if env := strings.TrimSpace(os.Getenv("R3P_WEB_SITES_DIR")); env != "" {
		return filepath.Clean(env)
	}
	if isSda1Mounted() {
		return webSitesRootBase
	}
	if st, err := os.Stat("/mnt/sda1"); err == nil && st.IsDir() {
		return webSitesRootBase
	}
	return "/overlay/sites"
}

func initWebSites() {
	webSitesOnce.Do(func() {
		loadWebSites()
	})
}

func loadWebSites() {
	webSitesMu.Lock()
	defer webSitesMu.Unlock()
	b, err := os.ReadFile(webSitesConfigFile)
	if err != nil {
		webSitesList = []WebSiteEntry{}
		return
	}
	var list []WebSiteEntry
	if json.Unmarshal(b, &list) == nil && list != nil {
		webSitesList = list
	} else {
		webSitesList = []WebSiteEntry{}
	}
}

func saveWebSitesLocked() error {
	_ = os.MkdirAll(filepath.Dir(webSitesConfigFile), 0755)
	b, err := json.MarshalIndent(webSitesList, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(webSitesConfigFile, b, 0644)
}

func normalizeSiteSlug(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "-")
	if !siteSlugRegex.MatchString(s) {
		return "", fmt.Errorf("tên site chỉ được chứa chữ thường a-z, số 0-9, '-' hoặc '_' (1-48 ký tự)")
	}
	return s, nil
}

func validateSiteRoutePrefix(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if strings.Contains(p, "..") || strings.ContainsAny(p, " \t\r\n?#") {
		return "", fmt.Errorf("routePrefix không hợp lệ")
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "", fmt.Errorf("routePrefix không thể là '/' gốc (hãy dùng domain riêng hoặc subpath như /blog)")
	}
	lower := strings.ToLower(p)
	for _, reserved := range []string{"/api", "/assets", "/favicon.ico"} {
		if lower == reserved || strings.HasPrefix(lower, reserved+"/") {
			return "", fmt.Errorf("routePrefix %q trùng với đường dẫn hệ thống R3P", p)
		}
	}
	return p, nil
}

func validateSiteRootDir(raw string) (string, error) {
	p := filepath.Clean(strings.TrimSpace(raw))
	if p == "" || !filepath.IsAbs(p) || strings.Contains(raw, "..") {
		return "", fmt.Errorf("thư mục site phải là đường dẫn tuyệt đối hợp lệ")
	}
	allowed := []string{
		"/mnt/sda1/Data/sites",
		"/mnt/sda1/sites",
		"/overlay/sites",
	}
	if env := strings.TrimSpace(os.Getenv("R3P_WEB_SITES_DIR")); env != "" {
		allowed = append(allowed, filepath.Clean(env))
	}
	ok := false
	for _, base := range allowed {
		if p == base || strings.HasPrefix(p, base+string(filepath.Separator)) {
			ok = true
			break
		}
	}
	if !ok {
		return "", fmt.Errorf("thư mục site phải nằm trong /mnt/sda1/Data/sites (hoặc /overlay/sites)")
	}
	return p, nil
}

func validateProxyTargetURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("proxyTarget phải là URL http:// hoặc https:// hợp lệ")
	}
	if u.User != nil {
		return "", fmt.Errorf("proxyTarget không được chứa thông tin đăng nhập nhúng")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return "", fmt.Errorf("proxyTarget không được trỏ tới địa chỉ link-local/metadata hoặc multicast")
		}
	}
	return u.String(), nil
}

func ensureStarterIndexHTML(dir, name string) {
	idxPath := filepath.Join(dir, "index.html")
	if _, err := os.Stat(idxPath); err == nil {
		return
	}
	html := fmt.Sprintf(`<!DOCTYPE html>
<html lang="vi">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>%s — Hosted on R3P</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 680px; margin: 4rem auto; padding: 0 1.25rem; line-height: 1.6; color: #e2e8f0; background: #0f172a; }
    code { background: #1e293b; padding: 0.2rem 0.45rem; border-radius: 4px; color: #38bdf8; }
  </style>
</head>
<body>
  <h1>%s</h1>
  <p>Trang web/blog này đang được host trực tiếp từ R3P Home Server tại <code>%s</code>.</p>
  <p>Hãy thay thế file <code>index.html</code> hoặc giải nén bộ static site (Hugo, Astro, HTML) vào thư mục này.</p>
</body>
</html>
`, name, name, dir)
	_ = atomicWriteFile(idxPath, []byte(html), 0644)
}

// webSitesMiddleware dispatches matching Host or RoutePrefix requests to hosted static sites
// or local reverse-proxy targets before falling back to the R3P Admin SPA.
func webSitesMiddleware(fallback http.Handler) http.Handler {
	initWebSites()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, "/api/") {
			fallback.ServeHTTP(w, r)
			return
		}

		reqHost := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(reqHost); err == nil {
			reqHost = h
		}

		webSitesMu.RLock()
		snapshot := make([]WebSiteEntry, len(webSitesList))
		copy(snapshot, webSitesList)
		webSitesMu.RUnlock()

		// 1. Exact Domain (Host header) match takes highest priority
		var matched *WebSiteEntry
		var matchedByPrefix bool
		for i := range snapshot {
			s := &snapshot[i]
			if !s.Enabled {
				continue
			}
			if s.Domain != "" && strings.EqualFold(s.Domain, reqHost) {
				matched = s
				break
			}
		}

		// 2. Longest RoutePrefix match
		if matched == nil {
			sort.Slice(snapshot, func(i, j int) bool {
				return len(snapshot[i].RoutePrefix) > len(snapshot[j].RoutePrefix)
			})
			for i := range snapshot {
				s := &snapshot[i]
				if !s.Enabled || s.RoutePrefix == "" {
					continue
				}
				if path == s.RoutePrefix || strings.HasPrefix(path, s.RoutePrefix+"/") {
					matched = s
					matchedByPrefix = true
					break
				}
			}
		}

		if matched == nil {
			fallback.ServeHTTP(w, r)
			return
		}

		if matched.Mode == "proxy" {
			// Reverse-proxy entries are intentionally Domain-only: their
			// response is a third-party app and must not share the management
			// origin/route namespace. Reject legacy route-prefix proxy entries.
			if matchedByPrefix {
				http.Error(w, "Reverse-proxy sites must be accessed through their configured Domain", http.StatusForbidden)
				return
			}
			// Do not impose the management SPA CSP on a third-party proxied
			// application; it may set its own policy.
			w.Header().Del("Content-Security-Policy")
			target, err := url.Parse(matched.ProxyTarget)
			if err != nil {
				http.Error(w, "Invalid proxy target", http.StatusBadGateway)
				return
			}
			proxy := httputil.NewSingleHostReverseProxy(target)
			proxy.FlushInterval = 100 * time.Millisecond
			origDirector := proxy.Director
			proxy.Director = func(req *http.Request) {
				origDirector(req)
				if matchedByPrefix && matched.StripPrefix {
					trimmed := strings.TrimPrefix(req.URL.Path, matched.RoutePrefix)
					if trimmed == "" {
						trimmed = "/"
					}
					req.URL.Path = trimmed
				}
				req.Header.Set("X-Forwarded-Host", r.Host)
				if r.TLS != nil {
					req.Header.Set("X-Forwarded-Proto", "https")
				} else {
					req.Header.Set("X-Forwarded-Proto", "http")
				}
			}
			proxy.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, pErr error) {
				http.Error(rw, "Upstream site unavailable: "+pErr.Error(), http.StatusBadGateway)
			}
			proxy.ServeHTTP(w, r)
			return
		}

		// Static site serving
		if matchedByPrefix && path == matched.RoutePrefix {
			http.Redirect(w, r, matched.RoutePrefix+"/", http.StatusMovedPermanently)
			return
		}
		// Static sites served under a same-origin route prefix are untrusted
		// content. A sandbox without allow-same-origin makes the document's JS
		// unable to read privileged same-origin API responses/cookies.
		if matchedByPrefix {
			w.Header().Set("Content-Security-Policy", staticSiteSandboxCSP)
		} else {
			// Domain-matched hosted sites are isolated by their hostname and
			// must not inherit the admin SPA's script/connect restrictions.
			w.Header().Del("Content-Security-Policy")
		}
		rel := path
		if matchedByPrefix {
			rel = strings.TrimPrefix(path, matched.RoutePrefix)
		}
		if rel == "" || rel == "/" {
			rel = "/index.html"
		}
		for _, seg := range strings.Split(strings.ReplaceAll(rel, "\\", "/"), "/") {
			if seg == ".." {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
		}
		cleanRel := posixpath.Clean("/" + strings.TrimPrefix(rel, "/"))
		relPath := strings.TrimPrefix(cleanRel, "/")
		if relPath == "" {
			relPath = "index.html"
		}
		relPath = filepath.FromSlash(relPath)
		root, rootErr := os.OpenRoot(matched.RootDir)
		if rootErr != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		f, openErr := root.Open(relPath)
		if openErr != nil {
			http.NotFound(w, r)
			return
		}
		info, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			http.NotFound(w, r)
			return
		}
		if info.IsDir() {
			_ = f.Close()
			f, openErr = root.Open(filepath.Join(relPath, "index.html"))
			if openErr != nil {
				http.NotFound(w, r)
				return
			}
			info, statErr = f.Stat()
			if statErr != nil {
				_ = f.Close()
				http.NotFound(w, r)
				return
			}
		}
		defer f.Close()
		if !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}

// handleWebSites handles GET and POST at /api/v1/sites.
func handleWebSites(w http.ResponseWriter, r *http.Request) {
	initWebSites()
	switch r.Method {
	case http.MethodGet:
		webSitesMu.RLock()
		items := make([]WebSiteEntry, len(webSitesList))
		copy(items, webSitesList)
		webSitesMu.RUnlock()
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"baseDir": defaultWebSitesBaseDir(),
			"sites":   items,
		})
	case http.MethodPost:
		var body struct {
			Name        string `json:"name"`
			Mode        string `json:"mode"`
			RoutePrefix string `json:"routePrefix"`
			Domain      string `json:"domain"`
			RootDir     string `json:"rootDir"`
			ProxyTarget string `json:"proxyTarget"`
			StripPrefix *bool  `json:"stripPrefix"`
			Enabled     *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Dữ liệu site không hợp lệ")
			return
		}
		slug, err := normalizeSiteSlug(body.Name)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		mode := strings.ToLower(strings.TrimSpace(body.Mode))
		if mode == "" {
			mode = "static"
		}
		if mode != "static" && mode != "proxy" {
			writeJSON(w, http.StatusBadRequest, false, "mode phải là 'static' hoặc 'proxy'")
			return
		}

		domain, err := normalizeSiteDomain(body.Domain)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		prefixRaw := strings.TrimSpace(body.RoutePrefix)
		// Proxy entries are Domain-only. Serving a third-party app under the
		// admin origin/route prefix would let it call /api/v1 with the admin
		// cookie (SameSite does not protect same-origin), so reject it.
		if mode == "proxy" {
			if domain == "" {
				writeJSON(w, http.StatusBadRequest, false, "reverse-proxy entries require a custom Domain")
				return
			}
			if prefixRaw != "" {
				writeJSON(w, http.StatusBadRequest, false, "reverse-proxy entries cannot use a route prefix; use a custom Domain")
				return
			}
		}
		if prefixRaw == "" && domain == "" {
			prefixRaw = "/sites/" + slug
		}
		prefix, err := validateSiteRoutePrefix(prefixRaw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, false, err.Error())
			return
		}
		var rootDir, proxyTarget string
		if mode == "static" {
			dirRaw := strings.TrimSpace(body.RootDir)
			if dirRaw == "" {
				dirRaw = filepath.Join(defaultWebSitesBaseDir(), slug, "public")
			}
			rootDir, err = validateSiteRootDir(dirRaw)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, false, err.Error())
				return
			}
			if mkErr := os.MkdirAll(rootDir, 0755); mkErr != nil {
				writeJSON(w, http.StatusInternalServerError, false, "Không thể tạo thư mục site: "+mkErr.Error())
				return
			}
			ensureStarterIndexHTML(rootDir, slug)
		} else {
			proxyTarget, err = validateProxyTargetURL(body.ProxyTarget)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, false, err.Error())
				return
			}
		}

		enabled := true
		if body.Enabled != nil {
			enabled = *body.Enabled
		}
		stripPrefix := true
		if body.StripPrefix != nil {
			stripPrefix = *body.StripPrefix
		}

		now := time.Now().UTC().Format(time.RFC3339)
		entry := WebSiteEntry{
			ID:          slug,
			Name:        slug,
			Mode:        mode,
			RoutePrefix: prefix,
			Domain:      domain,
			RootDir:     rootDir,
			ProxyTarget: proxyTarget,
			StripPrefix: stripPrefix,
			Enabled:     enabled,
			CreatedAt:   now,
			UpdatedAt:   now,
		}

		webSitesMu.Lock()
		for _, existing := range webSitesList {
			if existing.ID == entry.ID {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusConflict, false, "Site '"+slug+"' đã tồn tại")
				return
			}
			if prefix != "" && existing.RoutePrefix == prefix {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusConflict, false, "routePrefix '"+prefix+"' đã được sử dụng")
				return
			}
		}
		webSitesList = append(webSitesList, entry)
		saveErr := saveWebSitesLocked()
		webSitesMu.Unlock()
		if saveErr != nil {
			writeJSON(w, http.StatusInternalServerError, false, "Không thể lưu cấu hình site: "+saveErr.Error())
			return
		}
		writeJSON(w, http.StatusCreated, true, entry)
	default:
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}

// handleWebSiteItem handles PUT/PATCH and DELETE at /api/v1/sites/{id}.
func handleWebSiteItem(w http.ResponseWriter, r *http.Request) {
	initWebSites()
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/sites/"), "/")
	if id == "" || strings.Contains(id, "/") {
		writeJSON(w, http.StatusBadRequest, false, "ID site không hợp lệ")
		return
	}

	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		var body struct {
			Enabled     *bool   `json:"enabled"`
			Domain      *string `json:"domain"`
			RoutePrefix *string `json:"routePrefix"`
			ProxyTarget *string `json:"proxyTarget"`
			StripPrefix *bool   `json:"stripPrefix"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "Dữ liệu cập nhật không hợp lệ")
			return
		}
		webSitesMu.Lock()
		idx := -1
		for i := range webSitesList {
			if webSitesList[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			webSitesMu.Unlock()
			writeJSON(w, http.StatusNotFound, false, "Không tìm thấy site")
			return
		}
		cand := webSitesList[idx]
		if body.Enabled != nil {
			cand.Enabled = *body.Enabled
		}
		if body.Domain != nil {
			d, dErr := normalizeSiteDomain(*body.Domain)
			if dErr != nil {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, dErr.Error())
				return
			}
			cand.Domain = d
		}
		if body.RoutePrefix != nil {
			p, pErr := validateSiteRoutePrefix(*body.RoutePrefix)
			if pErr != nil {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, pErr.Error())
				return
			}
			cand.RoutePrefix = p
		}
		if cand.Mode == "proxy" {
			if cand.Domain == "" {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, "reverse-proxy entries require a custom Domain")
				return
			}
			if cand.RoutePrefix != "" {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, "reverse-proxy entries cannot use a route prefix; use a custom Domain")
				return
			}
		}
		if body.ProxyTarget != nil && cand.Mode == "proxy" {
			pt, ptErr := validateProxyTargetURL(*body.ProxyTarget)
			if ptErr != nil {
				webSitesMu.Unlock()
				writeJSON(w, http.StatusBadRequest, false, ptErr.Error())
				return
			}
			cand.ProxyTarget = pt
		}
		if body.StripPrefix != nil {
			cand.StripPrefix = *body.StripPrefix
		}
		cand.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		webSitesList[idx] = cand
		updated := cand
		_ = saveWebSitesLocked()
		webSitesMu.Unlock()
		writeJSON(w, http.StatusOK, true, updated)
	case http.MethodDelete:
		webSitesMu.Lock()
		found := false
		var next []WebSiteEntry
		for _, s := range webSitesList {
			if s.ID == id {
				found = true
				continue
			}
			next = append(next, s)
		}
		if found {
			webSitesList = next
			_ = saveWebSitesLocked()
		}
		webSitesMu.Unlock()
		if !found {
			writeJSON(w, http.StatusNotFound, false, "Không tìm thấy site")
			return
		}
		writeJSON(w, http.StatusOK, true, map[string]interface{}{"deleted": true, "id": id})
	default:
		w.Header().Set("Allow", "PUT, PATCH, DELETE, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}
