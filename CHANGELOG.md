# Changelog — R3P Home Server OS

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

> **Historical note (2026-12-15):** releases v1.1.27–v1.1.35 were tagged in Git but were not consistently recorded in this file. Their details may be incomplete; consult `git log` and the release tags. The entries below are not a complete history.

## [v1.1.38] - 2026-12-15 (Revision 38)

### Fixed
- **Dashboard tall-viewport layout:** the dashboard no longer leaves a large empty pane under the cards on tall desktop screens. The live log is now a full-width final row that grows to fill the remaining height; 1440×1000 and 1842×1285 were checked with the dashboard fitting the viewport.
- **Clients table:** the connected-device table now shows all current rows instead of clipping the fifth lease with a partial row.

### Changed
- **Hass themes are now structurally distinct:** Classic is flat/compact with 6–8px surfaces, Mushroom is frosted glass with 16px cards/pill controls and violet glow, and Neon is a square-cornered green HUD with a grid background, glow borders and monospace headings. Both dark and light modes are covered.
- **Theme selection:** choosing a style applies its signature accent (Classic blue, Mushroom violet, Neon green) and the appearance menu now shows a visual preview and short description for each style. Accent swatches remain available for manual overrides.
- **Dashboard shortcuts:** added a compact "Truy cập nhanh" card with links to System, Access, Firewall, AI/Telegram, Downloads and Apps.
- **v1.1.38 firmware images:** factory and sysupgrade images were rebuilt from source commit `b8c2437` with OpenWrt 25.12.5 ImageBuilder; `sysupgrade -T` accepted the sysupgrade image on the target. PB-Boot/Recovery remain historical v1.0.0-rc1 images. The firmware was not flashed during this app-level rollout.

### Tests
- Frontend: `npm test` 22/22 and `npm run build` passed. Theme preference tests now assert the style-signature accent behaviour.
- Live UI regression: 17 routes captured in the default theme, plus light-mode dashboard/System checks; no H1 truncation.
- Live app rollout: the signed v1.1.38 bundle was deployed; the device binary and web index hashes match the release artifacts, and the dashboard was checked at 1842×1285 and 1440×1000 with all three themes in dark and light modes.

## [v1.1.37] - 2026-12-15 (Revision 37)

### Security
- **CORS/origin validation:** same-origin checks now compare scheme, hostname and effective port (not just hostname), preventing cross-origin reads from another local service on a different port.
- **Security headers:** management responses now send CSP, HSTS and Permissions-Policy headers in addition to the existing nosniff/referrer/frame protections.
- **Authentication hardening:** new admin passwords require 12–64 characters; changing the root password revokes all active sessions and no longer overwrites the independent API token. The shipped first-boot `root`/`root` credential is accepted by the API only from local/private addresses until the password is changed from the LAN.
- **First-boot provisioning:** the Wi-Fi PSK is randomly generated per device and written only to `/root/r3p-first-boot-credentials.txt` (mode `0600`). No SMB shares, users or guest access are created by default.
- **SMB defaults:** Samba4, ksmbd and the API factory-share fallback all ship with no shares/users, no guest shares and `allow_guest_ipc=0`. Shares remain an explicit authenticated admin action. The factory-first-boot Wi-Fi setup also secures any secondary AP interface with the per-device PSK.
- **TLS certificate names:** regenerated self-signed certificates now cover the router hostname, active LAN IPs and the configured DuckDNS hostname (read from `/etc/r3p/ddns.json`), so remote access through DuckDNS no longer has an avoidable hostname-mismatch error.
- **File Explorer:** the sensitive-path denylist now covers additional credential and state files.
- **Hosted sites:** static-site serving blocks symlink escapes; same-origin route-prefix static sites are served with a CSP sandbox; reverse-proxy entries are restricted as documented in the API/security docs.
- **AI execution gates:** `allow_exec` and `auto_execute` are independent and default to `false`; LLM-generated tool blocks require `auto_execute`; direct `!command` execution via the web UI or allowlisted Telegram chat requires `allow_exec`; Telegram AI defaults to off.

### Added
- **Encrypted full backups:** `POST /api/v1/system/backup` with `{"passphrase":"..."}` returns an encrypted `.r3pbak` full backup (AES-256-GCM, PBKDF2-SHA256). Restore accepts a passphrase form field. Auto-backup configuration supports `encrypt` and a masked `passphrase`; auto-backups are encrypted when enabled.
- **Release signing:** release artifacts are signed with Ed25519 detached `.sig` files. GitHub OTA bundle/binary/sysupgrade downloads require a signature; sysupgrade additionally requires its `.sha256` sidecar. Signing tooling, key generation, key backup/rotation and verification are documented in `docs/RELEASE_SIGNING.md`.
- **v1.1.37 firmware images:** custom factory and sysupgrade images were rebuilt from the release source with OpenWrt 25.12.5 ImageBuilder (including the APK ABI-tag extraction workaround in `scripts/patch-imagebuilder-apk.sh`). `sysupgrade -T` accepted the sysupgrade image on the target; it was not flashed during this release. The factory image, sysupgrade image and `miwifi.bin` copy in `releases/firmware-bin/` are current; PB-Boot/Recovery remain historical v1.0.0-rc1 images.
- **CI:** `.github/workflows/ci.yml` runs `go vet`/`go test` and frontend tests/build on pushes and pull requests.

