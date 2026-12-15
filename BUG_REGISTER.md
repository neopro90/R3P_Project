# R3P Bug & Risk Register

Current release: **v1.1.38 / Rev 38** (source commit `b8c2437`, artifacts commit `4b89c06`). The v1.1.37 entries below remain part of the security/release baseline.
Audit baseline: pre-fix HEAD `75d87a1` (v1.1.36). Evidence for the initial findings is kept in the local, gitignored audit workspace.

## Fixed in v1.1.38

| ID | Severity | Area | Finding | Remediation / evidence |
|---|---|---|---|---|
| R3P-019 | Medium | UI/UX | The dashboard left a large empty area below the cards on tall desktop screens (e.g. 1842×1285), and the three Hass theme presets were mainly CSS-token variants; the default accent override made them look nearly identical. | Dashboard is now a full-height flex layout with the live log as the growing final row; added quick links and made the clients table show all current leases. Classic/Mushroom/Neon now have structurally different surfaces, radii, backgrounds and typography in both dark/light modes; selecting a style applies its signature accent and the appearance menu shows visual previews. Verified at 1842×1285 and 1440×1000 with six style/mode screenshots and a 17-route capture. |

## Fixed in v1.1.37

| ID | Severity | Area | Finding | Remediation / evidence |
|---|---|---|---|---|
| R3P-001 | Critical | Auth/exposure | Live admin was reachable publicly while the first-boot `root`/`root` credential was active; a weak password could be tried from remote networks. | Remote weak/default password guard in `auth.go` (private/link-local only until changed); live root API token, root/SSH, Wi-Fi AP, SMB and aria2 credentials rotated; old root/root, old API token and old SSH login verified rejected; public DuckDNS access kept intentionally. |
| R3P-002 | Critical | Backup | `GET /system/backup?include_secrets=1` could export credentials; sanitized backup rules were too broad. | Legacy flag returns HTTP 400; GET is an allowlist sanitized archive; full export is POST-only encrypted `.r3pbak` (AES-256-GCM, PBKDF2 200k), verified by decrypting and inspecting the archive; auto-backup encryption/passphrase masking added. |
| R3P-003 | High | File Explorer | Sensitive credential/state paths were reachable or not consistently denied. | Denylist extended and covered by tests (`file_explorer.go`, explorer tests); live `/etc/shadow`, API token, TLS key and `r3p.db` reads returned 403. |
| R3P-004 | High | AI execution | Default execution flags were permissive and the two execution gates were conflated. | `allow_exec` and `auto_execute` are independent, default `false`; LLM tool blocks require `auto_execute`, direct commands require `allow_exec`; Telegram AI defaults off; unit tests added. The live deployment's intentional AI enablement was not removed. |
| R3P-005 | High | SMB defaults | Factory Samba4/ksmbd overlays and the API shares fallback exposed guest shares; ksmbd guest IPC defaulted on. | Overlay files, API factory fallback and `shares.json` seed now have no shares/users; `allow_guest_ipc=0`; legacy live mirror cleaned to the single authenticated Share; shares remain explicit admin configuration with admin password rotation. |
| R3P-006 | High | Wi-Fi defaults | Wi-Fi AP PSK was a known default; a secondary AP could remain open. | Source generates a per-device PSK and secures every AP interface without touching the upstream STA key; live AP keys rotated for both radios, upstream key verified unchanged. |
| R3P-007 | High | CORS | Same-origin validation compared hostname only, allowing a different-port local service origin. | Scheme, hostname and effective port are compared; tests added; foreign-origin live API request returned 403 and no CORS allow header. |
| R3P-008 | High | Browser security | Missing CSP/HSTS/Permissions-Policy and loose frame behavior. | CSP, HSTS (TLS), Permissions-Policy, nosniff and frame/referrer headers added on management responses; verified live. |
| R3P-009 | High | OTA integrity | Remote GitHub OTA artifacts were not authenticated; bootstrapping trust was weak. | Ed25519 detached signatures are required for GitHub bundle, binary and sysupgrade; sysupgrade also requires `.sha256`; signing tool, public key, tests, release key backup and `docs/RELEASE_SIGNING.md` added; v1.1.37 artifacts signed and verified. |
| R3P-010 | Medium | Update temp handling | Staged firmware metadata and temp paths lived in shared `/tmp`; firmware apply operations could overlap. | Random `/tmp/r3p-*` paths, metadata moved to `/etc/r3p/staged-firmware.json` (0600), path validation and serialization added. |
| R3P-011 | Medium | Auto-backup | Target directory was interpolated into a root cron command; DB snapshot path could fail; no encryption. | Cron metacharacter/path validation, `/mnt` etc. target allowlist, DB snapshot path fix, encrypted auto-backups and passphrase masking added; live weekly job and encrypted output verified. |
| R3P-012 | Medium | Password flow | Changing the root password also overwrote the API token, and existing sessions remained valid. | Password handler no longer writes the API token; all sessions are revoked; new password minimum 12; tests added. Live service reload invalidated sessions. |
| R3P-013 | Medium | Password policy | UI values below 12 characters and weak initial defaults. | Server-side validation 12–64 characters; first-boot default rejected from remote addresses; live root password is a generated 24-character value. |
| R3P-014 | Medium | Hosted sites | Static-site file serving could follow symlinks outside the site root; route-prefix proxy had origin-isolation ambiguity. | `os.OpenRoot`-based static serving, symlink tests, CSP sandbox for same-origin route-prefix static sites, and domain-required reverse proxies; UI validation updated. |
| R3P-015 | Medium | Monitor stream | Unbounded SSE connections and long write windows (CSP/slow-client risk). | SSE subscriber cap, per-write deadlines, max lifetime, retry-after and no permanent deadline clearing; client translates stream errors into Vietnamese and displays them safely. |
| R3P-016 | Medium | UI/UX | Title clipping, broken mobile action rows, empty SSE banner, incomplete language cycle, AdBlock/lease field mismatch, missing confirmations, raw AI Markdown, password form not signing out. | Rebuilt shell/tokens/topbar/sidebar and all views; 22 Vitest tests; desktop (1440) and mobile (390) capture of all 17 routes; light/dark via real control; menus, focus/ESC, confirm dialog, sign-out and mobile drawer verified; no page errors and no empty alert banners in the final capture. |
| R3P-017 | Low | Release tooling | Unsafe staging (`git add -A`), hidden `sysupgrade` failures, stale image selection. | Explicit staging, real source SHA, signed artifacts, failing `sysupgrade` propagated, newest non-baseline image selection. `scripts/upload-github-rev.ps1` syntax checked; signed artifacts verified. |
| R3P-018 | Low | CI | No automated CI pipeline. | `.github/workflows/ci.yml` runs Go vet/tests and frontend tests/build with pinned runtime versions. |

## Open / residual risks

- **Self-signed TLS on a public endpoint:** CN/SAN now includes the DuckDNS hostname and LAN IPs, but browsers still warn. A trusted ACME certificate or VPN/source-IP restriction is recommended. Public DuckDNS access on 8443 is intentionally kept per the requirement.
- **Provider tokens not rotated automatically:** Telegram bot token, Gemini API key, Google Drive OAuth data and DuckDNS token were not changed by the application hardening. Rotate them at the provider if the device was exposed.
- **No MFA/TOTP or multi-user RBAC:** single admin root role only.
- **SMB shares created by an administrator** are generated with `force_root` and world-writable directory masks for compatibility; the authenticated UI controls guest/user lists. Avoid guest shares on untrusted networks.
- **Factory/bdata partition images** were not dumped in this pass; configuration/secret backups and encrypted restores were verified.
- **Stress/soak/resource acceptance** and destructive UI flows were not exhaustively exercised; the v1.1.37 firmware sysupgrade image was verified with `sysupgrade -T` but not flashed on the production unit.
- **App-level deployment** was performed on the live device; the firmware sysupgrade image is available as a signed release artifact for a future maintenance window.
