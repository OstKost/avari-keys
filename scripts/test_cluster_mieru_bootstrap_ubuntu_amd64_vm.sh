#!/usr/bin/env bash
set -euo pipefail

# Independent Mieru cold-start smoke. Uses its own Ubuntu overlay, CIDATA and
# artifact ISO; does not change or call the shared Hysteria/VLESS runner.
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
QEMU="/opt/homebrew/bin/qemu-system-x86_64"
QEMU_IMG="/opt/homebrew/bin/qemu-img"
BASE="${AVARI_UBUNTU_AMD64_BASE:-/tmp/avari-ubuntu-noble-amd64-20260911.img}"
BASE_SHA="612b2c0cc1bc413a6cb8c38fd611794caf0f2b436c50013d8b3794db12ad7354"
GATE="${AVARI_GATE_ARCHIVE:-/tmp/avari-server-gate-v1.1.0.tar.gz}"
GATE_SHA="5fac69e2e393eef9357b43be98634fda75d4936d2913ae6096c866d7a7c8e660"
MITA="${AVARI_MITA_DEB:-/tmp/mita_3.38.0_amd64.deb}"
MITA_SHA="5170555aace38f76862541587b632d61848bba12f2e845b057977c9f9257e59a"
SLAVE="${AVARI_SLAVE_RELEASE:-/tmp/avari-slave-amd64}"
SLAVE_SHA="ffe52c9ef66d02103679d6747be1af4e8f19edc31ae19da789ad5b151709b04d"
MAC="52:54:00:99:08:52"
TIMEOUT_SECONDS=1800
MODE="--preflight"

fail() { printf 'BLOCKER: %s\n' "$*" >&2; exit 2; }
usage() {
  cat <<'EOF'
Usage: scripts/test_cluster_mieru_bootstrap_ubuntu_amd64_vm.sh [--preflight|--run]

--preflight  Check pinned local inputs and QEMU tools; do not build or boot.
--run        Verify Ubuntu, Gate v1.1.0, Mita 3.38.0 and Slave v1.18.3,
             create a private QEMU TCG overlay and run the disposable guest.
             Set AVARI_UBUNTU_AMD64_BASE, AVARI_GATE_ARCHIVE, AVARI_MITA_DEB
             and AVARI_SLAVE_RELEASE to override the local artifact paths.

The guest checks empty-users fail-closed, then creates one temporary Mieru
client only through the authenticated Slave API, tests Mita health and repeats
the embedded provision helper while comparing Gate users. This is not a Master
registration smoke and does not alter the shared node-add/VLESS runner.
EOF
}
while (($#)); do
  case "$1" in
    --help|-h) usage; exit 0 ;;
    --preflight|--run) MODE="$1"; shift ;;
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
have hdiutil
printf 'PREFLIGHT host=%s qemu=%s accel=tcg mac=%s network=restricted-user-no-hostfwd\n' \
  "$(uname -m)" "$("$QEMU" --version | head -n 1)" "$MAC"
sha_ok "$BASE_SHA" "$BASE"
sha_ok "$GATE_SHA" "$GATE"
sha_ok "$MITA_SHA" "$MITA"
sha_ok "$SLAVE_SHA" "$SLAVE"
[[ "$MODE" == --run ]] || { printf 'PREFLIGHT_ONLY=PASS VM_STARTED=no\n'; exit 0; }

have timeout
have python3
have file
WORK="$(mktemp -d /tmp/avari-mieru-bootstrap.XXXXXX)"
VM_PID=""
SERIAL="/tmp/avari-mieru-bootstrap-$(date +%Y%m%d-%H%M%S).serial.log"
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

mkdir -p "$WORK/seed" "$WORK/artifacts"
file "$SLAVE" | grep -q 'ELF 64-bit LSB executable, x86-64' || fail "Slave release is not Linux amd64 ELF"
printf '%s\n' "$SLAVE_SHA" > "$WORK/artifacts/slave.sha256"
cp "$GATE" "$WORK/artifacts/gatearchive.tgz"
cp "$MITA" "$WORK/artifacts/mita.deb"
printf '%s\n' "$GATE_SHA" > "$WORK/artifacts/gate.sha256"
printf '%s\n' "$MITA_SHA" > "$WORK/artifacts/mita.sha256"
cp "$ROOT/deploy/cluster-ctl/internal/bootstrap/testdata/mieru_provision.py" "$WORK/artifacts/mieru_provision.py"
cp "$ROOT/scripts/test_cluster_mieru_bootstrap_linux_guest.py" "$WORK/artifacts/guest-smoke.py"
cp "$SLAVE" "$WORK/artifacts/slave-linux-amd64"

