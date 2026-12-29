# Changelog — R3P Home Server OS

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

> **Historical note (2026-12-15):** releases v1.1.27–v1.1.35 were tagged in Git but were not consistently recorded in this file. Their details may be incomplete; consult `git log` and the release tags. The entries below are not a complete history.

## [v1.3.46] - 2026-12-29 (Revision 46)

### Fixed
- **QR Code Format & Alignment Pattern Fix (`source/backend/qr_code.go`):** fixed `applyQRFormat()` MSB-first bit order and alignment pattern placement on row/col 6 for QR Versions 7+ (verified with `zxing-cpp` across 279-byte WireGuard `.conf` payloads for iOS/iPadOS scanning).

## [v1.3.45] - 2026-12-29 (Revision 45)

### Fixed
- **Double-Pipe DeepSeek DSML Regex (`source/backend/ai_agent.go`):** updated `dsmlInvokeRegex`, `dsmlParamRegex`, and `dsmlMarkupRegex` to match multi-pipe/spaced `< |  | DSML |  | ...>` variants so DeepSeek V3 tool calls (`r3p_status`, `wireguard_qr`, `exec_cmd`) always execute cleanly and never leak raw DSML to Telegram.

## [v1.3.44] - 2026-12-29 (Revision 44)

### Added & Fixed
- **Rich Dashboard VPN Monitor Widget (`frontend/src/components/dashboard/DashboardVpnCard.vue`):** upgraded with interactive WireGuard/Cloudflared/Tailscale tabs, live RX/TX throughput rate (`B/s`–`MB/s`) with a real-time dual sparkline, 1-click interface UP/DOWN toggle, and per-peer endpoint/handshake/RX/TX telemetry.
- **Pure-Go WireGuard QR Code PNG Generator (`source/backend/qr_code.go`, `RemoteTunnelsPanel.vue`):** zero-dependency QR Code PNG encoder for iOS/Android WireGuard configs, returned inline in `POST /api/v1/access/tunnels/wireguard/peer`, `POST /api/v1/access/tunnels/wireguard/qr`, and displayed directly in the Web UI.
- **AI Agent WireGuard Live Awareness, DSML Fix & `<wireguard_qr>` (`source/backend/ai_agent.go`, `ai_system_control.go`):**
  - Added `normalizeDSMLToolCalls()` + DSML stripping so DeepSeek V3 never leaks raw `< | DSML | ...>` markup to Telegram/Web UI.
  - Added `formatVPNLiveStatus()` to `<r3p_status scope="vpn" />` and `buildTargetedLiveStateContext()` so the AI Agent always sees live OpenWrt `wg0` / UCI / Cloudflared / Tailscale state without hallucinating `/etc/wireguard`.
  - Added `<wireguard_qr name="iPhone" />` tool so the Agent can create a peer and send a scannable QR PNG image directly into Telegram.

## [v1.3.43] - 2026-12-29 (Revision 43)

### Added
- **Dashboard Auto-Detecting VPN Monitor Card (`frontend/src/components/dashboard/DashboardVpnCard.vue`, `DashboardBasic.vue`):** split the wide Connected Devices row into a 3-column layout and added a live auto-refreshing VPN Monitor card (auto-detecting WireGuard, Cloudflare Tunnel, and Tailscale with RX/TX, peer handshake status, and direct link to `/access`).

## [v1.3.42] - 2026-12-29 (Revision 42)

### Added
- **Unified Remote Tunnel & VPN Monitor (`source/backend/remote_tunnels.go`, `frontend/src/components/access/RemoteTunnelsPanel.vue`):** auto-detects **WireGuard**, **Cloudflare Tunnel (`cloudflared`)**, and **Tailscale** without manual setup (`GET /api/v1/access/tunnels`), displaying live RX/TX traffic, handshake/online status, peers/ingress tables, and WireGuard interface toggle + 1-click client `.conf` provisioning (`POST/DELETE /api/v1/access/tunnels/wireguard/peer`).

## [v1.3.41] - 2026-12-29 (Revision 41)

