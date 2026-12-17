# MASTER CHECKLIST — R3P HOME SERVER OS

This master checklist tracks the completion of all 59 tasks across all 15 phases as defined in `MASTER EXECUTION PROMPT — R3P HOME SERVER OS.md`.

**Status note (2026-12-15):** `[x]` means implementation or evidence exists in the repository; `[ ]` means not verified, partial, or not complete. Several tasks were completed under labels other than the original task names, and `TASK_REGISTER.md` uses its own local numbering for later entries. This checklist is a planning tracker, not a substitute for CI results, hardware testing or a final release audit. See `PROJECT_STATUS.md` for current release readiness.

---

## Phase 0 — Project Initialization and Inventory
- [x] **TASK 000** — Initialize project (Folder structure, cleanup obsolete files, project registers)
- [x] **TASK 001** — Environment audit (Windows OS, CPU, RAM, disk, toolchains, compilers)
- [x] **TASK 002** — Source code audit (Source file classification, index, and reuse plan)

## Phase 1 — Live Hardware Audit
- [x] **TASK 003** — Connect to R3P (`192.168.2.1` / `fd9d:7191:fe39::1`, verify identity)
- [x] **TASK 004** — Hardware identification (SoC, RAM, NAND, partitions, wireless, USB)
- [x] **TASK 005** — Current firmware audit (Kernel, drivers, packages, running services)

## Phase 2 — Firmware Base Selection
- [x] **TASK 006** — Compare firmware candidates (Vendor base vs OpenWrt releases vs custom)
- [x] **TASK 007** — Firmware decision (Formal evaluation matrix and base decision report)

## Phase 3 — System Architecture
- [x] **TASK 008** — Architecture design (Modular monolith, backend & frontend design)
- [x] **TASK 009** — Architecture boundaries (Adapter layer, command isolation, validation)
- [x] **TASK 010** — API specification (REST `/api/v1/` routes and SSE endpoints; no WebSocket)

## Phase 4 — Resource and Compatibility Engineering
- [x] **TASK 011** — Resource budget (RAM, CPU, Flash, USB storage allocations)
- [x] **TASK 012** — Go compatibility (MIPS little-endian toolchain, soft-float/hard-float, ABI)
- [x] **TASK 013** — Package compatibility (Aria2, Samba, MQTT, SQLite, nftables, etc.)

## Phase 5 — Firmware Build System
- [x] **TASK 014** — Build environment (WSL ImageBuilder setup; reproducibility still being tightened)
- [x] **TASK 015** — Firmware configuration (Package selection, minimal LuCI-free footprint)
- [x] **TASK 016** — Build baseline firmware (Baseline image generation and checksum)
- [x] **TASK 017** — Image validation (Metadata, layout, kernel and rootfs verification)

## Phase 6 — Backend Implementation
- [x] **TASK 018** — Backend foundation (Modular Go REST daemon, logging, router config)
- [x] **TASK 019** — System adapter (SystemInfo, Network, Wireless, Firewall, Storage adapters)
- [x] **TASK 020** — Backend tests (Unit/adapter/API tests; see `source/backend/*_test.go`)
- [x] **TASK 021** — Backend cross-build (`mipsle` static binary generation)

## Phase 7 — Frontend Implementation
- [x] **TASK 022** — UI foundation (Vue 3 + TypeScript, Tailwind / Glassmorphism)
- [x] **TASK 023** — Implement all pages (Dashboard, Monitor, Download, Wireless, Firewall, NAS, Access, Automation, Apps, IoT, Plugins, System, Config, plus later views)
- [x] **TASK 024** — Frontend quality (v1.1.37 redesign complete; 22 Vitest tests; desktop/mobile/light screenshots and interaction audit of 17 routes; no lint script and full destructive-flow E2E still not automated)

