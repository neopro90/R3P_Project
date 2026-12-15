# API SPECIFICATION — R3P HOME SERVER OS (`v1.1.37`)

Base URL: `https://<router-ip>:8443/api/v1`

Every JSON response wraps data in a uniform envelope:
- Success: `{ "ok": true, "data": <payload> }`
- Error: `{ "ok": false, "error": "<message>" }`

## Authentication and transport

- All endpoints except `GET /api/v1/health` and `POST /api/v1/auth/session` require a valid `r3p_session` session cookie and a same-origin request. `GET /api/v1/auth/session` itself is authenticated and is used to check whether a session is active.
- A session lasts 8 hours. Cookies are `HttpOnly`, `SameSite=Strict`, scoped to `/api/v1`, and `Secure` when the request used HTTPS. `DELETE /api/v1/auth/session` revokes the current session; changing the root password revokes **all** sessions.
- The API token (`/etc/r3p/api-token`, or `R3P_API_TOKEN`/`R3P_API_TOKEN_FILE`) is independent of the Linux root password. Changing the root password does not overwrite the API token; changing the API token does not change the root password. The token is compared in constant time and is never logged.
- Failed login attempts are rate-limited per source IP (HTTP 429). The shipped first-boot `root`/`root` credential is rejected with HTTP 403 from non-private remote addresses until the password is changed from the LAN.
- New root passwords submitted via `POST /access/password` must be 12–64 characters. Existing weak passwords may still authenticate from the LAN so the admin can sign in and replace them.
- Same-origin checking validates the URL shape plus scheme, hostname and effective port; a different port on the same host is not treated as the same origin. Management responses carry `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `X-Frame-Options`, `Permissions-Policy`, a restrictive `Content-Security-Policy`, and (over TLS) `Strict-Transport-Security` (see `SECURITY_MODEL.md`).
- A plain HTTP listener on port 80 redirects to the HTTPS UI/API when TLS is configured; it does not bypass TLS. `R3P_ALLOW_HTTP=1` is required to intentionally serve cleartext.

## 1. Authentication & Telemetry

| Method | Route | Description |
|---|---|---|
| `GET` | `/health` | Unauthenticated liveness status (`version`, `arch`, `os`, uptime/status fields) |
| `GET` | `/auth/session` | Check active session status (requires the session cookie) |
| `POST` | `/auth/session` | Authenticate with Linux `/etc/shadow` password (`username` + `password`) or API token (`token`); returns `authenticated`, `expires_at` and sets `r3p_session` |
| `DELETE` | `/auth/session` | Revoke the current session and clear the cookie |
| `GET` | `/monitor/stream` | SSE live telemetry stream (`text/event-stream`) |
| `GET` | `/system` | System summary (`hostname`, `kernel`, `arch`, `version`, `hardware`, `lan_ip`, `timezone`, `internet`) |
| `GET` | `/memory` | `/proc/meminfo` & `/proc/iomem` breakdown (`physical_total_kb`, `reserved_kb`, `total_kb`, `used_kb`, `used_percent`) |

## 2. Network, Speedtest, Wireless & Firewall

| Method | Route | Description |
|---|---|---|
| `GET` | `/network` | Interface RX/TX byte counters and link status |
| `GET` | `/network/details` | Kernel routing table, active `/etc/resolv.conf` resolvers, ARP neighbors |
| `GET` | `/network/internet` | Live WAN reachability probe |
| `GET \| PUT` | `/network/interfaces-config` | View/save LAN, WAN, WWAN, USBWAN & quick gateway/DNS policy (enforces subnet overlap check) |
| `POST` | `/network/interfaces-config/action` | Bring interface `ifup` / `ifdown` or `reload` network stack |
| `POST` | `/network/speedtest?interface=wan` | Bound multi-stream HTTP download/upload speedtest + TCP RTT/jitter (returns `409` if a test is already active) |
| `GET \| PUT` | `/wireless` | Dual-band MT7615 radio configuration (`key` is masked on `GET`; update to change it) |
| `POST` | `/wireless/restart` | Reload wireless radios |
| `GET` | `/wireless/scan` | Nearby SSID scan; client Wi-Fi management is under `/wireless/client` and `/wireless/saved*` |
| `GET` | `/firewall` | Active UCI zones, NAT redirects, traffic rules & conntrack stats |
| `POST \| PATCH \| DELETE` | `/firewall/redirect` | Manage NAT port-forwarding rules (IPv4 + port validation, auto-rollback on commit error) |
| `POST \| PATCH \| DELETE` | `/firewall/rule` | Manage firewall traffic rules (`ACCEPT`/`DROP`/`REJECT`, `tcp`/`udp`/`all`) |

## 3. AdBlock, Access, DDNS & AI Assistant

| Method | Route | Description |
|---|---|---|
| `GET` | `/adblock` | AdBlock engine stats, DNS listening check, sources, whitelist & blacklist |
| `PUT` | `/adblock/config` | Update `enabled`, `force_dns`, `block_mode`, `upstream_dns`, `safe_search`, `auto_update` |
| `POST` | `/adblock/update` | Force refresh remote blocklists (SSRF checked) & reload `dnsmasq` |
| `POST \| PATCH \| DELETE` | `/adblock/lists` | Add/toggle/remove custom blocklist URLs |
| `POST \| DELETE` | `/adblock/domains` | Manage whitelist/blacklist entries; `/adblock/test` performs a domain lookup |
| `GET \| POST \| DELETE` | `/adblock/streams` | Live DNS stream inspector and stats reset |
| `GET` | `/access` | Dropbear SSH, DHCP pool, active/static leases, masked DDNS state |
| `PUT` | `/access/ssh` | Update SSH port & password/root-login policy |
| `PUT` | `/access/dhcp` | Configure `dnsmasq` LAN DHCP pool |
| `POST \| DELETE` | `/access/static-lease` | Add/remove MAC-bound DHCP static leases |
| `POST` | `/access/password` | Set the Linux root password (12–64 characters); revokes all active sessions and leaves `/etc/r3p/api-token` unchanged |
| `GET \| PUT` | `/access/ddns` | Configure DuckDNS/Cloudflare/No-IP/DynDNS/Custom DDNS; `POST /access/ddns/update` forces an update |
| `GET \| PUT` | `/ai/config` | Configure LLM provider, base URL, model, `allow_exec`, `auto_execute`, `telegram_ai_enabled` and related options; `api_key` is masked. The two execution flags are independent and default to `false` |
| `POST \| DELETE` | `/ai/chat` | Interactive chat, Browser Bridge continuation, bare-URL forwarding, `/sh ` commands & clear chat |
| `GET \| POST \| PUT \| DELETE` | `/ai/sessions` | Manage chat sessions; related collections are `/ai/memory`, `/ai/blueprint`, `/ai/quick-commands` |

AI execution semantics in v1.1.37:
- LLM-generated tool blocks (including `/sh ` commands returned by the model) run only when `auto_execute` is enabled.
- A direct `!command` submitted by the authenticated admin, or via an allowlisted Telegram chat, runs only when `allow_exec` is enabled.
- Both flags default to `false`; Telegram AI (`telegram_ai_enabled`) defaults to `false`. Request-side limits can only restrict a server policy, never raise execution above it.

## 4. Downloads, Telegram, GDrive, NAS & Files

| Method | Route | Description |
|---|---|---|
| `GET \| POST \| DELETE` | `/download/jobs` | Manage native `yt-dlp` / Aria2 download queue (`/download/jobs/{id}`, `/retry`) |
| `GET \| POST` | `/download/files` | Browse USB download library; `GET /download/file?sub_path=...` authenticated download |
| `GET \| PUT` | `/download/settings`, `/download/config` | Configure output directory, concurrency, schedules and quality preferences |
| `GET \| PUT \| DELETE` | `/download/cookies` | Manage Netscape `cookies.txt` for non-public `yt-dlp`/Facebook downloads; secrets are masked |
| `GET \| PUT \| DELETE` | `/telegram`, `/download/telegram/*` | Configure Telegram bot polling, URL vs AI auto-router, tests and logs |
| `GET \| POST \| PUT` | `/nas/gdrive-sync` | Configure Google Drive sync mappings & OAuth credentials (`POST .../run`, `/refresh`, `/clear-log`) |
| `GET` | `/usb/status`, `/nas/overview` | Disk partitions, temperatures & Samba4/FTP status; `/usb/mount`, `/usb/format`, `/usb/benchmark` act on storage |
| `GET \| POST \| PUT \| DELETE` | `/nas/services`, `/nas/shares`, `/nas/users` | Manage Samba4/FTP daemons, shared folders & UNIX/SMB accounts (`/nas/upload`, `/nas/download`, `/nas/mkdir`, `/nas/file`) |
| `GET \| POST \| DELETE` | `/explorer/list`, `/explorer/read`, `/explorer/raw`, `/explorer/write`, `/explorer/create`, `/explorer/delete` | Sandboxed Router File Explorer; sensitive credential/state paths and roots are denied |

## 5. Applications, Automation, IoT, Plugins, Sites, UCI, Backup & OTA

| Method | Route | Description |
|---|---|---|
| `GET \| POST` | `/services/all`, `/services/control` | Inspect procd services & control (`r3p-api` protected from stop/disable) |
| `GET \| POST \| DELETE` | `/packages`, `/packages/repos`, `/packages/search`, `/packages/install`, `/packages/remove` | APK/IPK package manager & GitHub repo inspector; `/packages/update-feeds` refreshes feeds |
| `GET \| POST \| PATCH \| DELETE` | `/automation/cron` | Manage root crontab schedules; `POST /automation/run` runs a validated entry |
| `GET \| POST \| PUT \| DELETE` | `/iot` | IoT LAN device & MQTT broker monitoring; `POST /iot/ping` probes an IoT target |
| `GET \| POST` | `/plugins` | Preset-allowlisted system plugins (`ram_flush`, `lan_probe`, `nand_health`, `dns_reload`, etc.) |
| `GET \| POST` | `/sites` | List & create lightweight static sites or reverse-proxy entries under `/mnt/sda1/Data/sites` |
| `PUT \| PATCH \| DELETE` | `/sites/{id}` | Toggle, update or remove a hosted site/proxy entry |
| `GET \| PUT` | `/config`; `GET /config/backups`; `POST /config/restore` | Direct UCI editor with `uci show` syntax validation, `.bak` backup & restore |
| `GET` | `/system/backup` | Download the **sanitized** config/state archive. It excludes credentials, TLS keys, Wi-Fi/network configuration and other secrets. The old `?include_secrets=1` mode is removed (HTTP 400) |
| `POST` | `/system/backup` | JSON `{"passphrase":"..."}` (minimum 10 characters) → encrypted **full** backup as `r3p-full-backup-<UTC>.r3pbak` in an R3PBAK container (AES-256-GCM, PBKDF2-SHA256, authenticated header). The response is an attachment; passphrase is never logged |
| `POST` | `/system/restore` | Restore an archive. Multipart fields: `file`, optional `passphrase`, optional `reboot`. Encrypted R3PBAK files are auto-detected and require the passphrase; legacy `.tar.gz` archives still work. Restore enforces archive path/symlink safety and an allowlist of config paths |
| `GET \| POST` | `/system/autobackup` | Read/save auto-backup settings, including `encrypt` and `passphrase` (the passphrase is masked in `GET` responses and never logged). `POST /system/autobackup/run` runs now; `GET/DELETE /system/autobackup/file?file=...` downloads or removes a generated backup |
| `GET \| POST` | `/system/db` | Inspect embedded `/etc/r3p/r3p.db` bucket counts/size and run `sync` / `migrate` |
| `GET \| PUT \| POST` | `/ui/preferences` | Persist UI theme, locale, layout and dashboard state in `r3p.db` |
| `POST` | `/system/restore`, `/system/settings`, `/system/drop-caches`, `/system/reboot` | Validated archive restore, hostname/timezone update & power controls |
| `GET \| PUT \| POST` | `/system/firmware/status`, `/config`, `/github-check`, `/github-update`, `/upload`, `/apply` | GitHub/manual OTA updater. GitHub `os_bundle`/`r3p_api` and `sysupgrade` downloads require a valid detached Ed25519 signature (`<artifact>.sig`) from the embedded release key; sysupgrade additionally requires `<artifact>.sha256`. Manual admin uploads are admin-trusted but still validated for size, tar safety, ELF32 MIPSLE headers and (when applicable) checksums. See `docs/RELEASE_SIGNING.md` |

Note: `Readme.md` and the security/architecture documents describe the operational context for these endpoints. Where this summary and the source disagree, the source and tested behaviour win.
