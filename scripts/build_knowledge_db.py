#!/usr/bin/env python3
"""
Distills the R3P_Project codebase, architecture docs, API routes, frontend views,
overlay services, and build/deploy scripts into a compact, searchable Knowledge DB
seed file embedded into the r3p-api Go binary (source/backend/ai_knowledge_seed.json).

Security: Strictly excludes backup/, build/keys/, reports/audit/, and any credential
or secret material. Safe to commit and embed into firmware binaries.
"""
from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parent.parent
BACKEND_DIR = ROOT / "source" / "backend"
FRONTEND_SRC = ROOT / "frontend" / "src"
DOCS_DIR = ROOT / "docs"
OVERLAY_ETC = ROOT / "build" / "files" / "etc"
OUTPUT_PATH = BACKEND_DIR / "ai_knowledge_seed.json"

MAX_DETAIL_CHARS = 1800

BACKEND_DESCRIPTIONS: dict[str, str] = {
    "main.go": "Entrypoint daemon r3p-api: khởi tạo TLS/HTTPS :8443 + HTTP :80 redirect, auth middleware, rate limiter, CORS, toàn bộ HTTP router /api/v1/*, SSE monitor stream, system/memory/network/logs/config/services handlers.",
    "ai_agent.go": "Root System AI Agent (Web UI + Telegram): quản lý config/sessions/memory/blueprint trong r3p.db, dựng prompt theo ngữ cảnh, gọi LLM API (Gemini/OpenAI/Anthropic/Ollama), thực thi bộ thẻ XML công cụ root và lọc cảnh báo rác.",
    "ai_knowledge.go": "Kho tri thức mã nguồn R3P (embedded + đồng bộ bbolt bucket knowledge_base trong r3p.db) và công cụ tra cứu <kb_search> + REST API /api/v1/ai/knowledge.",
    "ai_storage_index.go": "Bộ lập chỉ mục động thư mục /mnt/sda1 lưu cache RAM & USB (không mòn NAND), tự phân loại ảnh/video/audio/nén/tài liệu, giải quyết tên thư mục thông minh và cung cấp tool <storage_list>/<storage_search>.",
    "telegram_media.go": "Bộ công cụ Telegram Media/File native: streaming upload multipart (sendPhoto/sendVideo/sendAudio/sendDocument/sendMediaGroup), nén .zip/.tar.gz bằng Go stdlib, kiểm soát giới hạn 50MB + link xem R3P, cắt phần ~45MB theo yêu cầu bằng io.SectionReader.",
    "telegram.go": "Quản lý cấu hình Telegram Bot (/api/v1/telegram), phân tích phân luồng tin nhắn Telegram (URL thuần -> Downloader, văn bản/lệnh -> AI Agent, /start /id -> Help), chia nhỏ tin nhắn text <4096 ký tự.",
    "r3p_downloader.go": "Trình tải cục bộ R3P (yt-dlp, aria2, HTTP, ảnh MXH) + vòng lặp Telegram long-polling thống nhất (r3pTelegramPollerLoop), hàng đợi tải, lịch tải tự động, quản lý cookies.txt và gửi phản hồi Telegram.",
    "settings_db.go": "Lớp lưu trữ ACID nhúng bbolt tại /etc/r3p/r3p.db (mode 0600) với các bucket settings, collections, system_meta, audit_logs, knowledge_base; tự di trú legacy /etc/r3p/*.json và snapshot backup sạch.",
    "file_explorer.go": "File Explorer API (/api/v1/explorer/*): duyệt thư mục, đọc/ghi/tạo/xóa file an toàn bằng os.OpenRoot, phục vụ file raw inline/download (/api/v1/explorer/raw), chặn symlink và danh sách file nhạy cảm (isSensitiveExplorerPath).",
    "auth.go": "Xác thực session cookie r3p_session, kiểm tra /etc/shadow + API token độc lập, giới hạn tốc độ đăng nhập theo IP, chặn mật khẩu yếu mặc định từ mạng ngoài LAN.",
    "adblock.go": "Chặn quảng cáo DNS qua /tmp/dnsmasq.d/r3p-adblock.conf, tích hợp DNS-over-HTTPS (DoH) forwarder 127.0.0.1:5053, quản lý blocklist/whitelist/SafeSearch và phân tích truy vấn DNS trực tiếp.",
    "apps_pkg.go": "Quản lý gói phần mềm OpenWrt apk (không dùng opkg), kho ứng dụng tùy chỉnh, cài đặt/gỡ bỏ gói và ứng dụng.",
    "aria2.go": "Tích hợp JSON-RPC tới aria2c để tải file tốc độ cao và quản lý tác vụ tải nền.",
    "autobackup.go": "Sao lưu tự động định kỳ qua cron vào thư mục lưu trữ (/mnt/sda1/Share/Backups), hỗ trợ mã hóa AES-256-GCM .r3pbak và xoay vòng theo ngày giữ lại.",
    "backup_crypto.go": "Định dạng container sao lưu mã hóa R3PBAK (PBKDF2-HMAC-SHA256 200k vòng + AES-256-GCM), hỗ trợ tạo và giải mã full backup an toàn.",
    "cert.go": "Tự sinh chứng chỉ TLS self-signed (ECDSA/RSA) có SAN cho hostname, LAN IP và DuckDNS domain.",
    "crypt_shadow.go": "Xác minh mật khẩu hệ thống Linux/OpenWrt từ /etc/shadow (MD5/SHA256/SHA512 crypt).",
    "ddns.go": "Quản lý Dynamic DNS (DuckDNS, Cloudflare, No-IP, DynDNS, FreeDNS, Custom) và theo dõi IP công khai.",
    "downloader.go": "Tiện ích xác thực đích lưu trữ và cấu hình tải xuống chung.",
    "firmware_update.go": "Kiểm tra bản phát hành GitHub, tải & xác minh chữ ký số Ed25519 cho bundle/binary/sysupgrade, nâng cấp ứng dụng hoặc flash firmware OTA an toàn.",
    "gdrive_sync.go": "Đồng bộ thư mục cục bộ với Google Drive qua OAuth2 (tự làm mới token có khóa mutex) và quản lý cấu hình đồng bộ.",
    "handlers_ext.go": "Các handler mở rộng: quản lý Wi-Fi MT7615, tường lửa fw4/port-forward, NAS Samba4/ksmbd/FTP, IoT/MQTT, Plugins allowlist, Automation cron, Access/SSH/DHCP, kiểm thử Telegram.",
    "network_config.go": "Cấu hình giao diện mạng LAN/WAN/WWAN/USBWAN qua UCI, chống trùng subnet và khởi động lại giao diện.",
    "network_speedtest.go": "Đo tốc độ tải xuống/tải lên đa luồng và độ trễ/jitter gắn theo từng giao diện mạng (SO_BINDTODEVICE).",
    "photo.go": "Helper mở rộng xử lý ảnh/thumbnail nhẹ cho backend.",
    "release_signature.go": "Xác minh chữ ký Ed25519 nhúng khóa công khai cho các gói cập nhật và sysupgrade của R3P.",
    "ssrf_http.go": "HTTP client chống SSRF và DNS rebinding, chặn truy cập dải IP nội bộ/link-local/metadata khi gọi URL bên ngoài.",
    "usb_wireless_wan.go": "Quản lý ổ USB 3.0 (lsblk, mount, format, benchmark tốc độ đọc/ghi), WISP Wi-Fi client (wwan_sta) và USB Tethering/4G WAN.",
    "web_sites.go": "Host website/blog tĩnh từ /mnt/sda1/Data/sites (dùng os.OpenRoot + CSP sandbox) và reverse proxy theo domain.",
}


