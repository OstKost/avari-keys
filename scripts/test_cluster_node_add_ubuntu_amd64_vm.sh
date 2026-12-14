#!/usr/bin/env bash
set -euo pipefail

# Disposable full node-add staging harness. Runs an official Ubuntu 24.04 amd64
# cloud image under QEMU TCG with restricted user networking and no forwarding.
# Master and cluster-ctl are built locally. The Slave uses the pinned release.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
QEMU="${QEMU_X86_64:-/opt/homebrew/bin/qemu-system-x86_64}"
QEMU_IMG="${QEMU_IMG:-/opt/homebrew/bin/qemu-img}"
UBUNTU_RELEASE="https://cloud-images.ubuntu.com/releases/releases/24.04/release-20260911"
UBUNTU_SHA256="612b2c0cc1bc413a6cb8c38fd611794caf0f2b436c50013d8b3794db12ad7354"
HY2_SHA256="fc25edff9948708cb00a4ff01f3bccde677660aca050133bb1ad46c6860362d2"
XRAY_VERSION="v26.11.9"
XRAY_ARCHIVE_SHA256="b651f7e1d9966ee2c1b1ee1bf8b52c72771824d3065dce96bbc8bcc19ed95f82"
XRAY_BINARY_SHA256="e87bce586acdb9136aa5b1f1d9c8db9f1ea1d145b6d86368c7f6f662f9f6a66d"
XRAY_ARCHIVE="${AVARI_XRAY_AMD64_ARCHIVE:-/tmp/avari-xray-linux-amd64-v26.11.9.zip}"
XRAY_RELEASE_URL="https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/Xray-linux-64.zip"
PINNED_GATE_SHA256="5fac69e2e393eef9357b43be98634fda75d4936d2913ae6096c866d7a7c8e660"
PINNED_GATE_ARCHIVE="${AVARI_GATE_ARCHIVE:-/tmp/avari-server-gate-v1.1.0.tar.gz}"
PINNED_SLAVE="${AVARI_SLAVE_RELEASE:-/tmp/avari-slave-amd64}"
PINNED_SLAVE_SHA256="ffe52c9ef66d02103679d6747be1af4e8f19edc31ae19da789ad5b151709b04d"
HY2_BINARY="${AVARI_HYSTERIA_AMD64:-/tmp/avari-task099-preflight.7MWbo1/hysteria-linux-amd64}"
BASE_CACHE="${AVARI_UBUNTU_AMD64_BASE:-/tmp/avari-ubuntu-noble-amd64-20260911.img}"
RUN_TIMEOUT="${AVARI_NODE_ADD_TIMEOUT_SECONDS:-1800}"
PROTOCOL="hysteria2"
VLESS_PORT="24443"
VLESS_SNI="vless.task099.test"

fail() { printf 'BLOCKER: %s\n' "$*" >&2; exit 2; }
usage() {
  cat <<'EOF'
Usage: scripts/test_cluster_node_add_ubuntu_amd64_vm.sh [--help|--preflight|--run] [--protocol hysteria2|vless|hysteria2+vless] [staged Gate flags]

--preflight  Check tools and already-present pinned artifacts; do not download,
             build, or start a VM.
--run        Verify Ubuntu and release artifacts, build local Linux amd64
             Master/cluster-ctl, and run one isolated node-add VM.
             AVARI_SLAVE_RELEASE points to the pinned Slave v1.18.3 binary.
--staged-gate-archive FILE --staged-gate-sha256 HEX
             Explicitly opt into a local staged Gate archive. Both flags are
             required together and the digest is checked locally and again by
             cluster-ctl in the guest. The default stays pinned release v1.1.0.
--protocol hysteria2|vless|hysteria2+vless
             Select an isolated protocol case; the default remains hysteria2.
             VLESS uses the pinned official Xray v26.11.9 Linux amd64 asset
             and the supplied --vless-port/--vless-sni (default 24443/test SNI).
             hysteria2+vless runs both protocols together in one node-add VM.
--vless-port PORT --vless-sni HOST
             VLESS-only initial provisioning parameters.

QEMU is software TCG only on this ARM host. Guest networking is
-nic user,restrict=on with no hostfwd; the guest has no external network route.
The runner uses a fresh qcow2 overlay and deletes only its own temp directory.
EOF
}