### Changed
- **Sanitized backups:** the default `GET /api/v1/system/backup` archive no longer includes TLS private keys, aria2 RPC configuration, Wi-Fi PSKs or other excluded secrets; it remains a config/state archive for migration and diagnostics.
- **OTA policy:** manual admin uploads remain admin-trusted; remote GitHub updates are now rejected without a valid Ed25519 signature and, for sysupgrade images, a matching SHA-256 sidecar.
- **Release tooling:** `scripts/upload-github-rev.ps1` now runs tests/vet before building, uses explicit staging instead of `git add -A`, records the real source commit, and signs artifacts. `scripts/flash-router.sh` selects the newest image and no longer hides `sysupgrade` failures. Firmware overlay `build/files/etc` content is now trackable; generated `build/files/usr` and `build/files/www` remain ignored, and `build/keys/` is ignored.
- **Documentation:** API, security, data-model and architecture docs, flashing guides and project records were aligned with the v1.1.37 behaviour.
- **Frontend:** Vietnamese-first UI with a consistent design-token system, responsive desktop/mobile layouts, light/dark/Hass themes, proper landmarks/landmark titles/focus-visible styling, a focus-trapped native confirm dialog (no `window.confirm`), stream-error banner, accessible topbar appearance/account menus, safe local Markdown rendering for AI replies, responsive card headings/action rows and a loading state for NAS users. The incomplete EN/CN language cycle was removed from visible chrome. The Dashboard AdBlock/lease widgets and SystemView backup, restore, update and password flows were aligned with the v1.1.37 API contracts.

## [v1.1.36] - 2026-12-05 (Revision 36)

### Added
- **Downloader Netscape Cookie Support:** Added `/api/v1/download/cookies` (`GET/PUT/DELETE`), `/etc/r3p/downloader-cookies.txt` (`0600`, excluded from File Explorer & sanitized backups), `--cookies` injection for `yt-dlp`, cookie-authenticated fallback in `tryDownloadSocialImagePost`, and Cookie management UI in `DownloadBotView.vue`.
- **Lightweight Web / Blog Host & Reverse Proxy (`web_sites.go`, `WebSitesView.vue`):** Added `/api/v1/sites` & `/api/v1/sites/{id}` CRUD and `webSitesMiddleware` to host static sites/blogs from `/mnt/sda1/Data/sites/` and reverse-proxy LAN apps via `domain` or `routePrefix`.
- **AdBlock DoH Forwarder & Streaming Writer (`adblock.go`, `AdblockView.vue`):** Added embedded Go DNS-over-HTTPS UDP forwarder (`127.0.0.1:5053`), streaming `bufio.Writer` config generation to cut MIPS RAM spikes, and bounded ring-eviction for `syncAdblockStreamsFromLogs`.

### Changed & Fixed
- **Distinct Hass UI Themes (`style.css`):** Differentiated `hass-classic` (flat Material carbon), `hass-mushroom` (frosted glass + pill controls), and `hass-neon` (cyber HUD grid + monospace headers).
- **USB `/mnt/sda1/Share` Case Preservation (`downloader.go`, `usb_wireless_wan.go`):** Stopped auto-creating lowercase `/mnt/sda1/share` when user-created `/mnt/sda1/Share` already exists.

## [1.0.0-rc1] - 2026-11-06

### Added
- Phase 3 System Architecture deliverables: `docs/architecture/SYSTEM_ARCHITECTURE.md`, `docs/architecture/DATA_MODEL.md`, `docs/architecture/SECURITY_MODEL.md`, `docs/api/API_SPECIFICATION.md`.
- Phase 4 Resource Budget & Package Compatibility assessment: `reports/architecture/PACKAGE_COMPATIBILITY.md`.
- Phase 5 Firmware Build & Validation Report: `reports/build/BASELINE_BUILD_REPORT.md`.
- Phase 7 Frontend Build Quality Report: `reports/build/FRONTEND_TEST_REPORT.md`.
- Phase 10 Security Hardening Audit: `reports/architecture/SECURITY_AUDIT.md`.
- Phase 11 Disaster Recovery Plan: `deployment/recovery/RECOVERY_PLAN.md`.
- Production firmware release artifacts in `releases/v1.0.0-rc1/`.

### Fixed
- **LAN IPv4 Netmask Routing Bug:** Fixed first-boot configuration in `build/files/etc/uci-defaults/99-r3p-setup` to explicitly set `network.lan.netmask='255.255.255.0'` and `network.lan.ipaddr='192.168.2.1'`, preventing netifd from defaulting to `/32` host-only subnet.
- **Dropbear Dual-Stack Binding:** Removed `Interface='lan'` restriction so SSH binds dual-stack (`0.0.0.0:22` and `[::]:22`), allowing immediate access over IPv4 and IPv6.
- **Go API Server Dual-Stack Binding:** Configured `R3P_BIND=""` in procd init script to enable simultaneous IPv4 and IPv6 socket listening.