def read_text(path: Path) -> str:
    return path.read_text(encoding="utf-8", errors="replace").lstrip("\ufeff")


def trim(s: str, limit: int = MAX_DETAIL_CHARS) -> str:
    s = s.strip()
    if len(s) <= limit:
        return s
    return s[: limit - 16].rstrip() + "\n...(truncated)"


def extract_go_metadata(path: Path) -> dict[str, Any]:
    text = read_text(path)
    lines = text.splitlines()
    structs = re.findall(r"^type\s+([A-Za-z0-9_]+)\s+struct\b", text, re.M)
    funcs = re.findall(r"^func\s+(?:\([^)]*\)\s+)?([A-Za-z0-9_]+)\s*\(", text, re.M)
    consts = re.findall(r"^\s*([A-Za-z][A-Za-z0-9_]+)\s*=\s*\"([^\"]{2,80})\"", text, re.M)
    handlers = [f for f in funcs if f.startswith("handle")]
    key_funcs = [f for f in funcs if not f.startswith("handle")][:22]
    path_consts = [
        f"{k}={v}"
        for k, v in consts
        if v.startswith("/") or "bucket" in k.lower() or "rev" in k.lower()
    ][:12]
    return {
        "lines": len(lines),
        "structs": structs[:18],
        "handlers": handlers[:24],
        "funcs": key_funcs,
        "path_consts": path_consts,
    }


