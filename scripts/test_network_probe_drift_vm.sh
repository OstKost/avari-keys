#!/usr/bin/env bash
set -euo pipefail
BASE=${1:-/tmp/avari-ubuntu-base.Hkb98H/ubuntu-noble-arm64.qcow2}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
for x in qemu-system-aarch64 qemu-img hdiutil timeout go python3; do command -v "$x" >/dev/null || { echo "FAIL missing $x"; exit 2; }; done
[[ -r /opt/homebrew/share/qemu/edk2-aarch64-code.fd ]] || { echo 'FAIL missing AArch64 UEFI firmware'; exit 2; }
[[ -r "$BASE" ]] || { echo "FAIL missing base image $BASE"; exit 2; }
T=$(mktemp -d /tmp/avari-network-probe-drift.XXXXXX)
QEMU_PID=
cleanup(){ if [[ -n "$QEMU_PID" ]]; then kill "$QEMU_PID" 2>/dev/null || true; wait "$QEMU_PID" 2>/dev/null || true; fi; rm -rf "$T"; }
trap cleanup EXIT INT TERM
mkdir -p "$T/artifacts" "$T/cidata"
(
 cd "$ROOT/apps/backend"
 CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$T/artifacts/avari-master" ./cmd/master
 CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$T/artifacts/avari-slave" ./cmd/slave
)
install -m 755 "$ROOT/scripts/test_network_probe_drift_vm_guest.sh" "$T/artifacts/guest.sh"
qemu-img create -f qcow2 -F qcow2 -b "$BASE" "$T/overlay.qcow2" >/dev/null
hdiutil makehybrid -o "$T/artifacts.iso" -iso -joliet -default-volume-name ARTIFACTS "$T/artifacts" >/dev/null 2>&1
cat >"$T/cidata/user-data" <<'CLOUD'
#cloud-config
datasource_list: [ NoCloud, None ]
write_files:
  - path: /root/task102-boot.sh
    permissions: "0700"
    content: |
      #!/bin/bash
      set -uo pipefail
      exec > >(tee -a /dev/ttyAMA0) 2>&1
      rc=1
      trap 'echo RUNNER_EXIT=$rc; sync; sleep 2; systemctl poweroff' EXIT
      set -e
      mkdir -p /media/artifacts
      mount -o ro LABEL=ARTIFACTS /media/artifacts
      set +e
      /media/artifacts/guest.sh
      rc=$?
      set -e
runcmd:
  - /root/task102-boot.sh
CLOUD
cat >"$T/cidata/meta-data" <<EOF2
instance-id: avari-task102-probe-$(date +%s)
local-hostname: avari-task102-probe
EOF2
cat >"$T/cidata/network-config" <<'NET'
version: 2
ethernets:
  testnic:
    match:
      macaddress: "52:54:00:12:34:5d"
    set-name: eth0
    dhcp4: true
    dhcp6: false
NET
hdiutil makehybrid -o "$T/seed.iso" -iso -joliet -default-volume-name CIDATA "$T/cidata" >/dev/null 2>&1
set +e
timeout 480 /opt/homebrew/bin/qemu-system-aarch64 -machine virt,accel=hvf -cpu host -smp 4 -m 4096 \
 -drive if=pflash,format=raw,readonly=on,file=/opt/homebrew/share/qemu/edk2-aarch64-code.fd \
 -drive if=none,id=osdisk,file="$T/overlay.qcow2",format=qcow2 -device virtio-blk-pci,drive=osdisk,bootindex=1 \
 -drive file="$T/seed.iso",media=cdrom,if=virtio -drive file="$T/artifacts.iso",media=cdrom,if=virtio \
 -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:12:34:5d -nographic >"$T/console.log" 2>&1 &
QEMU_PID=$!
deadline=$((SECONDS+485))
while (( SECONDS < deadline )); do
 rg -a 'RUNNER_EXIT=' "$T/console.log" >/dev/null && break
 kill -0 "$QEMU_PID" 2>/dev/null || break
 sleep 1
done
if (( SECONDS >= deadline )); then kill "$QEMU_PID" 2>/dev/null || true; echo 'FAIL VM timeout after 485s'; fi
wait "$QEMU_PID" 2>/dev/null; rc=$?; set -e
awk '/MASTER_LOGIN=|MASTER_BOOTSTRAP=|SAMPLES_STAGE=|LAST_SAMPLE=|PASS TASK-102|FAIL |RUNNER_EXIT=/{print}' "$T/console.log" | tail -25
if [[ $rc -ne 0 ]] || ! rg -aq 'RUNNER_EXIT=0\r?$' "$T/console.log" ||
   ! rg -aq 'SAMPLES_STAGE=initial source=M0,S0 .*target=192\.0\.2\.10\r?$' "$T/console.log" ||
   ! rg -aq 'SAMPLES_STAGE=dns-changed source=M0,S0 .*target=192\.0\.2\.11 old_target=absent\r?$' "$T/console.log"; then
 report=$(mktemp "${TMPDIR:-/tmp}/avari-task102-probe-failure.XXXXXX")
 cp "$T/console.log" "$report"
 echo "FAIL guest/QEMU rc=$rc or missing sample marker; console=$report"
 exit 1
fi
echo 'PASS disposable TASK-102 Master/Slave loopback DNS drift VM'
