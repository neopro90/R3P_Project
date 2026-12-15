# DATA MODEL SPECIFICATION — R3P HOME SERVER OS (`v1.1.37`)

## 1. Storage & Persistence Model

R3P Home Server OS stores live telemetry strictly in memory (parsed from Linux `/proc` and `/sys`, including `/proc/iomem` physical DDR3 bounds), OpenWrt system configuration in `/etc/config/*` via UCI with `/etc/r3p/backups/*.bak` snapshots, firmware module settings, collections and UI preferences in an ACID embedded `bbolt` database at `/etc/r3p/r3p.db` (`0600`, auto-migrating legacy `/etc/r3p/*.json` files on startup), and bulk user media on USB 3.0 storage (`/mnt/sda1/`).

Additional vault-like files are root-only and are not part of the public data model:
- `/etc/r3p/api-token` (API credential; copy at `/root/r3p-api-token`)
- `/etc/r3p/api.key` / `api.crt` (generated TLS key pair)
- `/etc/r3p/aria2-rpc-token` and `/etc/r3p/aria2.conf` (RPC secret)
- `/root/r3p-first-boot-credentials.txt` (random per-device Wi-Fi PSK plus first-boot admin reminder; mode `0600`, delete after use)
- `/etc/shadow`, `/etc/dropbear/*`, Telegram/GDrive/DDNS/downloader credentials and downloader cookies

## 2. Core Data Entities

### 2.1. SSE Live Telemetry Payload (`/api/v1/monitor/stream`)
```json
{
  "cpu": 12.4,
  "ram": 28.5,
  "ramTotal": 512,
  "ramUsed": 145.9,
  "temp": 48.5,
  "uptime": 86400,
  "loadAvg": [0.18, 0.22, 0.19],
  "hostname": "R3P-Router",
  "appVersion": "v1.1.37"
}
```

### 2.2. Network Speedtest Result (`POST /api/v1/network/speedtest`)
```json
{
  "interface": "wan",
  "device": "eth0.2",
  "local_ip": "192.168.1.50",
  "server": "Cloudflare Edge",
  "download_mbps": 248.4,
  "upload_mbps": 182.1,
  "upload_supported": true,
  "latency_ms": 12.3,
  "jitter_ms": 1.8,
  "tested_at": "2026-12-15T21:30:00+07:00"
}
```

### 2.3. Download Job (`R3pDownloadJob`)
```json
{
  "id": "job-a1b2c3",
  "url": "https://example.com/video",
  "title": "Sample Media",
  "quality": "1080p",
  "engine": "yt-dlp",
  "status": "DOWNLOADING",
  "progress": 45.2,
  "speed": "8.4 MiB/s",
  "eta": "00:18",
  "output_path": "/mnt/sda1/downloads/Sample.mp4"
}
```

### 2.4. DDNS Configuration (`DDNSConfig` — `/etc/r3p/ddns.json`)
```json
{
  "enabled": true,
  "provider": "duckdns",
  "domain": "r3phome",
  "token": "••••1234",
  "check_interval": 10,
  "last_ip": "203.0.113.10",
  "last_status": "OK",
  "last_update": "2026-12-15 21:15:00"
}
```

### 2.5. System Plugin Manifest (`PluginManifest` — `/etc/r3p/plugins.json`)
```json
{
  "id": "plugin-nand-health",
  "name": "ESMT SLC NAND UBI Inspector",
  "version": "1.0.2",
  "author": "R3P Core",
  "description": "Reads UBI volume wear-leveling and bad block counters",
  "enabled": true,
  "command": "nand_health",
  "last_output": "...",
  "last_run": "2026-12-15 21:20:00"
}
```
> Only preset commands enumerated in `allowedPluginPresets` are permitted on execution (for example `ram_flush`, `flush_ram_cache`, `lan_probe`, `nand_health`, `dns_reload`, `reload_dnsmasq`, `disk_usage`, `uptime_check`, `listening_sockets`, `ntp_sync`). The allowlist is defined in source and is the authority if the examples drift.

