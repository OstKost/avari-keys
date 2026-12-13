#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

ART=/mnt
G=/run/avari-task099
mkdir -m 0700 "$G"
exec > >(tee -a /dev/console) 2>&1
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; sync; shutdown -h now || true' EXIT

echo "GUEST_OS=$(lsb_release -ds 2>/dev/null || cat /etc/os-release | head -1)"
echo "GUEST_ARCH=$(uname -m)"
[[ "$(uname -m)" == x86_64 ]] || { echo "FAIL expected x86_64 guest"; exit 1; }
[[ -d /run/systemd/system ]] || { echo "FAIL systemd is not running"; exit 1; }
mountpoint -q "$ART" || { echo "FAIL artifact ISO not mounted at $ART"; exit 1; }
echo "ARTIFACTS=$(find "$ART" -maxdepth 1 -type f -print | sort | sed 's#^/mnt/##' | tr '\n' ' ')"
GATE_SHA="$(cat "$ART/gate.sha256")"
GATE_CLASS="$(cat "$ART/gate.class")"
[[ "$GATE_SHA" =~ ^[0-9a-f]{64}$ ]] || { echo "FAIL staged Gate SHA-256 metadata invalid"; exit 1; }
GATE_ACTUAL="$(sha256sum "$ART/gate-archive" | awk '{print $1}')"
[[ "$GATE_ACTUAL" == "$GATE_SHA" ]] || { echo "FAIL staged Gate archive SHA-256 mismatch"; exit 1; }
echo "GATE_ARTIFACT_CLASS=$GATE_CLASS SHA256=$GATE_ACTUAL"

mkdir -p /root/.ssh
install -m 0600 "$ART/test_ssh_key" /root/.ssh/id_ed25519
chmod 0700 /root/.ssh
ip link set dev enp0s1 up 2>/dev/null || true
GUEST_IP="$(ip -4 -o addr show scope global | awk '{sub("/.*","",$4); print $4; exit}')"
[[ -n "$GUEST_IP" ]] || { echo "FAIL restricted QEMU NIC did not receive DHCP lease"; ip addr; exit 1; }
echo "GUEST_IP=$GUEST_IP"

# Make SSH host trust ephemeral and self-contained in this VM.
for _ in $(seq 1 60); do
  if systemctl is-active --quiet ssh || systemctl is-active --quiet sshd; then break; fi
  sleep 1
done
systemctl enable --now ssh
mkdir -p /root/.ssh
chmod 0700 /root/.ssh
ssh-keyscan -T 5 -t ed25519 "$GUEST_IP" 2>/dev/null > /root/.ssh/known_hosts
[[ -s /root/.ssh/known_hosts ]] || { echo "FAIL ssh-keyscan did not obtain guest host key"; exit 1; }
chmod 0600 /root/.ssh/known_hosts
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=5 "$GUEST_IP" 'printf SSH_LOOPBACK_OK' | grep -q SSH_LOOPBACK_OK
echo "PASS one-shot SSH key and Strict known_hosts handshake"

mkdir -p /usr/local/bin
install -m 0755 "$ART/hysteria-linux-amd64" /usr/local/bin/hysteria
HY2_SHA="$(sha256sum /usr/local/bin/hysteria | awk '{print $1}')"
[[ "$HY2_SHA" == fc25edff9948708cb00a4ff01f3bccde677660aca050133bb1ad46c6860362d2 ]] || { echo "FAIL Hysteria artifact digest mismatch"; exit 1; }
echo "PASS official Hysteria v2.14.0 Linux amd64 digest=$HY2_SHA"

