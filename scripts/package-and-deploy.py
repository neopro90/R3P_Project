#!/usr/bin/env python3
"""
Packages R3P OS Update Bundle (r3p-update-bundle.tar.gz) containing:
  - usr/bin/r3p-api (MIPSLE binary)
  - www/* (Vue 3 Production SPA)
  - etc/r3p/version.json (Release metadata)
And optionally deploys & verifies it on a live R3P router (default 192.168.1.7,
override with R3P_HOST or --host).
"""
import getpass
import gzip
import hashlib
import io
import json
import os
import sys
import tarfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BINARY_PATH = ROOT / "build" / "artifacts" / "r3p-api"
DIST_DIR = ROOT / "frontend" / "dist"
RELEASE_JSON = ROOT / "release.json"
BUNDLE_PATH = ROOT / "build" / "artifacts" / "r3p-update-bundle.tar.gz"


def build_bundle() -> Path:
    if not BINARY_PATH.exists():
        raise FileNotFoundError(f"Missing binary: {BINARY_PATH}")
    if not DIST_DIR.exists():
        raise FileNotFoundError(f"Missing frontend dist: {DIST_DIR}")

    BUNDLE_PATH.parent.mkdir(parents=True, exist_ok=True)
    now = int(time.time())

    with tarfile.open(BUNDLE_PATH, "w:gz") as tar:
        # 1. Add usr/bin/r3p-api with 0755 permissions
        api_bytes = BINARY_PATH.read_bytes()
        bin_sha = hashlib.sha256(api_bytes).hexdigest()
        BINARY_PATH.with_name(BINARY_PATH.name + ".sha256").write_text(f"{bin_sha}  r3p-api\n", encoding="utf-8")
        ti = tarfile.TarInfo(name="usr/bin/r3p-api")
        ti.size = len(api_bytes)
        ti.mode = 0o755
        ti.mtime = now
        tar.addfile(ti, io.BytesIO(api_bytes))

        # 2. Add etc/r3p/version.json
        if RELEASE_JSON.exists():
            ver_bytes = RELEASE_JSON.read_bytes().lstrip(b"\xef\xbb\xbf")
            ti_ver = tarfile.TarInfo(name="etc/r3p/version.json")
            ti_ver.size = len(ver_bytes)
            ti_ver.mode = 0o644
            ti_ver.mtime = now
            tar.addfile(ti_ver, io.BytesIO(ver_bytes))

        # 3. Add www/* from frontend/dist
        for fpath in sorted(DIST_DIR.rglob("*")):
            if fpath.is_file():
                rel = fpath.relative_to(DIST_DIR).as_posix()
                data = fpath.read_bytes()
                ti_web = tarfile.TarInfo(name=f"www/{rel}")
                ti_web.size = len(data)
                ti_web.mode = 0o644
                ti_web.mtime = now
                tar.addfile(ti_web, io.BytesIO(data))
                if rel.startswith("assets/") and rel.endswith((".js", ".css", ".svg")) and len(data) > 1024:
                    gz_data = gzip.compress(data, compresslevel=9)
                    if len(gz_data) < len(data):
                        ti_gz = tarfile.TarInfo(name=f"www/{rel}.gz")
                        ti_gz.size = len(gz_data)
                        ti_gz.mode = 0o644
                        ti_gz.mtime = now
                        tar.addfile(ti_gz, io.BytesIO(gz_data))

    bundle_sha = hashlib.sha256(BUNDLE_PATH.read_bytes()).hexdigest()
    BUNDLE_PATH.with_name(BUNDLE_PATH.name + ".sha256").write_text(
        f"{bundle_sha}  r3p-update-bundle.tar.gz\n", encoding="utf-8"
    )
    print(f"[OK] Built {BUNDLE_PATH} ({BUNDLE_PATH.stat().st_size:,} bytes, sha256={bundle_sha[:12]}...)")
    return BUNDLE_PATH