### Fixed
- **WireGuard Remote-Access Detection (`source/backend/webdav_server.go`, `frontend/src/components/nas/WebDavLabPanel.vue`):** `collectRemoteAccessStatus()` now detects WireGuard across `wg` binary, `/sys/module/wireguard`, `ip link show type wireguard`, and UCI `network.*.proto='wireguard'`, returning `wireguard_installed`, `wireguard_tools_installed`, `wireguard_configured`, and `wireguard_interfaces`, with a refresh button in the `"Truy cập từ xa (Không mở Port)"` panel.
- **SMB over WireGuard (`source/backend/handlers_ext.go`, `build/files/etc/config/samba4`, `build/files/etc/config/ksmbd`):** updated Samba4 and ksmbd interface bindings from `'lan'` to `'lan wg0'` so SMB shares remain accessible over WireGuard tunnels.
- **Firmware `wg` CLI Support (`scripts/build-custom.sh`, `scripts/verify-custom.sh`):** added `wireguard-tools` and `kmod-wireguard` to the custom OpenWrt firmware package list and verification manifest checks so `wg` and `/lib/netifd/proto/wireguard.sh` are baked into future firmware images.

## [v1.3.0] - 2026-12-17 (Revision 40)

### Added
- **Nano Banana (Gemini Image) AI Image Editing/Generation & Offline Image Engine (`source/backend/ai_image_edit.go`, disabled by default — toggleable via `image_edit_enabled`):** supports `<image_edit>`, `<image_generate>`, `<image_transform>` (pure-Go offline rotate/flip/resize/compress), Telegram photo + edit-caption auto-editing, `/edit`/`/sua` & `/draw`/`/ve` commands, `POST /api/v1/ai/image-edit`, and configurable model selection (`gemini-3.1-flash-image` Nano Banana 2 default, cascading cleanly across `gemini-2.5-flash-image`, `gemini-3-pro-image`, `gemini-nano-banana-3`). Off by default until enabled in AI Settings (requires Tier 1 Billing on Gemini API key).
- **Model-Based Agent Identity & Native TikTok Photo Albums:** Telegram and Web UI replies now identify the exact active model (`✨ [Gemini 3.1 Flash Lite]` vs `🐋 [DeepSeek V3 · Dự phòng]`), and TikTok `/photo/<id>` / `vt.tiktok.com` slideshows are downloaded natively in pure Go directly into `Downloads/Images/`.
- **Live `r3p.db` AI System Control (`source/backend/ai_system_control.go`):** added secret-redacted `<r3p_status>` (reads live Google Drive, Downloader, WebDAV, AdBlock, SMB, Mini Lab/UBI NAND, AI Failover, and System metrics directly from RAM/`r3p.db`), `<gdrive_set_direction>`, and allowlisted `<r3p_set>` (updates RAM + `r3p.db` + active services synchronously with Web UI, blocking secrets/passwords), plus targeted live-state context injection to eliminate stale-memory hallucinations.
- **Secondary Backup AI Provider with Auto-Failover (DeepSeek default):** added `fallback_enabled`, `fallback_provider` (`deepseek`), `fallback_base_url` (`https://api.deepseek.com/v1`), `fallback_model` (`deepseek-chat` / `deepseek-reasoner`), masked backup key storage, `POST /api/v1/ai/test` connection tester, and automatic failover from Primary (Gemini) to Secondary whenever primary hits quota (`429`), outage (`503`/`404`), or timeout — redacting both keys from all errors and logs. Updated `AiAssistantView.vue` with a dedicated Backup AI card, DeepSeek model pills, `Test` buttons, and live Failover badge.
- **Telegram Multimodal Inbox Auto-Tagging & Web Summarizer (`source/backend/ai_multimodal.go`):**
  - Incoming Telegram photos and documents save directly to `/mnt/sda1/Share/Inbox/{Photos,Docs}` and are indexed into `/mnt/sda1/.r3p-media-tags.json` (zero NAND writes) via Gemini Vision / LLM tagging, searchable with `<media_tag_search>` and `GET /api/v1/ai/media-tags`.
  - Added `/sum <url>` & `/tomtat <url>` Telegram commands, `<summarize_url>` tool, and `POST /api/v1/ai/summarize-url`: SSRF-safe web fetch + pure-Go HTML text extraction + LLM summary (with DeepSeek failover) saved as clean Markdown notes under `/mnt/sda1/Share/Notes/`.
  - Expanded Telegram multi-URL batch download queue from 5 to 10 URLs per message.
  - **Automatic Video / Image / Audio Download Classification (`media_type` default):** downloaded URLs from Telegram & Web UI are automatically organized via instant zero-copy `os.Rename` into `<OutputDirectory>/Videos/`, `Images/`, `Audio/`, and `Files/` (with configurable modes `media_type`, `media_type_extractor`, `media_type_date`, `extractor`, `date`, `flat` in `DownloadBotView.vue`), plus fast-path SSRF-safe direct image URL downloading (`Content-Type: image/*`).
