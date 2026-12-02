#!/usr/bin/env bash
set -euo pipefail
QEMU=/opt/homebrew/bin/qemu-system-x86_64
QEMU_IMG=/opt/homebrew/bin/qemu-img
BASE=/tmp/avari-ubuntu-noble-amd64-20260911.img
BASE_SHA=612b2c0cc1bc413a6cb8c38fd611794caf0f2b436c50013d8b3794db12ad7354
INSTALLER=/tmp/avari-task099-awg-v6.4.0.install_amneziawg_en.sh
INSTALLER_SHA=c603b0f338bd8565d4bb81c3f09a6a40adc3849ccb0a25ce9aae75b771d45054
MAC=52:54:00:99:08:54
MODE=--preflight
[[ ${1:-} != --run ]] || MODE=--run
[[ ${1:-} != --help ]] || { echo 'Usage: scripts/test_cluster_awg_preflight_ubuntu_amd64_vm.sh [--preflight|--run]'; exit 0; }
fail() { echo "BLOCKER: $*" >&2; exit 2; }
for tool in uname shasum awk hdiutil; do command -v "$tool" >/dev/null || fail "missing host tool $tool"; done
[[ -x "$QEMU" && -x "$QEMU_IMG" ]] || fail 'QEMU tools missing'
[[ "$($QEMU -accel help 2>&1)" == *tcg* ]] || fail 'QEMU TCG unavailable'
sha_ok() { local got; [[ -f "$2" ]] || fail "missing $2"; got="$(shasum -a 256 "$2" | awk '{print $1}')"; [[ "$got" == "$1" ]] || fail "SHA mismatch $2 got=$got expected=$1"; echo "PASS SHA256=$got FILE=$2"; }
echo "PREFLIGHT host=$(uname -m) qemu=$($QEMU --version | head -n 1) mac=$MAC network=restricted-user-no-hostfwd"
sha_ok "$BASE_SHA" "$BASE"
sha_ok "$INSTALLER_SHA" "$INSTALLER"
for flag in '--yes|-y' '--no-reboot' '--port=*' '--route-all' '--no-tweaks' '--allow-ipv6'; do grep -Fq -- "$flag" "$INSTALLER" || fail "pinned source missing $flag"; done
grep -q 'Reboot skipped (--no-reboot)' "$INSTALLER" || fail 'no-reboot text missing'
grep -q 'exit 75' "$INSTALLER" || fail 'exit 75 branch missing'
echo 'PASS SOURCE_CONTRACT flags=yes,no-reboot,port,route-all,no-tweaks,allow-ipv6; classic_awg=443; other_profiles=51820'
[[ "$MODE" == --run ]] || { echo 'PREFLIGHT_ONLY=PASS VM_STARTED=no AWG_INSTALLER_INVOKED=no'; exit 0; }
for tool in timeout python3; do command -v "$tool" >/dev/null || fail "missing host tool $tool"; done
WORK="$(mktemp -d /tmp/avari-awg-preflight.XXXXXX)"
SERIAL="/tmp/avari-awg-preflight-$(date +%Y%m%d-%H%M%S).serial.log"
cleanup() { [[ -d "$WORK" ]] && python3 -c 'import shutil,sys;shutil.rmtree(sys.argv[1])' "$WORK"; }
trap cleanup EXIT INT TERM
mkdir -p "$WORK/seed" "$WORK/artifacts"
cp "$INSTALLER" "$WORK/artifacts/install_amneziawg_en.sh"
cp "$(cd "$(dirname "$0")" && pwd)/test_cluster_awg_preflight_linux_guest.sh" "$WORK/artifacts/guest-runner.sh"
chmod 0755 "$WORK/artifacts/guest-runner.sh"
cat > "$WORK/seed/meta-data" <<'EOF'
instance-id: avari-task099-awg-preflight
local-hostname: task099-awg-preflight
EOF
cat > "$WORK/seed/network-config" <<EOF
version: 2
ethernets:
  enp0s1:
    match:
      macaddress: "$MAC"
    dhcp4: true
    dhcp6: false
EOF
cat > "$WORK/seed/user-data" <<'EOF'
#cloud-config
ssh_pwauth: false
disable_root: false
users:
  - name: root
    lock_passwd: true
    shell: /bin/bash
runcmd:
  - [ bash, -lc, "mount -o ro LABEL=ARTIFACTS /mnt || { echo 'FAIL could not mount ARTIFACTS'; exit 1; }; exec /mnt/guest-runner.sh" ]
EOF
"$QEMU_IMG" create -f qcow2 -F qcow2 -b "$BASE" "$WORK/overlay.qcow2" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name cidata -o "$WORK/seed.iso" "$WORK/seed" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name ARTIFACTS -o "$WORK/artifacts.iso" "$WORK/artifacts" >/dev/null
echo "VM_START overlay=$WORK/overlay.qcow2 mac=$MAC restricted=no-hostfwd timeout=900s"
set +e
set -o pipefail
timeout 900 "$QEMU" \
  -machine q35 -cpu max -accel tcg -smp 2 -m 4096 \
  -drive if=none,id=rootdisk,format=qcow2,file="$WORK/overlay.qcow2" \
  -device virtio-blk-pci,drive=rootdisk,bootindex=0 \
  -device virtio-scsi-pci,id=scsi \
  -drive if=none,id=seed,format=raw,media=cdrom,file="$WORK/seed.iso" -device scsi-cd,drive=seed \
  -drive if=none,id=artifacts,format=raw,media=cdrom,file="$WORK/artifacts.iso" -device scsi-cd,drive=artifacts \
  -nic user,restrict=on,model=virtio-net-pci,mac="$MAC" \
  -display none -serial stdio -monitor none -no-reboot 2>&1 | tee "$SERIAL" >/dev/null
qemu_rc=$?
set +o pipefail
set -e
echo "QEMU_EXIT=$qemu_rc SERIAL_LOG=$SERIAL"
grep -E 'RUNNER_EXIT=|AWG_|PASS |FAIL |GUEST_OS=|GUEST_ARCH=|GUEST_KERNEL=' "$SERIAL" || true
[[ "$qemu_rc" != 124 ]] || fail "VM timeout see $SERIAL"
grep -q 'RUNNER_EXIT=0' "$SERIAL" || fail "guest failed see $SERIAL"
grep -q 'AWG_REFUSAL_TEST=PASS installer_invoked=no apt_invoked=no' "$SERIAL" || fail "missing safe refusal result see $SERIAL"
echo 'PASS isolated Ubuntu 24 amd64 AWG preflight completed; AWG not installed or health-tested.'
