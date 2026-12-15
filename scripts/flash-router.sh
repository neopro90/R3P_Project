#!/bin/bash
# ============================================================
# R3P — Safe Flash Procedure Script
# Run from WSL or Linux, NOT from Windows PowerShell
# Prerequisites:
#   - Router accessible at $ROUTER_IP (default 192.168.1.1) via SSH
#   - A non-baseline sysupgrade image under build/output/ (or pass an image
#     path as the first argument)
# ============================================================

set -euo pipefail

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; BLUE='\033[0;34m'; NC='\033[0m'
log_info()  { echo -e "${GREEN}[INFO]${NC} $*"; }
log_warn()  { echo -e "${YELLOW}[WARN]${NC} $*"; }
log_error() { echo -e "${RED}[ERROR]${NC} $*"; }

ROUTER_IP="${ROUTER_IP:-192.168.1.1}"
ROUTER_USER="${ROUTER_USER:-root}"
PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUTPUT_DIR="${R3P_OUTPUT_DIR:-$PROJECT_ROOT/build/output}"
IMAGE_ARG="${1:-${R3P_FW_IMAGE:-}}"

echo ""
echo "╔═══════════════════════════════════════════╗"
echo "║     R3P — Safe Flash Procedure v1.1.37   ║"
echo "╚═══════════════════════════════════════════╝"
echo ""
log_warn "THIS WILL FLASH YOUR ROUTER. PROCEED WITH CARE."
echo ""

# ---- Find firmware image ----
if [ -n "$IMAGE_ARG" ]; then
    SYSUPGRADE="$IMAGE_ARG"
else
    # Newest non-baseline sysupgrade image by modification time. Baseline
    # images lack the custom overlay and must not be selected implicitly.
    SYSUPGRADE=$(find "$OUTPUT_DIR" -type f -name '*sysupgrade*.bin' \
        ! -path '*/baseline-*/*' -printf '%T@ %p\n' 2>/dev/null \
        | sort -nr | head -n 1 | cut -d' ' -f2- || true)
fi
if [ -z "$SYSUPGRADE" ] || [ ! -f "$SYSUPGRADE" ]; then
    log_error "No non-baseline sysupgrade .bin found in $OUTPUT_DIR"
    log_error "Build a custom image first (scripts/build-custom.sh) or pass the image path as the first argument."
    exit 1
fi
SYSUPGRADE="$(cd "$(dirname "$SYSUPGRADE")" && pwd)/$(basename "$SYSUPGRADE")"
IMAGE_DIR="$(dirname "$SYSUPGRADE")"
IMAGE_NAME="$(basename "$SYSUPGRADE")"

# ---- Verify artifact checksum ----
if [ -f "$IMAGE_DIR/sha256sums" ]; then
    log_info "Verifying checksum against $IMAGE_DIR/sha256sums ..."
    if ! (cd "$IMAGE_DIR" && sha256sum --check --ignore-missing sha256sums); then
        log_error "SHA-256 verification failed for $IMAGE_NAME"
        exit 1
    fi
else
    log_warn "No sha256sums file beside $IMAGE_NAME"
    if [ "${ALLOW_UNVERIFIED_IMAGE:-0}" != "1" ]; then
        log_error "Refusing to flash an unverified image. Set ALLOW_UNVERIFIED_IMAGE=1 only after manual verification."
        exit 1
    fi
fi
if [ -e "$SYSUPGRADE.sig" ]; then
    log_warn "A detached signature exists beside the image ($IMAGE_NAME.sig), but this local flash script does not verify it. For signed OTA, use the router updater."
fi

log_info "Firmware: $SYSUPGRADE"
log_info "Size: $(stat -c%s "$SYSUPGRADE") bytes ($(du -sh "$SYSUPGRADE" | awk '{print $1}'))"
echo ""

# ---- Pre-flash checks ----
log_info "=== Pre-flash checks ==="

# 1. Ping router
if ping -c 2 "$ROUTER_IP" &>/dev/null; then
    log_info "Router $ROUTER_IP reachable ✅"
else
    log_error "Router $ROUTER_IP NOT reachable"
    exit 1
fi

# 2. SSH check
if ssh -o ConnectTimeout=5 -o BatchMode=yes "$ROUTER_USER@$ROUTER_IP" 'echo SSH_OK' 2>/dev/null | grep -q SSH_OK; then
    log_info "SSH to router OK ✅"
