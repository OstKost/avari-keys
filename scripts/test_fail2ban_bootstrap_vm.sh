#!/usr/bin/env bash
set -Eeuo pipefail

if [[ $# != 2 ]]; then
    echo "Usage: $0 <Ubuntu Noble arm64 qcow2> <directory with Noble fail2ban and dependency .deb files>" >&2
    exit 2
fi
root=$(cd "$(dirname "$0")/.." && pwd)
base=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
packages=$(cd "$2" && pwd)
qemu=${QEMU_AARCH64:-/opt/homebrew/bin/qemu-system-aarch64}
image_tool=${QEMU_IMG:-/opt/homebrew/bin/qemu-img}
firmware=${QEMU_ARM64_UEFI:-/opt/homebrew/share/qemu/edk2-aarch64-code.fd}
[[ -f "$base" && -r "$firmware" && -x "$qemu" && -x "$image_tool" ]]
work=$(mktemp -d "${TMPDIR:-/tmp}/avari-fail2ban-bootstrap.XXXXXX")
trap 'echo "VM console $work/console.log"' EXIT

mkdir -p "$work/seed" "$work/artifacts/packages"
cp "$packages"/*.deb "$work/artifacts/packages/"
cp "$root/deploy/cluster-ctl/internal/bootstrap/assets/configure-ssh-fail2ban.sh" "$work/artifacts/"
cp "$root/scripts/test_fail2ban_bootstrap_vm_guest.sh" "$work/artifacts/guest.sh"
(
    cd "$root/apps/backend"
    export CGO_ENABLED=0 GOOS=linux GOARCH=arm64
    go build -o "$work/artifacts/avari-slave" ./cmd/slave
    go test -c -o "$work/artifacts/monitor.test" ./internal/monitor
)
cat > "$work/seed/meta-data" <<'YAML'
instance-id: avari-fail2ban-bootstrap
local-hostname: avari-fail2ban-bootstrap
YAML
cat > "$work/seed/network-config" <<'YAML'
version: 2
ethernets:
  testnic:
    match:
      macaddress: "52:54:00:12:34:68"
    dhcp4: true
    dhcp6: false
YAML
cat > "$work/seed/user-data" <<'YAML'
#cloud-config
package_update: false
package_upgrade: false
runcmd:
  - [mkdir, "-p", "/media/artifacts"]
  - [mount, "-o", "ro", "LABEL=ARTIFACTS", "/media/artifacts"]
  - [/bin/bash, "-c", "/bin/bash /media/artifacts/guest.sh >/dev/ttyAMA0 2>&1"]
YAML
hdiutil makehybrid -o "$work/seed.iso" -iso -joliet -default-volume-name CIDATA "$work/seed" >/dev/null 2>&1
hdiutil makehybrid -o "$work/artifacts.iso" -iso -joliet -default-volume-name ARTIFACTS "$work/artifacts" >/dev/null 2>&1
"$image_tool" create -f qcow2 -F qcow2 -b "$base" "$work/overlay.qcow2" >/dev/null

timeout 300 "$qemu" -machine virt,accel=hvf -cpu host -smp 2 -m 2048 \
    -drive if=pflash,format=raw,readonly=on,file="$firmware" \
    -drive if=none,id=osdisk,format=qcow2,file="$work/overlay.qcow2" -device virtio-blk-pci,drive=osdisk,bootindex=1 \
    -drive if=virtio,media=cdrom,file="$work/seed.iso" -drive if=virtio,media=cdrom,file="$work/artifacts.iso" \
    -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:12:34:68 -nographic >"$work/console.log" 2>&1
tr -d '\r' <"$work/console.log" | awk '/^PASS |^GUEST_EXIT=/'
grep -q $'^GUEST_EXIT=0\r$' "$work/console.log"
