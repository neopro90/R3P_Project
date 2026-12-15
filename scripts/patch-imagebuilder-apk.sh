#!/usr/bin/env bash
# Work around a current OpenWrt 25.12.5 APK ImageBuilder bug where the
# `openwrt:section=...` tag on the same apk-query line as
# `openwrt:abiversion=...` leaks into the package name argument, producing
# world[openwrt:section]. It also resets pkg_ver for every FormatPackages item.
# Idempotent; safe to run on every build. The change is limited to the local
# ImageBuilder checkout, not the R3P sources.
set -euo pipefail

IMAGEBUILDER_ROOT="${1:-/root/r3p-work/imagebuilder/openwrt-imagebuilder-25.12.5-ramips-mt7621.Linux-x86_64}"
MAKEFILE="$IMAGEBUILDER_ROOT/Makefile"
if [ ! -f "$MAKEFILE" ]; then
  echo "ImageBuilder Makefile not found: $MAKEFILE" >&2
  exit 1
fi

python3 - "$MAKEFILE" <<'PY'
import sys

path = sys.argv[1]
text = open(path, encoding="utf-8").read()
changed = False

# Reset pkg_ver each iteration so an earlier pinned package cannot poison a
# later unpinned one.
old_pkgver = "  $(eval pkg_name:=$(firstword $(subst =, ,$(pkg))))\n  $(if $(findstring =,$(pkg))"
new_pkgver = "  $(eval pkg_name:=$(firstword $(subst =, ,$(pkg))))\n  $(eval pkg_ver:=)\n  $(if $(findstring =,$(pkg))"
if old_pkgver in text:
    text = text.replace(old_pkgver, new_pkgver, 1)
    changed = True

# Only take the first token of the openwrt:abiversion tag value.
old_abi = "awk -F= '{print $$2; exit}')"
new_abi = "awk -F= '{print $$2; exit}' | awk '{print $$1}')"
if old_abi in text:
    text = text.replace(old_abi, new_abi, 1)
    changed = True

# Remove the diagnostic line some local builds may have.
text = text.replace("\t$(info DEBUG_FORMATTED_PACKAGES: $(BUILD_PACKAGES))\n", "")

if changed:
    open(path, "w", encoding="utf-8").write(text)
    print("ImageBuilder APK compatibility patch applied")
else:
    print("ImageBuilder APK compatibility patch already present")
PY