### 2.6. Release Metadata (`release.json` / `/etc/r3p/version.json`)
```json
{
  "version": "v1.1.37",
  "revision": 37,
  "released_at": "2026-12-15 21:35:00",
  "repo_url": "https://github.com/neopro90/R3P_Project.git",
  "branch": "main",
  "commit_sha": "<source commit SHA>",
  "changelog": "..."
}
```
`commit_sha` is the Git commit that produced the artifacts and is filled by the release tooling; it is intentionally empty until the source commit exists. It must never contain a version string. The same object is packaged as `/etc/r3p/version.json`.

### 2.7. Backup Models

**Sanitized backup (`GET /api/v1/system/backup`).** Gzip-compressed tar produced from an allowlist:
- `/etc/config/*` except `wireless`, `network`, `ddns` (values are sanitized)
- `/etc/r3p/version.json`, `/etc/r3p/SYSTEM_BLUEPRINT.md`
- `/etc/sysupgrade.conf`, `/etc/hosts`, `/etc/dnsmasq.conf`
- a redacted `etc/r3p/r3p-db-sanitized.json` settings snapshot

Credentials, TLS keys, Wi-Fi/network/DDNS UCI configuration, crontabs, session/AI/Telegram/GDrive/downloader state, Dropbear keys, `/etc/shadow`, the R3P database and backup directories are omitted. The old plaintext full-backup query parameter is rejected.

**Encrypted full backup (`POST /api/v1/system/backup`).** A full tar.gz is built in `/tmp` from `/etc/config`, `/etc/r3p`, `/etc/crontabs`, `/etc/dropbear`, `/etc/samba`, `/etc/passwd`, `/etc/shadow`, `/etc/group`, `/etc/rc.local`, `/etc/firewall.user`, `/etc/sysupgrade.conf`, `/etc/hosts`, `/etc/dnsmasq.conf` and `/etc/vsftpd.conf`, then encrypted as an R3PBAK container (download name `r3p-full-backup-<UTC>.r3pbak`):

| Offset | Size | Field |
|---:|---:|---|
| 0 | 6 | ASCII magic `R3PBAK` |
| 6 | 1 | format version (`1`) |
| 7 | 1 | reserved flags (`0`) |
| 8 | 4 | PBKDF2 iteration count, big-endian uint32 |
| 12 | 16 | random salt |
| 28 | 12 | random nonce |
| 40 | .. | AES-256-GCM ciphertext + 16-byte tag (header authenticated as AAD) |

The key is derived with PBKDF2-HMAC-SHA256; the current writer uses 200,000 iterations. The passphrase must be 10–1024 characters. Encrypted files are served as attachments, created mode `0600`, and auto-detected on restore by the magic bytes. The passphrase is never stored in the backup or logged.

**Auto-backup config (`/etc/r3p/autobackup.json`, also in `r3p.db`).** `AutoBackupConfig` includes `enabled`, `schedule`, `backup_type`, `target_dir`, `retention_days`, `last_run`, `last_status`, `last_file`, `last_output`, plus v1.1.37 `encrypt` and `passphrase`. `GET /api/v1/system/autobackup` masks the passphrase; `POST` accepts it and never logs it; scheduled/CLI backups are encrypted when `encrypt` is true.

### 2.8. AI Configuration

`AIConfig` includes `allow_exec` and `auto_execute` as independent booleans (both default `false`) and `telegram_ai_enabled` (default `false`). LLM-generated tool blocks require `auto_execute`; direct `!command` execution from the web UI or allowlisted Telegram requires `allow_exec`. Request parameters can only restrict the configured policy.

### 2.9. Hosted Site Entry

`WebSiteEntry` (persisted for `/api/v1/sites`) includes `id`, `name`, `mode` (`static` or `proxy`), `routePrefix`, `domain`, `rootDir`, `proxyTarget`, `stripPrefix` and `enabled`. Static entries point at directories below `/mnt/sda1/Data/sites`; proxy entries point at an HTTP(S) target with validation (scheme, credentials, private/link-local/metadata restrictions) and a dedicated domain. See `web_sites.go` for final validation rules.
