# PROJECT STATUS — R3P HOME SERVER OS

## Executive Summary

- **Target Device:** Xiaomi Mi Router 3 Pro (R3P / mir3p)
- **Base OS:** OpenWrt 25.12.5 (Kernel 6.12.94, Architecture: `mipsle_24kc`)
- **Bootloader:** unit-dependent; the audited unit had PB-Boot installed. Stock Xiaomi U-Boot and Breed units also exist — verify the bootloader before flashing (see [Readme.md](Readme.md) and the flashing guide).
- **Current Version:** `v1.1.37` / Rev 37. Source commit `fd49ceeb1102023b1b8eab2e0a00c279071c76bd`; signed artifact commit `588658b7f5aefdbb1bb74a2b37f0be70e69bb2a4`; annotated tag `v1.1.37`. `VERSION` and `release.json` are authoritative.
- **Status:** Released on hardware for v1.1.37 with security, UI, backup, OTA-signing and release-process hardening. Stress/soak, factory/bdata dump and exhaustive destructive UI coverage remain outside this pass (see Release Readiness below).
- **Management Web UI:** `https://192.168.2.1:8443` (HTTP port 80 redirects to HTTPS). Field deployments may use a different LAN subnet.
- **Management Backend:** Go 1.27.0 modular REST/SSE daemon (`r3p-api`), statically cross-compiled for `linux/mipsle` softfloat.
- **Default Network:** `192.168.2.1/24` (DHCP pool `192.168.2.100`–`192.168.2.249`)
- **First-boot credentials:** admin user `root` with initial password `root` (the API refuses this known default from non-private remote addresses until the password is changed from the LAN). The Wi-Fi PSK is randomly generated per device and written only to `/root/r3p-first-boot-credentials.txt` (mode `0600`). There are no default SMB shares, SMB users or guest shares.
- **Storage:** NAND overlay on `/dev/ubi0_1`; USB storage mounted under `/mnt/sda1`.

## Release Readiness (as of 2026-12-15)

| Area | Status | Notes |
|---|---|---|
| Backend/API feature work | Implemented | Go REST/SSE daemon and v1.1.37 security/backup/OTA changes; see source and tests. |
| Frontend | Complete for v1.1.37 | Shell/tokens/topbar/sidebar and all 17 views refreshed; 22 Vitest tests; desktop/mobile screenshot audit; real appearance, menu, confirm, sign-out and mobile drawer checks. No lint script; full destructive-flow E2E is not automated. |
| Automated checks | Passed | `go vet ./...` and `go test -count=1 ./...` passed; `npm test` passed 22/22; `npm run build` passed. `.github/workflows/ci.yml` runs these on push/PR. |
| Firmware images for v1.1.37 | Ready / not flashed | Factory, sysupgrade and miwifi images rebuilt from the release source; `sysupgrade -T` returned 0 on the target. PB-Boot/Recovery remain historical v1.0.0-rc1. OTA sysupgrade is signed. |
| Release signing | Complete | Ed25519 signatures verified for `build/artifacts/r3p-api`, `build/artifacts/r3p-update-bundle.tar.gz` and `R3P-Firmware-Sysupgrade.bin`; sidecars and public key are in place. See [docs/RELEASE_SIGNING.md](docs/RELEASE_SIGNING.md). |
| Hardware acceptance | Live tested | Final clean binary was deployed on the R3P; LAN/API/UI, DuckDNS HTTPS, certificate SAN, backup/restore format, encrypted auto-backup and credential rejection were checked. Stress/soak and full firmware flash were not performed. |
| Android application | Not started | Out of scope for the current release. |
| Final audit and sign-off | Completed for v1.1.37 scope | Findings and residual risks are recorded in [BUG_REGISTER.md](BUG_REGISTER.md); no independent third-party audit was performed. |

Task-level status is tracked in [MASTER_CHECKLIST.md](MASTER_CHECKLIST.md); [TASK_REGISTER.md](TASK_REGISTER.md) is a historical execution log with known reconciliation notes.

**Live v1.1.37 hardening (executed 2026-12-15):** root password, API token, both Wi-Fi AP keys, SMB root/admin passwords and the internal aria2 token were rotated; world-writable permissions and stale first-boot credential files were fixed; the self-signed TLS certificate was regenerated with CN/SAN for hostname, LAN IPs and the configured DuckDNS name; auto-backup encryption was enabled and the five pre-existing plaintext weekly backups were converted to encrypted `.r3pbak` (local plaintext copies kept outside the share). Old root/root, old API token and old SSH login were verified rejected; public DuckDNS access is intentionally retained. External provider credentials (Telegram, Gemini, Google, DuckDNS) are **not** rotated automatically and must be rotated/revoked manually where the provider supports it.

**v1.1.37 verification evidence (2026-12-15):** Go vet/tests and the 22-test frontend suite passed; the production UI capture used the hardened credentials for all 17 routes at 1440×1000 and 390×844; the final source-built binary hash on the device matches `build/artifacts/r3p-api`; old credentials were rejected; the encrypted full backup decrypted and contained the required config/secrets; `sysupgrade -T` accepted the v1.1.37 sysupgrade image. Detailed findings and residual risks are in [BUG_REGISTER.md](BUG_REGISTER.md) and `docs/RELEASE_SIGNING.md`.

## Hardware Snapshot (historical, 2026-11-06 manual audit — not live telemetry)

- **CPU:** MT7621AT @ 880 MHz, 2 cores / 4 threads; load sample 0.8%.
- **RAM:** 512 MB physical; sample showed roughly 360 MB available.
- **Flash:** 256 MB SLC NAND (ESMT reported on the audited unit).
- **Network:** 1 Gbps Ethernet; link and ping checks were manual.
- **Services observed:** `dropbear`, `r3p-api`, `dnsmasq`, `firewall4`, `odhcpd`, `procd`.
- **NAND/UBI:** root filesystem uses UBI; see `reports/audit/` for raw evidence.
