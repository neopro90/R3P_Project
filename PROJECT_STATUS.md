# PROJECT STATUS — R3P HOME SERVER OS

## Executive Summary

- **Target Device:** Xiaomi Mi Router 3 Pro (R3P / mir3p)
- **Base OS:** OpenWrt 25.12.5 (Kernel 6.12.94, Architecture: `mipsle_24kc`)
- **Bootloader:** unit-dependent; the audited unit had PB-Boot installed. Stock Xiaomi U-Boot and Breed units also exist — verify the bootloader before flashing (see [Readme.md](Readme.md) and the flashing guide).
- **Current Version:** `v1.1.37` / Rev 37 (release preparation). `VERSION` and `release.json` are authoritative; `release.json.commit_sha` is populated with the real source commit by the release tooling.
- **Status:** Functional on hardware, with v1.1.37 security and release-process hardening in progress. This is **not** a claim of complete automated acceptance (see Release Readiness below).
- **Management Web UI:** `https://192.168.2.1:8443` (HTTP port 80 redirects to HTTPS). Field deployments may use a different LAN subnet.
- **Management Backend:** Go 1.27.0 modular REST/SSE daemon (`r3p-api`), statically cross-compiled for `linux/mipsle` softfloat.
- **Default Network:** `192.168.2.1/24` (DHCP pool `192.168.2.100`–`192.168.2.249`)
- **First-boot credentials:** admin user `root` with initial password `root` (the API refuses this known default from non-private remote addresses until the password is changed from the LAN). The Wi-Fi PSK is randomly generated per device and written only to `/root/r3p-first-boot-credentials.txt` (mode `0600`). There are no default SMB shares, SMB users or guest shares.
- **Storage:** NAND overlay on `/dev/ubi0_1`; USB storage mounted under `/mnt/sda1`.

## Release Readiness (as of 2026-12-15)

| Area | Status | Notes |
|---|---|---|
| Backend/API feature work | Implemented | Go REST/SSE daemon and v1.1.37 security/backup/OTA changes; see source and tests. |
| Frontend | In progress | Redesign and consistency fixes are still being integrated for this release. |
| Automated checks | Added, results pending | `.github/workflows/ci.yml` runs Go vet/test and frontend test/build. Commands are also documented in [Readme.md](Readme.md). |
| Firmware images for v1.1.37 | **Not ready** | The images under `releases/firmware-bin/` are from the v1.0.0-rc1 build; rebuild and sign images for v1.1.37 before publishing. |
| Release signing | Tooling/documentation ready; artifacts not yet signed | Ed25519 `.sig` files are required for GitHub OTA bundle/binary/sysupgrade. See [docs/RELEASE_SIGNING.md](docs/RELEASE_SIGNING.md). |
| Hardware acceptance | Partial / manual | Boot, SSH, Web, API and basic network checks were performed manually; stress, stability, resource-acceptance and full end-to-end coverage are not evidenced. |
| Android application | Not started | Out of scope for the current release. |
| Final audit and sign-off | Pending | Historical task claims in `TASK_REGISTER.md` are not a substitute for a final release audit. |

Task-level status is tracked in [MASTER_CHECKLIST.md](MASTER_CHECKLIST.md); [TASK_REGISTER.md](TASK_REGISTER.md) is a historical execution log with known reconciliation notes.

**Live v1.1.37 hardening plan (operator-run; not an automatic feature):** the deployment pass for this release rotates the root password, API token, Wi-Fi AP PSK, and SMB root/admin passwords; fixes world-writable permissions on the live device; and regenerates the self-signed TLS certificate. External provider credentials (Telegram, Gemini, Google, DuckDNS) are **not** rotated automatically and must be rotated/revoked manually where the provider supports it.

## Hardware Snapshot (historical, 2026-11-06 manual audit — not live telemetry)

- **CPU:** MT7621AT @ 880 MHz, 2 cores / 4 threads; load sample 0.8%.
- **RAM:** 512 MB physical; sample showed roughly 360 MB available.
- **Flash:** 256 MB SLC NAND (ESMT reported on the audited unit).
- **Network:** 1 Gbps Ethernet; link and ping checks were manual.
- **Services observed:** `dropbear`, `r3p-api`, `dnsmasq`, `firewall4`, `odhcpd`, `procd`.
- **NAND/UBI:** root filesystem uses UBI; see `reports/audit/` for raw evidence.