# The bootstrap assumes a preinstalled Hysteria systemd unit when asking Gate
# to write config and restart it. Seed only that inert test unit; Gate performs
# the real config write/restart during node-add. Refuse an existing unit.
HY2_LOAD_STATE="$(systemctl show hysteria-server.service -p LoadState --value 2>/dev/null || true)"
[[ "$HY2_LOAD_STATE" == not-found ]] || { echo "FAIL unexpected pre-existing hysteria-server unit state=$HY2_LOAD_STATE"; exit 1; }
mkdir -p /etc/hysteria
cat > /etc/systemd/system/hysteria-server.service <<'UNIT'
[Unit]
Description=Hysteria 2 Server Service (disposable TASK-099 test)
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=/etc/hysteria
ExecStart=/usr/local/bin/hysteria server -c /etc/hysteria/config.yaml
Restart=on-failure
RestartSec=5
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable hysteria-server.service >/dev/null
echo "PASS seeded inert Hysteria test unit; LoadState=$HY2_LOAD_STATE; config/restart remains Gate-managed"

mkdir -p "$G" /etc/hosts.d
printf '127.0.0.1 master.task099.test hysteria.task099.test\n' >> /etc/hosts
openssl req -x509 -newkey rsa:2048 -nodes -days 2 \
  -keyout "$G/master-test.key" -out "$G/master-test.crt" \
  -subj '/CN=master.task099.test' \
  -addext 'subjectAltName=DNS:master.task099.test' >/dev/null 2>&1
openssl req -x509 -newkey rsa:2048 -nodes -days 2 \
  -keyout "$G/hysteria-test.key" -out "$G/hysteria-test.crt" \
  -subj '/CN=hysteria.task099.test' \
  -addext 'subjectAltName=DNS:hysteria.task099.test' >/dev/null 2>&1