def deploy_to_router(host=None, user=None, password=None):
    import paramiko

    host = host or os.environ.get("R3P_HOST", "192.168.1.7")
    user = user or os.environ.get("R3P_SSH_USER", "root")
    # Never accept the password on the command line or print it. Prefer
    # R3P_SSH_PASS/non-interactive use in automation; fall back to a prompt.
    if password is None:
        password = os.environ.get("R3P_SSH_PASS")
    if not password:
        password = getpass.getpass(f"SSH password for {user}@{host}: ")

    target_hosts = [host]
    if "--host" in sys.argv:
        idx = sys.argv.index("--host")
        if idx + 1 < len(sys.argv):
            target_hosts = [sys.argv[idx + 1]]

    ssh = None
    active_host = None
    for h in target_hosts:
        print(f"[*] Trying connection to {user}@{h} ...")
        try:
            client = paramiko.SSHClient()
            client.load_system_host_keys()
            # The router's SSH host keys change after a reflash, so accept an
            # unknown key on first use. Users who need strict pinning should
            # pre-populate known_hosts (and can switch this to RejectPolicy).
            client.set_missing_host_key_policy(paramiko.AutoAddPolicy())
            client.connect(h, username=user, password=password, timeout=4)
            ssh = client
            active_host = h
            print(f"[+] Connected successfully to {user}@{active_host}")
            break
        except Exception as e:
            print(f"[-] Could not reach {h}: {e}")

    if not ssh or not active_host:
        raise ConnectionError(f"Failed to connect to any target router host: {target_hosts}")

    bundle_bytes = BUNDLE_PATH.read_bytes()
    expected_sha = hashlib.sha256(bundle_bytes).hexdigest()
    print(f"[*] Streaming {len(bundle_bytes):,} bytes to /tmp/r3p-update-bundle.tar.gz ...")
    stdin, stdout, stderr = ssh.exec_command("cat > /tmp/r3p-update-bundle.tar.gz")
    stdin.write(bundle_bytes)
    stdin.channel.shutdown_write()
    stdout.read()

    remote_script = f"""
set -eu
BUNDLE=/tmp/r3p-update-bundle.tar.gz
echo '{expected_sha}  /tmp/r3p-update-bundle.tar.gz' | sha256sum -c -

rollback() {{
    /etc/init.d/r3p-api stop 2>/dev/null || true
    if [ -f /usr/bin/r3p-api.bak ]; then
        mv /usr/bin/r3p-api.bak /usr/bin/r3p-api
        chmod 755 /usr/bin/r3p-api
    fi
    if [ -d /www.bak ]; then
        rm -rf /www
        mv /www.bak /www
    fi
    if [ -f /etc/r3p/version.json.bak ]; then
        mv /etc/r3p/version.json.bak /etc/r3p/version.json
    fi
    rm -f "$BUNDLE"
    /etc/init.d/r3p-api start 2>/dev/null || true
}}

mkdir -p /etc/r3p /www
rm -rf /www.bak
if [ -d /www ]; then cp -a /www /www.bak; fi
if [ -f /etc/r3p/version.json ]; then cp /etc/r3p/version.json /etc/r3p/version.json.bak; fi
rm -f /usr/bin/r3p-api.bak
if [ -f /usr/bin/r3p-api ]; then cp /usr/bin/r3p-api /usr/bin/r3p-api.bak; fi

/etc/init.d/r3p-api stop 2>/dev/null || true
killall -9 r3p-api 2>/dev/null || true
rm -rf /www/assets
if ! tar -xzf "$BUNDLE" -C /; then
    echo 'EXTRACT_FAILED_ROLLING_BACK'
    rollback
    exit 1
fi
rm -f "$BUNDLE"
chmod 755 /usr/bin/r3p-api
sync
/etc/init.d/r3p-api start

HEALTH_OK_FLAG=0
for _i in 1 2 3 4 5 6 7 8 9 10; do
    sleep 1
    if (command -v curl >/dev/null && curl -kfsS https://127.0.0.1:8443/api/v1/health >/dev/null 2>&1) || wget -qO- --no-check-certificate https://127.0.0.1:8443/api/v1/health >/dev/null 2>&1; then
        HEALTH_OK_FLAG=1
        break
    fi
done

if [ "$HEALTH_OK_FLAG" = "1" ]; then
    rm -rf /www.bak
    rm -f /usr/bin/r3p-api.bak /etc/r3p/version.json.bak
    echo HEALTH_OK
else
    echo 'HEALTH_FAILED_ROLLING_BACK'
    rollback
    exit 1
fi
netstat -tlpn 2>/dev/null | grep r3p-api || true
"""
    script_in, script_out, script_err = ssh.exec_command("sh -s")
    script_in.write(remote_script.encode("utf-8"))
    script_in.channel.shutdown_write()
    rc = script_out.channel.recv_exit_status()
    out_text = script_out.read().decode("utf-8", errors="ignore").strip()
    err_text = script_err.read().decode("utf-8", errors="ignore").strip()
    ssh.close()
    if out_text:
        print(out_text)
    if err_text:
        print("STDERR:", err_text)
    if rc != 0:
        raise RuntimeError(
            f"Remote deployment failed (rc={rc}); rollback was attempted on the router. Review the output above."
        )
    print(f"[OK] Deployment to {active_host} completed!")


if __name__ == "__main__":
    # --deploy-only streams the already-built, already-signed release bundle
    # without rewriting it (and therefore without invalidating its .sig).
    if "--deploy-only" in sys.argv:
        if not BUNDLE_PATH.exists():
            raise FileNotFoundError(f"Missing prebuilt bundle: {BUNDLE_PATH}")
    else:
        build_bundle()
    if "--deploy" in sys.argv:
        deploy_to_router()
