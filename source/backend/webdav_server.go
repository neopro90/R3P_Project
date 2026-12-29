package main

import (
	"crypto/subtle"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

const webdavConfigFile = "/etc/r3p/webdav.json"

type WebDAVConfig struct {
	Enabled        bool   `json:"enabled"`
	ReadOnly       bool   `json:"read_only"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	HasPassword    bool   `json:"has_password"`
	PasswordMasked string `json:"password_masked,omitempty"`
	RootDir        string `json:"root_dir"`
}

var webdavMu sync.Mutex

func defaultWebDAVConfig() WebDAVConfig {
	root := "/mnt/sda1/Share"
	if _, err := os.Stat("/mnt/sda1"); err != nil {
		root = "/overlay/share"
	}
	return WebDAVConfig{
		Enabled:  false,
		ReadOnly: true,
		Username: "r3p",
		Password: "",
		RootDir:  root,
	}
}

func loadWebDAVConfig() WebDAVConfig {
	webdavMu.Lock()
	defer webdavMu.Unlock()
	cfg := defaultWebDAVConfig()
	settingsDBLoadJSON(bucketSettings, "webdav_config", webdavConfigFile, &cfg)
	if strings.TrimSpace(cfg.Username) == "" {
		cfg.Username = "r3p"
	}
	if strings.TrimSpace(cfg.RootDir) == "" {
		cfg.RootDir = "/mnt/sda1/Share"
	}
	cfg.HasPassword = cfg.Password != ""
	cfg.PasswordMasked = maskSecretKey(cfg.Password)
	return cfg
}

func saveWebDAVConfig(cfg WebDAVConfig) error {
	webdavMu.Lock()
	defer webdavMu.Unlock()
	cfg.HasPassword = cfg.Password != ""
	return settingsDBSaveJSON(bucketSettings, "webdav_config", webdavConfigFile, 0600, cfg)
}

func isAllowedWebDAVRoot(root string) bool {
	cleaned := filepath.ToSlash(filepath.Clean(strings.TrimSpace(root)))
	if cleaned == "" || strings.Contains(cleaned, "..") {
		return false
	}
	return cleaned == "/mnt/sda1" || strings.HasPrefix(cleaned, "/mnt/sda1/") ||
		cleaned == "/overlay/share" || strings.HasPrefix(cleaned, "/overlay/share/")
}

func resolveWebDAVPath(rootDir, reqPath string) (string, string, error) {
	rel := strings.TrimPrefix(reqPath, "/dav")
	if decoded, err := url.PathUnescape(rel); err == nil {
		rel = decoded
	}
	if strings.Contains(rel, "\x00") || strings.Contains(rel, "\\") {
		return "", "", errors.New("invalid path")
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", "", errors.New("path traversal blocked")
		}
	}
	cleanedRel := path.Clean("/" + rel)
	if strings.Contains(cleanedRel, "\x00") {
		return "", "", errors.New("invalid path")
	}
	// Block hidden R3P internal metadata files on USB root
	base := path.Base(cleanedRel)
	if strings.HasPrefix(base, ".r3p-") {
		return "", "", errors.New("access to internal metadata denied")
	}

	rootClean := filepath.Clean(rootDir)
	realRoot, err := filepath.EvalSymlinks(rootClean)
	if err != nil {
		realRoot = rootClean
	}
	target := filepath.Join(realRoot, filepath.FromSlash(strings.TrimPrefix(cleanedRel, "/")))
	relCheck, err := filepath.Rel(realRoot, target)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		return "", "", errors.New("path traversal blocked")
	}
	// If target exists, resolve symlinks and verify containment inside realRoot
	if realTarget, sErr := filepath.EvalSymlinks(target); sErr == nil {
		rc, rErr := filepath.Rel(realRoot, realTarget)
		if rErr != nil || rc == ".." || strings.HasPrefix(rc, ".."+string(os.PathSeparator)) {
			return "", "", errors.New("symlink escape blocked")
		}
		target = realTarget
	} else {
		// For new files (PUT/MKCOL), ensure parent directory doesn't escape via symlink
		parent := filepath.Dir(target)
		if realParent, pErr := filepath.EvalSymlinks(parent); pErr == nil {
			rc, rErr := filepath.Rel(realRoot, realParent)
			if rErr != nil || rc == ".." || strings.HasPrefix(rc, ".."+string(os.PathSeparator)) {
				return "", "", errors.New("parent symlink escape blocked")
			}
		}
	}
	return target, cleanedRel, nil
}

func webdavCheckBasicAuth(r *http.Request, cfg WebDAVConfig) bool {
	if strings.TrimSpace(cfg.Password) == "" {
		return false
	}
	u, p, ok := r.BasicAuth()
	if !ok {
		return false
	}
	uMatch := subtle.ConstantTimeCompare([]byte(u), []byte(cfg.Username)) == 1
	pMatch := subtle.ConstantTimeCompare([]byte(p), []byte(cfg.Password)) == 1
	return uMatch && pMatch
}

func escapeWebDAVHref(relPath string, isDir bool) string {
	parts := strings.Split(strings.TrimPrefix(relPath, "/"), "/")
	var enc []string
	for _, p := range parts {
		if p == "" {
			continue
		}
		enc = append(enc, url.PathEscape(p))
	}
	href := "/dav/"
	if len(enc) > 0 {
		href += strings.Join(enc, "/")
		if isDir {
			href += "/"
		}
	}
	return href
}

func xmlEscapeString(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func writeWebDAVPropResponse(w io.Writer, href string, fi os.FileInfo) {
	isDir := fi.IsDir()
	name := fi.Name()
	if href == "/dav/" {
		name = "Share"
	}
	modTime := fi.ModTime().UTC().Format(http.TimeFormat)
	fmt.Fprintf(w, "<D:response><D:href>%s</D:href><D:propstat><D:prop>", xmlEscapeString(href))
	fmt.Fprintf(w, "<D:displayname>%s</D:displayname>", xmlEscapeString(name))
	fmt.Fprintf(w, "<D:getlastmodified>%s</D:getlastmodified>", xmlEscapeString(modTime))
	if isDir {
		fmt.Fprint(w, "<D:resourcetype><D:collection/></D:resourcetype>")
	} else {
		ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if ct == "" {
			ct = "application/octet-stream"
		}
		fmt.Fprint(w, "<D:resourcetype/>")
		fmt.Fprintf(w, "<D:getcontentlength>%d</D:getcontentlength>", fi.Size())
		fmt.Fprintf(w, "<D:getcontenttype>%s</D:getcontenttype>", xmlEscapeString(ct))
	}
	fmt.Fprint(w, "</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>")
}

// handleWebDAV serves RFC 4918 WebDAV at /dav/ for direct-play video/photo streaming & file access.
func handleWebDAV(w http.ResponseWriter, r *http.Request) {
	cfg := loadWebDAVConfig()
	if !cfg.Enabled {
		http.Error(w, "R3P WebDAV server is disabled (enable it in Share & USB).", http.StatusServiceUnavailable)
		return
	}
	if !webdavCheckBasicAuth(r, cfg) {
		w.Header().Set("WWW-Authenticate", `Basic realm="R3P WebDAV"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("DAV", "1")
	w.Header().Set("MS-Author-Via", "DAV")

	allowMethods := "OPTIONS, GET, HEAD, PROPFIND"
	if !cfg.ReadOnly {
		allowMethods += ", PUT, MKCOL, DELETE, MOVE"
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", allowMethods)
		w.WriteHeader(http.StatusOK)
		return
	}

	target, cleanedRel, err := resolveWebDAVPath(cfg.RootDir, r.URL.Path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	switch r.Method {
	case "PROPFIND":
		fi, statErr := os.Stat(target)
		if statErr != nil {
			http.NotFound(w, r)
			return
		}
		depth := strings.TrimSpace(r.Header.Get("Depth"))
		if depth == "" {
			depth = "1"
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprint(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
		writeWebDAVPropResponse(w, escapeWebDAVHref(cleanedRel, fi.IsDir()), fi)
		if fi.IsDir() && depth != "0" {
			if entries, rErr := os.ReadDir(target); rErr == nil {
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), ".r3p-") {
						continue
					}
					if cfi, cErr := e.Info(); cErr == nil {
						childRel := path.Join(cleanedRel, e.Name())
						writeWebDAVPropResponse(w, escapeWebDAVHref(childRel, cfi.IsDir()), cfi)
					}
				}
			}
		}
		fmt.Fprint(w, `</D:multistatus>`)

	case http.MethodGet, http.MethodHead:
		fi, statErr := os.Stat(target)
		if statErr != nil {
			http.NotFound(w, r)
			return
		}
		if fi.IsDir() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>R3P WebDAV %s</title><h3>R3P WebDAV: %s</h3><ul>",
				xmlEscapeString(cleanedRel), xmlEscapeString(cleanedRel))
			if entries, rErr := os.ReadDir(target); rErr == nil {
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), ".r3p-") {
						continue
					}
					href := escapeWebDAVHref(path.Join(cleanedRel, e.Name()), e.IsDir())
					fmt.Fprintf(w, `<li><a href="%s">%s</a></li>`, xmlEscapeString(href), xmlEscapeString(e.Name()))
				}
			}
			fmt.Fprint(w, "</ul>")
			return
		}
		f, oErr := os.Open(target)
		if oErr != nil {
			http.Error(w, "cannot open file", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		// http.ServeContent handles HTTP Range (206 Partial Content) automatically for smooth video seeking!
		http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)

	case http.MethodPut:
		if cfg.ReadOnly {
			http.Error(w, "WebDAV is in Read-Only mode", http.StatusForbidden)
			return
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			http.Error(w, "mkdir failed", http.StatusInternalServerError)
			return
		}
		tmp := target + ".davtmp"
		out, err := os.Create(tmp)
		if err != nil {
			http.Error(w, "create failed", http.StatusInternalServerError)
			return
		}
		_, cpErr := io.Copy(out, r.Body)
		clErr := out.Close()
		if cpErr != nil || clErr != nil {
			_ = os.Remove(tmp)
			http.Error(w, "write failed", http.StatusInternalServerError)
			return
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			http.Error(w, "commit failed", http.StatusInternalServerError)
			return
		}
		invalidateStorageIndexCache()
		w.WriteHeader(http.StatusCreated)

	case "MKCOL":
		if cfg.ReadOnly {
			http.Error(w, "WebDAV is in Read-Only mode", http.StatusForbidden)
			return
		}
		if err := os.Mkdir(target, 0755); err != nil {
			http.Error(w, "mkcol failed", http.StatusConflict)
			return
		}
		invalidateStorageIndexCache()
		w.WriteHeader(http.StatusCreated)

	case http.MethodDelete:
		if cfg.ReadOnly {
			http.Error(w, "WebDAV is in Read-Only mode", http.StatusForbidden)
			return
		}
		if cleanedRel == "/" {
			http.Error(w, "cannot delete root", http.StatusForbidden)
			return
		}
		if err := os.RemoveAll(target); err != nil {
			http.Error(w, "delete failed", http.StatusInternalServerError)
			return
		}
		invalidateStorageIndexCache()
		w.WriteHeader(http.StatusNoContent)

	case "MOVE":
		if cfg.ReadOnly {
			http.Error(w, "WebDAV is in Read-Only mode", http.StatusForbidden)
			return
		}
		destHeader := strings.TrimSpace(r.Header.Get("Destination"))
		du, uErr := url.Parse(destHeader)
		if uErr != nil || !strings.HasPrefix(du.Path, "/dav") {
			http.Error(w, "invalid Destination header", http.StatusBadRequest)
			return
		}
		destTarget, _, dErr := resolveWebDAVPath(cfg.RootDir, du.Path)
		if dErr != nil {
			http.Error(w, dErr.Error(), http.StatusForbidden)
			return
		}
		if err := os.Rename(target, destTarget); err != nil {
			http.Error(w, "move failed", http.StatusInternalServerError)
			return
		}
		invalidateStorageIndexCache()
		w.WriteHeader(http.StatusCreated)

	default:
		w.Header().Set("Allow", allowMethods)
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
	}
}

