#!/usr/bin/env python3
"""
R3P Home Server OS — Multi-Day Soak Test & Stability Watchdog

Tracks live health on an OpenWrt R3P router (default 192.168.1.7) without
wearing NAND or waking a sleeping USB disk:
  - r3p-api PID (crash/restart detection), VmRSS, VmSize, Threads, Open FDs
  - System MemAvailable / MemTotal, load averages, /overlay & /tmp usage
  - HTTPS /api/v1/health latency & HTTP status
  - Telegram bot polling / error delta from logread
  - USB disk standby/temperature state via /api/v1/system/temperatures (passive)

Usage examples:
  # Quick 1-minute baseline (4 samples, 15s apart)
  python scripts/soak_monitor.py --samples 4 --interval 15

  # Multi-day 72-hour soak test (sample every 5 minutes)
  python scripts/soak_monitor.py --duration-hours 72 --interval 300

Credentials:
  Provide R3P_SSH_PASS env var or --cred-file (default auto-detects
  backup/device-post-v1.1.37/credentials.txt if present). Secrets are never
  logged or written to reports.
"""
import argparse
import csv
import datetime as dt
import http.cookiejar
import json
import os
import pathlib
import re
import ssl
import sys
import time
import urllib.request

import paramiko

ROOT = pathlib.Path(__file__).resolve().parent.parent
DEFAULT_CRED = ROOT / "backup" / "device-post-v1.1.37" / "credentials.txt"


def load_password(cred_file: pathlib.Path | None) -> str:
    env_pw = os.environ.get("R3P_SSH_PASS")
    if env_pw:
        return env_pw
    if cred_file and cred_file.exists():
        for line in cred_file.read_text(encoding="utf-8", errors="replace").splitlines():
            m = re.match(r"(?i)^\s*password\s*[:=]\s*(.+)$", line.strip())
            if m:
                return m.group(1).strip().strip("\"'")
    raise RuntimeError("SSH/Web password not found: set R3P_SSH_PASS or pass --cred-file")


