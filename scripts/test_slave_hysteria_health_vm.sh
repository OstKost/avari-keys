#!/usr/bin/env bash
set -euo pipefail

# Real systemd Hysteria health check in a private disposable Ubuntu ARM64 VM.
# No published Slave release is implied; this builds the current local source.
BASE=${1:-/tmp/avari-ubuntu-base.Hkb98H/ubuntu-noble-arm64.qcow2}
HY2=${2:-/tmp/avari-real-hy2.yqeBCa/hysteria-linux-arm64}
BASE_SHA=50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e
HY2_SHA=e7c52241299fe85aba11e9d36e85d8d88ddbb5799ac0e33d272219d20e313bab
ROOT=$(cd "$(dirname "$0")/.." && pwd)
if [[ ${1:-} == --help || ${1:-} == -h ]]; then
  echo "Usage: $0 [verified-ubuntu-arm64-base.qcow2] [verified-hysteria-linux-arm64]"
  echo 'Builds a local Linux ARM64 Slave and tests Hysteria health against real systemd unit states in a disposable Ubuntu VM.'
  exit 0
fi
for x in qemu-system-aarch64 qemu-img hdiutil timeout python3 go; do command -v "$x" >/dev/null || { echo "FAIL missing $x"; exit 2; }; done
[[ -r /opt/homebrew/share/qemu/edk2-aarch64-code.fd ]] || { echo 'FAIL missing QEMU AArch64 UEFI firmware'; exit 2; }
[[ $(shasum -a 256 "$BASE" | awk '{print $1}') == "$BASE_SHA" ]] || { echo 'FAIL Ubuntu base SHA-256 mismatch'; exit 2; }
[[ $(shasum -a 256 "$HY2" | awk '{print $1}') == "$HY2_SHA" ]] || { echo 'FAIL Hysteria SHA-256 mismatch'; exit 2; }
T=$(mktemp -d /tmp/avari-slave-hysteria-health.XXXXXX)
cleanup() { if [[ -n ${QEMU_PID:-} ]]; then kill "$QEMU_PID" 2>/dev/null || true; wait "$QEMU_PID" 2>/dev/null || true; fi; rm -rf "$T"; }
trap cleanup EXIT INT TERM
mkdir -p "$T/artifacts" "$T/cidata"
(
  cd "$ROOT/apps/backend"
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$T/artifacts/avari-slave" ./cmd/slave
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$T/artifacts/avari-master" ./cmd/master
)
install -m 755 "$HY2" "$T/artifacts/hysteria"
cp "$ROOT/scripts/test_slave_hysteria_health_vm_guest.sh" "$T/artifacts/guest.sh"
chmod 755 "$T/artifacts/guest.sh"
qemu-img create -f qcow2 -F qcow2 -b "$BASE" "$T/overlay.qcow2" >/dev/null
hdiutil makehybrid -o "$T/artifacts.iso" -iso -joliet -default-volume-name ARTIFACTS "$T/artifacts" >/dev/null 2>&1
cat >"$T/cidata/user-data" <<'CLOUD'
#cloud-config
datasource_list: [ NoCloud, None ]
write_files:
  - path: /root/task100-boot.sh
    permissions: "0700"
    content: |
      #!/bin/bash
      set -euxo pipefail
      exec > >(tee -a /dev/ttyAMA0) 2>&1
      mkdir -p /media/artifacts
      mount -o ro LABEL=ARTIFACTS /media/artifacts
      ls -la /media/artifacts
      set +e
      /media/artifacts/guest.sh
      rc=$?
      set -e
      echo RUNNER_EXIT=$rc
      sync
      sleep 2
      systemctl poweroff
runcmd:
  - /root/task100-boot.sh
CLOUD
cat >"$T/cidata/meta-data" <<EOF
instance-id: avari-task100-hysteria-$(date +%s)
local-hostname: avari-task100-hysteria
EOF
cat >"$T/cidata/network-config" <<'NET'
version: 2
ethernets:
  testnic:
    match:
      macaddress: "52:54:00:12:34:5c"
    set-name: eth0
    dhcp4: true
    dhcp6: false
NET
hdiutil makehybrid -o "$T/seed.iso" -iso -joliet -default-volume-name CIDATA "$T/cidata" >/dev/null 2>&1
set +e
timeout 300 /opt/homebrew/bin/qemu-system-aarch64 -machine virt,accel=hvf -cpu host -smp 4 -m 4096 \
  -drive if=pflash,format=raw,readonly=on,file=/opt/homebrew/share/qemu/edk2-aarch64-code.fd \
  -drive if=none,id=osdisk,file="$T/overlay.qcow2",format=qcow2 -device virtio-blk-pci,drive=osdisk,bootindex=1 \
  -drive file="$T/seed.iso",media=cdrom,if=virtio -drive file="$T/artifacts.iso",media=cdrom,if=virtio \
  -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:12:34:5c -nographic >"$T/console.log" 2>&1 &
QEMU_PID=$!
deadline=$((SECONDS + 305))
while (( SECONDS < deadline )); do
  if rg -a 'RUNNER_EXIT=' "$T/console.log" >/dev/null; then break; fi
  if ! kill -0 "$QEMU_PID" 2>/dev/null; then break; fi
  sleep 1
done
if (( SECONDS >= deadline )); then kill "$QEMU_PID" 2>/dev/null || true; echo 'FAIL QEMU guest timeout after 305s'; fi
wait "$QEMU_PID" 2>/dev/null
qrc=$?
set -e
awk '/^LOCAL_ARTIFACT=/{show=1} show{print} /RUNNER_EXIT=/{exit}' "$T/console.log" | tail -100
if [[ $qrc -ne 0 ]] || ! rg -a 'RUNNER_EXIT=0' "$T/console.log" >/dev/null; then
  report="${TMPDIR:-/tmp}/avari-task100-hysteria-health-failure.log"
  cp "$T/console.log" "$report"
  echo "FAIL guest runner/QEMU status: qemu_exit=$qrc; console preserved at $report"
  tail -100 "$report"
  exit 1
fi
echo 'PASS disposable Ubuntu ARM64 systemd Hysteria health runner'