mode="--preflight"
STAGED_GATE_ARCHIVE=""
STAGED_GATE_SHA256=""
while (($#)); do
  case "$1" in
    --help|-h) mode="--help"; shift ;;
    --preflight|--run) mode="$1"; shift ;;
    --staged-gate-archive)
      (($# >= 2)) || { usage >&2; exit 2; }
      STAGED_GATE_ARCHIVE="$2"; shift 2 ;;
    --staged-gate-sha256)
      (($# >= 2)) || { usage >&2; exit 2; }
      STAGED_GATE_SHA256="$2"; shift 2 ;;
    --protocol)
      (($# >= 2)) || { usage >&2; exit 2; }
      PROTOCOL="$2"; shift 2 ;;
    --vless-port)
      (($# >= 2)) || { usage >&2; exit 2; }
      VLESS_PORT="$2"; shift 2 ;;
    --vless-sni)
      (($# >= 2)) || { usage >&2; exit 2; }
      VLESS_SNI="$2"; shift 2 ;;
    *) usage >&2; exit 2 ;;
  esac
done
[[ "$mode" != "--help" ]] || { usage; exit 0; }
[[ "$PROTOCOL" == hysteria2 || "$PROTOCOL" == vless || "$PROTOCOL" == hysteria2+vless ]] || fail "unsupported --protocol case"
if [[ "$PROTOCOL" == vless || "$PROTOCOL" == hysteria2+vless ]]; then
  [[ "$VLESS_PORT" =~ ^[0-9]+$ ]] && ((VLESS_PORT >= 1024 && VLESS_PORT <= 65535)) || fail "VLESS port must be 1024..65535"
  [[ "$VLESS_SNI" =~ ^[A-Za-z0-9.-]+$ && "$VLESS_SNI" == *.* ]] || fail "VLESS SNI must be a DNS hostname"
fi
if [[ -n "$STAGED_GATE_ARCHIVE" || -n "$STAGED_GATE_SHA256" ]]; then
  [[ -n "$STAGED_GATE_ARCHIVE" && -n "$STAGED_GATE_SHA256" ]] || fail "both --staged-gate-archive and --staged-gate-sha256 are required"
  [[ "$STAGED_GATE_SHA256" =~ ^[0-9a-fA-F]{64}$ ]] || fail "staged Gate SHA-256 must be 64 hex characters"
  GATE_ARCHIVE="$STAGED_GATE_ARCHIVE"
  GATE_SHA256="$STAGED_GATE_SHA256"
  GATE_LABEL="LOCAL_STAGED_BUILD_NOT_RELEASE"
else
  GATE_ARCHIVE="$PINNED_GATE_ARCHIVE"
  GATE_SHA256="$PINNED_GATE_SHA256"
  GATE_LABEL="PINNED_RELEASE_v1.1.0"
fi

have() { command -v "$1" >/dev/null 2>&1 || fail "missing command: $1"; }
sha_ok() {
  local expected="$1" path="$2" actual
  [[ -f "$path" ]] || fail "missing pinned artifact: $path"
  actual="$(shasum -a 256 "$path" | awk '{print $1}')"
  [[ "$actual" == "$expected" ]] || fail "SHA-256 mismatch for $path: got $actual"
  printf 'PASS SHA256 %s %s\n' "$actual" "$path"
}

have uname
have shasum
have awk
[[ -x "$QEMU" ]] || fail "QEMU x86_64 binary not executable: $QEMU"
[[ -x "$QEMU_IMG" ]] || fail "qemu-img not executable: $QEMU_IMG"
[[ "$(uname -m)" == arm64 || "$(uname -m)" == aarch64 ]] || printf 'NOTE host architecture=%s\n' "$(uname -m)"
[[ "$($QEMU -accel help 2>&1)" == *tcg* ]] || fail "QEMU TCG accelerator unavailable"
printf 'PREFLIGHT host=%s qemu=%s accel=tcg\n' "$(uname -m)" "$($QEMU --version | head -n 1)"
printf 'PREFLIGHT network=-nic user,restrict=on,model=virtio-net-pci no-hostfwd\n'
printf 'GATE_ARTIFACT_CLASS=%s\n' "$GATE_LABEL"
printf 'PROTOCOL_CASE=%s\n' "$PROTOCOL"

if [[ "$mode" == --preflight ]]; then
  [[ -f "$BASE_CACHE" ]] && sha_ok "$UBUNTU_SHA256" "$BASE_CACHE" || printf 'MISSING official Ubuntu base cache: %s\n' "$BASE_CACHE"
  [[ -f "$GATE_ARCHIVE" ]] && sha_ok "$GATE_SHA256" "$GATE_ARCHIVE" || printf 'MISSING Gate archive: %s\n' "$GATE_ARCHIVE"
  [[ -f "$PINNED_SLAVE" ]] && sha_ok "$PINNED_SLAVE_SHA256" "$PINNED_SLAVE" || printf 'MISSING Slave release: %s\n' "$PINNED_SLAVE"
  [[ -f "$HY2_BINARY" ]] && sha_ok "$HY2_SHA256" "$HY2_BINARY" || printf 'MISSING official Hysteria v2.14.0 amd64 asset: %s\n' "$HY2_BINARY"
  if [[ "$PROTOCOL" == vless || "$PROTOCOL" == hysteria2+vless ]]; then
    [[ -f "$XRAY_ARCHIVE" ]] && sha_ok "$XRAY_ARCHIVE_SHA256" "$XRAY_ARCHIVE" || printf 'MISSING official Xray %s Linux amd64 zip: %s\n' "$XRAY_VERSION" "$XRAY_ARCHIVE"
    printf 'XRAY_OFFICIAL_BINARY_SHA256=%s\n' "$XRAY_BINARY_SHA256"
  fi
  printf 'SCOPE preflight only; no VM or provisioning was run.\n'
  exit 0
fi

have curl
have go
have hdiutil
have timeout
have python3
have unzip
have file
sha_ok "$GATE_SHA256" "$GATE_ARCHIVE"
sha_ok "$PINNED_SLAVE_SHA256" "$PINNED_SLAVE"
sha_ok "$HY2_SHA256" "$HY2_BINARY"
if [[ "$PROTOCOL" == vless || "$PROTOCOL" == hysteria2+vless ]]; then
  if [[ ! -f "$XRAY_ARCHIVE" ]]; then
    curl --fail --location --retry 3 "$XRAY_RELEASE_URL" -o "${TMPDIR:-/tmp}/avari-xray-linux-amd64-${XRAY_VERSION}.zip"
    XRAY_ARCHIVE="${TMPDIR:-/tmp}/avari-xray-linux-amd64-${XRAY_VERSION}.zip"
  fi
  sha_ok "$XRAY_ARCHIVE_SHA256" "$XRAY_ARCHIVE"
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/avari-node-add-amd64.XXXXXX")"
vm_pid=""
cleanup() {
  if [[ -n "$vm_pid" ]] && kill -0 "$vm_pid" 2>/dev/null; then
    kill "$vm_pid" 2>/dev/null || true
    wait "$vm_pid" 2>/dev/null || true
  fi
  [[ -z "$work" || ! -d "$work" ]] || python3 -c 'import shutil,sys; shutil.rmtree(sys.argv[1])' "$work"
}
trap cleanup EXIT INT TERM

if [[ ! -f "$BASE_CACHE" ]]; then
  curl --fail --location --retry 3 "$UBUNTU_RELEASE/ubuntu-24.04-server-cloudimg-amd64.img" -o "$work/ubuntu-base.img"
  curl --fail --location --retry 3 "$UBUNTU_RELEASE/SHA256SUMS" -o "$work/SHA256SUMS"
  official_sha="$(awk '$2 == "*ubuntu-24.04-server-cloudimg-amd64.img" {print $1}' "$work/SHA256SUMS")"
  [[ "$official_sha" == "$UBUNTU_SHA256" ]] || fail "official SHA256SUMS entry differs from pinned Ubuntu digest"
  sha_ok "$UBUNTU_SHA256" "$work/ubuntu-base.img"
  mv "$work/ubuntu-base.img" "$BASE_CACHE"
fi
sha_ok "$UBUNTU_SHA256" "$BASE_CACHE"

printf 'BUILD local Linux amd64 Master and cluster-ctl\n'
(cd "$ROOT/apps/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$work/avari-master" ./cmd/master)
(cd "$ROOT/deploy/cluster-ctl" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$work/avari-cluster-ctl" ./cmd)
printf 'LOCAL_BUILD master=%s cluster_ctl=%s\n' \
  "$(shasum -a 256 "$work/avari-master" | awk '{print $1}')" \
  "$(shasum -a 256 "$work/avari-cluster-ctl" | awk '{print $1}')"

if [[ "$PROTOCOL" == vless || "$PROTOCOL" == hysteria2+vless ]]; then
  unzip -p "$XRAY_ARCHIVE" xray > "$work/xray-linux-amd64"
  chmod 0755 "$work/xray-linux-amd64"
  xray_sha="$(shasum -a 256 "$work/xray-linux-amd64" | awk '{print $1}')"
  [[ "$xray_sha" == "$XRAY_BINARY_SHA256" ]] || fail "extracted Xray binary SHA-256 differs from pinned release binary digest"
  file "$work/xray-linux-amd64" | grep -q 'ELF 64-bit LSB executable, x86-64' || fail "official Xray asset does not contain Linux amd64 ELF"
  printf 'XRAY_OFFICIAL_RELEASE=%s ARCHIVE_SHA256=%s BINARY_SHA256=%s\n' "$XRAY_VERSION" "$XRAY_ARCHIVE_SHA256" "$xray_sha"
fi

mkdir -p "$work/seed" "$work/artifacts"
cp "$work/avari-master" "$work/avari-cluster-ctl" "$work/artifacts/"
cp "$PINNED_SLAVE" "$work/artifacts/avari-slave"
cp "$GATE_ARCHIVE" "$work/artifacts/gate-archive"
printf '%s\n' "$GATE_SHA256" >"$work/artifacts/gate.sha256"
printf '%s\n' "$GATE_LABEL" >"$work/artifacts/gate.class"
cp "$HY2_BINARY" "$work/artifacts/hysteria-linux-amd64"
printf '%s\n' "$PROTOCOL" >"$work/artifacts/protocol-case"
if [[ "$PROTOCOL" == hysteria2+vless ]]; then
  printf '%s\n' "$HY2_SHA256" >"$work/artifacts/hysteria.sha256"
fi
if [[ "$PROTOCOL" == vless || "$PROTOCOL" == hysteria2+vless ]]; then
  cp "$work/xray-linux-amd64" "$work/artifacts/xray-linux-amd64"
  printf '%s\n' "$XRAY_BINARY_SHA256" >"$work/artifacts/xray.sha256"
  printf 'BUILD VLESS test-case Go httptest TLS1.3 fixture and SOCKS/HTTP probe (Linux amd64)\n'
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
    -o "$work/artifacts/vless-probe-linux-amd64" "$ROOT/scripts/test_vless_node_add_probe.go"
  file "$work/artifacts/vless-probe-linux-amd64" | grep -q 'ELF 64-bit LSB executable, x86-64' || fail "VLESS probe helper is not Linux amd64 ELF"
  shasum -a 256 "$work/artifacts/vless-probe-linux-amd64" | awk '{print $1}' >"$work/artifacts/vless-probe.sha256"
  printf '%s\n' "$VLESS_PORT" >"$work/artifacts/vless-port"
  printf '%s\n' "$VLESS_SNI" >"$work/artifacts/vless-sni"
  cp "$ROOT/scripts/test_cluster_node_add_ubuntu_amd64_vm_guest_vless.sh" "$work/artifacts/guest-runner.sh"
else
  cp "$ROOT/scripts/test_cluster_node_add_ubuntu_amd64_vm_guest.sh" "$work/artifacts/guest-runner.sh"
fi
cp "$ROOT/scripts/test_cluster_node_add_ubuntu_amd64_https_proxy.py" "$work/artifacts/https-proxy.py"
cat >"$work/seed/meta-data" <<'EOF'
instance-id: avari-task099-node-add-smoke
local-hostname: task099-node-add
EOF
cat >"$work/seed/network-config" <<'EOF'
version: 2
ethernets:
  enp0s1:
    match:
      macaddress: "52:54:00:99:00:01"
    dhcp4: true
    dhcp6: false
EOF
cat >"$work/seed/user-data" <<'EOF'
#cloud-config
ssh_pwauth: false
disable_root: false
users:
  - name: root
    lock_passwd: true
    shell: /bin/bash
    ssh_authorized_keys:
      - TEST_KEY_PLACEHOLDER
runcmd:
  - [ bash, -lc, "mount -o ro /dev/sr1 /mnt || mount -o ro /dev/cdrom /mnt; exec /mnt/guest-runner.sh" ]
EOF
ssh-keygen -q -t ed25519 -N '' -f "$work/seed/test_ssh_key"
pubkey="$(cat "$work/seed/test_ssh_key.pub")"
sed -i '' "s|TEST_KEY_PLACEHOLDER|$pubkey|" "$work/seed/user-data"
cp "$work/seed/test_ssh_key" "$work/artifacts/test_ssh_key"
hdiutil makehybrid -iso -joliet -default-volume-name cidata -o "$work/seed.iso" "$work/seed" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name ARTIFACTS -o "$work/artifacts.iso" "$work/artifacts" >/dev/null
"$QEMU_IMG" create -f qcow2 -F qcow2 -b "$BASE_CACHE" "$work/overlay.qcow2" >/dev/null
printf 'VM_START disposable overlay=%s guest-network=restricted-no-forwarding timeout=%ss\n' "$work/overlay.qcow2" "$RUN_TIMEOUT"
set +e
timeout "$RUN_TIMEOUT" "$QEMU" \
  -machine q35 -cpu max -accel tcg -smp 2 -m 4096 \
  -drive if=none,id=rootdisk,format=qcow2,file="$work/overlay.qcow2" \
  -device virtio-blk-pci,drive=rootdisk,bootindex=0 \
  -device virtio-scsi-pci,id=scsi \
  -drive if=none,id=seed,format=raw,media=cdrom,file="$work/seed.iso" -device scsi-cd,drive=seed \
  -drive if=none,id=artifacts,format=raw,media=cdrom,file="$work/artifacts.iso" -device scsi-cd,drive=artifacts \
  -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:99:00:01 \
  -display none -serial stdio -monitor none -no-reboot \
  2>&1 | tee "$work/console.log" >/dev/null
qemu_rc=${PIPESTATUS[0]}
set -e
cp "$work/console.log" /tmp/avari-task099-node-add-last-console.log
printf 'QEMU_EXIT=%s\n' "$qemu_rc"
if [[ "$qemu_rc" == 124 ]]; then
  cp "$work/console.log" /tmp/avari-task099-node-add-last-console.log
  printf 'BLOCKER guest did not shut down before timeout; full serial transcript: /tmp/avari-task099-node-add-last-console.log\n'
  exit 1
fi
grep -E 'RUNNER_EXIT=|NODE_ADD_RESULT=|NODE_ADD_FIRST_ATTEMPT=|NODE_ADD_RETRY=|NODE_ADD_REPEAT=|MASTER_NODE_ID|HYSTERIA_|XRAY_|VLESS_|PROTOCOL_USERS|COMBINED_NODE_PROTOCOLS|PROTOCOL_CASE=|GUEST_OS=|GUEST_ARCH=|PREFLIGHT_EXIT=|GATE_|SLAVE_|PASS |FAIL |BLOCKER |Step .+ failed' "$work/console.log" | sed -E 's/((ADMIN_PASSWORD|JWT_SECRET|token|password)[=: ]+)[^[:space:]]+/\1[REDACTED]/Ig' || true
grep -q 'RUNNER_EXIT=0' "$work/console.log" || {
  cp "$work/console.log" /tmp/avari-task099-node-add-last-console.log
  fail "guest runner did not report RUNNER_EXIT=0; full serial transcript: /tmp/avari-task099-node-add-last-console.log"
}
printf 'PASS disposable Ubuntu 24 amd64 full node-add runner completed.\n'