cat > "$WORK/seed/meta-data" <<'EOF'
instance-id: avari-task099-mieru-smoke
local-hostname: task099-mieru-smoke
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
  - [ bash, -lc, "mount -o ro LABEL=ARTIFACTS /mnt || { echo 'FAIL could not mount ARTIFACTS ISO'; exit 1; }; exec /mnt/guest-runner.sh" ]
EOF
cat > "$WORK/artifacts/guest-runner.sh" <<'GUEST'
#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
ART=/mnt
R=/run/avari-task099-mieru-smoke
mkdir -m 0700 "$R"
exec > >(tee -a /dev/console) 2>&1
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; sync; systemctl poweroff || true' EXIT

if command -v lsb_release >/dev/null 2>&1; then
  GUEST_OS="$(lsb_release -ds)"
else
  . /etc/os-release
  GUEST_OS="$PRETTY_NAME"
fi
echo "GUEST_OS=$GUEST_OS"
echo "GUEST_ARCH=$(uname -m)"
[[ "$(uname -m)" == x86_64 ]] || { echo "FAIL guest architecture is not x86_64"; exit 1; }
[[ -d /run/systemd/system ]] || { echo "FAIL guest systemd is not running"; exit 1; }
mountpoint -q "$ART" || { echo "FAIL artifact ISO is not mounted"; exit 1; }
for pair in "gate.sha256:gatearchive.tgz" "mita.sha256:mita.deb" "slave.sha256:slave-linux-amd64"; do
  expected="$(echo "$pair" | cut -d: -f1 | xargs -I{} cat "$ART/{}")"
  file="$(echo "$pair" | cut -d: -f2)"
  [[ -f "$ART/$file" ]] || { echo "FAIL missing artifact file $file"; ls -la "$ART"; exit 1; }
  actual="$(sha256sum "$ART/$file" | awk '{print $1}')"
  [[ "$expected" =~ ^[0-9a-f]{64}$ && "$actual" == "$expected" ]] || { echo "FAIL guest digest $file"; exit 1; }
  echo "PASS GUEST_SHA256 file=$file sha256=$actual"
done
echo "ARTIFACT_VERSIONS gate=v1.1.0 mita=v3.38.0 slave=v1.18.3"

mkdir -p /etc/mita /etc/avari-keys /opt/avari-keys/mieru
cat > /etc/mita/server_config.json <<'JSON'
{"portBindings":[{"port":28443,"protocol":"TCP"}],"users":[],"loggingLevel":"INFO","mtu":1400,"dns":{"dualStack":"PREFER_IPv4"}}
JSON
chmod 0644 /etc/mita/server_config.json
dpkg -i "$ART/mita.deb"
systemctl stop mita.service 2>/dev/null || true
systemctl disable mita.service 2>/dev/null || true
systemctl is-active --quiet mita.service && { echo "FAIL Mita did not stop before empty-users scenario"; exit 1; }

mkdir "$R/gate"
tar -xzf "$ART/gatearchive.tgz" -C "$R/gate"
install -m 0755 "$R/gate/avari-server-gate" /usr/local/bin/avari-server-gate
install -m 0644 "$R/gate/avari-server-gate.service" /etc/systemd/system/avari-server-gate.service
install -m 0755 "$ART/slave-linux-amd64" /usr/local/bin/avari-slave
python3 - <<'PY'
import pathlib,secrets
p=pathlib.Path("/etc/avari-keys/slave.env")
p.write_text("\n".join([
    "SLAVE_API_KEY="+secrets.token_hex(32),
    "SLAVE_HOST=127.0.0.1",
    "SLAVE_PORT=8081",
    "AWG_USE_MOCK=1",
    "HYSTERIA_ENABLED=false",
    "MIERU_ENABLED=1",
    "MIERU_SERVER=mieru-smoke.invalid",
    "MIERU_PORT=28443",
    "MIERU_ADMIN_URL=http://127.0.0.1:9081/v1",
    "MIERU_TOKEN_PATH=/etc/avari-server-gate/token",
    "MIERU_CONFIG_PATH=/etc/mita/server_config.json",
    "MIERU_USERS_PATH=/opt/avari-keys/mieru/users.json",
    "UPDATE_STATE_PATH=/run/avari-task099-mieru-smoke/update-state.json",
    "FIREWALL_STATE_PATH=/run/avari-task099-mieru-smoke/firewall.json",
])+"\n")
p.chmod(0o600)
PY
cat > /etc/systemd/system/avari-slave-mieru-smoke.service <<'UNIT'
[Unit]
Description=Disposable TASK-099 Mieru Smoke Slave
After=network.target avari-server-gate.service