## Phase 8 — System Service Implementation
- [x] **TASK 025** — Network services (Interfaces, DHCP, DNS, routing)
- [x] **TASK 026** — Wireless services (2.4/5GHz configuration, hostapd integration)
- [x] **TASK 027** — Firewall services (Zone rules, port forward, connection tracking)
- [x] **TASK 028** — NAS services (USB detection, mount management, SMB/SFTP)
- [x] **TASK 029** — Download service (Aria2 JSON-RPC daemon, queue management)
- [x] **TASK 030** — Automation service (Scheduler and cron implemented; webhook triggers not implemented)
- [x] **TASK 031** — Plugin service (Plugin manifest, lifecycle, allowlisted execution)

## Phase 9 — Android Application
- [ ] **TASK 032** — Android project audit (Project inspection / setup)
- [ ] **TASK 033** — Android implementation (Jetpack Compose app)
- [ ] **TASK 034** — Android tests (APK build and API integration tests)

## Phase 10 — Security Hardening
- [x] **TASK 035** — Authentication (Password hashing, session management, token auth; v1.1.37 adds session revocation, 12-character minimum and LAN-only first-boot default)
- [ ] **TASK 036** — Authorization (RBAC: Admin, Operator, Read-only — not implemented; current model is single admin role)
- [ ] **TASK 037** — Secrets (Credentials isolation and sanitized/encrypted backups are implemented; general at-rest encryption of all configuration is not implemented)
- [x] **TASK 038** — Security tests (Injection, path traversal, permission and SSRF checks; unit tests plus CI workflow)

## Phase 11 — Deployment Preparation
- [ ] **TASK 039** — Identify exact hardware again (Pre-flash verification — manual audit exists; no enforced repeat gate)
- [ ] **TASK 040** — Full backup (v1.1.37 config/secret backups, encrypted `.r3pbak`, and cross-format decryption verified; factory/bdata partition dump not performed)
- [x] **TASK 041** — Recovery plan (TFTP and U-Boot recovery documentation in `deployment/recovery/RECOVERY_PLAN.md`)
- [ ] **TASK 042** — Flash safety gate (GitHub OTA now requires Ed25519 `.sig`; manual upload paths remain admin-trusted and do not enforce a signature)

## Phase 12 — Live Hardware Deployment
- [x] **TASK 043** — Deployment staging (Staged deployment pipeline — `scripts/package-and-deploy.py`, manual)
- [x] **TASK 044** — Firmware installation (Sysupgrade execution — manual evidence in `TASK_REGISTER.md`)
- [x] **TASK 045** — Backend deployment (Binary installation & procd registration — manual)
- [x] **TASK 046** — Frontend deployment (Static web assets to `/www` — manual)
- [x] **TASK 047** — Service deployment (Service enabling and dependency order — manual)

## Phase 13 — Hardware Acceptance Testing
- [x] **TASK 048** — System test (Boot, SSH, Web, API, Network — manual checks only)
- [x] **TASK 049** — Functional test (All 17 routes render-tested at 1440×1000 and 390×844, plus real theme switch, menus, focus/ESC, confirm dialog, sign-out and mobile drawer; full destructive flows not exhaustive)
- [ ] **TASK 050** — Stress test (CPU/RAM/traffic load testing — not evidenced)
- [ ] **TASK 051** — Stability test (Process restart, persistence, rotation — not evidenced)
- [ ] **TASK 052** — Resource acceptance (Idle and load resource profile audit — not evidenced)

## Phase 14 — Bug Fix and Regression
- [x] **TASK 053** — Bug tracking (`BUG_REGISTER.md` records fixed findings, evidence and open residual risks)
- [x] **TASK 054** — Regression testing (Go vet/tests, 22 frontend tests, production build and live API/UI smoke checks passed for v1.1.37)
- [x] **TASK 055** — Final integration (v1.1.37 clean binary deployed on the R3P; LAN/API/UI, public DuckDNS HTTPS, credential rejection, certificate SAN and backup/restore format verified)

## Phase 15 — Release and Handover
- [x] **TASK 056** — Release build (v1.1.38 factory/sysupgrade/miwifi images, static binary, web bundle and Ed25519 signatures built; `sysupgrade -T` passed; firmware not flashed)
- [x] **TASK 057** — Release documentation (Readme, dashboard/themes changelog, flashing guide, project status and bug register refreshed for v1.1.38)
- [x] **TASK 058** — Final audit (v1.1.38 dashboard/theme findings, fixes and residual risks documented; no independent third-party audit)
- [x] **TASK 059** — Final release (v1.1.38 signed app/bundle/firmware artifacts committed; annotated tag and branch published to GitHub)

