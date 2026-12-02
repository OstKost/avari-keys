#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BACKEND="$ROOT/apps/backend"
GATE_DIR="${AVARI_SERVER_GATE_DIR:-/Volumes/KingstonM2/Projects/avari-server-gate}"
QEMU="${QEMU_X86_64:-/opt/homebrew/bin/qemu-system-x86_64}"
QEMU_IMG="${QEMU_IMG:-/opt/homebrew/bin/qemu-img}"
BASE="${AVARI_UBUNTU_AMD64_BASE:-/tmp/avari-ubuntu-noble-amd64-20260911.img}"
BASE_SHA="612b2c0cc1bc413a6cb8c38fd611794caf0f2b436c50013d8b3794db12ad7354"
XRAY_ARCHIVE="${AVARI_XRAY_AMD64_ARCHIVE:-/tmp/avari-xray-linux-amd64-v26.11.9.zip}"
XRAY_ARCHIVE_SHA="b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82"
XRAY_BINARY_SHA="e87bce586acdb9136aa5b1f1d9c8db9f1ea1d145b6d86368c7f6f662f9f6a66d"
RUN_TIMEOUT="${AVARI_VLESS_COMPAT_TIMEOUT_SECONDS:-600}"

fail() { printf 'BLOCKER: %s\n' "$*" >&2; exit 2; }
sha_ok() {
  local expected="$1" path="$2" actual
  [[ -f "$path" ]] || fail "missing verified input: $path"
  actual="$(shasum -a 256 "$path" | awk '{print $1}')"
  [[ "$actual" == "$expected" ]] || fail "SHA-256 mismatch for $path: got $actual"
  printf 'PASS SHA256 %s %s\n' "$actual" "$path"
}
usage() {
  cat <<'EOF'
Usage: scripts/test_vless_linux_compatibility_vm.sh [--help|--preflight|--run]

Cross-compiles the opt-in Master VLESS lifecycle/traffic test and Gate's
loopback Reality harness for Linux amd64, then runs them in an Ubuntu 24 amd64
QEMU TCG overlay with restricted user networking and no host forwarding.
Uses only preverified local Ubuntu and Xray inputs; it does not download assets.
EOF
}

mode="${1:---preflight}"
case "$mode" in
  --help|-h) usage; exit 0 ;;
  --preflight|--run) ;;
  *) usage >&2; exit 2 ;;
esac
[[ -x "$QEMU" ]] || fail "QEMU x86_64 executable missing: $QEMU"
[[ -x "$QEMU_IMG" ]] || fail "qemu-img executable missing: $QEMU_IMG"
[[ "$($QEMU -accel help 2>&1)" == *tcg* ]] || fail "QEMU TCG unavailable"
printf 'PREFLIGHT host=%s qemu=%s accel=tcg network=-nic-user-restrict-no-hostfwd\n' "$(uname -m)" "$($QEMU --version | head -n 1)"
sha_ok "$BASE_SHA" "$BASE"
sha_ok "$XRAY_ARCHIVE_SHA" "$XRAY_ARCHIVE"
[[ -f "$GATE_DIR/go.mod" ]] || fail "Server Gate source checkout missing go.mod: $GATE_DIR"
[[ -f "$GATE_DIR/go.sum" ]] || fail "Server Gate source checkout missing go.sum: $GATE_DIR"
[[ "$mode" == --run ]] || { printf 'SCOPE preflight only; no VM was started.\n'; exit 0; }

work="$(mktemp -d "${TMPDIR:-/tmp}/avari-vless-linux-compat.XXXXXX")"
cleanup() {
  [[ -z "$work" || ! -d "$work" ]] || python3 -c 'import shutil,sys; shutil.rmtree(sys.argv[1])' "$work"
}
trap cleanup EXIT INT TERM
mkdir -p "$work/seed" "$work/artifacts/gate-source"

