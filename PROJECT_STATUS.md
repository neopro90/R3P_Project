# PROJECT STATUS — R3P HOME SERVER OS

## Executive Summary

- **Target Device:** Xiaomi Mi Router 3 Pro (R3P / mir3p)
- **Base OS:** OpenWrt 25.12.5 (Kernel 6.12.94, Architecture: `mipsle_24kc`)
- **Bootloader:** unit-dependent; the audited unit had PB-Boot installed. Stock Xiaomi U-Boot and Breed units also exist — verify the bootloader before flashing (see [Readme.md](Readme.md) and the flashing guide).
- **Current Version:** `v1.2.0` / Rev 39. Feature commits `3bd9d44` (AI Knowledge DB / `/mnt/sda1` Indexer / Telegram Media), `5ab1e5f` (USB `%` fix & 3 UI themes), `526aeb2` (modular Dashboard & theme CSS refactor), `4015def` (Auth/NAS/Firewall/UCI integration tests & soak monitor). `VERSION` and `release.json` are authoritative.
- **Status:** App/web/agent bundle (`r3p-api` + `/www/*`) built, Ed25519-signed, and verified live on `192.168.1.7` as `v1.2.0`. Multi-day soak testing (`scripts/soak_monitor.py`), optional OpenWrt ImageBuilder firmware image rebuild, and GitHub tag/push remain operator-controlled steps.
- **Management Web UI:** `https://192.168.2.1:8443` (HTTP port 80 redirects to HTTPS). Field deployments may use a different LAN subnet.
- **Management Backend:** Go 1.27.0 modular REST/SSE daemon (`r3p-api`), statically cross-compiled for `linux/mipsle` softfloat.
- **Default Network:** `192.168.2.1/24` (DHCP pool `192.168.2.100`–`192.168.2.249`)
- **First-boot credentials:** admin user `root` with initial password `root` (the API refuses this known default from non-private remote addresses until the password is changed from the LAN). The Wi-Fi PSK is randomly generated per device and written only to `/root/r3p-first-boot-credentials.txt` (mode `0600`). There are no default SMB shares, SMB users or guest shares.
- **Storage:** NAND overlay on `/dev/ubi0_1`; USB storage mounted under `/mnt/sda1`.

## Release Readiness (as of 2026-12-16 — v1.2.0)

| Area | Status | Notes |
|---|---|---|
| Backend/API & AI Agent | Implemented & live verified | Go REST/SSE daemon (`v1.2.0`) with Knowledge DB (`<kb_search>`), RAM/USB `/mnt/sda1` indexer (`<storage_list>`/`<storage_search>`), native Telegram media/album/archive/split tools, clean Telegram replies, and accurate NAS/USB `%` deduplication & rounding. |
| Frontend & Themes | Complete & modularized | 4 complete selectable interfaces (`Basic`, `Glassmorphism`, `Big Sur` full-width, `Liquid Glass`) in Light & Dark modes. Refactored into `useDashboardData.ts`, 4 dashboard components, and `styles/themes/{glass,bigsur,liquid}.css`. 24 Vitest tests pass; Playwright verified at `2560×1080`, `1920×1080`, `1440×1000`, and `390×844` with zero desktop scroll and zero horizontal overflow. |
| Automated checks | Passed | `go vet ./...` and `go test -count=1 ./...` (including Auth/CORS, NAS, Firewall dry-run, UCI masking, and AI/Telegram tests) passed; `npm test` 24/24 and `npm run build` passed. |
| Soak & stability tooling | Baseline verified; multi-day ready | `scripts/soak_monitor.py` verified live on `192.168.1.7` (`RSS ~19.1 MB`, `FDs = 10`, `restarts = 0`, `tgErr = 0`, `USB = active`). Ready for unattended 24h–72h runs. |
| Firmware images | v1.1.38 on disk (app-level rollout for v1.2.0) | `r3p-api` and `r3p-update-bundle.tar.gz` are rebuilt & Ed25519-signed for `v1.2.0`. Full OpenWrt `.bin` firmware images remain at `v1.1.38` until an ImageBuilder pass is requested. |
| Release signing | App/bundle signed for v1.2.0 | Ed25519 detached signatures verified for `build/artifacts/r3p-api` and `build/artifacts/r3p-update-bundle.tar.gz`. See [docs/RELEASE_SIGNING.md](docs/RELEASE_SIGNING.md). |
| Hardware acceptance | Live tested on 192.168.1.7 | Signed `v1.2.0` bundle deployed & verified live (`/api/v1/health` reports `v1.2.0`, `/api/v1/nas` reports `/mnt/sda1` `0.18%` first, 9/9 live Telegram Bot chats passed, all 4 UIs screenshot-verified). |
| Android application | Not started | Out of scope for the current release. |
| Git publish / tag | Local commits clean (unpushed) | Feature/refactor/test/release commits cleanly separated on local `main`; push/tag intentionally left to operator. |

Task-level status is tracked in [MASTER_CHECKLIST.md](MASTER_CHECKLIST.md); [TASK_REGISTER.md](TASK_REGISTER.md) is a historical execution log with known reconciliation notes.

**Live v1.1.37 hardening (executed 2026-12-15):** root password, API token, both Wi-Fi AP keys, SMB root/admin passwords and the internal aria2 token were rotated; world-writable permissions and stale first-boot credential files were fixed; the self-signed TLS certificate was regenerated with CN/SAN for hostname, LAN IPs and the configured DuckDNS name; auto-backup encryption was enabled and the five pre-existing plaintext weekly backups were converted to encrypted `.r3pbak` (local plaintext copies kept outside the share). Old root/root, old API token and old SSH login were verified rejected; public DuckDNS access is intentionally retained. External provider credentials (Telegram, Gemini, Google, DuckDNS) are **not** rotated automatically and must be rotated/revoked manually where the provider supports it.

The operator changed the live root password at 23:16 on 2026-12-15. The local credential record was updated and a fresh encrypted full backup (`r3p-full-backup-20261215-234315.r3pbak`) was taken afterwards; the v1.1.38 deploy did not rotate credentials.

**v1.1.38 verification evidence (2026-12-15):** Go vet/tests and the 22-test frontend suite passed; the dashboard fits 1440×1000 and 1842×1285 without bottom empty space; six style/mode combinations were captured; 17 routes were captured on the live app; the v1.1.38 source-built binary and web index hashes on the device match the signed artifacts, with `release.json.commit_sha` pointing at `b8c2437`; the encrypted full backup at 23:43 decrypted and contained the required config/secrets and version v1.1.38; `sysupgrade -T` accepted the v1.1.38 sysupgrade image. Detailed findings and residual risks are in [BUG_REGISTER.md](BUG_REGISTER.md) and `docs/RELEASE_SIGNING.md`.

## Hardware Snapshot (historical, 2026-11-06 manual audit — not live telemetry)

- **CPU:** MT7621AT @ 880 MHz, 2 cores / 4 threads; load sample 0.8%.
- **RAM:** 512 MB physical; sample showed roughly 360 MB available.
- **Flash:** 256 MB SLC NAND (ESMT reported on the audited unit).
- **Network:** 1 Gbps Ethernet; link and ping checks were manual.
- **Services observed:** `dropbear`, `r3p-api`, `dnsmasq`, `firewall4`, `odhcpd`, `procd`.
- **NAND/UBI:** root filesystem uses UBI; see `reports/audit/` for raw evidence.
