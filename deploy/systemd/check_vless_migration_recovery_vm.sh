#!/usr/bin/env bash
set -euo pipefail

# Read-only host preflight for run_vless_migration_recovery_vm.sh.
BASE=${1:-/tmp/avari-ubuntu-base.Hkb98H/ubuntu-noble-arm64.qcow2}
XRAY_ZIP=${2:-${VLESS_MIGRATION_XRAY_ZIP:-}}
BASE_SHA=50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e
XRAY_SHA=1811c8f1da0c3b6dc707ebaf1c8390e987ba39859a8f0a7aadd8526157f2ec8d

fail() { echo "FAIL preflight: $*" >&2; exit 2; }
[[ -f "$BASE" ]] || fail "base image not found: $BASE"
[[ ! -w "$BASE" ]] || fail "base image has write access; supply a read-only reference image"
actual_base=$(shasum -a 256 "$BASE" | awk '{print $1}')
[[ "$actual_base" == "$BASE_SHA" ]] || fail "base SHA256 mismatch: expected=$BASE_SHA actual=$actual_base"

for tool in qemu-system-aarch64 qemu-img hdiutil timeout python3 go unzip shasum file rg; do
  command -v "$tool" >/dev/null 2>&1 || fail "missing host tool: $tool"
done
[[ "$(uname -s)" == Darwin && "$(uname -m)" == arm64 ]] || fail "this runner currently requires Apple Silicon macOS with HVF"
[[ -r /opt/homebrew/share/qemu/edk2-aarch64-code.fd ]] || fail "missing QEMU AArch64 firmware: /opt/homebrew/share/qemu/edk2-aarch64-code.fd"
qemu-img info "$BASE" | rg -q 'file format: qcow2' || fail "base image is not qcow2"

[[ -n "$XRAY_ZIP" && -f "$XRAY_ZIP" ]] || fail "verified Xray archive unavailable; expected official artifact https://github.com/XTLS/Xray-core/releases/download/v26.10.31/Xray-linux-arm64-v8a.zip (SHA-256 $XRAY_SHA)"
actual_xray=$(shasum -a 256 "$XRAY_ZIP" | awk '{print $1}')
[[ "$actual_xray" == "$XRAY_SHA" ]] || fail "Xray archive digest mismatch: expected=$XRAY_SHA actual=$actual_xray"
tmp_xray=$(mktemp /tmp/avari-vless-xray-preflight.XXXXXX)
trap 'rm -f "$tmp_xray"' EXIT
unzip -p "$XRAY_ZIP" xray > "$tmp_xray" || fail "official archive has no xray executable"
file "$tmp_xray" | rg -q 'ELF 64-bit.*ARM aarch64' || fail "Xray executable is not Linux ARM64: $(file "$tmp_xray")"

echo "PASS preflight: read-only Ubuntu ARM64 base sha256=$actual_base"
echo "PASS preflight: official Xray-core v26.10.31 Linux ARM64 asset sha256=$actual_xray"
qemu-system-aarch64 --version | head -1