- **Pure-Go 2-Phase SHA-256 Read-Only Duplicate Finder & Top-Dir Tools:** added `<storage_duplicates>`, `<storage_top_dirs>`, and `GET /api/v1/nas/duplicates` (Size -> streaming SHA-256 verification, read-only never deletes user files), surfaced in `NasView.vue`.
- **Zero-Dependency RFC 4918 WebDAV Streaming Server (`/dav/`, `source/backend/webdav_server.go`):** supports `OPTIONS`, `PROPFIND` (Depth 0/1), `GET`/`HEAD` with `http.ServeContent` HTTP Range seeking (`206 Partial Content` for smooth 1080p/4K direct play on VLC/Infuse/nPlayer/Kodi/Windows/macOS without CPU transcoding), optional Read-Write (`PUT`/`MKCOL`/`DELETE`/`MOVE`), constant-time HTTP Basic Auth, strict root jail + symlink-escape & `.r3p-*` internal file blocking, disabled & Read-Only by default until password is set (`GET/PUT /api/v1/nas/webdav` + `WebDavLabPanel.vue` with remote-access status for WireGuard/Cloudflared/Tailscale).
- **Mini Lab Watchdog, UBI SLC NAND Health & Non-Gateway Optimizer (`source/backend/lab_monitor.go`):**
  - Read-only UBI SLC NAND health telemetry from `/sys/class/ubi/ubi0/*` (`bad_peb_count`, `max_erase_count`, `total_eraseblocks`, `reserved_for_bad`).
  - Debounced TCP/HTTP Uptime Watchdog (2 consecutive fails + cooldown before alerting via Telegram, plus recovery alerts) and optional scheduled daily Telegram health digest (`GET/PUT /api/v1/lab/monitor`).
  - Mini Lab non-gateway diagnostics & 1-click actions (`GET /api/v1/lab/status`, `POST /api/v1/lab/optimize`): detects `dnsmasq` LAN DHCP conflicts while preserving AdBlock DNS Shield, 1-click disable LAN DHCP, USB 3.0 Auto-Standby configuration, live probe-now, and on-demand Telegram digest (`MiniLabMonitorPanel.vue` in `AutomationView.vue`).

### Tests & Live Verification
- Backend: added `source/backend/minilab_failover_webdav_test.go` covering DeepSeek failover + dual key redaction, USB media tag search, HTML sanitizer, SHA-256 duplicate finder, tool gating, WebDAV auth/Range/traversal/RW controls, UBI sysfs health, and monitor debounce; `go vet ./...` and `go test -count=1 ./...` passed with zero new external Go dependencies (`go.mod` unchanged).
- Frontend: `npm test` (6 files / 24 tests) and `npm run build` (`vue-tsc -b && vite build`) passed.
- Knowledge DB: regenerated embedded `ai_knowledge_seed.json` (49 entries, hash `5d5a59938dd57077`).
- Live deployment on `192.168.1.7`: Ed25519-signed `v1.3.0` (`r3p-api` ~12.37 MB, `VmRSS ~19.1 MB`, `10 FDs`) verified across all 12 new/existing API checks (live UBI NAND: `healthy`, `0` bad PEBs, `13` max erase count; live SHA-256 duplicate scan over 833 files; live TCP probe `192.168.1.1:80 UP 2ms`; SSRF & WebDAV traversal guards verified), plus Playwright visual screenshot audit of `AiAssistantView`, `NasView`, `AutomationView`, and all 17 routes (`0` page errors, `0` 5xx, `0` overflow).

## [v1.2.0] - 2026-12-16 (Revision 39)

