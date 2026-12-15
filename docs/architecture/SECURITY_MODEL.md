# SECURITY MODEL — R3P HOME SERVER OS (`v1.1.37`)

## 1. Core Principles

1. **LAN management over explicit TLS (`:8443`).** The init script generates a self-signed ECDSA certificate/key (`/etc/r3p/api.crt`, `/etc/r3p/api.key`, mode `0600`); the daemon serves the SPA and `/api/v1/*` with TLS 1.2+ and does not fall back to cleartext. A port-80 listener redirects to HTTPS when TLS is configured (`R3P_ALLOW_HTTP=1` is required to intentionally serve cleartext).
2. **Same-origin API access.** Origin checks validate URL shape, scheme, hostname and effective port (a different port on the same host is a different origin). Only same-origin credentialed API requests are allowed; wildcard CORS is not enabled. Management responses set `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `X-Frame-Options`, `Permissions-Policy`, a restrictive `Content-Security-Policy`, and (over TLS) `Strict-Transport-Security`.
3. **Structured validation and explicit failure.** Config endpoints validate IPv4/netmask/port ranges/MAC/cron/preset allowlists, run commands with argument arrays, create `.bak` snapshots before UCI changes, and roll back on UCI errors.
4. **Execution is opt-in.** AI tool execution and direct command execution are independent, default-off capabilities behind an authenticated admin session.
5. **Signed remote updates.** GitHub OTA artifacts require an Ed25519 signature from the embedded release key. Manual uploads are an explicit admin-trusted path.

## 2. Authentication, Sessions and First Boot

- **Credentials accepted on `POST /api/v1/auth/session`:** Linux `/etc/shadow` password verification (SHA-256 `$5$` / SHA-512 `$6$` crypt vectors implemented in `crypt_shadow.go`) and an independent 256-bit API token (`R3P_API_TOKEN`, or `/etc/r3p/api-token` / `R3P_API_TOKEN_FILE`). The token is compared in constant time and is never returned or logged.
- **First-boot default:** the image ships `root`/`root` for initial provisioning. The API rejects this known weak/default credential with HTTP 403 from non-private remote addresses until the password is changed from the LAN. Local/private addresses (loopback, RFC1918/ULA, link-local) may still use the initial credential so an administrator can sign in and change it. **This guard covers the API only.** Dropbear password/root login remains enabled on the LAN by default; change the root password immediately after first boot. The firewall's WAN input is rejected by default, but any port-forward or tunnel to SSH bypasses that protection.
- **Password policy:** new passwords set through `POST /api/v1/access/password` must be 12–64 characters and contain no `\r`, `\n`, quotes, backslash or NUL. Existing shorter passwords remain usable from the LAN so the admin can replace them. A password change revokes all active API sessions; existing SSH sessions are not terminated.
- **Sessions and cookies:** valid logins issue `r3p_session` with `HttpOnly`, `SameSite=Strict`, `Path=/api/v1`, 8-hour expiry, and `Secure` when the connection uses TLS. Sessions have a bounded size (64 active). Deleting the session or changing the root password revokes access.
- **API token independence:** changing the root password no longer overwrites `/etc/r3p/api-token`; the token and Linux password are separate credentials and should be rotated independently.
- **Rate limiting:** failed logins are limited per source IP (10 failures per 5 minutes, HTTP 429 with `Retry-After`).
- **Wi-Fi / first-boot credentials:** the onboarding PSK is randomly generated per device and applied to every AP interface (including a secondary 5 GHz AP if present). The PSK and the admin password reminder are written to `/root/r3p-first-boot-credentials.txt` (mode `0600`). The file is root-only and should be deleted after saving the credentials. Connect by Ethernet for initial provisioning.
- **No default SMB exposure:** the image creates no SMB shares, users or guest shares; the API factory-share fallback is empty and `allow_guest_ipc` defaults off. Shares and accounts must be created from the authenticated NAS UI. Administrator-created shares are generated with `force_root` and world-writable directory masks for compatibility (the authenticated UI controls each share's `guest_ok` and user list); NAS storage directories remain world-writable at the filesystem layer, so SMB authorization must be configured deliberately and guest sharing should be avoided on untrusted networks.
- **Admin password field:** the API token is generated on first boot by the init script (`/etc/r3p/api-token`, `0600`), with a copy at `/root/r3p-api-token` for local SSH retrieval. The init script sets `/etc/r3p` to `0700` and keys/tokens to `0600`.

## 3. Secret Handling and Backups

- **Sanitized default backup (`GET /api/v1/system/backup`):** an allowlist archive. It includes selected non-secret UCI config (`/etc/config/*` except `wireless`, `network`, `ddns`; values are sanitized), `/etc/r3p/version.json`, `SYSTEM_BLUEPRINT.md`, `/etc/sysupgrade.conf`, `/etc/hosts`, `/etc/dnsmasq.conf`, and a redacted `r3p-db-sanitized.json` snapshot. It excludes `/etc/shadow`, Dropbear keys, the API token and TLS private key, the aria2 RPC token and `aria2.conf`, Wi-Fi/network/DDNS UCI config, crontabs, backup directories, session files, AI/Telegram/GDrive/downloader/DDNS JSON, saved Wi-Fi and downloader cookies. The old `?include_secrets=1` download path is rejected; a full export must be encrypted.
- **Encrypted full backup (`POST /api/v1/system/backup`):** JSON body `{"passphrase":"..."}` (minimum 10 characters) returns an encrypted full archive named `r3p-full-backup-<UTC>.r3pbak`. The container is identified by the `R3PBAK` magic header and uses AES-256-GCM with a PBKDF2-HMAC-SHA256 key (200,000 iterations, 16-byte random salt, 12-byte random nonce; the header is authenticated as additional data). It includes the full config/state set (including `/etc/config`, `/etc/r3p`, `/etc/crontabs`, Dropbear host keys, Samba data, `/etc/passwd` and `/etc/shadow`). Files are created mode `0600` and served as an attachment; the passphrase is never logged.
- **Restore (`POST /api/v1/system/restore`):** accepts multipart `file` with optional `passphrase` and `reboot` fields (or a raw body with query parameters for legacy clients). Encrypted R3PBAK files are auto-detected and require the passphrase; legacy `.tar.gz` archives remain supported without one. Both paths enforce archive safety (no path traversal, symlinks, devices or hardlinks) and a config whitelist.
- **Automatic backups:** `GET|POST /api/v1/system/autobackup` stores `encrypt` and `passphrase` settings. The passphrase is masked in `GET` responses, never logged, and auto-backups are encrypted when `encrypt` is enabled. Generated files are written mode `0600`.
- **Other secret-bearing files** (tokens, OAuth secrets, bot tokens, HTTP credentials) are stored root-only, masked on read APIs, and excluded from the sanitized archive and File Explorer denylist. See the File Explorer section below.

## 4. SSRF, Path Traversal, File Explorer and Hosted Sites

- **Outbound HTTP / SSRF protection (`ssrf_http.go`, `aria2.go`, `ai_agent.go`):** custom AdBlock sources, DDNS custom URLs, package downloads, download jobs and public AI base URLs validate schemes, block embedded credentials, reject loopback/private/link-local/unspecified/multicast destinations, and re-validate destinations across HTTP redirects. Local AI endpoints on loopback/private LAN hosts are permitted where the feature is designed to use them (for example Ollama) while link-local/metadata/multicast targets remain blocked.
- **File Explorer:** paths normalize via `path.Clean`; the denylist now also covers TLS keys, `aria2.conf`, `/etc/config/wireless|network|ddns`, `/root/r3p-api-token`, `uhttpd.key`, backup directories and the extended credential/state file set (both `/etc/...` and `/overlay/upper/...` forms). Symlink ancestors are rejected, operations are confined with Go `os.OpenRoot`, and inline SVG/HTML previews are not served.
- **Hosted sites (`web_sites.go`):** static site roots are validated and accessed through Go `os.OpenRoot` so symlinks cannot escape the site root. Same-origin route-prefix static sites are served with a CSP sandbox that omits `allow-same-origin`. Reverse-proxy entries are validated (http/https only, no embedded credentials, link-local/metadata/multicast targets rejected), require a dedicated `Domain`, and are rejected at the route-prefix matching layer.
- **Protected self-service:** `/api/v1/services/control` and package removal reject stopping, disabling or removing `r3p-api`.
- **Manual admin uploads:** file uploads are authenticated admin actions and remain admin-trusted. They are still validated for maximum size, tar path/symlink safety, ELF32 MIPSLE headers and sysupgrade `-T` where applicable. Do not treat the admin upload path as a signature-verified path.

## 5. OTA Integrity and Release Signing

- **Ed25519 release signatures:** the trust anchor is the public key compiled into the daemon (`source/backend/release_signature.go`):
  `721dff2160d4213a4f264c74bea3f7a74e4e10d8f66df1ffc8109ef1a0d5e905`
- **What must be signed:** GitHub `os_bundle`, direct `r3p_api` binary and `sysupgrade` updates download `<artifact>.sig` next to the artifact and verify it with the embedded key. Sysupgrade additionally requires `<artifact>.sha256`. Missing, malformed or non-matching signatures/checksums cause the update to be refused. The `.sig` file is detached hex Ed25519 over the exact artifact bytes.
- **Where the key lives:** the private key is never committed and is ignored under `build/keys/` (for example `build/keys/release.ed25519.key`). Signing is an offline release action; CI does not hold the key. Key generation, signing, backup and rotation are documented in `docs/RELEASE_SIGNING.md`.
- **Transport and validation:** remote GitHub fetches use an HTTPS-only public client with redirect/host validation, size limits and download timeouts. The signature check is independent of TLS so a changed GitHub account/repository or a compromised branch cannot silently replace the embedded trusted key without a signature.
- **Manual uploads:** see above; they do not require `.sig`. A forced sysupgrade still requires explicit admin action and cannot bypass archive/ELF safety checks.
- **Key rotation:** a new public key requires a new daemon build; release procedure must preserve trust across the transition (see `docs/RELEASE_SIGNING.md`).

## 6. AI Execution Controls

- `allow_exec` and `auto_execute` are independent booleans in the AI configuration; both default to `false`.
- LLM-generated tool blocks (including model-returned `/sh ` commands) execute only when `auto_execute` is enabled.
- A direct `!command` from the authenticated web UI or an allowlisted Telegram chat executes only when `allow_exec` is enabled.
- Telegram AI (`telegram_ai_enabled`) defaults to `false`.
- Request-level parameters may further restrict execution but can never raise it above the server policy. Terminal/tool execution remains behind an authenticated admin session.

## 7. Other Hardening Notes

- The init service runs the daemon unprivileged only insofar as OpenWrt/procd permits; the daemon itself needs root for UCI/firewall/file operations. Treat the API as root-equivalent and keep `/etc/r3p` and `build/keys` root-only.
- Remote access is intentionally supported for deployments that enable a WAN HTTPS rule (the R3P deployment can use DuckDNS on port 8443). This materially increases exposure: keep the independent API token and root password strong, never serve the admin UI over plaintext, and prefer a trusted ACME certificate, source-IP restriction, or VPN where practical. The generated self-signed certificate includes the configured DDNS hostname in its SAN; browsers still require an explicit exception until a trusted certificate is installed.
- The API is not safe to expose over HTTP. Plain HTTP is only for a trusted management LAN with TLS disabled intentionally; port 80 redirects to HTTPS when TLS is configured and `R3P_ALLOW_HTTP=1` overrides that explicitly. Existing sessions are in-memory and are lost on restart.

## 8. Operator Hardening Checklist (v1.1.37)

This is an operator-run pass after deploying v1.1.37, not an automatic migration:

- Rotate the root password, the API token (replace `/etc/r3p/api-token` and `/root/r3p-api-token`, keeping mode `0600`), the Wi-Fi AP PSKs (both AP interfaces, without changing the upstream station key), and the SMB root/admin passwords. Use passwords of at least 12 characters for admin/root where supported.
- Fix world-writable permissions found on the live device (for example configuration/script files that should be root-only) and confirm `/etc/r3p` is `0700` with secrets `0600`.
- Regenerate the self-signed TLS certificate/key pair and make sure the private key is `0600`.
- Re-check that the intended default SMB shares/users are absent, that only the intentional WAN 8443 management rule exists for remote access, and that no extra management ports are forwarded.
- External credentials (Telegram bot token, Gemini API key, Google OAuth client/refresh tokens, DuckDNS token) are **not** rotated by the application automatically. Rotate or revoke them manually at the provider, then re-enter the new values. Downloader cookies and other bearer credentials are likewise operator-managed.
