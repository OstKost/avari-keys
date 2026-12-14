#!/usr/bin/env bash
# Disposable Ubuntu guest: real Mita behind Avari Server Gate, published or
# locally built Master/Slave with managed Mieru start, and repeat bootstrap.
set -Eeuo pipefail
umask 077

ART=/mnt
R=/run/avari-task099-mieru-smoke
mkdir -m 0700 "$R"
exec > >(tee -a /dev/console) 2>&1
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; sync; systemctl poweroff || true' EXIT

NODE_NAME="task099-mieru-smoke"
GUEST_IP=""
MASTER_PID=""
PROXY_PID=""

fail() { echo "FAIL $*"; exit 1; }
redact() {
  sed -E 's/((password|token|secret|SLAVE_API_KEY|ADMIN_PASSWORD|JWT_SECRET)[=: ]+)[^[:space:]]+/\1[REDACTED]/Ig' "$@"
}

echo "GUEST_OS=$(lsb_release -ds 2>/dev/null || head -1 /etc/os-release)"
echo "GUEST_ARCH=$(uname -m)"
[[ "$(uname -m)" == x86_64 ]] || fail "guest architecture is not x86_64"
[[ -d /run/systemd/system ]] || fail "guest systemd is not running"
mountpoint -q "$ART" || fail "artifact ISO is not mounted"

for pair in "gate.sha256:gate-archive" "mita.sha256:mita.deb" "slave.sha256:avari-slave" "master.sha256:avari-master"; do
  expected="$(cat "$ART/${pair%%:*}")"
  file="${pair##*:}"
  actual="$(sha256sum "$ART/$file" | awk '{print $1}')"
  [[ "$expected" =~ ^[0-9a-f]{64}$ && "$actual" == "$expected" ]] || fail "artifact digest mismatch: $file"
  echo "PASS GUEST_SHA256 file=$file sha256=$actual"
done
for binary in avari-master avari-cluster-ctl; do
  [[ -f "$ART/$binary" ]] || fail "missing $binary"
  file "$ART/$binary" | grep -q 'ELF 64-bit LSB executable, x86-64' || fail "$binary is not Linux amd64 ELF"
done
echo "ARTIFACTS gate=v1.1.0 mita=v3.38.0 slave=$(cat "$ART/slave-origin") master=$(cat "$ART/master-origin") cluster-ctl=local-build"

mkdir -p /etc/mita /etc/avari-keys /opt/avari-keys/mieru
cat > /etc/mita/server_config.json <<'JSON'
{"portBindings":[{"port":28443,"protocol":"TCP"}],"users":[],"loggingLevel":"INFO","mtu":1400,"dns":{"dualStack":"PREFER_IPv4"}}
JSON
chmod 0644 /etc/mita/server_config.json
dpkg -i "$ART/mita.deb" >/dev/null
systemctl stop mita.service 2>/dev/null || true
systemctl disable mita.service 2>/dev/null || true
systemctl is-active --quiet mita.service && fail "Mita did not stop before the zero-user bootstrap"
echo "PASS real Mita package installed and stopped before bootstrap"

# One-shot SSH trust is required only for cluster-ctl to reach this same guest.
mkdir -p /root/.ssh
install -m 0600 "$ART/test_ssh_key" /root/.ssh/id_ed25519
chmod 0700 /root/.ssh
ip link set dev enp0s1 up 2>/dev/null || true
GUEST_IP="$(ip -4 -o addr show scope global | awk '{sub("/.*","",$4); print $4; exit}')"
[[ -n "$GUEST_IP" ]] || fail "restricted QEMU NIC did not receive a DHCP lease"
echo "GUEST_IP=$GUEST_IP"
for _ in $(seq 1 60); do
  if systemctl is-active --quiet ssh || systemctl is-active --quiet sshd; then break; fi
  sleep 1
done
systemctl enable --now ssh
ssh-keyscan -T 5 -t ed25519 "$GUEST_IP" 2>/dev/null > /root/.ssh/known_hosts
[[ -s /root/.ssh/known_hosts ]] || fail "ssh-keyscan did not obtain the guest host key"
chmod 0600 /root/.ssh/known_hosts
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=5 "$GUEST_IP" 'printf SSH_LOOPBACK_OK' | grep -q SSH_LOOPBACK_OK \
  || fail "strict one-shot SSH handshake failed"
echo "PASS one-shot SSH key and Strict known_hosts handshake"

printf '127.0.0.1 master.task099.test mieru.task099.test\n' >> /etc/hosts
openssl req -x509 -newkey rsa:2048 -nodes -days 2 \
  -keyout "$R/master-test.key" -out "$R/master-test.crt" \
  -subj '/CN=master.task099.test' \
  -addext 'subjectAltName=DNS:master.task099.test' >/dev/null 2>&1
chmod 0600 "$R/master-test.key"

