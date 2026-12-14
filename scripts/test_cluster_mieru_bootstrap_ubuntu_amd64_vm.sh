#!/usr/bin/env bash
set -euo pipefail

# Disposable TASK-099 Mieru E2E: real Mita + Gate, Master/Slave either built
# locally or taken from a published release, ordinary Master key issuance,
# revocation and repeat bootstrap. Uses its own Ubuntu overlay, CIDATA and
# artifact ISO; it never touches a production node and does not change the
# shared Hysteria/VLESS runner.
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
QEMU="${QEMU_X86_64:-/opt/homebrew/bin/qemu-system-x86_64}"
QEMU_IMG="${QEMU_IMG:-/opt/homebrew/bin/qemu-img}"
UBUNTU_RELEASE="https://cloud-images.ubuntu.com/releases/releases/24.04/release-20260911"
UBUNTU_SHA256="612b2c0cc1bc413a6cb8c38fd611794caf0f2b436c50013d8b3794db12ad7354"
BASE="${AVARI_UBUNTU_AMD64_BASE:-/tmp/avari-ubuntu-noble-amd64-20260911.img}"
GATE_REPOSITORY="OstKost/avari-server-gate"
GATE_TAG="v1.1.0"
GATE_ASSET="avari-server-gate-linux-amd64.tar.gz"
GATE="${AVARI_GATE_ARCHIVE:-/tmp/avari-server-gate-v1.1.0.tar.gz}"
GATE_SHA="5fac69e2e393eef9357b43be98634fda75d4936d2913ae6096c866d7a7c8e660"
# Official server package enfein/mieru v3.38.0 and its published checksum.
MITA="${AVARI_MITA_DEB:-/tmp/mita_3.38.0_amd64.deb}"
MITA_SHA="5170555aace38f76862541587b632d61848bba12f2e845b057977c9f9257e59a"
MITA_URL="https://github.com/enfein/mieru/releases/download/v3.38.0/mita_3.38.0_amd64.deb"
MITA_SHA_URL="https://github.com/enfein/mieru/releases/download/v3.38.0/mita_3.38.0_amd64.deb.sha256.txt"
MAC="52:54:00:99:08:52"
TIMEOUT_SECONDS="${AVARI_MIERU_E2E_TIMEOUT_SECONDS:-2400}"
MODE="--preflight"
RELEASE_TAG="${AVARI_RELEASE_TAG:-v1.20.0}"
USE_RELEASE="${AVARI_USE_RELEASE_ARTIFACTS:-0}"

fail() { printf 'BLOCKER: %s\n' "$*" >&2; exit 2; }
usage() {
  cat <<'EOF'
Usage: scripts/test_cluster_mieru_bootstrap_ubuntu_amd64_vm.sh [--preflight|--run|--run-release]

--preflight    Check local tools and pinned artifacts; do not download, build or boot.
--run          Verify the official Ubuntu 24.04 amd64 cloud image, Gate v1.1.0
               and Mita 3.38.0, build Linux amd64 Master, Slave and cluster-ctl
               from this tree, then run one disposable QEMU TCG VM.
--run-release  Use the published Master and Slave binaries from the release
               selected by AVARI_RELEASE_TAG (default v1.20.0), verify them
               against the release SHA256SUMS, build cluster-ctl locally, then
               run the same disposable VM.

The guest verifies every staged digest, installs the real Mita package, and
runs `avari-cluster-ctl --node-add --protocols mieru` against an isolated
Master. The first Mieru key is created through the ordinary Master API, then
revoked, bootstrap is repeated while the key is active and while Mita is idle,
and the node ID and Mieru lifecycle are checked each time. Guest networking is
-nic user,restrict=on with no host forwarding; credentials are never printed.
EOF
}
while (($#)); do
  case "$1" in
    --help|-h) usage; exit 0 ;;
    --preflight|--run) MODE="$1"; shift ;;
    --run-release) MODE="--run"; USE_RELEASE=1; shift ;;
    *) usage >&2; exit 2 ;;
  esac
done

have() { command -v "$1" >/dev/null 2>&1 || fail "missing tool: $1"; }
sha_ok() {
  local expected="$1" path="$2" actual
  [[ -f "$path" ]] || fail "missing artifact: $path"
  actual="$(shasum -a 256 "$path" | awk '{print $1}')"
  [[ "$actual" == "$expected" ]] || fail "SHA-256 mismatch: $path got=$actual expected=$expected"
  printf 'PASS SHA256=%s FILE=%s\n' "$actual" "$path"
}