printf 'BUILD cross-compiled Linux amd64 opt-in VLESS compatibility tests\n'
(cd "$BACKEND" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$work/artifacts/master-compat.test" ./internal/master)
(cd "$GATE_DIR" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$work/artifacts/gate-harness.test" ./internal/transport/http)
cp "$GATE_DIR/go.mod" "$GATE_DIR/go.sum" "$work/artifacts/gate-source/"
unzip -p "$XRAY_ARCHIVE" xray > "$work/artifacts/xray-linux-amd64"
chmod 0755 "$work/artifacts/xray-linux-amd64"
xray_sha="$(shasum -a 256 "$work/artifacts/xray-linux-amd64" | awk '{print $1}')"
[[ "$xray_sha" == "$XRAY_BINARY_SHA" ]] || fail "Xray ELF digest differs from verified release"
file "$work/artifacts/master-compat.test" "$work/artifacts/gate-harness.test" "$work/artifacts/xray-linux-amd64" | tee "$work/artifacts/file-types.txt"
grep -q 'ELF 64-bit LSB executable, x86-64' "$work/artifacts/file-types.txt" || fail "test/Xray payload is not Linux amd64 ELF"
printf '%s\n' "$xray_sha" > "$work/artifacts/xray.sha256"
printf '%s\n' "$(shasum -a 256 "$work/artifacts/master-compat.test" | awk '{print $1}')" > "$work/artifacts/master-test.sha256"
printf '%s\n' "$(shasum -a 256 "$work/artifacts/gate-harness.test" | awk '{print $1}')" > "$work/artifacts/gate-test.sha256"
cp "$ROOT/scripts/test_vless_linux_compatibility_vm_guest.sh" "$work/artifacts/guest-runner.sh"

cat > "$work/seed/meta-data" <<'EOF'
instance-id: avari-vless-linux-compat-smoke
local-hostname: vless-compat-test
EOF
cat > "$work/seed/network-config" <<'EOF'
version: 2
ethernets:
  enp0s1:
    match:
      macaddress: "52:54:00:99:10:01"
    dhcp4: true
    dhcp6: false
EOF
cat > "$work/seed/user-data" <<'EOF'
#cloud-config
ssh_pwauth: false
runcmd:
  - [ bash, -lc, "mkdir -p /mnt/artifacts; mount -o ro /dev/sr1 /mnt/artifacts || mount -o ro /dev/cdrom /mnt/artifacts; exec /mnt/artifacts/guest-runner.sh" ]
EOF
hdiutil makehybrid -iso -joliet -default-volume-name cidata -o "$work/seed.iso" "$work/seed" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name ARTIFACTS -o "$work/artifacts.iso" "$work/artifacts" >/dev/null
"$QEMU_IMG" create -f qcow2 -F qcow2 -b "$BASE" "$work/overlay.qcow2" >/dev/null
printf 'VM_START disposable overlay=%s guest-network=restricted-no-forwarding timeout=%ss\n' "$work/overlay.qcow2" "$RUN_TIMEOUT"
set +e
timeout "$RUN_TIMEOUT" "$QEMU" \
  -machine q35 -cpu max -accel tcg -smp 2 -m 4096 \
  -drive if=none,id=rootdisk,format=qcow2,file="$work/overlay.qcow2" \
  -device virtio-blk-pci,drive=rootdisk,bootindex=0 \
  -device virtio-scsi-pci,id=scsi \
  -drive if=none,id=seed,format=raw,media=cdrom,file="$work/seed.iso" -device scsi-cd,drive=seed \
  -drive if=none,id=artifacts,format=raw,media=cdrom,file="$work/artifacts.iso" -device scsi-cd,drive=artifacts \
  -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:99:10:01 \
  -display none -serial stdio -monitor none -no-reboot \
  2>&1 | tee "$work/console.raw" >/dev/null
qemu_rc=${PIPESTATUS[0]}
set -e
python3 - "$work/console.raw" /tmp/avari-vless-linux-compat-console.log <<'PY'
from pathlib import Path
import re,sys
s=Path(sys.argv[1]).read_text(errors='replace')
s=re.sub(r'(AuthKey\[:16\]: )\[[^]]+\]',r'\1[KEY_REDACTED]',s)
s=re.sub(r'(ClientShortId: )\[[^]]+\]',r'\1[REDACTED]',s)
s=re.sub(r'\b[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}\b','[UUID_REDACTED]',s)
s=re.sub(r'\b[A-Za-z0-9_-]{43,}\b','[KEY_REDACTED]',s)
Path(sys.argv[2]).write_text(s)
PY
printf 'QEMU_EXIT=%s\n' "$qemu_rc"
grep -E 'GUEST_|COMPAT_|VLESS_|GATE_|XRAY_|=== RUN|--- PASS|--- FAIL|PASS |FAIL |RUNNER_EXIT|panic:|BLOCKER:' /tmp/avari-vless-linux-compat-console.log || true
grep -q 'VLESS_COMPAT_TEST=PASS' /tmp/avari-vless-linux-compat-console.log || fail "Linux compatibility test did not report PASS; sanitized transcript: /tmp/avari-vless-linux-compat-console.log"
[[ "$qemu_rc" == 0 ]] || fail "QEMU exited $qemu_rc; sanitized transcript: /tmp/avari-vless-linux-compat-console.log"
printf 'PASS Linux/amd64 VLESS compatibility test completed in disposable Ubuntu 24 TCG VM.\n'