chmod 0600 "$G"/*.key

ADMIN_PASSWORD="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
JWT_SECRET="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
MASTER_PORT=18080 DB_PATH="$G/master.sqlite" ADMIN_USER=Forve \
  ADMIN_PASSWORD="$ADMIN_PASSWORD" JWT_SECRET="$JWT_SECRET" \
  /mnt/avari-master >"$G/master.log" 2>&1 &
MASTER_PID=$!
python3 /mnt/https-proxy.py --listen 127.0.0.1:18443 \
  --upstream 127.0.0.1:18080 --cert "$G/master-test.crt" \
  --key "$G/master-test.key" >"$G/proxy.log" 2>&1 &
PROXY_PID=$!
TARGET_PID=""
QUIC_CLIENT_PID=""
cleanup_services() {
  for pid in "$QUIC_CLIENT_PID" "$TARGET_PID" "$PROXY_PID" "$MASTER_PID"; do
    [[ -z "$pid" ]] || kill "$pid" 2>/dev/null || true
  done
}
trap 'rc=$?; cleanup_services; echo "RUNNER_EXIT=$rc"; sync; shutdown -h now || true' EXIT
ready=0
for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:18080/health >/dev/null && \
     curl -fsS --cacert "$G/master-test.crt" https://master.task099.test:18443/health >/dev/null; then ready=1; break; fi
  sleep 1
done
[[ "$ready" == 1 ]] || { echo "FAIL isolated Master or TLS proxy health"; cat "$G/master.log" "$G/proxy.log"; exit 1; }
echo "PASS isolated Master SQLite and trusted loopback TLS reverse proxy"

# --check is observational only; it runs before provisioning and has no --apply.
set +e
/mnt/avari-cluster-ctl --check --host "$GUEST_IP" --role direct \
  --port-profile classic_awg --protocols hysteria2 --json > "$G/preflight.json" 2>&1
PREFLIGHT_RC=$?
set -e
echo "PREFLIGHT_EXIT=$PREFLIGHT_RC"
cat "$G/preflight.json"
echo "PASS cluster-ctl --check --json completed without --apply; status=$PREFLIGHT_RC"

export SSL_CERT_FILE="$G/master-test.crt"
export HOME=/root
export AVARI_SLAVE_BINARY=/mnt/avari-slave
if [[ "$GATE_CLASS" == LOCAL_STAGED_BUILD_NOT_RELEASE ]]; then
  export AVARI_SERVER_GATE_SHA256="$GATE_SHA"
fi
exec 3<<<"$ADMIN_PASSWORD"
set +e
/mnt/avari-cluster-ctl --node-add --host "$GUEST_IP" \
  --node-name task099-hysteria-smoke --role direct --country TST \
  --domain hysteria.task099.test --api-url http://127.0.0.1:8081 \
  --port-profile classic_awg --protocols hysteria2 \
  --master-url https://master.task099.test:18443 \
  --master-user Forve --master-password-fd 3 \
  --server-gate-archive /mnt/gate-archive \
  --hysteria-cert-path "$G/hysteria-test.crt" \
  --hysteria-key-path "$G/hysteria-test.key" \
  --hysteria-sha256 "$HY2_SHA" > "$G/node-add.log" 2>&1
NODE_RC=$?
set -e
if [[ "$NODE_RC" != 0 ]] && grep -q 'configure Slave API key failed: Process exited with status 7' "$G/node-add.log"; then
  echo "NODE_ADD_FIRST_ATTEMPT=FAIL transient_health_curl_exit=7"
  ready=0
  for _ in $(seq 1 30); do
    if curl -fsS http://127.0.0.1:8081/health > "$G/slave-health-retry.json" 2>/dev/null; then ready=1; break; fi
    sleep 1
  done
  if [[ "$ready" == 1 ]]; then
    echo "PASS Slave health became ready after first start; retrying identical node-add with checksum verification enabled"
    exec 4<<<"$ADMIN_PASSWORD"
    set +e
    /mnt/avari-cluster-ctl --node-add --host "$GUEST_IP" \
      --node-name task099-hysteria-smoke --role direct --country TST \
      --domain hysteria.task099.test --api-url http://127.0.0.1:8081 \
      --port-profile classic_awg --protocols hysteria2 \
      --master-url https://master.task099.test:18443 \
      --master-user Forve --master-password-fd 4 \
      --server-gate-archive /mnt/gate-archive \
      --hysteria-cert-path "$G/hysteria-test.crt" \
      --hysteria-key-path "$G/hysteria-test.key" \
      --hysteria-sha256 "$HY2_SHA" > "$G/node-add-retry.log" 2>&1
    NODE_RC=$?
    set -e
    if [[ "$NODE_RC" == 0 ]]; then
      echo "NODE_ADD_RETRY=PASS exit=0"
    else
      echo "NODE_ADD_RETRY=FAIL exit=$NODE_RC"
      sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' "$G/node-add-retry.log"
    fi
  else
    echo "FAIL Slave health did not become ready after first start"
  fi
fi
if [[ "$NODE_RC" != 0 ]]; then
  echo "NODE_ADD_RESULT=FAIL exit=$NODE_RC"
  sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' "$G/node-add.log"
  echo "GATE_UNIT_STATE=$(systemctl is-active avari-server-gate 2>/dev/null || true)"
  ss -ltnp '( sport = :9081 )' 2>/dev/null || true
  echo "SLAVE_UNIT_STATE=$(systemctl is-active avari-slave 2>/dev/null || true)"
  systemctl show avari-slave.service -p LoadState -p ActiveState -p SubState 2>/dev/null || true
  ss -ltnp '( sport = :8081 )' 2>/dev/null || true
  curl -sS -o "$G/slave-health-failure.json" -w 'SLAVE_HEALTH_HTTP=%{http_code}\n' \
    http://127.0.0.1:8081/health || true
  if [[ -s /etc/avari-server-gate/token ]]; then
    GATE_TOKEN="$(cat /etc/avari-server-gate/token)"
    curl -sS -o "$G/gate-capabilities.json" -w 'GATE_CAPABILITIES_AUTH_HTTP=%{http_code}\n' \
      -H "Authorization: Bearer $GATE_TOKEN" http://127.0.0.1:9081/v1/capabilities || true
    curl -sS -o "$G/gate-hysteria-config.json" -w 'GATE_HYSTERIA_CONFIG_HTTP=%{http_code}\n' \
      -H "Authorization: Bearer $GATE_TOKEN" http://127.0.0.1:9081/v1/hysteria/config || true
    unset GATE_TOKEN
  else
    echo "GATE_TOKEN_FILE=missing"
  fi
  [[ ! -s "$G/gate-capabilities.json" ]] || cat "$G/gate-capabilities.json"
  [[ ! -s "$G/gate-hysteria-config.json" ]] || cat "$G/gate-hysteria-config.json"
  systemctl show hysteria-server.service -p LoadState -p ActiveState -p SubState 2>/dev/null || true
  cat "$G/preflight.json"
  exit "$NODE_RC"
fi
[[ "$NODE_RC" == 0 ]] || { echo "FAIL node-add retry remained unsuccessful"; exit "$NODE_RC"; }
echo "NODE_ADD_RESULT=PASS exit=0"
grep -E '^\[[^]]+\] ' "$G/node-add.log" || true
ADMIN_PASSWORD="$ADMIN_PASSWORD" python3 -c 'import json,os,sys; json.dump({"username":"Forve","password":os.environ["ADMIN_PASSWORD"]},open(sys.argv[1],"w",encoding="utf-8"))' "$G/admin-login.json"
curl -fsS --cacert "$G/master-test.crt" -H 'Content-Type: application/json' \
  --data-binary @"$G/admin-login.json" \
  https://master.task099.test:18443/api/v1/auth/login > "$G/admin-login-response.json"
ADMIN_TOKEN="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("token",""))' "$G/admin-login-response.json")"
[[ -n "$ADMIN_TOKEN" ]] || { echo "FAIL test Master admin login"; exit 1; }
printf 'Authorization: Bearer %s\n' "$ADMIN_TOKEN" > "$G/admin.header"
unset ADMIN_TOKEN
ADMIN_HEADER="@$G/admin.header"
curl -fsS --cacert "$G/master-test.crt" -H "$ADMIN_HEADER" \
  https://master.task099.test:18443/api/v1/admin/nodes > "$G/nodes.json"
NODE_ID="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); rows=d if isinstance(d,list) else d.get("nodes",[]); found=[x for x in rows if x.get("name")=="task099-hysteria-smoke"]; print(found[0].get("id","") if len(found)==1 else "")' "$G/nodes.json")"
[[ -n "$NODE_ID" ]] || { echo "FAIL expected one registered Master node"; exit 1; }
echo "MASTER_NODE_ID_FIRST=$NODE_ID"

# Create a disposable user and a Master-issued Hysteria credential. Secrets are
# kept in root-only files and are never printed or placed in curl arguments.
TEST_USER="task099-hysteria"
TEST_USER_PASSWORD="$(python3 -c 'import secrets; print(secrets.token_urlsafe(24))')"
TEST_USER_PASSWORD="$TEST_USER_PASSWORD" TEST_USER="$TEST_USER" \
  python3 -c 'import json,os,sys; json.dump({"username":os.environ["TEST_USER"],"password":os.environ["TEST_USER_PASSWORD"]},open(sys.argv[1],"w",encoding="utf-8"))' "$G/user-register.json"
register_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/user-register-response.json" -w '%{http_code}' \
  -H 'Content-Type: application/json' --data-binary @"$G/user-register.json" \
  https://master.task099.test:18443/api/v1/auth/register)"
[[ "$register_code" == 201 ]] || { echo "FAIL test-user registration HTTP=$register_code"; exit 1; }
curl -fsS --cacert "$G/master-test.crt" -H "$ADMIN_HEADER" \
  https://master.task099.test:18443/api/v1/admin/users > "$G/users.json"
USER_ID="$(python3 -c 'import json,sys; rows=json.load(open(sys.argv[1])); print(next((str(u["id"]) for u in rows if u.get("username")==sys.argv[2]),""))' "$G/users.json" "$TEST_USER")"
[[ -n "$USER_ID" ]] || { echo "FAIL test user not found through Master API"; exit 1; }
activate_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/activate.json" -w '%{http_code}' \
  -H "$ADMIN_HEADER" -X POST "https://master.task099.test:18443/api/v1/admin/users/$USER_ID/activate")"
[[ "$activate_code" == 200 ]] || { echo "FAIL test-user activation HTTP=$activate_code"; exit 1; }
curl -fsS --cacert "$G/master-test.crt" -H 'Content-Type: application/json' \
  --data-binary @"$G/user-register.json" \
  https://master.task099.test:18443/api/v1/auth/login > "$G/user-login-response.json"
USER_TOKEN="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("token",""))' "$G/user-login-response.json")"
[[ -n "$USER_TOKEN" ]] || { echo "FAIL test-user login"; exit 1; }
printf 'Authorization: Bearer %s\n' "$USER_TOKEN" > "$G/user.header"
unset USER_TOKEN TEST_USER_PASSWORD
python3 - "$G/key-request.json" "$NODE_ID" <<'PY'
import json,sys
json.dump({'node_id':int(sys.argv[2]),'device_name':'task099-quic-smoke','protocol':'hysteria2'},open(sys.argv[1],'w',encoding='utf-8'))
PY
key_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/key-response.json" -w '%{http_code}' \
  -H "@$G/user.header" -H 'Content-Type: application/json' --data-binary @"$G/key-request.json" \
  https://master.task099.test:18443/api/v1/keys)"
[[ "$key_code" == 201 ]] || { echo "FAIL Hysteria key creation HTTP=$key_code"; exit 1; }
python3 - "$G/key-response.json" "$G/hysteria-client.yaml" "$G/hysteria-test.crt" <<'PY'
import json,sys
import re
from urllib.parse import unquote,urlsplit,parse_qs
r=json.load(open(sys.argv[1])); raw=r.get('vpn_uri',''); u=urlsplit(raw)
credential=unquote(u.username or u.password or '')
uri_ok=u.scheme=='hysteria2' and bool(credential) and bool(u.hostname) and bool(u.port)
print('HYSTERIA_PROFILE_FIELDS='+','.join(sorted(r.keys())))
print('HYSTERIA_PROFILE_PROTOCOL='+str(r.get('protocol','')))
print('HYSTERIA_PROFILE_URI_VALID='+str(uri_ok).lower())
print('HYSTERIA_PROFILE_URI_SCHEME='+u.scheme)
print('HYSTERIA_PROFILE_URI_HAS_CREDENTIALS='+str(bool(credential)).lower())
print('HYSTERIA_PROFILE_URI_HOST='+str(u.hostname or ''))
print('HYSTERIA_PROFILE_URI_PORT='+str(u.port or ''))
if uri_ok:
    host,port,password=u.hostname,u.port,credential
    sni=parse_qs(u.query).get('sni',[host])[0]
    print('HYSTERIA_CLIENT_SOURCE=Master vpn_uri')
else:
    # Keep the real Master API result as the credential source if this build
    # omits vpn_uri but still returns the exact Slave-generated client config.
    cfg=r.get('config','')
    values={}
    for line in cfg.splitlines():
        m=re.match(r'^\s*(server|auth|sni):\s*["\']?([^"\']+?)["\']?\s*$',line)
        if m: values[m.group(1)]=m.group(2)
    server=values.get('server',''); password=values.get('auth','')
    if r.get('protocol')!='hysteria2' or not server or not password:
        raise SystemExit('FAIL Master response lacks usable Hysteria2 URI and config credentials')
    host,sep,port_text=server.rpartition(':')
    if not sep or not port_text.isdigit(): raise SystemExit('FAIL Master profile config server endpoint invalid')
    port=int(port_text); sni=values.get('sni',host)
    print('HYSTERIA_CLIENT_SOURCE=Master config')
def q(v): return json.dumps(v)
text='server: '+q(host+':'+str(port))+'\nauth: '+q(password)+'\ntls:\n  sni: '+q(sni)+'\n  insecure: false\n  ca: '+q(sys.argv[3])+'\nsocks5:\n  listen: "127.0.0.1:21080"\n  disableUDP: true\n'
open(sys.argv[2],'w',encoding='utf-8').write(text)
PY
cat > "$G/http-target.py" <<'PY'
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
class H(BaseHTTPRequestHandler):
    def do_GET(self):
        b=b'local-hysteria-target'; self.send_response(200); self.send_header('Content-Length',str(len(b))); self.end_headers(); self.wfile.write(b)
    def log_message(self,*a): pass
ThreadingHTTPServer(('127.0.0.1',18081),H).serve_forever()
PY
python3 "$G/http-target.py" > "$G/target.log" 2>&1 &
TARGET_PID=$!
sleep 1
probe_real_quic() {
  label="$1"
  if [[ -n "$QUIC_CLIENT_PID" ]]; then kill "$QUIC_CLIENT_PID" 2>/dev/null || true; wait "$QUIC_CLIENT_PID" 2>/dev/null || true; fi
  /usr/local/bin/hysteria client -c "$G/hysteria-client.yaml" >"$G/hysteria-client.log" 2>&1 &
  QUIC_CLIENT_PID=$!
  listener=0
  for _ in $(seq 1 20); do
    if ss -ltn '( sport = :21080 )' | grep -q 21080; then listener=1; break; fi
    kill -0 "$QUIC_CLIENT_PID" 2>/dev/null || break
    sleep 1
  done
  [[ "$listener" == 1 ]] || { echo "FAIL QUIC client SOCKS listener $label"; cat "$G/hysteria-client.log"; return 1; }
  body="$(curl --fail --silent --show-error --max-time 15 --socks5-hostname 127.0.0.1:21080 http://127.0.0.1:18081)" || { echo "FAIL real QUIC proxied HTTP GET $label"; cat "$G/hysteria-client.log"; return 1; }
  [[ "$body" == local-hysteria-target ]] || { echo "FAIL unexpected proxied response $label"; return 1; }
  echo "PASS real Hysteria QUIC SOCKS GET $label"
}
probe_real_quic before-repeat

# Idempotency: rerun the same selected Hysteria bootstrap against the same
# guest hostname and Master, then assert Master kept its original numeric ID.
exec 4<<<"$ADMIN_PASSWORD"
set +e
/mnt/avari-cluster-ctl --node-add --host "$GUEST_IP" \
  --node-name task099-hysteria-smoke --role direct --country TST \
  --domain hysteria.task099.test --api-url http://127.0.0.1:8081 \
  --port-profile classic_awg --protocols hysteria2 \
  --master-url https://master.task099.test:18443 \
  --master-user Forve --master-password-fd 4 \
  --server-gate-archive /mnt/gate-archive \
  --hysteria-cert-path "$G/hysteria-test.crt" \
  --hysteria-key-path "$G/hysteria-test.key" \
  --hysteria-sha256 "$HY2_SHA" > "$G/node-add-repeat.log" 2>&1
REPEAT_RC=$?
set -e
[[ "$REPEAT_RC" == 0 ]] || { echo "NODE_ADD_REPEAT=FAIL exit=$REPEAT_RC"; sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' "$G/node-add-repeat.log"; exit "$REPEAT_RC"; }
echo "NODE_ADD_REPEAT=PASS exit=0"
curl -fsS --cacert "$G/master-test.crt" -H "$ADMIN_HEADER" \
  https://master.task099.test:18443/api/v1/admin/nodes > "$G/nodes-repeat.json"
NODE_ID_REPEAT="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); rows=d if isinstance(d,list) else d.get("nodes",[]); found=[x for x in rows if x.get("name")=="task099-hysteria-smoke"]; print(found[0].get("id","") if len(found)==1 else "")' "$G/nodes-repeat.json")"
[[ "$NODE_ID_REPEAT" == "$NODE_ID" ]] || { echo "FAIL Master node ID changed first=$NODE_ID second=$NODE_ID_REPEAT"; exit 1; }
echo "MASTER_NODE_ID_SECOND=$NODE_ID_REPEAT"
probe_real_quic after-repeat
curl -fsS http://127.0.0.1:8081/health > "$G/slave-health.json"
python3 - "$G/slave-health.json" <<'PY'
import json,sys
h=json.load(open(sys.argv[1]))
if h.get('hysteria_available') is not True:
    raise SystemExit('FAIL Slave /health hysteria_available is not true')
print('PASS Slave /health hysteria_available=true')
PY
systemctl is-active --quiet hysteria-server
systemctl is-active --quiet avari-slave
ss -lun '( sport = :8443 )' | grep -q 8443 || { echo "FAIL Hysteria UDP listener 8443 missing"; exit 1; }
echo "PASS Hysteria systemd service and UDP listener active"
