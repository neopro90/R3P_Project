# R3P API

The Go API is intended for the R3P (`linux/mipsle`, soft-float) target. Build from this directory:

```powershell
$env:GOOS = "linux"
$env:GOARCH = "mipsle"
$env:GOMIPS = "softfloat"
$env:CGO_ENABLED = "0"
go build -ldflags="-s -w" -trimpath -o ..\..\build\artifacts\r3p-api .
```

Signed releases set the version, revision and build date through `-ldflags="-X main.Version=… -X main.RevisionStr=… -X main.BuildDate=…"`; see `scripts/upload-github-rev.ps1` and `docs/RELEASE_SIGNING.md`. The firmware build scripts under `scripts/`/`build/` may additionally UPX-pack the binary; validate the packaged artifact on the target before deployment.

## Authentication

All `/api/v1` routes except `/api/v1/health` and the session-creation `POST /api/v1/auth/session` require an authenticated session. Login accepts either the generated API token (set `R3P_API_TOKEN`, or the non-empty token file `/etc/r3p/api-token`; override its path with `R3P_API_TOKEN_FILE`) or the OS `root` password from `/etc/shadow`. The API token is independent of the root password. A successful login issues an eight-hour HttpOnly, SameSite=Strict cookie; `DELETE /api/v1/auth/session` revokes the current session, and changing the root password revokes all sessions and never overwrites the API token. New root passwords must be 12–64 characters. The shipped first-boot `root`/`root` password is accepted only from loopback, RFC1918/ULA or link-local addresses until the administrator changes it; weak/default password logins from remote addresses are rejected.

Use the API only on a trusted management network and enable HTTPS before deployment. Set `R3P_TLS_CERT` and `R3P_TLS_KEY` together to make the Go listener use TLS 1.2 or newer. If neither is configured, it serves plain HTTP; authentication does not encrypt the token or traffic, so do not expose that configuration to an untrusted network. Responses carry CSP, Permissions-Policy, nosniff and frame/referrer headers; HSTS is added when the request used TLS. Cross-origin websites cannot read API responses because same-origin validation compares scheme, hostname and effective port.

The firmware init service creates a random 256-bit API token on first boot and stores it in `/etc/r3p/api-token` with root-only permissions. It also writes a copy to `/root/r3p-api-token` so an administrator can retrieve it over local root SSH after securing SSH access. The token is never baked into the image or printed to logs. The init service runs `r3p-api generate-cert CERT_PATH KEY_PATH` to create a self-signed ECDSA TLS certificate and private key on first boot; the private key is root-only. The certificate covers `localhost`, the router hostname, active interface IPv4 addresses and, when `/etc/r3p/ddns.json` is configured, the DDNS hostname (for example `<name>.duckdns.org`). The firmware serves the SPA and API together at `https://<router-host>:8443`. Self-signed certificates still produce browser warnings; use a trusted certificate for production.

Cross-origin requests are allowed only when the request Origin matches the request's scheme, hostname and effective port. Wildcard CORS is not enabled.

## Backups and restore

- `GET /api/v1/system/backup` returns a genuinely sanitized allowlist archive (no `/etc/shadow`, API token/TLS key, Wi-Fi/network/DDNS secrets, crontabs, Samba data, credentials JSON or `r3p.db`). `include_secrets=1` is rejected with HTTP 400.
- `POST /api/v1/system/backup` with `{"passphrase":"…"}` (minimum 10 characters) returns an encrypted `.r3pbak` full backup using AES-256-GCM and PBKDF2-HMAC-SHA256 (200,000 iterations). It contains the complete `/etc/config`, `/etc/r3p`, Dropbear/Samba credentials and other configuration/state required for an immediate restore.
- The restore endpoint accepts legacy `.tar.gz` uploads and encrypted `.r3pbak` uploads with a `passphrase` form field. Auto-backup settings support `encrypt` and a masked `passphrase`; scheduled backups are encrypted when enabled. The stored passphrase is root-only device state and is not returned by the API.

## AI execution gates