func collectRemoteAccessStatus() map[string]interface{} {
	wgToolsInstalled := hasBinary("wg")
	wgKernelLoaded := false
	if _, err := os.Stat("/sys/module/wireguard"); err == nil {
		wgKernelLoaded = true
	}

	var wgIfaceList []string
	if wgToolsInstalled {
		if out, err := runCmd(2, "wg", "show", "interfaces"); err == nil {
			wgIfaceList = strings.Fields(out)
		}
	}
	if len(wgIfaceList) == 0 {
		if out, err := runCmd(2, "sh", "-c", "ip -o link show type wireguard 2>/dev/null | awk -F': ' '{print $2}' | cut -d@ -f1"); err == nil {
			wgIfaceList = strings.Fields(out)
		}
	}

	wgConfigured := false
	if out, err := runCmd(2, "sh", "-c", "uci -q show network 2>/dev/null | grep -q \"\\.proto='wireguard'\""); err == nil {
		_ = out
		wgConfigured = true
	}
	if len(wgIfaceList) > 0 {
		wgConfigured = true
	}

	wgInstalled := wgToolsInstalled || wgKernelLoaded || wgConfigured || len(wgIfaceList) > 0
	cfInstalled := hasBinary("cloudflared")
	tsInstalled := hasBinary("tailscale")

	lanIP := strings.TrimSpace(getLANPrimaryIP())
	if lanIP == "" {
		lanIP = "192.168.1.7"
	}
	return map[string]interface{}{
		"lan_ip":                    lanIP,
		"webdav_url":                fmt.Sprintf("https://%s:8443/dav/", lanIP),
		"wireguard_installed":       wgInstalled,
		"wireguard_tools_installed": wgToolsInstalled,
		"wireguard_configured":      wgConfigured,
		"wireguard_interfaces":      wgIfaceList,
		"cloudflared_installed":     cfInstalled,
		"tailscale_installed":       tsInstalled,
	}
}