for tool in uname shasum awk tar; do have "$tool"; done
[[ -x "$QEMU" ]] || fail "QEMU x86_64 not executable: $QEMU"
[[ -x "$QEMU_IMG" ]] || fail "qemu-img not executable: $QEMU_IMG"
[[ "$("$QEMU" -accel help 2>&1)" == *tcg* ]] || fail "QEMU TCG is unavailable"
printf 'PREFLIGHT host=%s qemu=%s accel=tcg mac=%s network=restricted-user-no-hostfwd\n' \
  "$(uname -m)" "$("$QEMU" --version | head -n 1)" "$MAC"

if [[ "$USE_RELEASE" != 0 && "$USE_RELEASE" != 1 ]]; then
  fail "AVARI_USE_RELEASE_ARTIFACTS must be 0 or 1"
fi

if [[ "$MODE" == --preflight ]]; then
  [[ -f "$BASE" ]] && sha_ok "$UBUNTU_SHA256" "$BASE" || printf 'MISSING official Ubuntu base cache: %s\n' "$BASE"
  [[ -f "$GATE" ]] && sha_ok "$GATE_SHA" "$GATE" || printf 'MISSING Gate archive: %s\n' "$GATE"
  [[ -f "$MITA" ]] && sha_ok "$MITA_SHA" "$MITA" || printf 'MISSING Mita deb: %s\n' "$MITA"
  if [[ "$USE_RELEASE" == 1 ]]; then
    printf 'PLAN artifacts=published release_tag=%s download=avari-master-amd64,avari-slave-amd64,SHA256SUMS cluster_ctl=local-build\n' "$RELEASE_TAG"
  else
    printf 'PLAN artifacts=local-build components=master,slave,cluster-ctl\n'
  fi
  printf 'PREFLIGHT_ONLY=PASS VM_STARTED=no\n'
  exit 0
fi

have timeout
have python3
have file
have go
have hdiutil
have gh
have curl
have ssh-keygen

if [[ ! -f "$BASE" ]]; then
  printf 'DOWNLOAD official Ubuntu cloud image\n'
  TMP_BASE="$(mktemp -t avari-ubuntu-base)"
  curl --fail --location --retry 3 "$UBUNTU_RELEASE/ubuntu-24.04-server-cloudimg-amd64.img" -o "$TMP_BASE"
  curl --fail --location --retry 3 "$UBUNTU_RELEASE/SHA256SUMS" -o "$TMP_BASE.sums"
  official_sha="$(awk '$2 == "*ubuntu-24.04-server-cloudimg-amd64.img" {print $1}' "$TMP_BASE.sums")"
  [[ "$official_sha" == "$UBUNTU_SHA256" ]] || fail "official Ubuntu SHA256SUMS entry differs from the pinned digest"
  sha_ok "$UBUNTU_SHA256" "$TMP_BASE"
  mv "$TMP_BASE" "$BASE"
  rm -f "$TMP_BASE.sums"
fi
sha_ok "$UBUNTU_SHA256" "$BASE"

if [[ ! -f "$GATE" ]]; then
  printf 'DOWNLOAD Gate %s release archive\n' "$GATE_TAG"
  gh release download "$GATE_TAG" -R "$GATE_REPOSITORY" -p "$GATE_ASSET" -O "$GATE" --clobber
fi
sha_ok "$GATE_SHA" "$GATE"

if [[ ! -f "$MITA" ]]; then
  printf 'DOWNLOAD official Mita v3.38.0 amd64 package\n'
  curl --fail --location --retry 3 "$MITA_URL" -o "$MITA"
  curl --fail --location --retry 3 "$MITA_SHA_URL" -o "$MITA.sha256.txt"
  published_sha="$(awk '{print $1}' "$MITA.sha256.txt")"
  [[ "$published_sha" == "$MITA_SHA" ]] || fail "published Mita checksum differs from the pinned digest"
  rm -f "$MITA.sha256.txt"
fi
sha_ok "$MITA_SHA" "$MITA"