ADMIN_PASSWORD="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
JWT_SECRET="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
export ADMIN_PASSWORD
MASTER_PORT=18080 DB_PATH="$R/master.sqlite" ADMIN_USER=Forve \
  ADMIN_PASSWORD="$ADMIN_PASSWORD" JWT_SECRET="$JWT_SECRET" \
  "$ART/avari-master" >"$R/master.log" 2>&1 &
MASTER_PID=$!
python3 "$ART/https-proxy.py" --listen 127.0.0.1:18443 \
  --upstream 127.0.0.1:18080 --cert "$R/master-test.crt" \
  --key "$R/master-test.key" >"$R/proxy.log" 2>&1 &
PROXY_PID=$!
cleanup_services() {
  for pid in "$PROXY_PID" "$MASTER_PID"; do
    [[ -z "$pid" ]] || kill "$pid" 2>/dev/null || true
  done
}
trap 'rc=$?; cleanup_services; echo "RUNNER_EXIT=$rc"; sync; systemctl poweroff || true' EXIT

ready=0
for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:18080/health >/dev/null 2>&1 && \
     curl -fsS --cacert "$R/master-test.crt" https://master.task099.test:18443/health >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 1
done
[[ "$ready" == 1 ]] || { redact "$R/master.log" "$R/proxy.log"; fail "isolated Master or TLS proxy health"; }
echo "PASS isolated Master SQLite and trusted loopback TLS proxy"

export SSL_CERT_FILE="$R/master-test.crt"
export HOME=/root
export AVARI_SLAVE_BINARY="$ART/avari-slave"
export AVARI_SLAVE_SHA256="$(cat "$ART/slave.sha256")"
export AVARI_SERVER_GATE_SHA256="$(cat "$ART/gate.sha256")"

run_node_add() {
  local log="$1" rc
  exec 9<<<"$MASTER_TOKEN"
  if "$ART/avari-cluster-ctl" --node-add --host "$GUEST_IP" \
    --node-name "$NODE_NAME" --role direct --country TST \
    --domain mieru.task099.test --api-url http://127.0.0.1:8081 \
    --port-profile stealth_quic --protocols mieru \
    --master-url https://master.task099.test:18443 \
    --master-token-fd 9 \
    --server-gate-archive "$ART/gate-archive" > "$log" 2>&1; then
    rc=0
  else
    rc=$?
  fi
  exec 9<&-
  return "$rc"
}

bootstrap_with_retry() {
  local label="$1" log="$R/$1.log" attempt rc
  for attempt in 1 2; do
    if run_node_add "$log"; then rc=0; else rc=$?; fi
    [[ "$rc" == 0 ]] && { echo "BOOTSTRAP_${label}=PASS exit=0 attempt=$attempt"; return 0; }
    if [[ "$attempt" == 1 ]] && grep -q 'configure Slave API key failed: Process exited with status 7' "$log"; then
      echo "BOOTSTRAP_${label}_FIRST_ATTEMPT=FAIL transient_health_curl_exit=7"
      for _ in $(seq 1 30); do
        curl -fsS http://127.0.0.1:8081/health >/dev/null 2>&1 && break
        sleep 1
      done
      continue
    fi
    redact "$log"
    echo "GATE_UNIT_STATE=$(systemctl is-active avari-server-gate 2>/dev/null || true)"
    echo "SLAVE_UNIT_STATE=$(systemctl is-active avari-slave 2>/dev/null || true)"
    echo "MITA_UNIT_STATE=$(systemctl is-active mita 2>/dev/null || true)"
    fail "bootstrap $label failed with exit $rc"
  done
  fail "bootstrap $label retry remained unsuccessful"
}

python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" bootstrap-token
MASTER_TOKEN="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["admin_token"])' "$R/e2e-state.json")"
[[ -n "$MASTER_TOKEN" ]] || fail "bootstrap admin token is empty"

bootstrap_with_retry first
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" initial
NODE_ID_FIRST="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["node_id"])' "$R/e2e-state.json")"
echo "MASTER_NODE_ID_FIRST=$NODE_ID_FIRST"
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" create --device first

bootstrap_with_retry repeat_active
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" node-id
NODE_ID_ACTIVE="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["node_id"])' "$R/e2e-state.json")"
[[ "$NODE_ID_ACTIVE" == "$NODE_ID_FIRST" ]] || fail "repeat bootstrap changed the active-node ID"
echo "MASTER_NODE_ID_ACTIVE_REPEAT=$NODE_ID_ACTIVE"
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" verify --device first
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" revoke --device first
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" create --device second
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" revoke --device second

bootstrap_with_retry repeat_idle
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" node-id
NODE_ID_IDLE="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["node_id"])' "$R/e2e-state.json")"
[[ "$NODE_ID_IDLE" == "$NODE_ID_FIRST" ]] || fail "idle repeat bootstrap changed the node ID"
echo "MASTER_NODE_ID_IDLE_REPEAT=$NODE_ID_IDLE"
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" create --device third
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" revoke --device third
python3 "$ART/master-e2e.py" --node-name "$NODE_NAME" final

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
echo "MIERU_MASTER_E2E=PASS"