[Service]
Type=simple
EnvironmentFile=/etc/avari-keys/slave.env
ExecStart=/usr/local/bin/avari-slave
Restart=on-failure
RestartSec=1

[Install]
WantedBy=multi-user.target
UNIT
chmod 0644 /etc/systemd/system/avari-slave-mieru-smoke.service
/usr/local/bin/avari-server-gate setup --no-tui
systemctl daemon-reload
systemctl enable --now avari-slave-mieru-smoke.service
ready=0
for _ in $(seq 1 60); do
  if python3 -c 'import urllib.request; urllib.request.urlopen("http://127.0.0.1:8081/health",timeout=2).read()' 2>/dev/null; then ready=1; break; fi
  sleep 1
done
[[ "$ready" == 1 ]] || { echo "FAIL disposable Slave health never became ready"; systemctl status avari-slave-mieru-smoke.service --no-pager || true; exit 1; }
echo "PASS isolated Gate, packaged Mita and released Slave are ready"
python3 "$ART/guest-smoke.py" --provision-script "$ART/mieru_provision.py"
systemctl stop avari-server-gate.service
python3 - <<'PY'
import json, urllib.error, urllib.request
try:
    urllib.request.urlopen("http://127.0.0.1:9081/v1/status", timeout=5).close()
except urllib.error.HTTPError:
    raise SystemExit("FAIL Gate API is still listening")
except urllib.error.URLError:
    pass
else:
    raise SystemExit("FAIL Gate API remains available")
with urllib.request.urlopen("http://127.0.0.1:8081/health", timeout=5) as response:
    if json.load(response).get("mieru_available", False) is not False:
        raise SystemExit("FAIL Slave reported Mieru available while Gate API was down")
print("MIERU_HEALTH=PASS gate_api=unreachable slave_mieru_available=false")
PY
echo "MIERU_GUEST_SMOKE=PASS"
GUEST
chmod 0755 "$WORK/artifacts/guest-runner.sh"

"$QEMU_IMG" create -f qcow2 -F qcow2 -b "$BASE" "$WORK/overlay.qcow2" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name cidata -o "$WORK/seed.iso" "$WORK/seed" >/dev/null
hdiutil makehybrid -iso -joliet -default-volume-name ARTIFACTS -o "$WORK/artifacts.iso" "$WORK/artifacts" >/dev/null
printf 'VM_START overlay=%s mac=%s network=restricted-user-no-hostfwd timeout=%ss\n' "$WORK/overlay.qcow2" "$MAC" "$TIMEOUT_SECONDS"
set +e
set -o pipefail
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
qemu_rc=$?
set +o pipefail
set -e
printf 'QEMU_EXIT=%s\nSERIAL_LOG=%s\n' "$qemu_rc" "$SERIAL"
grep -E 'RUNNER_EXIT=|EMPTY_USERS=|MASTER_REGISTRATION=|SEEDED_USER=|MITA_START=|REPEAT=|CLEANUP=|MIERU_GUEST_SMOKE=|GUEST_OS=|GUEST_ARCH=|PASS |FAIL |BLOCKER ' "$SERIAL" || true
[[ "$qemu_rc" != 124 ]] || fail "guest timed out; serial transcript: $SERIAL"
grep -q 'RUNNER_EXIT=0' "$SERIAL" || fail "guest failed; inspect serial transcript: $SERIAL"
grep -q 'MIERU_GUEST_SMOKE=PASS' "$SERIAL" || fail "guest did not report smoke PASS; serial transcript: $SERIAL"
printf 'PASS disposable Ubuntu 24 amd64 Mieru smoke completed.\n'