## Phase 16 — UI interface programme & USB storage accuracy (v1.2.0)
- [x] **TASK 060** — Keep the original interface as **Basic** (`Appearance → Giao diện → Basic`; Classic/Mushroom/Neon variants and accent remain available)
- [x] **TASK 061** — **Glassmorphism (#2)** refined (removed left icon rail, upscaled typography, unified CPU/RAM/WAN sparklines, merged live logs into segmented tab for 1-screen desktop fit)
- [x] **TASK 062** — **Big Sur (#3)** redesigned as full-width macOS Control Center + Activity Monitor Bento (removed redundant bottom dock & width cap, colorful macOS squircle icons throughout, full DHCP/Procd/Logs, Storage, Wi-Fi, AdBlock & 6 quick tiles)
- [x] **TASK 063** — **Liquid Glass (#4)** balanced with optical glass material preserved, full operational panels restored (Ports & Wi-Fi, Procd Services, AdBlock & Hardware), dual NAND + USB 3.0 storage, and snug 6 quick shortcuts
- [x] **TASK 064** — Fixed USB `/mnt/sda1` `0%` bug & duplicate `/overlay`/`/rom` ordering; refactored `DashboardView.vue` into `useDashboardData.ts` + 4 theme components and split `style.css` into `styles/themes/{glass,bigsur,liquid}.css`

## Phase 17 — AI Knowledge, Telegram Media & Stability Hardening (v1.2.0)
- [x] **TASK 065** — Built R3P source Knowledge DB (`scripts/build_knowledge_db.py`, bbolt `knowledge_base`, `<kb_search>`), dynamic RAM/USB `/mnt/sda1` indexer (`<storage_list>`, `<storage_search>`), native Telegram media/album/archive/split tools, and removed unrelated warnings from Telegram replies (verified 9/9 live chats)
- [x] **TASK 066** — Added backend integration tests (`api_integration_test.go`: Auth/CORS, NAS parsing/rounding, Firewall dry-run validation, UCI masking/allowlist) and multi-day soak watchdog (`scripts/soak_monitor.py`) with live baseline PASS on `192.168.1.7`
- [x] **TASK 067** — Bumped version to `v1.2.0` (Rev 39), signed app/bundle artifacts with Ed25519, deployed & verified live on `192.168.1.7`, and published `v1.2.0` (`799f71b`) to GitHub

## Phase 18 — Mini Lab Edition & DeepSeek Auto-Failover (v1.3.0)
- [x] **TASK 068** — Secondary Backup AI API (`DeepSeek` default) with automatic failover on primary quota/outage, masked key storage, `POST /api/v1/ai/test` tester, and Backup AI settings panel in `AiAssistantView.vue`
- [x] **TASK 069** — Telegram multimodal inbox auto-tagging (`/mnt/sda1/.r3p-media-tags.json`), `/sum` SSRF-safe web summarizer (`/mnt/sda1/Share/Notes/`), pure-Go 2-phase SHA-256 read-only duplicate finder & top-dir tools, and 10-URL Telegram batch queue
- [x] **TASK 070** — Zero-dependency RFC 4918 WebDAV server (`/dav/`) with Basic Auth, HTTP Range streaming, Read-Only default & traversal/symlink guards, plus `WebDavLabPanel.vue` in `NasView.vue`
- [x] **TASK 071** — Mini Lab Uptime Watchdog (debounced Telegram alerts + daily digest), read-only UBI SLC NAND health (`/sys/class/ubi/ubi0/*`), non-gateway LAN DHCP optimizer, and `MiniLabMonitorPanel.vue` in `AutomationView.vue`
- [x] **TASK 072** — Added `minilab_failover_webdav_test.go`, refreshed Knowledge DB (49 entries), built & Ed25519-signed `v1.3.0` (Rev 40), deployed & verified live on `192.168.1.7` across APIs and Playwright UI screenshots