WORK="$(mktemp -d /tmp/avari-mieru-e2e.XXXXXX)"
VM_PID=""
SERIAL="/tmp/avari-mieru-e2e-$(date +%Y%m%d-%H%M%S).serial.log"
cleanup() {
  if [[ -n "$VM_PID" ]] && kill -0 "$VM_PID" 2>/dev/null; then
    kill "$VM_PID" 2>/dev/null || true
    wait "$VM_PID" 2>/dev/null || true
  fi
  if [[ -n "$WORK" && -d "$WORK" ]]; then
    python3 -c 'import shutil,sys; shutil.rmtree(sys.argv[1])' "$WORK"
  fi
}
trap cleanup EXIT INT TERM

printf 'BUILD local Linux amd64 cluster-ctl\n'
(cd "$ROOT/deploy/cluster-ctl" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$WORK/avari-cluster-ctl" ./cmd)

if [[ "$USE_RELEASE" == 1 ]]; then
  REPO_SLUG="$(git -C "$ROOT" config --get remote.origin.url | sed -E 's#^git@github.com:##; s#^https://github.com/##; s#\.git$##')"
  [[ "$REPO_SLUG" == */* ]] || fail "cannot derive GitHub repository from origin"
  mkdir -p "$WORK/release"
  printf 'DOWNLOAD published Master and Slave from %s %s\n' "$REPO_SLUG" "$RELEASE_TAG"
  gh release download "$RELEASE_TAG" -R "$REPO_SLUG" \
    -p avari-master-amd64 -p avari-slave-amd64 -p SHA256SUMS \
    -D "$WORK/release" --clobber
  verify_release_asset() {
    local name="$1" expected actual
    expected="$(awk -v n="$name" '$2 == n {print $1}' "$WORK/release/SHA256SUMS")"
    [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || fail "release $RELEASE_TAG has no digest for $name"
    actual="$(shasum -a 256 "$WORK/release/$name" | awk '{print $1}')"
    [[ "$actual" == "$expected" ]] || fail "release digest mismatch: $name got=$actual expected=$expected"
    printf 'PASS RELEASE_SHA256 tag=%s file=%s sha256=%s\n' "$RELEASE_TAG" "$name" "$actual"
  }
  verify_release_asset avari-master-amd64
  verify_release_asset avari-slave-amd64
  cp "$WORK/release/avari-master-amd64" "$WORK/avari-master"
  cp "$WORK/release/avari-slave-amd64" "$WORK/avari-slave"
  MASTER_ORIGIN="published $RELEASE_TAG"
  SLAVE_ORIGIN="published $RELEASE_TAG"
else
  printf 'BUILD local Linux amd64 Master and Slave\n'
  (cd "$ROOT/apps/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$WORK/avari-slave" ./cmd/slave)
  (cd "$ROOT/apps/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$WORK/avari-master" ./cmd/master)
  MASTER_ORIGIN="local-build"
  SLAVE_ORIGIN="local-build"
fi

for binary in avari-slave avari-master avari-cluster-ctl; do
  file "$WORK/$binary" | grep -q 'ELF 64-bit LSB executable, x86-64' || fail "$binary is not Linux amd64 ELF"
done
# Downloaded release assets are not executable; the guest runs Master from the
# read-only artifact ISO, so the mode must be fixed before the ISO is built.
chmod 0755 "$WORK/avari-slave" "$WORK/avari-master" "$WORK/avari-cluster-ctl"
SLAVE_SHA="$(shasum -a 256 "$WORK/avari-slave" | awk '{print $1}')"
MASTER_SHA="$(shasum -a 256 "$WORK/avari-master" | awk '{print $1}')"
printf 'ARTIFACT_ORIGIN master=%s slave=%s cluster_ctl=local-build\n' "$MASTER_ORIGIN" "$SLAVE_ORIGIN"
printf 'ARTIFACT_SHA256 slave_sha256=%s master_sha256=%s cluster_ctl_sha256=%s\n' \
  "$SLAVE_SHA" "$MASTER_SHA" \
  "$(shasum -a 256 "$WORK/avari-cluster-ctl" | awk '{print $1}')"

mkdir -p "$WORK/seed" "$WORK/artifacts"
cp "$WORK/avari-slave" "$WORK/avari-master" "$WORK/avari-cluster-ctl" "$WORK/artifacts/"
printf '%s\n' "$SLAVE_SHA" > "$WORK/artifacts/slave.sha256"
printf '%s\n' "$MASTER_SHA" > "$WORK/artifacts/master.sha256"
printf '%s\n' "$SLAVE_ORIGIN" > "$WORK/artifacts/slave-origin"
printf '%s\n' "$MASTER_ORIGIN" > "$WORK/artifacts/master-origin"
cp "$GATE" "$WORK/artifacts/gate-archive"
printf '%s\n' "$GATE_SHA" > "$WORK/artifacts/gate.sha256"
cp "$MITA" "$WORK/artifacts/mita.deb"
printf '%s\n' "$MITA_SHA" > "$WORK/artifacts/mita.sha256"
cp "$ROOT/scripts/test_cluster_mieru_bootstrap_ubuntu_amd64_vm_guest.sh" "$WORK/artifacts/guest-runner.sh"
cp "$ROOT/scripts/test_cluster_mieru_master_e2e.py" "$WORK/artifacts/master-e2e.py"
cp "$ROOT/scripts/test_cluster_node_add_ubuntu_amd64_https_proxy.py" "$WORK/artifacts/https-proxy.py"
chmod 0755 "$WORK/artifacts/guest-runner.sh"

cat > "$WORK/seed/meta-data" <<'EOF'
instance-id: avari-task099-mieru-e2e
local-hostname: task099-mieru-e2e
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
    ssh_authorized_keys:
      - TEST_KEY_PLACEHOLDER
runcmd:
  - [ bash, -lc, "mount -o ro /dev/sr1 /mnt || mount -o ro /dev/cdrom /mnt; exec /mnt/guest-runner.sh" ]
EOF
ssh-keygen -q -t ed25519 -N '' -f "$WORK/seed/test_ssh_key"
PUBKEY="$(cat "$WORK/seed/test_ssh_key.pub")"
sed -i '' "s|TEST_KEY_PLACEHOLDER|$PUBKEY|" "$WORK/seed/user-data"
cp "$WORK/seed/test_ssh_key" "$WORK/artifacts/test_ssh_key"

"$QEMU_IMG" create -f qcow2 -F qcow2 -b "$BASE" "$WORK/overlay.qcow2" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name cidata -o "$WORK/seed.iso" "$WORK/seed" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name ARTIFACTS -o "$WORK/artifacts.iso" "$WORK/artifacts" >/dev/null
printf 'VM_START overlay=%s mac=%s network=restricted-user-no-hostfwd timeout=%ss\n' "$WORK/overlay.qcow2" "$MAC" "$TIMEOUT_SECONDS"

set +e
timeout "$TIMEOUT_SECONDS" "$QEMU" \
  -machine q35 -cpu max -accel tcg -smp 2 -m 4096 \
  -drive if=none,id=rootdisk,format=qcow2,file="$WORK/overlay.qcow2" \
  -device virtio-blk-pci,drive=rootdisk,bootindex=0 \
  -device virtio-scsi-pci,id=scsi \
  -drive if=none,id=seed,format=raw,media=cdrom,file="$WORK/seed.iso" -device scsi-cd,drive=seed \
  -drive if=none,id=artifacts,format=raw,media=cdrom,file="$WORK/artifacts.iso" -device scsi-cd,drive=artifacts \
  -nic user,restrict=on,model=virtio-net-pci,mac="$MAC" \
  -display none -serial stdio -monitor none -no-reboot \
  2>&1 | tee "$SERIAL" >/dev/null
qemu_rc=${PIPESTATUS[0]}
set -e
printf 'QEMU_EXIT=%s\nSERIAL_LOG=%s\n' "$qemu_rc" "$SERIAL"
grep -E 'RUNNER_EXIT=|GUEST_OS=|GUEST_ARCH=|BOOTSTRAP_|MASTER_NODE_ID|NODE_ID_AFTER_REPEAT|NODE_HAS_MIERU=|INITIAL_MIERU=|KEY_|FINAL_MIERU=|MIERU_|PASS |FAIL |FAIL:|BLOCKER ' "$SERIAL" \
  | sed -E 's/((password|token|secret|SLAVE_API_KEY|ADMIN_PASSWORD|JWT_SECRET)[=: ]+)[^[:space:]]+/\1[REDACTED]/Ig' || true
[[ "$qemu_rc" != 124 ]] || fail "guest timed out; serial transcript: $SERIAL"
grep -q 'RUNNER_EXIT=0' "$SERIAL" || fail "guest failed; inspect serial transcript: $SERIAL"
grep -q 'MIERU_MASTER_E2E=PASS' "$SERIAL" || fail "guest did not report Mieru E2E PASS; serial transcript: $SERIAL"
printf 'PASS disposable Ubuntu 24 amd64 Mieru Master E2E completed.\n'