func hasBinary(name string) bool {
	if _, err := runCmd(2, "which", name); err == nil {
		return true
	}
	for _, dir := range []string{"/usr/bin", "/usr/sbin", "/sbin", "/bin", "/usr/local/bin"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func getLANPrimaryIP() string {
	out, err := runCmd(2, "sh", "-c", "ip -4 addr show br-lan 2>/dev/null | awk '/inet /{print $2}' | cut -d/ -f1 | head -n1")
	if err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	return ""
}

// GET / PUT /api/v1/nas/webdav
func handleNASWebDAVConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := loadWebDAVConfig()
		safe := cfg
		safe.Password = ""
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"config":        safe,
			"remote_access": collectRemoteAccessStatus(),
		})
	case http.MethodPut:
		var body struct {
			Enabled  *bool  `json:"enabled"`
			ReadOnly *bool  `json:"read_only"`
			Username string `json:"username"`
			Password string `json:"password"`
			RootDir  string `json:"root_dir"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, false, "invalid JSON")
			return
		}
		cfg := loadWebDAVConfig()
		if body.Enabled != nil {
			cfg.Enabled = *body.Enabled
		}
		if body.ReadOnly != nil {
			cfg.ReadOnly = *body.ReadOnly
		}
		if u := strings.TrimSpace(body.Username); u != "" {
			cfg.Username = u
		}
		if p := strings.TrimSpace(body.Password); p != "" && !strings.Contains(p, "••••") {
			if len(p) < 6 {
				writeJSON(w, http.StatusBadRequest, false, "mật khẩu WebDAV phải tối thiểu 6 ký tự")
				return
			}
			cfg.Password = p
		}
		if rd := strings.TrimSpace(body.RootDir); rd != "" {
			if !isAllowedWebDAVRoot(rd) {
				writeJSON(w, http.StatusBadRequest, false, "thư mục gốc WebDAV chỉ cho phép trong /mnt/sda1 hoặc /overlay/share")
				return
			}
			cfg.RootDir = filepath.ToSlash(filepath.Clean(rd))
		}
		if cfg.Enabled && strings.TrimSpace(cfg.Password) == "" {
			writeJSON(w, http.StatusBadRequest, false, "vui lòng đặt mật khẩu WebDAV trước khi bật")
			return
		}
		if err := saveWebDAVConfig(cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, false, err.Error())
			return
		}
		safe := loadWebDAVConfig()
		safe.Password = ""
		writeJSON(w, http.StatusOK, true, map[string]interface{}{
			"saved":         true,
			"config":        safe,
			"remote_access": collectRemoteAccessStatus(),
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
	}
}