### Added
- **R3P Knowledge Base (`<kb_search>` & `/api/v1/ai/knowledge`):** automated distillation script (`scripts/build_knowledge_db.py`) generates an embedded source/API/DB knowledge seed (`ai_knowledge_seed.json`, 46 entries) synced into bbolt bucket `knowledge_base` with Vietnamese-folded search so the AI agent answers architecture and configuration questions accurately without bloating prompts.
- **Dynamic `/mnt/sda1` Storage Indexer (`<storage_list>`, `<storage_search>`, `/api/v1/ai/storage-index`):** indexes directory tree and media/archive metadata in RAM with optional cache on `/mnt/sda1/.r3p-storage-index.json` (zero NAND writes), automatically invalidated on File Explorer / Downloader mutations.
- **Native Telegram Media Tools:** streaming multipart uploads (`<telegram_send>`, `<telegram_send_album>`, `<telegram_send_archive>`, `<telegram_split_send>`) with pure-Go `.zip`/`.tar.gz` archiving (<50 MB), `sendMediaGroup` albums, 50 MB Telegram limit checks with direct R3P links, explicit-request ~45 MB split sending, and strict path/symlink guards.
- **UI Interfaces (#2 Glassmorphism, #3 Big Sur, #4 Liquid Glass):**
  - **Basic (#1):** preserved intact with Classic/Mushroom/Neon presets and accurate USB storage display.
  - **Glassmorphism (#2):** single floating glass sidebar (far-left icon rail removed), upscaled legible typography, unified live SVG area sparklines across CPU/RAM/WAN, tabbed `Thiết bị đang kết nối` / `Nhật ký trực tiếp` for 1-screen zero-scroll fit on desktop (`1920×1080` and `1440×1000`).
  - **Big Sur (#3):** full-width (`max-width: none`) macOS Control Center + Activity Monitor Bento workspace without redundant bottom dock or static menu bar, colorful macOS squircle icons across sidebar/sections/quick-launch tiles, unified sparklines, side-by-side 2.4GHz/5GHz Wi-Fi status, and full DHCP/Procd/Logs sheet.
  - **Liquid Glass (#4):** optical specular glass material, iridescent hero rim, and glowing orb preserved while restoring all operational panels (Ports & Wi-Fi, Procd Services, AdBlock & Hardware), unified sparklines, dual NAND + USB 3.0 bars, and balanced 6-shortcut grid with zero dead space.
- **Integration Tests & Multi-Day Soak Monitor:** added `source/backend/api_integration_test.go` (Auth/CORS pipeline, NAS volume deduplication & percent rounding, Firewall redirect dry-run validation, UCI secret masking/allowlist) and `scripts/soak_monitor.py` (tracks `r3p-api` PID/RSS/FDs, system RAM/load, `/api/v1/health`, Telegram error deltas, and passive USB standby state).

### Fixed
- **USB `/mnt/sda1` storage percentage reporting `0%`:** fixed rounding truncation in both backend (`handlers_ext.go`, `usb_wireless_wan.go`) and frontend (`utils/r3p.ts`) so non-empty drives display accurate sub-1% usage (`0.18%` for `847.6 MB / 458.4 GB`) with a minimum visible bar width (`>= 3%`).
- **Duplicate `/overlay` & `/rom 100%` hijacking dashboard storage cards:** `/api/v1/nas` now deduplicates identical mount points (`/dev/ubi0_1` & `overlayfs:/overlay`) and ranks writable storage (`/mnt/sd*`, `/overlay`, `/tmp`) ahead of read-only `/rom`.
- **Clean Telegram AI replies:** removed unrelated system/Wi-Fi/AdBlock/RAM warning injection from Telegram AI prompts and replies.

### Changed
- **Modular Frontend UI Architecture:** split `DashboardView.vue` (~2,012 lines) into a thin dispatcher plus shared `useDashboardData.ts` composable and 4 per-theme components (`DashboardBasic.vue`, `DashboardGlass.vue`, `DashboardBigSur.vue`, `DashboardLiquid.vue`); split `style.css` into base styles plus `styles/themes/{glass,bigsur,liquid}.css`.

### Tests & Live Verification
- Backend: `go vet ./...` and `go test -count=1 ./...` passed (including new Auth/NAS/Firewall/UCI integration and AI/Telegram tests).
- Frontend: `npm test` (6 files / 24 tests) and `npm run build` (`vue-tsc -b && vite build`) passed.
- Signed rollout: Ed25519-signed `r3p-api` and `r3p-update-bundle.tar.gz` deployed and verified live on `192.168.1.7` (`v1.2.0`), Playwright verified across all 4 themes at `2560×1080`, `1920×1080`, `1440×1000`, and `390×844` (zero desktop scroll, zero horizontal overflow), Telegram Bot verified 9/9 live chats, and `soak_monitor.py` baseline verified PASS (`RSS ~19.1 MB`, `FDs = 10`, `restarts = 0`, `tgErr = 0`).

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