- `allow_exec` and `auto_execute` are independent booleans and default to `false`. LLM-generated tool blocks require `auto_execute`; direct `!command` execution from the UI or an allowlisted Telegram chat requires `allow_exec`. Telegram AI is disabled by default. The live configuration may explicitly enable these gates; source defaults remain off.

## Remote updates

- GitHub-driven bundle, binary and sysupgrade updates verify a detached Ed25519 `.sig`; sysupgrade additionally requires a matching `.sha256` sidecar. Manual admin uploads are authenticated but treated as admin-trusted and validated for format/safety rather than signature. Key handling is documented in [`docs/RELEASE_SIGNING.md`](../../docs/RELEASE_SIGNING.md).

## Unified Settings DB & UI Preferences

- Firmware module configs, automation/AI collections, audit events, and web dashboard preferences (`/api/v1/ui/preferences`) are persisted atomically in `/etc/r3p/r3p.db` (`bbolt`, mode `0600`) with automatic legacy JSON migration and `/tmp`-safe backup/restore sanitization.

## Router File Explorer

- `GET /api/v1/explorer/list`, `/explorer/read`, `/explorer/raw`, `POST /explorer/write`, `/explorer/create`, and `DELETE /explorer/delete` operate under Go `os.OpenRoot` (`/`), resolve ancestor symlinks via `filepath.EvalSymlinks`, cap directory listings at 500 entries, and block sensitive credential paths (`/etc/shadow`, `/etc/r3p/api-token`, `/etc/r3p/r3p.db`, `/etc/dropbear/`, etc.) plus dangerous OS root directories from modification/deletion.
- `GET /api/v1/files`, `/files/download`, and `/files/preview` provide read-only mounted USB media browsing and raster image previews (SVG/HTML inline serving is blocked).

## Mini-server module status

- `GET /api/v1/modules` reports observed process/package/storage state for SSH, DNS, adblock-fast, Telegram, aria2, ksmbd, and Photo Library. `active`, `enabled`, `installed`, and `not-installed` have different meanings; service process presence does not prove complete health.
- OpenWrt firmware includes `dropbear`, `dnsmasq`, `adblock-fast`, `aria2`, `ksmbd-server`, and `kmod-fs-ksmbd`. Neither Samba4 nor ksmbd ships a default share; the factory share list is empty and no SMB users are created. `ksmbd` is not enabled by default. Adblock Fast being installed/enabled does not independently prove that DNS filtering is active.
- `/etc/init.d/r3p-aria2` starts aria2 with JSON-RPC restricted to loopback. A random first-boot RPC secret is stored root-only in `/etc/r3p/aria2-rpc-token`; the frontend never sees it.

## Downloads and Telegram Auto Download

- `GET /api/v1/downloads` returns aria2 active, waiting, and recent stopped jobs.
- `POST /api/v1/downloads` accepts `{"url":"…","mount":"…","path":"…"}` and queues the URL in an existing directory on a mounted removable USB volume.
- `GET /api/v1/telegram` returns configuration state and the chat ID, never the bot token.
- `PUT /api/v1/telegram` stores the bot token, allowlisted chat ID, and existing USB destination; this operation requires HTTPS. `DELETE /api/v1/telegram` removes the saved token and stops polling, also over HTTPS.
- Telegram long polling accepts text/caption URLs only from the configured chat ID. HTTP(S) and magnet links are extracted and queued; private/local literal IPs, local hostnames, and domains resolving to non-public addresses are rejected before queueing; redirects are disabled, and queued files stay in the selected USB folder. aria2 resolves domain names when it later performs the transfer, so these checks do not guarantee protection from DNS rebinding; use trusted URLs, a private trusted chat, and outbound firewall restrictions.
- Telegram credentials are written atomically with owner-only permissions to `/etc/r3p/telegram.json`; they are not returned, logged, or stored in browser preferences.

Telegram Bot API and aria2 are external services and were not contacted by local tests. Actual download, Telegram polling, DNS filtering, SMB share setup, and USB runtime require validation on a controlled R3P. The security checks reduce exposure but do not replace outbound firewall policy or device testing.
