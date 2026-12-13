#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
QEMU=/opt/homebrew/bin/qemu-system-x86_64
QEMU_IMG=/opt/homebrew/bin/qemu-img
BASE="${AVARI_UBUNTU_AMD64_BASE:-/tmp/avari-ubuntu-noble-amd64-20260911.img}"
BASE_SHA=612b2c0cc1bc413a6cb8c38fd611794caf0f2b436c50013d8b3794db12ad7354
INSTALLER="${AVARI_AWG_INSTALLER:-/tmp/avari-task099-awg-v6.4.0.install_amneziawg_en.sh}"
INSTALLER_SHA=c603b0f338bd8565d4bb81c3f09a6a40adc3849ccb0a25ce9aae75b771d45054
MAC=52:54:00:99:08:56
MODE=--preflight
RESUME=

fail() { printf 'BLOCKER: %s\n' "$*" >&2; exit 2; }
usage() {
  cat <<'EOF'
Usage: scripts/test_cluster_awg_install_ubuntu_amd64_vm.sh [--preflight|--run|--resume WORKDIR]

Preflight verifies the pinned Ubuntu base and upstream v6.4.0 installer.
Run creates a private 12 GiB QCOW2 overlay, builds a Linux amd64 Slave artifact and
boots an Ubuntu 24 guest with no host forwarding and FQDN-allowlisted egress. The guest runs the
real pinned installer with classic_awg port 443 and --no-reboot; exit 75 is
handled only by a separate bounded QEMU guest reboot. No Master registration
or active node is used. On an unfinished exit 75, WORKDIR is preserved and can
be passed to --resume.
EOF
}
while (($#)); do
  case "$1" in
    --help|-h) usage; exit 0 ;;
    --preflight|--run) MODE="$1"; shift ;;
    --resume) [[ $# -ge 2 ]] || fail '--resume requires a work directory'; MODE=--resume; RESUME="$2"; shift 2 ;;
    *) usage >&2; exit 2 ;;
  esac
done

have() { command -v "$1" >/dev/null 2>&1 || fail "missing host tool: $1"; }
sha_ok() {
  local expected="$1" path="$2" actual
  [[ -f "$path" ]] || fail "missing artifact: $path"
  actual="$(shasum -a 256 "$path" | awk '{print $1}')"
  [[ "$actual" == "$expected" ]] || fail "SHA-256 mismatch: $path got=$actual expected=$expected"
  printf 'PASS SHA256=%s FILE=%s\n' "$actual" "$path"
}
for tool in uname shasum awk hdiutil; do have "$tool"; done
[[ -x "$QEMU" && -x "$QEMU_IMG" ]] || fail 'QEMU x86_64 and qemu-img are required'
[[ "$($QEMU -accel help 2>&1)" == *tcg* ]] || fail 'QEMU TCG unavailable'
printf 'PREFLIGHT host=%s qemu=%s accel=tcg mac=%s network=user-no-hostfwd-guest-egress-allowlist profile=classic_awg port=443\n' \
  "$(uname -m)" "$($QEMU --version | head -n 1)" "$MAC"
sha_ok "$BASE_SHA" "$BASE"
sha_ok "$INSTALLER_SHA" "$INSTALLER"
for flag in '--yes|-y' '--no-reboot' '--port=*' '--route-all' '--no-tweaks' '--allow-ipv6'; do
  grep -Fq -- "$flag" "$INSTALLER" || fail "pinned installer does not parse $flag"
done
grep -q 'Reboot skipped (--no-reboot)' "$INSTALLER" || fail 'upstream no-reboot explanation missing'
grep -q 'exit 75' "$INSTALLER" || fail 'upstream exit 75 contract missing'
echo 'PASS SOURCE_CONTRACT all provisioning flags are accepted; classic_awg maps to --port=443; installer has no --profile flag'
[[ "$MODE" != --preflight ]] || { echo 'PREFLIGHT_ONLY=PASS VM_STARTED=no'; exit 0; }

for tool in go file timeout python3; do have "$tool"; done
if [[ "$MODE" == --resume ]]; then
  WORK="$RESUME"
  [[ -d "$WORK" && "$WORK" == /tmp/avari-awg-install.* ]] || fail 'resume path must be an existing /tmp/avari-awg-install.* workdir'
  for file in overlay.qcow2 seed.iso artifacts.iso; do [[ -f "$WORK/$file" ]] || fail "resume artifact missing: $WORK/$file"; done
  [[ "$(shasum -a 256 "$WORK/artifacts/install_amneziawg_en.sh" | awk '{print $1}')" == "$INSTALLER_SHA" ]] || fail 'resume installer digest changed'
else
  WORK="$(mktemp -d /tmp/avari-awg-install.XXXXXX)"
  mkdir -p "$WORK/seed" "$WORK/artifacts"
  cp "$INSTALLER" "$WORK/artifacts/install_amneziawg_en.sh"
  cp "$ROOT/scripts/test_cluster_awg_install_linux_guest.sh" "$WORK/artifacts/guest-runner.sh"
  chmod 0755 "$WORK/artifacts/guest-runner.sh"
  chmod 0755 "$WORK/artifacts/guest-runner.sh"
  (cd "$ROOT/apps/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$WORK/artifacts/avari-slave" ./cmd/slave)
  file "$WORK/artifacts/avari-slave" | grep -q 'ELF 64-bit LSB executable, x86-64' || fail 'Slave is not a Linux amd64 ELF'
  shasum -a 256 "$WORK/artifacts/avari-slave" | awk '{print $1}' > "$WORK/artifacts/slave.sha256"
  cat > "$WORK/seed/meta-data" <<'EOF'
instance-id: avari-task099-awg-install-smoke
local-hostname: task099-awg-install-smoke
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
write_files:
  - path: /etc/systemd/system/avari-awg-install-smoke.service
    permissions: '0644'
    content: |
      [Unit]
      Description=Disposable TASK-099 AWG installer smoke
      After=network-online.target local-fs.target
      Wants=network-online.target
      RequiresMountsFor=/mnt
      [Service]
      Type=oneshot
      ExecStart=/mnt/guest-runner.sh
      TimeoutStartSec=1800
      [Install]
      WantedBy=multi-user.target
runcmd:
  - [ bash, -lc, "mkdir -p /mnt; grep -q '^LABEL=AWGART /mnt ' /etc/fstab || echo 'LABEL=AWGART /mnt iso9660 ro,nofail 0 0' >> /etc/fstab; mount -o ro LABEL=AWGART /mnt || { echo 'FAIL artifact ISO mount'; exit 1; }; systemctl daemon-reload; systemctl enable --now avari-awg-install-smoke.service" ]
EOF
  "$QEMU_IMG" create -f qcow2 -F qcow2 -b "$BASE" "$WORK/overlay.qcow2" >/dev/null
  # Leave room for the guest kernel upgrade, compiler and DKMS build.
  "$QEMU_IMG" resize "$WORK/overlay.qcow2" 12G >/dev/null
  hdiutil makehybrid -iso -joliet -default-volume-name cidata -o "$WORK/seed.iso" "$WORK/seed" >/dev/null
  hdiutil makehybrid -iso -joliet -default-volume-name AWGART -o "$WORK/artifacts.iso" "$WORK/artifacts" >/dev/null
  printf 'PASS SLAVE_ARTIFACT sha256=%s\n' "$(cat "$WORK/artifacts/slave.sha256")"
fi

SERIAL="/tmp/avari-awg-install-$(date +%Y%m%d-%H%M%S).serial.log"
touch "$SERIAL"
KEEP_WORK=0
cleanup() {
  local rc=$?
  if [[ "$rc" == 0 || "$KEEP_WORK" != 1 ]]; then
    python3 -c 'import shutil,sys;shutil.rmtree(sys.argv[1])' "$WORK"
    echo "PASS TEMP_OVERLAY_REMOVED base_unchanged=yes serial=$SERIAL"
  elif [[ -d "$WORK" ]]; then
    echo "PRESERVED_WORKDIR=$WORK"
    echo "RESUME_COMMAND=scripts/test_cluster_awg_install_ubuntu_amd64_vm.sh --resume $WORK"
    echo "SERIAL_LOG=$SERIAL"
  fi
}
trap cleanup EXIT INT TERM
boot=0
while (( boot < 4 )); do
  boot=$((boot + 1))
  bootlog="$WORK/serial.boot$boot.log"
  echo "VM_BOOT=$boot overlay=$WORK/overlay.qcow2 mac=$MAC network=user-no-hostfwd-guest-egress-allowlist timeout=1800s"
  set +e
  set -o pipefail
  timeout 1800 "$QEMU" \
    -machine q35 -cpu max -accel tcg -smp 2 -m 4096 \
    -drive if=none,id=rootdisk,format=qcow2,file="$WORK/overlay.qcow2" \
    -device virtio-blk-pci,drive=rootdisk,bootindex=0 \
    -device virtio-scsi-pci,id=scsi \
    -drive if=none,id=seed,format=raw,media=cdrom,file="$WORK/seed.iso" -device scsi-cd,drive=seed \
    -drive if=none,id=artifacts,format=raw,media=cdrom,file="$WORK/artifacts.iso" -device scsi-cd,drive=artifacts \
    -nic user,model=virtio-net-pci,mac="$MAC" \
    -display none -serial stdio -monitor none -no-reboot 2>&1 | tee -a "$SERIAL" "$bootlog" >/dev/null
  qemu_rc=$?
  set +o pipefail
  set -e
  echo "QEMU_BOOT_EXIT=$qemu_rc BOOT_LOG=$bootlog"
  grep -E 'AWG_DEP |AWG_KERNEL|AWG_MODULE|AWG_INSTALL=|AWG_REBOOT_REQUIRED=|AWG_SERVICE |SLAVE_HEALTH |AWG_SMOKE=|RUNNER_EXIT=|FAIL ' "$bootlog" || true
  if grep -q '^AWG_SMOKE=PASS' "$bootlog"; then
    echo 'PASS REAL_AWG_AND_SLAVE_SMOKE=PASS'
    exit 0
  fi
  if grep -q '^AWG_INSTALL=REBOOT_REQUIRED' "$bootlog"; then
    step="$(sed -n 's/^AWG_INSTALL=REBOOT_REQUIRED step=//p' "$bootlog" | tail -n 1)"
    echo "HOST_SEPARATE_GUEST_REBOOT=performed step=$step (installer returned 75; base image remains read-only)"
    continue
  fi
  if [[ "$qemu_rc" == 124 ]]; then fail "guest boot timed out; see $SERIAL"; fi
  fail "guest install/smoke failed; see $SERIAL"
done
KEEP_WORK=1
fail "installer still requests a guest reboot after four boots; preserve overlay and resume after inspecting $SERIAL"