else
    log_error "SSH to router FAILED. Set up SSH key or use ssh-copy-id."
    exit 1
fi

# 3. Check NAND chip on router
log_info "Checking NAND chip on router..."
NAND_INFO=$(ssh "$ROUTER_USER@$ROUTER_IP" 'dmesg | grep -i "Manufacturer ID" | head -1' 2>/dev/null || "")
if echo "$NAND_INFO" | grep -q "0xc8"; then
    log_info "NAND: ESMT (0xc8) — SAFE ✅"
elif echo "$NAND_INFO" | grep -q "0x2c"; then
    log_warn "NAND: Micron (0x2c) — CAUTION: known bad block issues"
    echo -n "Continue anyway? (yes/no): "
    read CONFIRM
    [ "$CONFIRM" = "yes" ] || exit 1
else
    log_warn "NAND chip not identified: $NAND_INFO"
    echo -n "Continue anyway? (yes/no): "
    read CONFIRM
    [ "$CONFIRM" = "yes" ] || exit 1
fi

# 4. Check current router firmware
CURRENT_VER=$(ssh "$ROUTER_USER@$ROUTER_IP" 'cat /etc/openwrt_release | grep DISTRIB_RELEASE' 2>/dev/null || echo "unknown")
log_info "Router current: $CURRENT_VER"

# 5. Free space check on router
FREE_TMP=$(ssh "$ROUTER_USER@$ROUTER_IP" 'df -k /tmp | tail -1 | awk '"'"'{print $4}'"'"'' 2>/dev/null || echo "0")
FW_SIZE_KB=$(( $(stat -c%s "$SYSUPGRADE") / 1024 + 1 ))
if [ "$FREE_TMP" -gt "$FW_SIZE_KB" ]; then
    log_info "Router /tmp free: ${FREE_TMP}KB — Firmware needs: ${FW_SIZE_KB}KB ✅"
else
    log_error "Not enough space in /tmp (free: ${FREE_TMP}KB, need: ${FW_SIZE_KB}KB)"
    exit 1
fi

echo ""
log_warn "=== FINAL WARNING ==="
log_warn "About to flash: $IMAGE_NAME"
log_warn "Router: $ROUTER_IP"
log_warn "This uses sysupgrade -n and will ERASE the current configuration."
log_warn "The router will reboot. SSH session will drop."
echo ""
echo -n "Type 'FLASH' to confirm: "
read FINAL_CONFIRM
[ "$FINAL_CONFIRM" = "FLASH" ] || { log_info "Aborted."; exit 0; }

# ---- Upload firmware ----
log_info "Uploading firmware to router /tmp/..."
scp "$SYSUPGRADE" "$ROUTER_USER@$ROUTER_IP:/tmp/firmware.bin"
log_info "Upload complete ✅"

# ---- Flash ----
log_info "Starting sysupgrade (router will reboot in ~90 seconds)..."
set +e
ssh "$ROUTER_USER@$ROUTER_IP" 'sysupgrade -v -n /tmp/firmware.bin'
FLASH_RC=$?
set -e
if [ "$FLASH_RC" -ne 0 ] && [ "$FLASH_RC" -ne 255 ]; then
    log_error "sysupgrade failed on the router (ssh exit $FLASH_RC); aborting before the reboot wait."
    exit 1
fi
if [ "$FLASH_RC" -eq 255 ]; then
    log_warn "SSH connection dropped (expected while the router reboots); verifying the router returns before reporting success."
fi

log_info "Waiting for router to come back online..."
sleep 30
ROUTER_ONLINE=0
for i in $(seq 1 20); do
    if ping -c 1 "$ROUTER_IP" &>/dev/null; then
        log_info "Router is back online after $((30 + i*5)) seconds ✅"
        ROUTER_ONLINE=1
        sleep 5
        break
    fi
    sleep 5
    echo -n "."
done
echo ""
if [ "$ROUTER_ONLINE" -ne 1 ]; then
    log_error "Router did not come back online within the wait window; flash status is unknown. Do not retry blindly."
    exit 1
fi

# ---- Post-flash verification ----
log_info "Running post-flash verification..."
if ! bash "$(dirname "${BASH_SOURCE[0]}")/post-flash-check.sh"; then
    log_error "Post-flash verification failed; investigate before treating this as a successful flash."
    exit 1
fi

echo ""
echo "╔═══════════════════════════════════════════╗"
echo "║          Flash Procedure Complete         ║"
echo "╚═══════════════════════════════════════════╝"
