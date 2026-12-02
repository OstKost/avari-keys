#!/usr/bin/env bash
set -euo pipefail

# Opt-in disposable Ubuntu Noble ARM64 systemd/Xray SIGKILL recovery smoke.
SCRIPT_DIR=$(cd -- "$(dirname -- "$0")" && pwd)
PROJECT_ROOT=$(cd -- "$SCRIPT_DIR/../.." && pwd)
GATE_REPO=${GATE_REPO:-"$PROJECT_ROOT/../avari-server-gate"}
BASE=/tmp/avari-ubuntu-base.Hkb98H/ubuntu-noble-arm64.qcow2
XRAY_ZIP=${VLESS_MIGRATION_XRAY_ZIP:-}
BOOT_TIMEOUT=360
while (($#)); do
  case "$1" in
    --base) BASE=$2; shift 2 ;;
    --xray-zip) XRAY_ZIP=$2; shift 2 ;;
    --gate-repo) GATE_REPO=$2; shift 2 ;;
    --timeout) BOOT_TIMEOUT=$2; shift 2 ;;
    -h|--help)
      cat <<'HELP'
Usage: run_vless_migration_recovery_vm.sh [--base read-only-qcow2] [--xray-zip official-Xray-linux-arm64.zip] [--gate-repo path] [--timeout seconds]

Creates an isolated QEMU overlay and NoCloud/ARTIFACTS ISOs in /tmp, boots an
Ubuntu Noble ARM64 guest, then runs SIGKILL recovery cases at gate install,
after old-unit stop, after new-unit start, and during rollback, using two
transient systemd units and a real Xray listener. It never writes the base
image and never accesses host systemd or working nodes.
HELP
      exit 0 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

[[ -d "$GATE_REPO/internal/service" ]] || { echo "FAIL Gate source unavailable: $GATE_REPO" >&2; exit 2; }
T=$(mktemp -d /tmp/avari-vless-migration-vm.XXXXXX)
trap 'rm -rf "$T"' EXIT INT TERM
XRAY_URL=https://github.com/XTLS/Xray-core/releases/download/v26.10.31/Xray-linux-arm64-v8a.zip
if [[ -z "$XRAY_ZIP" ]]; then
  command -v curl >/dev/null 2>&1 || { echo "FAIL missing curl; Xray artifact: $XRAY_URL" >&2; exit 2; }
  XRAY_ZIP=$T/xray-linux-arm64.zip
  curl -fL "$XRAY_URL" -o "$XRAY_ZIP"
fi
"$SCRIPT_DIR/check_vless_migration_recovery_vm.sh" "$BASE" "$XRAY_ZIP"

mkdir -p "$T/cidata" "$T/artifacts"
unzip -p "$XRAY_ZIP" xray > "$T/artifacts/xray"
chmod 755 "$T/artifacts/xray"
(cd "$GATE_REPO" && env CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c -o "$T/artifacts/vless-migration.test" ./internal/service)
chmod 755 "$T/artifacts/vless-migration.test"

qemu-img create -f qcow2 -F qcow2 -b "$BASE" "$T/overlay.qcow2" >/dev/null
cat > "$T/guest.sh" <<'GUEST'
#!/usr/bin/env bash
set -euo pipefail
mkdir -p /mnt/artifacts
mount -o ro /dev/disk/by-label/ARTIFACTS /mnt/artifacts
install -m 755 /mnt/artifacts/xray /usr/local/bin/xray
install -m 755 /mnt/artifacts/vless-migration.test /root/vless-migration.test
printf 'avari-vless-migration-disposable-v1\n' >/run/avari-vless-migration-vm
chmod 600 /run/avari-vless-migration-vm
set +e
VLESS_MIGRATION_VM_OPTIN=1 /root/vless-migration.test -test.run '^TestVlessMigrationDisposableVMRecovery$' -test.v >/root/result.log 2>&1
rc=$?
set -e
echo "RUNNER_EXIT=$rc" >>/root/result.log
cat /root/result.log >/dev/ttyAMA0
systemctl poweroff
exit 0
GUEST
chmod 700 "$T/guest.sh"
base64 < "$T/guest.sh" | tr -d '\n' > "$T/guest.b64"
python3 - "$T" <<'PY'
import pathlib,sys
p=pathlib.Path(sys.argv[1])
encoded=(p/'guest.b64').read_text()
user_data='''#cloud-config
datasource_list: [ NoCloud, None ]
write_files:
  - path: /root/guest.b64
    permissions: "0600"
    content: '''+encoded+'''
  - path: /root/boot-test
    permissions: "0700"
    content: |
      #!/bin/bash
      set -euo pipefail
      base64 -d /root/guest.b64 >/root/guest.sh
      chmod 700 /root/guest.sh
      /root/guest.sh
runcmd:
  - /root/boot-test
'''
(p/'cidata/user-data').write_text(user_data)
(p/'cidata/meta-data').write_text('instance-id: avari-vless-migration-recovery-v1\nlocal-hostname: avari-vless-migration-recovery\n')
(p/'cidata/network-config').write_text('''version: 2
ethernets:
  testnic:
    match:
      macaddress: "52:54:00:12:34:5c"
    set-name: eth0
    dhcp4: true
    dhcp6: false
''')
PY
hdiutil makehybrid -o "$T/seed.iso" -iso -joliet -default-volume-name CIDATA "$T/cidata" >/dev/null 2>&1
hdiutil makehybrid -o "$T/artifacts.iso" -iso -joliet -default-volume-name ARTIFACTS "$T/artifacts" >/dev/null 2>&1

set +e
timeout "$BOOT_TIMEOUT" qemu-system-aarch64 -machine virt,accel=hvf -cpu host -smp 4 -m 4096 \
  -drive if=pflash,format=raw,readonly=on,file=/opt/homebrew/share/qemu/edk2-aarch64-code.fd \
  -drive if=none,id=osdisk,file="$T/overlay.qcow2",format=qcow2 -device virtio-blk-pci,drive=osdisk,bootindex=1 \
  -drive file="$T/seed.iso",media=cdrom,if=virtio -drive file="$T/artifacts.iso",media=cdrom,if=virtio \
  -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:12:34:5c -nographic >"$T/console.log" 2>&1
qrc=$?
set -e
awk '/=== RUN   TestVlessMigrationDisposableVMRecovery/{show=1} show{print} /RUNNER_EXIT=/{exit}' "$T/console.log" | tail -160
if [[ "$qrc" -eq 124 ]]; then echo "FAIL QEMU guest timeout after ${BOOT_TIMEOUT}s"; exit 1; fi
rg -a 'RUNNER_EXIT=0' "$T/console.log" >/dev/null || { echo "FAIL guest runner; QEMU rc=$qrc"; tail -100 "$T/console.log"; exit 1; }
echo 'PASS disposable Ubuntu ARM64 systemd/Xray recovery: after_gate_install, after_old_stop, after_new_start, after_rollback_stop_new'
echo 'SCOPE: temporary overlay/ISOs, two transient systemd units, loopback listener only; public commit disabled'
