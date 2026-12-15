# SYSTEM ARCHITECTURE SPECIFICATION — R3P HOME SERVER OS (`v1.1.37`)

## 1. High-Level Architecture Overview

R3P Home Server OS employs a self-contained **Modular Monolith** designed specifically for the hardware envelope of the **Xiaomi Mi Router 3 Pro** (`MT7621AT` dual-core 880 MHz MIPS32 LE, 512 MB DDR3 RAM, 256 MB SLC NAND, USB 3.0).

```
+-------------------------------------------------------------------------+
|                              FRONTEND LAYER                             |
|    Vue 3.5 / TypeScript / Pinia / Tailwind CSS v4 / Hass Multi-Theme    |
|     Native Fetch (apiRequest/apiFetchRaw) + EventSource SSE Client      |
+-------------------------------------------------------------------------+
                                    |
                                    | HTTPS :8443 (JSON API & text/event-stream)
                                    v
+-------------------------------------------------------------------------+
|                         BACKEND LAYER (r3p-api)                         |
|         Single Static Go Binary (linux/mipsle softfloat, -s -w)         |
|                                                                         |
|  +-------------------------------------------------------------------+  |
|  | TLS 1.2+ HTTP | Session Auth | Rate Limiter | Same-Origin CORS     |  |
|  | CSP / HSTS / Permissions-Policy | Ed25519 OTA signature verifier |  |
|  +-------------------------------------------------------------------+  |
|  |                     Core Feature Modules                          |  |
|  |  dashboard | network_config | network_speedtest | wireless        |  |
|  |  firewall  | adblock        | ai_agent          | ddns            |  |
|  |  r3p_downloader + aria2 + telegram | gdrive_sync | nas            |  |
|  |  file_explorer | apps_pkg | automation | iot | plugins | ota      |  |
|  |  web_sites | backup_crypto (sanitized GET + encrypted full POST)   |  |
|  +-------------------------------------------------------------------+  |
+-------------------------------------------------------------------------+
                                    |
                                    | ubus / uci / netifd / procd / fw4 / procfs
                                    v
+-------------------------------------------------------------------------+
|                        OPENWRT EMBEDDED LINUX                           |
|          OpenWrt 25.12.5 (ramips/mt7621) · Linux 6.12 · musl            |
+-------------------------------------------------------------------------+
```

## 2. Layer Definitions

### 2.1. Presentation Layer (Frontend SPA)

- **Framework:** Vue 3.5 (`<script setup lang="ts">`) + Pinia stores (`auth`, `system`, `network`) + Vue Router. The UI is being refreshed for v1.1.37; see the frontend commit history for the final scope.
- **Theming & language:** Custom Hass-inspired themes (`hass-classic`, `hass-mushroom`, `hass-neon`), Dark/Light/System modes, 5 accent color palettes (`blue`, `teal`, `purple`, `green`, `orange`), and a Vietnamese-first UI. The visible EN/CN language switch is being removed for v1.1.37; translation infrastructure may remain in the code for future use.
- **Transport:** Lightweight native `fetch` wrapper (`api.ts`: `apiRequest` & `apiFetchRaw`) with automatic `r3p:unauthorized` session invalidation, visibility-aware polling, and Server-Sent Events (`useSSE.ts` -> `/api/v1/monitor/stream`). Zero external Axios or WebSocket runtime bloat.
- **Verification:** `vue-tsc -b` strict TypeScript checking, `vitest` unit tests (`happy-dom`), and a CI workflow. The release process runs tests before building.

### 2.2. Backend Daemon (`source/backend` -> `/usr/bin/r3p-api`)