def extract_api_routes() -> list[tuple[str, str, str]]:
    main_go = read_text(BACKEND_DIR / "main.go")
    pat = re.compile(
        r'mux\.HandleFunc\(\s*"([^"]+)"\s*,\s*cors\(\s*([A-Za-z0-9_.]+)\s*,\s*([^)]+)\)\s*\)'
    )
    routes: list[tuple[str, str, str]] = []
    for m in pat.finditer(main_go):
        route, handler, methods_raw = m.group(1), m.group(2), m.group(3)
        methods = ",".join(re.findall(r'"([A-Z]+)"', methods_raw))
        routes.append((route, methods, handler))
    return routes


def extract_db_schema() -> tuple[list[str], list[str]]:
    sdb = read_text(BACKEND_DIR / "settings_db.go")
    buckets = re.findall(r'bucket[A-Za-z0-9_]+\s*=\s*"([^"]+)"', sdb)
    mig = re.findall(r'Bucket:\s*(bucket[A-Za-z0-9_]+),\s*Key:\s*"([^"]+)",\s*FilePath:\s*"([^"]+)"', sdb)
    mig_lines = [f"{b}/{k} (legacy {fp})" for b, k, fp in mig]
    return buckets, mig_lines


def extract_frontend_routes_and_views() -> tuple[list[str], list[str], list[str]]:
    views = sorted(p.name for p in (FRONTEND_SRC / "views").glob("*.vue"))
    router_file = FRONTEND_SRC / "router" / "index.ts"
    routes: list[str] = []
    if router_file.exists():
        rt = read_text(router_file)
        for m in re.finditer(r"path:\s*['\"]([^'\"]+)['\"].*?name:\s*['\"]([^'\"]+)['\"]", rt, re.S):
            routes.append(f"{m.group(1)} ({m.group(2)})")
    stores = sorted(p.name for p in (FRONTEND_SRC / "stores").glob("*.ts"))
    return views, routes, stores


def extract_markdown_headings_and_excerpt(path: Path, max_chars: int = 1200) -> str:
    text = read_text(path)
    out: list[str] = []
    for line in text.splitlines():
        s = line.strip()
        if not s:
            continue
        if s.startswith("```"):
            continue
        out.append(s)
        if sum(len(x) + 1 for x in out) >= max_chars:
            break
    return trim("\n".join(out), max_chars)