class LiveProber:
    def __init__(self, host: str, user: str, password: str, port: int = 8443):
        self.host = host
        self.user = user
        self.password = password
        self.port = port
        self.ctx = ssl._create_unverified_context()
        self.cj = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPSHandler(context=self.ctx),
            urllib.request.HTTPCookieProcessor(self.cj),
        )
        self.authed = False

    def _api(self, method: str, path: str, body=None, timeout: int = 12):
        data = json.dumps(body).encode("utf-8") if body is not None else None
        headers = {"Content-Type": "application/json"} if data is not None else {}
        req = urllib.request.Request(
            f"https://{self.host}:{self.port}{path}",
            data=data,
            headers=headers,
            method=method,
        )
        t0 = time.perf_counter()
        with self.opener.open(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            ms = round((time.perf_counter() - t0) * 1000.0, 1)
            return resp.status, ms, json.loads(raw)

    def ensure_auth(self):
        if self.authed:
            return
        st, _, data = self._api("POST", "/api/v1/auth/session", {"username": self.user, "password": self.password})
        if st == 200 and data.get("ok"):
            self.authed = True

    def ssh_snapshot(self) -> dict:
        cmd = r"""
PID=$(pidof r3p-api | awk '{print $1}')
echo "PID=${PID:-0}"
if [ -n "$PID" ] && [ -r "/proc/$PID/status" ]; then
  awk '/^(VmRSS|VmSize|Threads):/{gsub(/kB/,""); print $1 $2}' "/proc/$PID/status"
  FD_COUNT=$(ls "/proc/$PID/fd" 2>/dev/null | wc -l)
  echo "FDS=${FD_COUNT:-0}"
else
  echo "VmRSS:0"
  echo "VmSize:0"
  echo "Threads:0"
  echo "FDS=0"
fi
awk '/^(MemTotal|MemAvailable):/{print $1 $2}' /proc/meminfo
LOAD=$(cut -d' ' -f1-2 /proc/loadavg)
echo "LOAD=$LOAD"
OVL=$(df -k /overlay 2>/dev/null | awk 'NR==2{print $3 "/" $2}')
TMP=$(df -k /tmp 2>/dev/null | awk 'NR==2{print $3 "/" $2}')
echo "OVERLAY=${OVL:-0/0}"
echo "TMPFS=${TMP:-0/0}"
TG_ERR=$(logread 2>/dev/null | grep -iE 'telegram.*(error|fail|timeout|eof|disconnect)' | wc -l)
echo "TG_LOG_ERRORS=${TG_ERR:-0}"
"""
        ssh = paramiko.SSHClient()
        ssh.set_missing_host_key_policy(paramiko.AutoAddPolicy())
        ssh.connect(self.host, username=self.user, password=self.password, timeout=8)
        try:
            _, stdout, _ = ssh.exec_command(cmd, timeout=15)
            out = stdout.read().decode("utf-8", errors="replace")
        finally:
            ssh.close()

        parsed = {}
        for line in out.splitlines():
            line = line.strip()
            if not line:
                continue
            if "=" in line:
                k, v = line.split("=", 1)
                parsed[k.strip()] = v.strip()
            elif ":" in line:
                k, v = line.split(":", 1)
                parsed[k.strip()] = v.strip()
        return parsed

    def sample(self) -> dict:
        ts = dt.datetime.now(dt.timezone.utc).astimezone().isoformat(timespec="seconds")
        row: dict = {
            "timestamp": ts,
            "health_ok": False,
            "health_ms": -1.0,
            "version": "",
            "pid": 0,
            "rss_kb": 0,
            "vmsize_kb": 0,
            "threads": 0,
            "fds": 0,
            "mem_avail_kb": 0,
            "mem_total_kb": 0,
            "load_1m": 0.0,
            "overlay_used_kb": 0,
            "tmp_used_kb": 0,
            "tg_log_errors": 0,
            "usb_disk_state": "unknown",
            "usb_disk_temp_c": 0.0,
            "soc_temp_c": 0.0,
            "error": "",
        }
        try:
            st, ms, hdata = self._api("GET", "/api/v1/health")
            row["health_ok"] = st == 200 and bool(hdata.get("ok"))
            row["health_ms"] = ms
            row["version"] = str(hdata.get("data", {}).get("version", ""))
        except Exception as e:
            row["error"] = f"health:{e}"

        try:
            self.ensure_auth()
            st, _, tdata = self._api("GET", "/api/v1/system/temperatures")
            if st == 200 and tdata.get("ok"):
                for item in tdata.get("data", {}).get("temperatures", []):
                    zone = item.get("zone")
                    if zone == "usb_disk":
                        row["usb_disk_state"] = str(item.get("disk_state") or item.get("status") or "active")
                        row["usb_disk_temp_c"] = float(item.get("temp_celsius") or 0)
                    elif zone == "soc":
                        row["soc_temp_c"] = float(item.get("temp_celsius") or 0)
        except Exception as e:
            self.authed = False
            row["error"] = (row["error"] + "; " if row["error"] else "") + f"temp:{e}"

        try:
            snap = self.ssh_snapshot()
            row["pid"] = int(snap.get("PID", "0") or 0)
            row["rss_kb"] = int(snap.get("VmRSS", "0") or 0)
            row["vmsize_kb"] = int(snap.get("VmSize", "0") or 0)
            row["threads"] = int(snap.get("Threads", "0") or 0)
            row["fds"] = int(snap.get("FDS", "0") or 0)
            row["mem_avail_kb"] = int(snap.get("MemAvailable", "0") or 0)
            row["mem_total_kb"] = int(snap.get("MemTotal", "0") or 0)
            loads = (snap.get("LOAD", "0 0") or "0 0").split()
            row["load_1m"] = float(loads[0]) if loads else 0.0
            row["overlay_used_kb"] = int((snap.get("OVERLAY", "0/0").split("/")[0]) or 0)
            row["tmp_used_kb"] = int((snap.get("TMPFS", "0/0").split("/")[0]) or 0)
            row["tg_log_errors"] = int(snap.get("TG_LOG_ERRORS", "0") or 0)
        except Exception as e:
            row["error"] = (row["error"] + "; " if row["error"] else "") + f"ssh:{e}"

        return row


def summarize(rows: list[dict]) -> dict:
    if not rows:
        return {"verdict": "FAIL", "reason": "no samples collected"}
    pids = [r["pid"] for r in rows if r["pid"] > 0]
    restarts = sum(1 for a, b in zip(pids, pids[1:]) if a != b)
    health_ok = sum(1 for r in rows if r["health_ok"])
    rss_vals = [r["rss_kb"] for r in rows if r["rss_kb"] > 0]
    fd_vals = [r["fds"] for r in rows if r["fds"] > 0]
    rss_delta_kb = (rss_vals[-1] - rss_vals[0]) if len(rss_vals) >= 2 else 0
    fd_delta = (fd_vals[-1] - fd_vals[0]) if len(fd_vals) >= 2 else 0
    tg_err_delta = max(0, rows[-1]["tg_log_errors"] - rows[0]["tg_log_errors"])
    usb_states = sorted({r["usb_disk_state"] for r in rows})

    verdict = "PASS"
    notes = []
    if health_ok < len(rows):
        verdict = "FAIL"
        notes.append(f"health failures ({len(rows) - health_ok}/{len(rows)})")
    if restarts > 0:
        verdict = "FAIL"
        notes.append(f"r3p-api restarted {restarts} time(s)")
    if rss_delta_kb > 20 * 1024:
        verdict = "WARN" if verdict == "PASS" else verdict
        notes.append(f"RSS grew by {rss_delta_kb / 1024:.1f} MB (investigate memory leak)")
    if fd_delta > 25:
        verdict = "WARN" if verdict == "PASS" else verdict
        notes.append(f"open FDs grew by +{fd_delta} (investigate FD leak)")
    if tg_err_delta > 10:
        verdict = "WARN" if verdict == "PASS" else verdict
        notes.append(f"Telegram polling log errors +{tg_err_delta}")

    return {
        "verdict": verdict,
        "samples": len(rows),
        "health_ok": f"{health_ok}/{len(rows)}",
        "restarts": restarts,
        "rss_start_mb": round(rss_vals[0] / 1024, 2) if rss_vals else 0,
        "rss_end_mb": round(rss_vals[-1] / 1024, 2) if rss_vals else 0,
        "rss_delta_kb": rss_delta_kb,
        "fds_start": fd_vals[0] if fd_vals else 0,
        "fds_end": fd_vals[-1] if fd_vals else 0,
        "fds_delta": fd_delta,
        "tg_err_delta": tg_err_delta,
        "usb_states_seen": usb_states,
        "notes": notes,
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="R3P live multi-day soak monitor")
    parser.add_argument("--host", default=os.environ.get("R3P_HOST", "192.168.1.7"))
    parser.add_argument("--user", default=os.environ.get("R3P_SSH_USER", "root"))
    parser.add_argument("--port", type=int, default=8443)
    parser.add_argument("--interval", type=int, default=300, help="Seconds between samples (default 300)")
    parser.add_argument("--samples", type=int, default=0, help="Exact number of samples (overrides --duration-hours)")
    parser.add_argument("--duration-hours", type=float, default=24.0, help="Duration in hours (default 24)")
    parser.add_argument("--cred-file", type=pathlib.Path, default=DEFAULT_CRED)
    parser.add_argument("--out-dir", type=pathlib.Path, default=ROOT / "reports" / "soak")
    args = parser.parse_args()

    password = load_password(args.cred_file)
    total_samples = args.samples if args.samples > 0 else max(2, int((args.duration_hours * 3600) // max(1, args.interval)) + 1)

    args.out_dir.mkdir(parents=True, exist_ok=True)
    stamp = dt.datetime.now().strftime("%Y%m%d-%H%M%S")
    jsonl_path = args.out_dir / f"soak-{stamp}.jsonl"
    csv_path = args.out_dir / f"soak-{stamp}.csv"

    prober = LiveProber(args.host, args.user, password, args.port)
    rows: list[dict] = []
    fieldnames = [
        "timestamp", "health_ok", "health_ms", "version", "pid",
        "rss_kb", "vmsize_kb", "threads", "fds", "mem_avail_kb", "mem_total_kb",
        "load_1m", "overlay_used_kb", "tmp_used_kb", "tg_log_errors",
        "usb_disk_state", "usb_disk_temp_c", "soc_temp_c", "error",
    ]

    print(f"[SOAK] Monitoring {args.host}:{args.port} — {total_samples} samples every {args.interval}s")
    print(f"[SOAK] Output: {jsonl_path}")

    with open(jsonl_path, "w", encoding="utf-8") as jf, open(csv_path, "w", encoding="utf-8", newline="") as cf:
        writer = csv.DictWriter(cf, fieldnames=fieldnames)
        writer.writeheader()
        try:
            for idx in range(total_samples):
                row = prober.sample()
                rows.append(row)
                jf.write(json.dumps(row, ensure_ascii=False) + "\n")
                jf.flush()
                writer.writerow(row)
                cf.flush()
                print(
                    f"[{idx + 1}/{total_samples}] {row['timestamp']} "
                    f"ok={row['health_ok']} ({row['health_ms']}ms) pid={row['pid']} "
                    f"RSS={row['rss_kb']/1024:.1f}MB FDs={row['fds']} "
                    f"Avail={row['mem_avail_kb']/1024:.0f}MB load={row['load_1m']:.2f} "
                    f"USB={row['usb_disk_state']}({row['usb_disk_temp_c']:.0f}C) tgErr={row['tg_log_errors']}"
                    + (f" ERR={row['error']}" if row["error"] else ""),
                    flush=True,
                )
                if idx + 1 < total_samples:
                    time.sleep(args.interval)
        except KeyboardInterrupt:
            print("\n[SOAK] Interrupted early by user; summarizing collected samples...")

    summary = summarize(rows)
    summary_path = args.out_dir / f"soak-{stamp}-summary.json"
    summary_path.write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print("\n[SOAK SUMMARY]")
    print(json.dumps(summary, indent=2, ensure_ascii=False))
    return 0 if summary["verdict"] != "FAIL" else 1


if __name__ == "__main__":
    sys.exit(main())