- **Target:** Cross-compiled statically (`GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 -trimpath -ldflags="-s -w"`).
- **Network & Speedtest (`network_config.go`, `network_speedtest.go`):** Configures LAN/WAN/WWAN/USBWAN interfaces with subnet overlap prevention and runs real socket-bound (`SO_BINDTODEVICE`/local IP dial) multi-stream HTTP download/upload speedtests with TCP RTT/jitter measurement and concurrency locking (`409 Conflict` when busy).
- **AdBlock & DNS (`adblock.go`):** Atomically streams `/tmp/dnsmasq.d/r3p-adblock.conf` via `bufio.Writer` from local builtins + SSRF-checked public sources, includes an embedded Go DNS-over-HTTPS (DoH) UDP forwarder (`127.0.0.1:5053`), controls `dnsmasq` `force_dns` / upstream resolvers / SafeSearch, and classifies live DNS queries from `logread`.
- **Downloader, Telegram & GDrive (`r3p_downloader.go`, `aria2.go`, `telegram.go`, `gdrive_sync.go`):** Fully local download queue powered by native HTTP/S, `yt-dlp` (with Netscape `cookies.txt` support at `/etc/r3p/downloader-cookies.txt` for non-public links), and `aria2` JSON-RPC on `/mnt/sda1/downloads`, paired with Telegram long-polling message analyzer (routing pure URLs to Downloader and natural-language messages to AI) and background Google Drive sync with mutex-coalesced OAuth2 refresh.
- **Lightweight Web / Blog Host & Reverse Proxy (`web_sites.go`, `WebSitesView.vue`):** Hosts static websites/blogs from `/mnt/sda1/Data/sites/` and reverse-proxies local/LAN web apps via `Host` header or subpath routing (`webSitesMiddleware`). v1.1.37 adds path/symlink hardening and CSP sandboxing for same-origin route-prefix sites; proxy routes require a dedicated Domain.
- **AI Assistant (`ai_agent.go`):** Multi-provider OpenAI-compatible + Gemini agent with Browser Bridge option, `r3p.db` persistence for config/memory/quick-commands, session history, URL pre-filtering, `/sh` / `!` root shell routing gated by the independent `auto_execute` / `allow_exec` flags (both default off), and SSRF/DNS-rebinding-checked base URLs.
- **Router Operations (`handlers_ext.go`, `apps_pkg.go`, `file_explorer.go`, `ddns.go`, `firmware_update.go`):** MT7615 Wi-Fi + station management, `fw4`/UCI port forwards & traffic rules with snapshot rollback, NAS Samba4/FTP + USB 3.0 mount/format/benchmark, APK/IPK + GitHub App Manager, ICMP/TCP IoT & MQTT broker liveness probing, preset-allowlisted Plugins & Automation cron jobs, raw UCI editor with secret masking and `.bak` restore, sanitized backups, and Ed25519-signed OTA updates.
- **Security & Release Integrity (`auth.go`, `backup_crypto.go`, `release_signature.go`, `main.go`):** Session auth with revocation, per-IP login throttling, 12-character minimum for new admin passwords, LAN/private-only first-boot default guard, independent API token, same-origin validation by scheme/host/port, CSP/HSTS/Permissions-Policy headers, sanitized config backup and AES-256-GCM encrypted full backup, and Ed25519 verification of GitHub release artifacts (bundle, binary, sysupgrade). See [SECURITY_MODEL.md](SECURITY_MODEL.md) and [RELEASE_SIGNING.md](../RELEASE_SIGNING.md).

## 3. Storage Hierarchy & Constraints

| Medium | Mount / Path | Purpose |
|---|---|---|
| **SLC NAND (UBIFS)** | `/etc/r3p/r3p.db`, `/etc/config/`, `/www/`, `/usr/bin/r3p-api` | Embedded `bbolt` Settings DB (`0600`), UCI configs, SPA assets, Go binary |
| **SLC NAND (UBIFS)** | `/etc/r3p/` (`0700`) | API token, TLS key pair, per-module state, AI/Telegram/GDrive/DDNS credentials (root-only files) |
| **SLC NAND (UBIFS)** | `/root/r3p-first-boot-credentials.txt` (`0600`) | One-time first-boot Wi-Fi PSK and admin reminder; delete after saving |
| **RAM (`tmpfs`)** | `/tmp/` | `/tmp/dnsmasq.d/r3p-adblock.conf`, runtime logs, staged OTA/restore uploads, temporary backup/encryption staging |
| **USB 3.0 External** | `/mnt/sda1/` (ext4/exfat/vfat) | Downloaded media (`/mnt/sda1/downloads`), hosted static sites (`/mnt/sda1/Data/sites`), NAS shares, Google Drive local mirror, backups |

Release signing keys are **not** part of the router image or the public repository; they live in the release manager's offline `build/keys/` directory (ignored). The daemon embeds only the Ed25519 public key.