def build_entries() -> list[dict[str, Any]]:
    entries: list[dict[str, Any]] = []

    release_meta: dict[str, Any] = {}
    if (ROOT / "release.json").exists():
        release_meta = json.loads(read_text(ROOT / "release.json"))
    version = release_meta.get("version", "v1.1.38")
    revision = release_meta.get("revision", 38)

    # 1. Core project overview & runtime environment
    entries.append(
        {
            "id": "project-overview",
            "category": "architecture",
            "title": "Tổng quan dự án R3P Home Server OS",
            "path": "PROJECT_STATUS.md",
            "tags": ["r3p", "overview", "architecture", "openwrt", "version", "go", "vue", "mipsle"],
            "summary": f"R3P Home Server OS ({version} / Rev {revision}) chạy trên Xiaomi Mi Router 3 Pro (mir3p, MT7621AT, 512MB RAM, 256MB NAND, USB 3.0 /mnt/sda1), gồm backend Go tĩnh /usr/bin/r3p-api và frontend Vue 3 SPA tại /www/.",
            "details": trim(
                "\n".join(
                    [
                        f"- Phiên bản: {version} (Rev {revision}), OpenWrt 25.12.5, Linux Kernel 6.12.94, kiến trúc mipsle_24kc.",
                        "- Backend daemon: /usr/bin/r3p-api (Go modular monolith, HTTP :80 redirect -> HTTPS :8443, service /etc/init.d/r3p-api).",
                        "- Frontend SPA: Vue 3.5 + TypeScript + Pinia + Tailwind CSS v4 tại /www/, giao tiếp /api/v1/* + SSE /api/v1/monitor/stream.",
                        "- Kho cấu hình ACID: /etc/r3p/r3p.db (bbolt, mode 0600). Không mở trực tiếp bằng cat/sed.",
                        "- Lưu trữ ngoài USB 3.0: /mnt/sda1 (~458GB). Thư mục tải xuống thường dùng /mnt/sda1/Share/Downloads hoặc /mnt/sda1/downloads.",
                        "- Công cụ hệ thống OpenWrt trên router: BusyBox ash (/bin/sh), apk (KHÔNG dùng opkg), fw4/nftables, dnsmasq, dropbear, curl, yt-dlp, tar, gzip, find, stat, du, python3.",
                        "- Công cụ KHÔNG cài sẵn trên router: shuf, zip, unzip, split, ffmpeg, ffprobe, aria2c, sort -R, sort -h. Phải dùng thẻ công cụ Go native thay vì shell!",
                    ]
                )
            ),
        }
    )

    # 2. Hardware & Flash layout
    hw_text = read_text(ROOT / "Hardware.md") if (ROOT / "Hardware.md").exists() else ""
    flash_text = read_text(ROOT / "Flash Layout.md") if (ROOT / "Flash Layout.md").exists() else ""
    entries.append(
        {
            "id": "hardware-flash-layout",
            "category": "hardware",
            "title": "Phần cứng Xiaomi Mi Router 3 Pro (R3P) & Bảng phân vùng NAND Flash",
            "path": "Hardware.md, Flash Layout.md",
            "tags": ["hardware", "mt7621", "mt7615", "ram", "nand", "flash", "mtd", "ubi", "overlay", "usb", "wifi"],
            "summary": "CPU MT7621AT 2 nhân 880MHz (4 luồng), 512MB DDR3 RAM, 256MB SLC NAND (UBI /overlay ~206MB, /rom SquashFS), Wi-Fi MT7615N 4x4 2.4GHz/5GHz, 1x USB 3.0 (/mnt/sda1).",
            "details": trim(
                "Hardware.md:\n"
                + hw_text
                + "\n\nFlash Layout.md:\n"
                + flash_text
                + "\n\nLưu ý vận hành: /tmp nằm trên RAM tmpfs (~216MB) nên dùng cho file tạm/nén; tránh ghi log hoặc file tạm lớn vào /overlay NAND."
            ),
        }
    )

    # 3. Database schema (r3p.db bbolt)
    buckets, mig_lines = extract_db_schema()
    entries.append(
        {
            "id": "database-r3p-bbolt",
            "category": "storage_db",
            "title": "Cơ sở dữ liệu nhúng /etc/r3p/r3p.db (bbolt) & Cấu trúc Buckets",
            "path": "source/backend/settings_db.go",
            "tags": ["database", "bbolt", "r3p.db", "buckets", "settings", "collections", "system_meta", "audit_logs", "knowledge_base", "migration"],
            "summary": "Toàn bộ cấu hình, bộ nhớ AI, phiên chat, hàng đợi tải, chia sẻ SMB và tri thức mã nguồn lưu trong bbolt DB /etc/r3p/r3p.db.",
            "details": trim(
                "Buckets: "
                + ", ".join(buckets)
                + "\n\nCác key di trú & quản lý:\n- "
                + "\n- ".join(mig_lines)
                + "\n\nNgoài ra bucket knowledge_base lưu các mục tri thức mã nguồn R3P (đồng bộ theo content_hash để tránh ghi mòn NAND) và bucket system_meta lưu ai_blueprint, ai_blueprint_rev, kb_hash, schema_version."
            ),
        }
    )

    # 4. AI Agent tools & Telegram media handling
    entries.append(
        {
            "id": "ai-tools-and-telegram",
            "category": "architecture",
            "title": "Bộ công cụ AI Agent, Chỉ mục /mnt/sda1 & Gửi file/media qua Telegram",
            "path": "source/backend/ai_agent.go, source/backend/ai_storage_index.go, source/backend/telegram_media.go",
            "tags": ["ai", "agent", "telegram", "sendPhoto", "sendVideo", "sendDocument", "sendMediaGroup", "zip", "tar.gz", "split", "sda1", "kb_search", "storage"],
            "summary": "Agent dùng thẻ XML Go native để tra cứu kho tri thức (<kb_search>), duyệt/tìm kiếm /mnt/sda1 (<storage_list>, <storage_search>), gửi ảnh/video/album/file nén qua Telegram (<telegram_send>, <telegram_send_album>, <telegram_send_archive>, <telegram_split_send>).",
            "details": trim(
                "\n".join(
                    [
                        "- <kb_search query=\"...\" category=\"...\" />: Tra cứu kho tri thức mã nguồn R3P trong bbolt.",
                        "- <storage_list path=\"/mnt/sda1/...\" type=\"all|image|video|audio|archive|document\" sort=\"newest|oldest|largest|smallest|name|random\" limit=\"20\" recursive=\"false\" />: Liệt kê thư mục/file từ chỉ mục động /mnt/sda1.",
                        "- <storage_search query=\"...\" path=\"/mnt/sda1\" type=\"...\" sort=\"...\" limit=\"20\" />: Tìm kiếm file/thư mục không phân biệt hoa thường/dấu tiếng Việt.",
                        "- <telegram_send path=\"...\" mode=\"auto|photo|video|audio|document\" type=\"image|video|all\" random=\"N\" latest=\"N\" caption=\"...\" />: Gửi 1 file hoặc chọn ngẫu nhiên/mới nhất N file từ thư mục qua Telegram (streaming multipart, tự chọn sendPhoto/sendVideo/sendAudio/sendDocument/sendMediaGroup).",
                        "- <telegram_send_album path=\"...\" type=\"image|video\" random=\"N\" latest=\"N\" caption=\"...\" />: Gửi album nhiều ảnh/video qua sendMediaGroup (tối đa 10 mục/album).",
                        "- <telegram_send_archive path=\"...\" format=\"zip|tar.gz\" name=\"...\" caption=\"...\" />: Nén thư mục hoặc nhiều file bằng Go stdlib (không cần lệnh zip) và gửi qua Telegram nếu < 50MB.",
                        "- <telegram_split_send path=\"...\" part_mb=\"45\" />: Chỉ dùng khi người dùng YÊU CẦU RÕ chia nhỏ file > 50MB thành từng phần ~45MB (streaming io.SectionReader, không tốn bộ nhớ tạm).",
                        "- Giới hạn Telegram Bot API: ảnh sendPhoto tối đa 10MB (tự chuyển sendDocument nếu 10-50MB), file đơn tối đa 50MB. File > 50MB sẽ báo dung lượng + link tải R3P (/api/v1/explorer/raw?path=...).",
                        "- Phạm vi bảo mật: chỉ cho gửi file từ /mnt/sda1, /overlay/downloads, /tmp; chặn symlink thoát ra ngoài và chặn tuyệt đối file hệ thống/nhạy cảm.",
                    ]
                )
            ),
        }
    )

    # 5. REST API Routes grouped by domain
    routes = extract_api_routes()
    groups: dict[str, list[str]] = {
        "system_auth_ota": [],
        "network_wifi_firewall_adblock": [],
        "ai_explorer_nas_usb": [],
        "downloader_telegram_gdrive": [],
        "services_apps_iot_sites_config": [],
    }
    for route, methods, handler in routes:
        line = f"{methods} {route} -> {handler}"
        if any(k in route for k in ("/health", "/auth", "/system", "/memory", "/ui/", "/monitor")):
            groups["system_auth_ota"].append(line)
        elif any(k in route for k in ("/network", "/wireless", "/firewall", "/adblock", "/access")):
            groups["network_wifi_firewall_adblock"].append(line)
        elif any(k in route for k in ("/ai/", "/explorer", "/files", "/usb", "/nas", "/shares", "/smb", "/ftp")):
            groups["ai_explorer_nas_usb"].append(line)
        elif any(k in route for k in ("/download", "/telegram", "/gdrive", "/aria2")):
            groups["downloader_telegram_gdrive"].append(line)
        else:
            groups["services_apps_iot_sites_config"].append(line)

    group_titles = {
        "system_auth_ota": "REST API: Hệ thống, Xác thực, OTA Firmware, Backup & SSE",
        "network_wifi_firewall_adblock": "REST API: Mạng, Wi-Fi, Tường lửa, AdBlock & Access/DDNS",
        "ai_explorer_nas_usb": "REST API: AI Agent, File Explorer, USB 3.0 & NAS/SMB",
        "downloader_telegram_gdrive": "REST API: Downloader, Telegram Bot & Google Drive Sync",
        "services_apps_iot_sites_config": "REST API: Dịch vụ, Gói APK, IoT, Plugins, Web Sites, Cron & UCI",
    }
    for gkey, glines in groups.items():
        if not glines:
            continue
        entries.append(
            {
                "id": f"api-routes-{gkey}",
                "category": "api_routes",
                "title": group_titles[gkey],
                "path": "source/backend/main.go",
                "tags": ["api", "rest", "endpoint", "http", gkey] + [x.split("_")[0] for x in gkey.split("_")],
                "summary": f"Danh sách {len(glines)} endpoint REST API nhóm {gkey} đăng ký trong source/backend/main.go.",
                "details": trim("\n".join(glines), 2400),
            }
        )

    # 6. Backend Go modules (auto-extracted from source/backend/*.go, excluding tests)
    for go_file in sorted(BACKEND_DIR.glob("*.go")):
        if go_file.name.endswith("_test.go"):
            continue
        meta = extract_go_metadata(go_file)
        desc = BACKEND_DESCRIPTIONS.get(
            go_file.name,
            f"Module Go {go_file.name} trong backend r3p-api ({meta['lines']} dòng).",
        )
        detail_parts = [f"File: source/backend/{go_file.name} ({meta['lines']} dòng)"]
        if meta["structs"]:
            detail_parts.append("Structs: " + ", ".join(meta["structs"]))
        if meta["handlers"]:
            detail_parts.append("HTTP Handlers: " + ", ".join(meta["handlers"]))
        if meta["funcs"]:
            detail_parts.append("Key Functions: " + ", ".join(meta["funcs"]))
        if meta["path_consts"]:
            detail_parts.append("Paths/Consts: " + "; ".join(meta["path_consts"]))
        stem = go_file.stem
        entries.append(
            {
                "id": f"backend-{stem}",
                "category": "backend_module",
                "title": f"Backend Module: {go_file.name}",
                "path": f"source/backend/{go_file.name}",
                "tags": ["backend", "go", stem, go_file.name] + [t for t in stem.split("_") if len(t) > 1],
                "summary": desc,
                "details": trim("\n".join(detail_parts), 1600),
            }
        )

    # 7. Frontend SPA architecture
    views, fe_routes, stores = extract_frontend_routes_and_views()
    entries.append(
        {
            "id": "frontend-spa-structure",
            "category": "frontend",
            "title": "Cấu trúc Frontend SPA (Vue 3.5 + Pinia + Tailwind v4)",
            "path": "frontend/src/",
            "tags": ["frontend", "vue", "typescript", "pinia", "router", "views", "ui", "themes", "glassmorphism"],
            "summary": f"Frontend Vue 3 SPA gồm {len(views)} màn hình (views), {len(stores)} Pinia stores ({', '.join(stores)}), hỗ trợ đa giao diện/chủ đề (Basic Classic/Mushroom/Neon, Glassmorphism preview).",
            "details": trim(
                "Views (frontend/src/views/):\n- "
                + ", ".join(views)
                + "\n\nRoutes (frontend/src/router/index.ts):\n- "
                + "\n- ".join(fe_routes[:30])
                + "\n\nStores: "
                + ", ".join(stores)
                + "\nAPI Client: frontend/src/services/api.ts (apiRequest/apiFetchRaw), SSE: composables/useSSE.ts."
            ),
        }
    )

    # 8. OpenWrt overlay init scripts & UCI defaults
    overlay_items: list[str] = []
    if OVERLAY_ETC.exists():
        for p in sorted(OVERLAY_ETC.rglob("*")):
            if p.is_file():
                rel = p.relative_to(ROOT).as_posix()
                overlay_items.append(f"{rel} ({p.stat().st_size} bytes)")
    entries.append(
        {
            "id": "openwrt-overlay-services",
            "category": "scripts_deploy",
            "title": "Dịch vụ init.d & Cấu hình Overlay OpenWrt",
            "path": "build/files/etc/",
            "tags": ["openwrt", "overlay", "init.d", "procd", "uci-defaults", "samba", "ksmbd", "uhttpd", "r3p-api", "service"],
            "summary": "Các file cấu hình mặc định trong image OpenWrt: /etc/init.d/r3p-api, /etc/init.d/r3p-aria2, 99-r3p-setup, 98-r3p-aria2, cấu hình ksmbd/samba4/uhttpd.",
            "details": trim(
                "Overlay files:\n- "
                + "\n- ".join(overlay_items)
                + "\n\nQuản lý dịch vụ trên router: /etc/init.d/r3p-api restart|status, /etc/init.d/dnsmasq reload, /etc/init.d/firewall reload, wifi reload."
            ),
        }
    )

    # 9. Build, Deploy & Signing scripts
    script_items: list[str] = []
    for folder in (ROOT / "scripts", ROOT / "deployment" / "scripts"):
        if folder.exists():
            for p in sorted(folder.rglob("*")):
                if p.is_file() and "__pycache__" not in p.parts:
                    rel = p.relative_to(ROOT).as_posix()
                    script_items.append(f"{rel} ({p.stat().st_size} bytes)")
    entries.append(
        {
            "id": "build-deploy-scripts",
            "category": "scripts_deploy",
            "title": "Scripts Build, Cross-Compile, Ký OTA & Triển khai (Deploy)",
            "path": "scripts/, deployment/scripts/",
            "tags": ["scripts", "build", "deploy", "flash", "release", "signing", "ed25519", "bundle", "firmware"],
            "summary": "Bộ script dựng firmware OpenWrt ImageBuilder, đóng gói r3p-update-bundle.tar.gz, triển khai SSH lên router, ký Ed25519 và upload GitHub release.",
            "details": trim(
                "Danh sách scripts:\n- "
                + "\n- ".join(script_items)
                + "\n\nLệnh cross-compile backend trên Windows/Linux: GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o ../../build/artifacts/r3p-api ."
            ),
        }
    )

    # 10. Curated docs summaries
    doc_specs = [
        ("docs-security-model", "security", "Mô hình bảo mật R3P (Auth, Path Guard, Backup Encryption, OTA)", DOCS_DIR / "architecture" / "SECURITY_MODEL.md", ["security", "auth", "cors", "csp", "backup", "r3pbak", "ota", "ed25519", "ssrf"]),
        ("docs-data-model", "storage_db", "Đặc tả Data Model & Định dạng Backup R3PBAK", DOCS_DIR / "architecture" / "DATA_MODEL.md", ["data", "model", "r3pbak", "backup", "telemetry", "ddns", "plugins", "websites"]),
        ("docs-release-signing", "security", "Quy trình ký số OTA Ed25519 & Xác minh bản phát hành", DOCS_DIR / "RELEASE_SIGNING.md", ["release", "signing", "ed25519", "ota", "verify", "signature"]),
        ("docs-ui-interfaces", "frontend", "Tài liệu giao diện UI & Chủ đề (Basic, Glassmorphism, Big Sur, Liquid Glass)", DOCS_DIR / "UI_INTERFACES.md", ["ui", "theme", "glassmorphism", "classic", "mushroom", "neon"]),
        ("docs-bug-register", "docs", "Sổ theo dõi lỗi & lịch sử khắc phục (BUG_REGISTER)", ROOT / "BUG_REGISTER.md", ["bug", "fix", "audit", "hardening", "v1.1.37", "v1.1.38"]),
    ]
    for eid, cat, title, fpath, tags in doc_specs:
        if fpath.exists():
            excerpt = extract_markdown_headings_and_excerpt(fpath, 1400)
            entries.append(
                {
                    "id": eid,
                    "category": cat,
                    "title": title,
                    "path": fpath.relative_to(ROOT).as_posix(),
                    "tags": tags,
                    "summary": f"Tóm tắt tài liệu {fpath.relative_to(ROOT).as_posix()}.",
                    "details": excerpt,
                }
            )

    return entries


def main() -> None:
    entries = build_entries()
    canonical = json.dumps(entries, ensure_ascii=False, sort_keys=True).encode("utf-8")
    content_hash = hashlib.sha256(canonical).hexdigest()[:16]

    release_ver = "v1.1.38"
    if (ROOT / "release.json").exists():
        try:
            release_ver = json.loads(read_text(ROOT / "release.json")).get("version", release_ver)
        except Exception:
            pass

    bundle = {
        "schema_version": 1,
        "project_version": release_ver,
        "content_hash": content_hash,
        "entry_count": len(entries),
        "entries": entries,
    }

    encoded = json.dumps(bundle, ensure_ascii=False, indent=2) + "\n"
    OUTPUT_PATH.write_text(encoded, encoding="utf-8")
    print(f"[OK] Generated {OUTPUT_PATH} ({len(entries)} entries, {len(encoded.encode('utf-8')):,} bytes, hash={content_hash})")


if __name__ == "__main__":
    main()
