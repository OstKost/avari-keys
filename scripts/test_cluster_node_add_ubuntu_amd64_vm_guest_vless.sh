#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

ART=/mnt
G=/run/avari-task099-vless
mkdir -m 0700 "$G"
exec > >(tee -a /dev/console) 2>&1
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; sync; shutdown -h now || true' EXIT

echo "GUEST_OS=$(lsb_release -ds 2>/dev/null || cat /etc/os-release | head -1)"
echo "GUEST_ARCH=$(uname -m)"
[[ "$(uname -m)" == x86_64 ]] || { echo "FAIL expected x86_64 guest"; exit 1; }
[[ -d /run/systemd/system ]] || { echo "FAIL systemd is not running"; exit 1; }
mountpoint -q "$ART" || { echo "FAIL artifact ISO not mounted at $ART"; exit 1; }
PROTOCOL_CASE="$(cat "$ART/protocol-case")"
[[ "$PROTOCOL_CASE" == vless || "$PROTOCOL_CASE" == hysteria2+vless ]] || { echo "FAIL unsupported protocol case for VLESS guest runner"; exit 1; }
HAS_HYSTERIA=false
[[ "$PROTOCOL_CASE" != hysteria2+vless ]] || HAS_HYSTERIA=true
GATE_SHA="$(cat "$ART/gate.sha256")"
GATE_CLASS="$(cat "$ART/gate.class")"
XRAY_SHA="$(cat "$ART/xray.sha256")"
VLESS_PROBE_SHA="$(cat "$ART/vless-probe.sha256")"
VLESS_PORT="$(cat "$ART/vless-port")"
VLESS_SNI="$(cat "$ART/vless-sni")"
[[ "$GATE_SHA" =~ ^[0-9a-f]{64}$ && "$XRAY_SHA" =~ ^[0-9a-f]{64}$ && "$VLESS_PROBE_SHA" =~ ^[0-9a-f]{64}$ ]] || { echo "FAIL artifact digest metadata invalid"; exit 1; }
[[ "$VLESS_PORT" =~ ^[0-9]+$ ]] && ((VLESS_PORT >= 1024 && VLESS_PORT <= 65535)) || { echo "FAIL VLESS port metadata invalid"; exit 1; }
[[ "$VLESS_SNI" =~ ^[A-Za-z0-9.-]+$ && "$VLESS_SNI" == *.* ]] || { echo "FAIL VLESS SNI metadata invalid"; exit 1; }
GATE_ACTUAL="$(sha256sum "$ART/gate-archive" | awk '{print $1}')"
XRAY_ACTUAL="$(sha256sum "$ART/xray-linux-amd64" | awk '{print $1}')"
VLESS_PROBE_ACTUAL="$(sha256sum "$ART/vless-probe-linux-amd64" | awk '{print $1}')"
[[ "$GATE_ACTUAL" == "$GATE_SHA" ]] || { echo "FAIL staged Gate archive SHA-256 mismatch"; exit 1; }
[[ "$XRAY_ACTUAL" == "$XRAY_SHA" ]] || { echo "FAIL official Xray ELF SHA-256 mismatch"; exit 1; }
[[ "$VLESS_PROBE_ACTUAL" == "$VLESS_PROBE_SHA" ]] || { echo "FAIL VLESS helper ELF SHA-256 mismatch"; exit 1; }
echo "GATE_ARTIFACT_CLASS=$GATE_CLASS SHA256=$GATE_ACTUAL"
echo "XRAY_ARTIFACT_CLASS=OFFICIAL_XTLS_RELEASE_v26.11.9 SHA256=$XRAY_ACTUAL"
echo "VLESS_HELPER_ARTIFACT_CLASS=LOCAL_TEST_ONLY SHA256=$VLESS_PROBE_ACTUAL"
echo "PROTOCOL_CASE=$PROTOCOL_CASE VLESS_PORT=$VLESS_PORT VLESS_SNI=$VLESS_SNI"
HY2_SHA=""
if [[ "$HAS_HYSTERIA" == true ]]; then
  HY2_SHA="$(cat "$ART/hysteria.sha256")"
  HY2_ACTUAL="$(sha256sum "$ART/hysteria-linux-amd64" | awk '{print $1}')"
  [[ "$HY2_SHA" == "$HY2_ACTUAL" && "$HY2_SHA" == fc25edff9948708cb00a4ff01f3bccde677660aca050133bb1ad46c6860362d2 ]] || { echo "FAIL combined-case Hysteria artifact digest mismatch"; exit 1; }
  echo "HYSTERIA_ARTIFACT_CLASS=OFFICIAL_HYSTERIA_v2.14.0 SHA256=$HY2_ACTUAL"
fi

mkdir -p /root/.ssh
install -m 0600 "$ART/test_ssh_key" /root/.ssh/id_ed25519
chmod 0700 /root/.ssh
ip link set dev enp0s1 up 2>/dev/null || true
GUEST_IP="$(ip -4 -o addr show scope global | awk '{sub("/.*","",$4); print $4; exit}')"
[[ -n "$GUEST_IP" ]] || { echo "FAIL restricted QEMU NIC did not receive DHCP lease"; exit 1; }
echo "GUEST_IP=$GUEST_IP"
systemctl enable --now ssh >/dev/null
ssh-keyscan -T 5 -t ed25519 "$GUEST_IP" 2>/dev/null > /root/.ssh/known_hosts
[[ -s /root/.ssh/known_hosts ]] || { echo "FAIL ssh-keyscan did not obtain guest host key"; exit 1; }
chmod 0600 /root/.ssh/known_hosts
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=5 "$GUEST_IP" 'printf SSH_LOOPBACK_OK' | grep -q SSH_LOOPBACK_OK
echo "PASS one-shot SSH key and Strict known_hosts handshake"

mkdir -p /usr/local/bin
XRAY_LOAD_STATE="$(systemctl show xray.service -p LoadState --value 2>/dev/null || true)"
[[ "$XRAY_LOAD_STATE" == not-found ]] || { echo "FAIL unexpected pre-existing Xray unit state=$XRAY_LOAD_STATE"; exit 1; }
[[ ! -e /etc/xray/config.json && ! -e /etc/avari-vless/config.json ]] || { echo "FAIL unexpected pre-existing or legacy VLESS config"; exit 1; }
install -m 0755 "$ART/xray-linux-amd64" /usr/local/bin/xray
install -m 0755 "$ART/vless-probe-linux-amd64" /usr/local/bin/vless-node-add-probe
XRAY_SHA_INSTALLED="$(sha256sum /usr/local/bin/xray | awk '{print $1}')"
[[ "$XRAY_SHA_INSTALLED" == "$XRAY_SHA" ]] || { echo "FAIL installed Xray SHA-256 mismatch"; exit 1; }
/usr/local/bin/xray version >/dev/null
echo "PASS official Xray Linux amd64 executable installed with matching digest"
if [[ "$HAS_HYSTERIA" == true ]]; then
  install -m 0755 "$ART/hysteria-linux-amd64" /usr/local/bin/hysteria
  HY2_LOAD_STATE="$(systemctl show hysteria-server.service -p LoadState --value 2>/dev/null || true)"
  [[ "$HY2_LOAD_STATE" == not-found ]] || { echo "FAIL unexpected pre-existing Hysteria unit state=$HY2_LOAD_STATE"; exit 1; }
  install -d -m 0700 /etc/hysteria
  cat > /etc/systemd/system/hysteria-server.service <<'UNIT'
[Unit]
Description=Hysteria test service (disposable TASK-099 combined case)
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
  echo "PASS seeded inert Hysteria unit; LoadState=$HY2_LOAD_STATE; Gate will manage config and restart"
fi
cat > /etc/systemd/system/xray.service <<'UNIT'
[Unit]
Description=Xray Service (disposable TASK-099 VLESS test)
After=network.target nss-lookup.target

[Service]
User=root
ExecStart=/usr/local/bin/xray run -config /etc/xray/config.json
Restart=on-failure
RestartPreventExitStatus=23
LimitNPROC=10000
LimitNOFILE=1000000

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
echo "PASS seeded disposable xray.service unit; Gate starts the official Xray ELF after writing its config"

printf '127.0.0.1 master.task099.test %s hysteria.task099.test\n' "$VLESS_SNI" >> /etc/hosts
openssl req -x509 -newkey rsa:2048 -nodes -days 2 \
  -keyout "$G/master-test.key" -out "$G/master-test.crt" \
  -subj '/CN=master.task099.test' \
  -addext 'subjectAltName=DNS:master.task099.test' >/dev/null 2>&1
if [[ "$HAS_HYSTERIA" == true ]]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 \
    -keyout "$G/hysteria-test.key" -out "$G/hysteria-test.crt" \
    -subj '/CN=hysteria.task099.test' \
    -addext 'subjectAltName=DNS:hysteria.task099.test' >/dev/null 2>&1
  chmod 0600 "$G/hysteria-test.key"
fi
if ss -ltn '( sport = :443 )' | grep -q ':443'; then
  echo "FAIL TCP 443 is already occupied; refusing to alter another service"
  exit 1
fi
/usr/local/bin/vless-node-add-probe serve >"$G/reality-dest.log" 2>&1 &
TLS_TARGET_PID=$!
tls_ready=0
for _ in $(seq 1 10); do
  if grep -q '^TLS_TARGET_READY addr=127.0.0.1:443 min_version=TLS1.3 source=Go-httptest$' "$G/reality-dest.log" && \
     grep -q '^HTTP_TARGET_READY addr=127.0.0.1:18082 source=Go-httptest$' "$G/reality-dest.log" && \
     { [[ "$HAS_HYSTERIA" != true ]] || grep -q '^HYSTERIA_HTTP_TARGET_READY addr=127.0.0.1:18081 source=Go-httptest$' "$G/reality-dest.log"; } && \
     curl --silent --show-error --fail --insecure --max-time 2 --tlsv1.3 --tls-max 1.3 \
       --resolve "$VLESS_SNI:443:127.0.0.1" "https://$VLESS_SNI/" | grep -q 'local-reality-destination' && \
     curl --silent --show-error --fail --max-time 2 http://127.0.0.1:18082/ | grep -q 'local-vless-target' && \
     { [[ "$HAS_HYSTERIA" != true ]] || curl --silent --show-error --fail --max-time 2 http://127.0.0.1:18081/ | grep -q 'local-hysteria-target'; }; then
    tls_ready=1; break
  fi
  kill -0 "$TLS_TARGET_PID" 2>/dev/null || { echo "FAIL Go httptest TLS 1.3/HTTP Reality fixtures exited"; cat "$G/reality-dest.log"; exit 1; }
  sleep 1
done
[[ "$tls_ready" == 1 ]] || { echo "FAIL bounded Go httptest TLS 1.3/HTTP readiness probe timed out"; cat "$G/reality-dest.log"; exit 1; }
REALITY_TLS_ACCEPT_BASELINE="$(grep -c '^REALITY_DEST_TLS_ACCEPT ' "$G/reality-dest.log" || true)"
REALITY_HTTP_GET_BASELINE="$(grep -c '^REALITY_DEST_REQUEST ' "$G/reality-dest.log" || true)"
LOCAL_TARGET_GET_BASELINE="$(grep -c '^LOCAL_HTTP_TARGET_GET$' "$G/reality-dest.log" || true)"
HYSTERIA_TARGET_GET_BASELINE="$(grep -c '^LOCAL_HYSTERIA_TARGET_GET$' "$G/reality-dest.log" || true)"
echo "REALITY_FIXTURE_BASELINE tls_accepts=$REALITY_TLS_ACCEPT_BASELINE http_gets=$REALITY_HTTP_GET_BASELINE local_target_gets=$LOCAL_TARGET_GET_BASELINE hysteria_target_gets=$HYSTERIA_TARGET_GET_BASELINE"
echo "PASS REALITY_DEST_TLS13_LOOPBACK server=Go-httptest TLS=1.3 SNI=$VLESS_SNI endpoint=127.0.0.1:443"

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
VLESS_CLIENT_PID=""
HY_CLIENT_PID=""
cleanup_services() {
  for pid in "$HY_CLIENT_PID" "$VLESS_CLIENT_PID" "$TARGET_PID" "$TLS_TARGET_PID" "$PROXY_PID" "$MASTER_PID"; do
    [[ -z "$pid" ]] || kill "$pid" 2>/dev/null || true
  done
  systemctl stop xray.service avari-slave.service avari-server-gate.service 2>/dev/null || true
  if [[ "$HAS_HYSTERIA" == true ]]; then systemctl stop hysteria-server.service 2>/dev/null || true; fi
}
trap 'rc=$?; cleanup_services; echo "RUNNER_EXIT=$rc"; sync; shutdown -h now || true' EXIT

ready=0
for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:18080/health >/dev/null && \
     curl -fsS --cacert "$G/master-test.crt" https://master.task099.test:18443/health >/dev/null; then ready=1; break; fi
  sleep 1
done
[[ "$ready" == 1 ]] || { echo "FAIL isolated Master or TLS proxy health"; exit 1; }
echo "PASS isolated Master SQLite and trusted loopback TLS reverse proxy"

export SSL_CERT_FILE="$G/master-test.crt"
export HOME=/root
export AVARI_SLAVE_BINARY=/mnt/avari-slave
if [[ "$GATE_CLASS" == LOCAL_STAGED_BUILD_NOT_RELEASE ]]; then
  export AVARI_SERVER_GATE_SHA256="$GATE_SHA"
fi
NODE_NAME=task099-vless-smoke
NODE_DOMAIN="$VLESS_SNI"
PROTOCOLS=vless
HYSTERIA_NODE_ARGS=()
if [[ "$HAS_HYSTERIA" == true ]]; then
  NODE_NAME=task099-hysteria-vless-smoke
  NODE_DOMAIN=hysteria.task099.test
  PROTOCOLS=hysteria2,vless
  HYSTERIA_NODE_ARGS=(--hysteria-cert-path "$G/hysteria-test.crt" --hysteria-key-path "$G/hysteria-test.key" --hysteria-sha256 "$HY2_SHA")
  echo "COMBINED_NODE_PROTOCOLS=$PROTOCOLS HYSTERIA_UDP_PORT=8443 VLESS_TCP_PORT=$VLESS_PORT"
fi
set +e
/mnt/avari-cluster-ctl --check --host "$GUEST_IP" --role direct \
  --port-profile classic_awg --protocols "$PROTOCOLS" --vless-port "$VLESS_PORT" \
  --vless-sni "$VLESS_SNI" --vless-xray-sha256 "$XRAY_SHA" \
  "${HYSTERIA_NODE_ARGS[@]}" --json >"$G/preflight.json" 2>&1
PREFLIGHT_RC=$?
set -e
echo "PREFLIGHT_EXIT=$PREFLIGHT_RC"
echo "PASS cluster-ctl --check completed without --apply"

ADMIN_PASSWORD_FILE="$G/admin-password"
printf '%s' "$ADMIN_PASSWORD" > "$ADMIN_PASSWORD_FILE"
unset ADMIN_PASSWORD
exec 3<"$ADMIN_PASSWORD_FILE"
set +e
/mnt/avari-cluster-ctl --node-add --host "$GUEST_IP" \
  --node-name "$NODE_NAME" --role direct --country TST \
  --domain "$NODE_DOMAIN" --api-url http://127.0.0.1:8081 \
  --port-profile classic_awg --protocols "$PROTOCOLS" \
  --master-url https://master.task099.test:18443 --master-user Forve --master-password-fd 3 \
  --server-gate-archive /mnt/gate-archive --vless-port "$VLESS_PORT" \
  --vless-sni "$VLESS_SNI" --vless-xray-sha256 "$XRAY_SHA" \
  "${HYSTERIA_NODE_ARGS[@]}" >"$G/node-add.log" 2>&1
NODE_RC=$?
set -e
FIRST_NODE_RC=$NODE_RC
if [[ "$NODE_RC" != 0 ]] && grep -q 'configure Slave API key failed: Process exited with status 7' "$G/node-add.log"; then
  echo "NODE_ADD_FIRST_ATTEMPT=FAIL transient_health_curl_exit=7"
  if [[ "$HAS_HYSTERIA" == true ]]; then
    echo "NODE_ADD_FAIL_FAST=enabled combined_protocol_case=true; retry is not accepted"
    echo "NODE_ADD_RESULT=FAIL exit=$NODE_RC"
    sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' "$G/node-add.log"
    echo "GATE_UNIT_STATE=$(systemctl is-active avari-server-gate 2>/dev/null || true)"
    systemctl show avari-slave.service -p LoadState -p ActiveState -p SubState 2>/dev/null || true
    curl -fsS http://127.0.0.1:8081/health 2>&1 | sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' || true
    exit "$NODE_RC"
  fi
  ready=0
  for _ in $(seq 1 30); do
    if curl -fsS http://127.0.0.1:8081/health >/dev/null 2>&1; then ready=1; break; fi
    sleep 1
  done
  if [[ "$ready" == 1 ]]; then
    echo "PASS Slave health became ready; retrying same node-add protocols=$PROTOCOLS with digest verification enabled"
    exec 4<"$ADMIN_PASSWORD_FILE"
    set +e
    /mnt/avari-cluster-ctl --node-add --host "$GUEST_IP" \
      --node-name "$NODE_NAME" --role direct --country TST \
      --domain "$NODE_DOMAIN" --api-url http://127.0.0.1:8081 \
      --port-profile classic_awg --protocols "$PROTOCOLS" \
      --master-url https://master.task099.test:18443 --master-user Forve --master-password-fd 4 \
      --server-gate-archive /mnt/gate-archive --vless-port "$VLESS_PORT" \
      --vless-sni "$VLESS_SNI" --vless-xray-sha256 "$XRAY_SHA" \
      "${HYSTERIA_NODE_ARGS[@]}" >"$G/node-add-retry.log" 2>&1
    NODE_RC=$?
    set -e
    if [[ "$NODE_RC" == 0 ]]; then
      echo "NODE_ADD_RETRY=PASS exit=0"
    else
      echo "NODE_ADD_RETRY=FAIL exit=$NODE_RC"
    fi
  fi
fi
if [[ "$NODE_RC" != 0 ]]; then
  echo "NODE_ADD_RESULT=FAIL exit=$NODE_RC"
  sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' "$G/node-add.log"
  echo "GATE_UNIT_STATE=$(systemctl is-active avari-server-gate 2>/dev/null || true)"
  systemctl show xray.service -p LoadState -p ActiveState -p SubState 2>/dev/null || true
  systemctl show hysteria-server.service -p LoadState -p ActiveState -p SubState 2>/dev/null || true
  ss -ltn "( sport = :$VLESS_PORT )" 2>/dev/null || true
  if [[ -s /etc/avari-server-gate/token ]]; then
    printf "Authorization: Bearer %s\n" "$(cat /etc/avari-server-gate/token)" >"$G/gate.header"
    curl -sS -o "$G/gate-capabilities.json" -w 'GATE_CAPABILITIES_AUTH_HTTP=%{http_code}\n' \
      -H "@$G/gate.header" http://127.0.0.1:9081/v1/capabilities || true
    python3 - "$G/gate-capabilities.json" <<'PY'
import json,sys
try:
    c=json.load(open(sys.argv[1]))
    print('GATE_CAPABILITIES_VALUES vless_clients=%s vless_empty_clients=%s' % (c.get('vless_clients'), c.get('vless_empty_clients')))
except Exception:
    pass
PY
  fi
  exit "$NODE_RC"
fi
if [[ "$FIRST_NODE_RC" == 0 ]]; then
  echo "NODE_ADD_FIRST_ATTEMPT=PASS exit=0"
else
  echo "NODE_ADD_FIRST_ATTEMPT=FAIL original_exit=$FIRST_NODE_RC retry_exit=$NODE_RC"
fi
echo "NODE_ADD_RESULT=PASS exit=0"

printf "Authorization: Bearer %s\n" "$(cat /etc/avari-server-gate/token)" >"$G/gate.header"
curl -fsS -H "@$G/gate.header" \
  http://127.0.0.1:9081/v1/capabilities >"$G/gate-capabilities.json"
python3 - "$G/gate-capabilities.json" <<'PY'
import json,sys
c=json.load(open(sys.argv[1]))
if c.get('vless_clients') != 1 or c.get('vless_empty_clients') != 1:
    raise SystemExit('FAIL real Gate VLESS capabilities missing or incompatible')
print('PASS authenticated real Gate capabilities vless_clients=1 vless_empty_clients=1')
PY
curl -fsS -H "Authorization: Bearer $(cat /etc/avari-server-gate/token)" \
  http://127.0.0.1:9081/v1/vless/status >"$G/vless-status.json"
python3 - "$G/vless-status.json" "$VLESS_PORT" "$VLESS_SNI" <<'PY'
import json,sys
s=json.load(open(sys.argv[1]))
if not (s.get('installed') and s.get('configured') and s.get('systemd_active') and s.get('port')==int(sys.argv[2]) and s.get('sni')==sys.argv[3] and s.get('binary_path')=='/usr/local/bin/xray'):
    raise SystemExit('FAIL real Gate VLESS status does not match provisioned service')
print('PASS real Gate VLESS status installed/configured/active on requested port and SNI')
PY
python3 - "$GATE_SHA" <<'PY'
import json,sys
p='/etc/xray/config.json'
c=json.load(open(p))
ins=c.get('inbounds',[])
if len(ins)!=1: raise SystemExit('FAIL unexpected Xray inbound count')
i=ins[0]; rs=i.get('streamSettings',{}).get('realitySettings',{})
if i.get('port')!=int(open('/mnt/vless-port').read()) or i.get('protocol')!='vless' or i.get('settings',{}).get('decryption')!='none' or i.get('streamSettings',{}).get('security')!='reality' or len(i.get('settings',{}).get('clients',[]))!=0 or not rs.get('privateKey') or rs.get('dest')!=open('/mnt/vless-sni').read().strip()+':443' or open('/mnt/vless-sni').read().strip() not in rs.get('serverNames',[]):
    raise SystemExit('FAIL Xray server config does not match empty VLESS Reality contract')
print('PASS Xray config is empty-client Reality with loopback TLS destination '+rs.get('dest',''))
import hashlib
json.dump({'port':i['port'],'protocol':i['protocol'],'security':i['streamSettings']['security'],
           'server_names':rs.get('serverNames',[]),'short_ids':rs.get('shortIds',[]),
           'private_key_sha256':hashlib.sha256(json.dumps(rs['privateKey'],sort_keys=True).encode()).hexdigest()},
          open('/run/avari-task099-vless/reality-baseline.json','w',encoding='utf-8'))
print('VLESS_BOOTSTRAP_REALITY_FINGERPRINT saved; private key value is not emitted')
PY
/usr/local/bin/xray run -test -config /etc/xray/config.json >/dev/null 2>&1 || { echo "FAIL Xray config validation"; exit 1; }
systemctl is-active --quiet xray.service
ss -ltn "( sport = :$VLESS_PORT )" | grep -q ":$VLESS_PORT" || { echo "FAIL Xray listener missing"; exit 1; }
if [[ "$HAS_HYSTERIA" == true ]]; then
  systemctl is-active --quiet hysteria-server.service || { echo "FAIL Hysteria systemd unit is not active"; exit 1; }
  ss -lun '( sport = :8443 )' | grep -q ':8443' || { echo "FAIL Hysteria UDP listener 8443 missing"; exit 1; }
  echo "PASS Hysteria systemd unit and UDP listener active port=8443"
fi
curl -fsS http://127.0.0.1:8081/health >"$G/slave-health.json"
python3 - "$G/slave-health.json" "$HAS_HYSTERIA" <<'PY'
import json,sys
h=json.load(open(sys.argv[1]))
if h.get('vless_available') is not True:
    raise SystemExit('FAIL Slave /health vless_available is not true')
if sys.argv[2]=='true' and h.get('hysteria_available') is not True:
    raise SystemExit('FAIL Slave /health hysteria_available is not true in combined case')
print('PASS Slave /health vless_available=true'+(' hysteria_available=true' if sys.argv[2]=='true' else ''))
PY
echo "PASS Xray systemd service and TCP listener active"
# The bootstrap config was checked above against the requested DNS Dest and
# SNI. Only the disposable test guest gets this numeric loopback Dest override.
python3 - "$VLESS_SNI" <<'PY'
import json,sys
p='/etc/xray/config.json'
c=json.load(open(p))
i=c['inbounds'][0]
r=i['streamSettings']['realitySettings']
expected=sys.argv[1]+':443'
if r.get('dest')!=expected or sys.argv[1] not in r.get('serverNames',[]):
    raise SystemExit('FAIL staged bootstrap Reality Dest/SNI changed before test isolation')
r['dest']='127.0.0.1:443'
json.dump(c,open(p,'w',encoding='utf-8'))
print('TEST_REALITY_DEST_OVERRIDE=127.0.0.1:443 TEST_REALITY_SNI='+sys.argv[1]+' scope=disposable-guest-only')
PY
/usr/local/bin/xray run -test -config /etc/xray/config.json >/dev/null 2>&1 || { echo "FAIL numeric loopback Reality Dest validation"; exit 1; }
systemctl restart xray.service
systemctl is-active --quiet xray.service
# Match the real VLESS compatibility harness: keep the inbound loopback-only
# and restrict the staged Xray freedom outbound to the local HTTP target.
python3 - <<'PY'
import json
p='/etc/xray/config.json'
c=json.load(open(p))
ins=[i for i in c.get('inbounds',[]) if i.get('protocol')=='vless']
if len(ins)!=1: raise SystemExit('FAIL cannot isolate test VLESS inbound')
ins[0]['listen']='127.0.0.1'
c['routing']={'rules':[{'type':'field','network':'tcp','outboundTag':'direct'}]}
c['outbounds']=[{'protocol':'freedom','tag':'direct','settings':{'finalRules':[{'action':'allow','ip':['127.0.0.1/32']}]}}]
json.dump(c,open(p,'w',encoding='utf-8'))
print('PASS test-only Xray loopback inbound and loopback-only outbound fence')
PY
/usr/local/bin/xray run -test -config /etc/xray/config.json >/dev/null 2>&1 || { echo "FAIL Xray test-only loopback fence validation"; exit 1; }
systemctl restart xray.service
systemctl is-active --quiet xray.service
printf 'TEST_XRAY_CONFIGURED_BIND=%s\n' "$(python3 -c 'import json; print(json.load(open("/etc/xray/config.json"))["inbounds"][0].get("listen",""))')"
ss -ltn "sport = :$VLESS_PORT" || true

ADMIN_PASSWORD="$(cat "$ADMIN_PASSWORD_FILE")"
ADMIN_PASSWORD="$ADMIN_PASSWORD" python3 -c 'import json,os,sys; json.dump({"username":"Forve","password":os.environ["ADMIN_PASSWORD"]},open(sys.argv[1],"w",encoding="utf-8"))' "$G/admin-login.json"
unset ADMIN_PASSWORD
curl -fsS --cacert "$G/master-test.crt" -H 'Content-Type: application/json' \
  --data-binary @"$G/admin-login.json" \
  https://master.task099.test:18443/api/v1/auth/login >"$G/admin-login-response.json"
ADMIN_TOKEN="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("token",""))' "$G/admin-login-response.json")"
[[ -n "$ADMIN_TOKEN" ]] || { echo "FAIL test Master admin login"; exit 1; }
printf 'Authorization: Bearer %s\n' "$ADMIN_TOKEN" >"$G/admin.header"
unset ADMIN_TOKEN
curl -fsS --cacert "$G/master-test.crt" -H "@$G/admin.header" \
  https://master.task099.test:18443/api/v1/admin/nodes >"$G/nodes.json"
NODE_ID="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); rows=d if isinstance(d,list) else d.get("nodes",[]); found=[x for x in rows if x.get("name")==sys.argv[2]]; print(found[0].get("id","") if len(found)==1 else "")' "$G/nodes.json" "$NODE_NAME")"
[[ -n "$NODE_ID" ]] || { echo "FAIL expected one registered Master node"; exit 1; }
echo "MASTER_NODE_ID=$NODE_ID"

TEST_USER="task099-vless"
TEST_USER_PASSWORD="$(python3 -c 'import secrets; print(secrets.token_urlsafe(24))')"
TEST_USER_PASSWORD="$TEST_USER_PASSWORD" TEST_USER="$TEST_USER" \
  python3 -c 'import json,os,sys; json.dump({"username":os.environ["TEST_USER"],"password":os.environ["TEST_USER_PASSWORD"]},open(sys.argv[1],"w",encoding="utf-8"))' "$G/user-register.json"
register_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/user-register-response.json" -w '%{http_code}' \
  -H 'Content-Type: application/json' --data-binary @"$G/user-register.json" \
  https://master.task099.test:18443/api/v1/auth/register)"
[[ "$register_code" == 201 ]] || { echo "FAIL test-user registration HTTP=$register_code"; exit 1; }
curl -fsS --cacert "$G/master-test.crt" -H "@$G/admin.header" \
  https://master.task099.test:18443/api/v1/admin/users >"$G/users.json"
USER_ID="$(python3 -c 'import json,sys; rows=json.load(open(sys.argv[1])); print(next((str(u["id"]) for u in rows if u.get("username")==sys.argv[2]),""))' "$G/users.json" "$TEST_USER")"
[[ -n "$USER_ID" ]] || { echo "FAIL test user not found through Master API"; exit 1; }
activate_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/activate.json" -w '%{http_code}' \
  -H "@$G/admin.header" -X POST "https://master.task099.test:18443/api/v1/admin/users/$USER_ID/activate")"
[[ "$activate_code" == 200 ]] || { echo "FAIL test-user activation HTTP=$activate_code"; exit 1; }
curl -fsS --cacert "$G/master-test.crt" -H 'Content-Type: application/json' \
  --data-binary @"$G/user-register.json" \
  https://master.task099.test:18443/api/v1/auth/login >"$G/user-login-response.json"
USER_TOKEN="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("token",""))' "$G/user-login-response.json")"
[[ -n "$USER_TOKEN" ]] || { echo "FAIL test-user login"; exit 1; }
printf 'Authorization: Bearer %s\n' "$USER_TOKEN" >"$G/user.header"
unset USER_TOKEN TEST_USER_PASSWORD
create_second_key() {
  local protocol="$1" response="$2" code
  printf '{"node_id":%s,"device_name":"task099-%s-second","protocol":"%s"}' "$NODE_ID" "$protocol" "$protocol" >"$G/second-key-request.json"
  code="$(curl -sS --cacert "$G/master-test.crt" -o "$response" -w '%{http_code}' \
    -H "@$G/user.header" -H 'Content-Type: application/json' --data-binary @"$G/second-key-request.json" \
    https://master.task099.test:18443/api/v1/keys)"
  [[ "$code" == 201 ]] || { echo "FAIL second $protocol key creation HTTP=$code"; exit 1; }
}

revoke_master_key() {
  local response="$1" key_id code
  key_id="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "$response")"
  code="$(curl -sS --cacert "$G/master-test.crt" -o /dev/null -w '%{http_code}' \
    -H "@$G/user.header" -X DELETE "https://master.task099.test:18443/api/v1/keys/$key_id")"
  [[ "$code" == 200 ]] || { echo "FAIL Master test key revoke HTTP=$code"; exit 1; }
}

write_hysteria_client() {
  python3 - "$1" "$2" "$G/hysteria-test.crt" <<'PY'
import json,sys
from urllib.parse import unquote,urlsplit,parse_qs
response=json.load(open(sys.argv[1])); uri=urlsplit(response.get('vpn_uri',''))
credential=unquote(uri.username or uri.password or '')
if uri.scheme!='hysteria2' or not credential or not uri.hostname or not uri.port:
    raise SystemExit('FAIL Master Hysteria profile is not a usable hysteria2 URI')
sni=parse_qs(uri.query).get('sni',[uri.hostname])[0]
if sni!='hysteria.task099.test': raise SystemExit('FAIL Hysteria profile SNI does not match test TLS certificate')
def q(value): return json.dumps(value)
yaml='server: '+q(uri.hostname+':'+str(uri.port))+'\nauth: '+q(credential)+'\ntls:\n  sni: '+q(sni)+'\n  insecure: false\n  ca: '+q(sys.argv[3])+'\nsocks5:\n  listen: "127.0.0.1:21080"\n  disableUDP: true\n'
open(sys.argv[2],'w',encoding='utf-8').write(yaml)
PY
}

probe_hysteria() {
  /usr/local/bin/hysteria client -c "$1" >"$G/hysteria-client.log" 2>&1 &
  HY_CLIENT_PID=$!
  local result=1
  for _ in $(seq 1 20); do
    if ss -H -ltn '( sport = :21080 )' | grep -q ':21080'; then
      /usr/local/bin/vless-node-add-probe probe --socks 127.0.0.1:21080 --target 127.0.0.1:18081 \
        --body local-hysteria-target --timeout 10s && result=0
      break
    fi
    kill -0 "$HY_CLIENT_PID" 2>/dev/null || break
    sleep 1
  done
  kill "$HY_CLIENT_PID" 2>/dev/null || true
  wait "$HY_CLIENT_PID" 2>/dev/null || true
  HY_CLIENT_PID=""
  return "$result"
}

if [[ "$HAS_HYSTERIA" == true ]]; then
  python3 - "$G/hysteria-key-request.json" "$NODE_ID" <<'PY'
import json,sys
json.dump({'node_id':int(sys.argv[2]),'device_name':'task099-hysteria-combined-smoke','protocol':'hysteria2'},open(sys.argv[1],'w',encoding='utf-8'))
PY
  hy_key_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/hysteria-key-response.json" -w '%{http_code}' \
    -H "@$G/user.header" -H 'Content-Type: application/json' --data-binary @"$G/hysteria-key-request.json" \
    https://master.task099.test:18443/api/v1/keys)"
  [[ "$hy_key_code" == 201 ]] || { echo "FAIL Master Hysteria key creation HTTP=$hy_key_code"; exit 1; }
  create_second_key hysteria2 "$G/hysteria-second-response.json"
  write_hysteria_client "$G/hysteria-key-response.json" "$G/hysteria-client.yaml"
  write_hysteria_client "$G/hysteria-second-response.json" "$G/hysteria-second-client.yaml"
  probe_hysteria "$G/hysteria-client.yaml"
  probe_hysteria "$G/hysteria-second-client.yaml"
  echo "PASS HYSTERIA_TWO_QUIC_GETS_AFTER_ISSUE status=200"
fi
python3 - "$G/key-request.json" "$NODE_ID" <<'PY'
import json,sys
json.dump({'node_id':int(sys.argv[2]),'device_name':'task099-vless-smoke','protocol':'vless'},open(sys.argv[1],'w',encoding='utf-8'))
PY
key_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/key-response.json" -w '%{http_code}' \
  -H "@$G/user.header" -H 'Content-Type: application/json' --data-binary @"$G/key-request.json" \
  https://master.task099.test:18443/api/v1/keys)"
[[ "$key_code" == 201 ]] || { echo "FAIL VLESS key creation HTTP=$key_code"; exit 1; }
CLIENT_NAME="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("client_name",""))' "$G/key-response.json")"
[[ "$CLIENT_NAME" == vless_* ]] || { echo "FAIL Master returned no generated VLESS client name"; exit 1; }
printf "Authorization: Bearer %s\n" "$(cat /etc/avari-server-gate/token)" >"$G/gate.header"
curl -fsS -H "@$G/gate.header" http://127.0.0.1:9081/v1/vless/clients >"$G/vless-clients-after-issue.json"
python3 - "$G/vless-clients-after-issue.json" "$CLIENT_NAME" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); names=d.get('clients',[])
if sys.argv[2] not in names: raise SystemExit('FAIL Gate does not list the Master-issued VLESS client')
print('PASS Gate lists the Master-issued VLESS client before traffic probe')
PY
python3 - "$G/master.sqlite" "$NODE_ID" "$CLIENT_NAME" <<'PY'
import os, sqlite3, stat, sys, urllib.error, urllib.request
env_path = '/etc/avari-keys/slave.env'
if stat.S_IMODE(os.stat(env_path).st_mode) != 0o600 or os.stat(env_path).st_uid != 0:
    raise SystemExit('FAIL Slave env must have root ownership and mode 0600')
with sqlite3.connect(f'file:{sys.argv[1]}?mode=ro', uri=True) as db:
    api_url, api_key = db.execute('SELECT api_url, api_key FROM nodes WHERE id = ?', (int(sys.argv[2]),)).fetchone()
with open(env_path) as source:
    configured_key = next(line.strip().partition('=')[2] for line in source if line.startswith('SLAVE_API_KEY='))
if not api_key or api_key != configured_key or api_url != 'http://127.0.0.1:8081':
    raise SystemExit('FAIL Master node URL or API key does not match the Slave')
url = f'{api_url}/api/v1/clients/{sys.argv[3]}?protocol=vless'
try:
    urllib.request.urlopen(url, timeout=5).close()
except urllib.error.HTTPError as error:
    if error.code not in (401, 403):
        raise SystemExit(f'FAIL unauthenticated Slave request returned HTTP {error.code}')
else:
    raise SystemExit('FAIL unauthenticated Slave request succeeded')
with urllib.request.urlopen(urllib.request.Request(url, headers={'X-API-Key': api_key}), timeout=5) as response:
    if response.status != 200:
        raise SystemExit('FAIL stored Master API key was rejected')
print('PASS MASTER_SLAVE_REGISTRATION_MATCH protected_profile=200 env_mode=0600')
PY

write_vless_client() {
python3 - "$1" "$2" "$VLESS_PORT" <<'PY'
import json,sys
from urllib.parse import urlparse,parse_qs
r=json.load(open(sys.argv[1])); uri=urlparse(r.get('vpn_uri',''))
q=parse_qs(uri.query)
required=('sni','pbk','sid','fp')
if uri.scheme!='vless' or uri.username is None or int(uri.port or 0)!=int(sys.argv[3]) or any(not q.get(k) for k in required):
    raise SystemExit('FAIL Master response lacks usable VLESS Reality profile')
if q['sni'][0] != open('/mnt/vless-sni').read().strip():
    raise SystemExit('FAIL Master VLESS profile SNI does not match the test Reality destination')
server=json.load(open('/etc/xray/config.json'))
server_in=server.get('inbounds',[{}])[0]
server_clients=server_in.get('settings',{}).get('clients',[])
matched=[c for c in server_clients if c.get('id')==uri.username]
if len(matched)!=1:
    raise SystemExit('FAIL Master URI UUID does not match exactly one active server Xray client')
if matched[0].get('flow','') != q.get('flow',[''])[0]:
    raise SystemExit('FAIL Master URI flow does not match its active server Xray client')
reality=server_in.get('streamSettings',{}).get('realitySettings',{})
if q['sni'][0] not in reality.get('serverNames',[]) or q['sid'][0] not in reality.get('shortIds',[]):
    raise SystemExit('FAIL Master URI SNI/shortId does not match active server Reality settings')
try:
    import base64
    from cryptography.hazmat.primitives import serialization
    from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey
except ImportError:
    print('NOTE installed cryptography library unavailable; public key derivation not independently checked')
else:
    private=reality['privateKey']
    raw=bytes(private) if isinstance(private,list) else base64.urlsafe_b64decode(private+'='*((-len(private))%4))
    derived=X25519PrivateKey.from_private_bytes(raw).public_key().public_bytes(serialization.Encoding.Raw,serialization.PublicFormat.Raw)
    public_key=q['pbk'][0]
    public=base64.urlsafe_b64decode(public_key+'='*((-len(public_key))%4))
    if derived!=public:
        raise SystemExit('FAIL Master URI public key does not derive from active server Reality private key')
    print('PASS Master URI public key matches active server Reality key pair')
client={
  'log':{'loglevel':'debug'},
  'inbounds':[{'listen':'127.0.0.1','port':21081,'protocol':'socks','settings':{'udp':False}}],
  'outbounds':[{'tag':'master-vless','protocol':'vless',
    'settings':{'vnext':[{'address':'127.0.0.1','port':int(uri.port),'users':[{'id':uri.username,'encryption':'none','flow':q.get('flow',[''])[0]}]}]},
    'streamSettings':{'network':'tcp','security':'reality',
      'realitySettings':{'serverName':q['sni'][0],'fingerprint':q['fp'][0],'publicKey':q['pbk'][0],'shortId':q['sid'][0]}}}]
}
print('PASS Master URI UUID/flow match exactly one active server Xray client')
json.dump(client,open(sys.argv[2],'w',encoding='utf-8'))
print('PASS Master issued VLESS Reality key with URI SNI/publicKey/shortId/fingerprint/flow; credential not printed')
PY
}
create_second_key vless "$G/vless-second-response.json"
write_vless_client "$G/key-response.json" "$G/vless-client.json"
write_vless_client "$G/vless-second-response.json" "$G/vless-second-client.json"
python3 - "$G/vless-client.json" "$G/vless-second-client.json" <<'PY'
import json,sys
ids = [json.load(open(path))['outbounds'][0]['settings']['vnext'][0]['users'][0]['id'] for path in sys.argv[1:]]
if ids[0] == ids[1]:
    raise SystemExit('FAIL Master issued identical VLESS UUIDs')
print('PASS VLESS_UUIDS_DISTINCT')
PY
python3 - "$G/reality-baseline.json" "$G/vless-client.json" "$VLESS_SNI" <<'PY'
import hashlib,json,sys
baseline=json.load(open(sys.argv[1]))
server=json.load(open('/etc/xray/config.json'))
inbound=next(i for i in server.get('inbounds',[]) if i.get('protocol')=='vless')
reality=inbound['streamSettings']['realitySettings']
private_hash=hashlib.sha256(json.dumps(reality['privateKey'],sort_keys=True).encode()).hexdigest()
client=json.load(open(sys.argv[2]))
profile=client['outbounds'][0]['streamSettings']['realitySettings']
unchanged=(inbound['port']==baseline['port'] and inbound['protocol']==baseline['protocol']
 and inbound['streamSettings']['security']==baseline['security']
 and reality.get('serverNames',[])==baseline['server_names']
 and reality.get('shortIds',[])==baseline['short_ids']
 and private_hash==baseline['private_key_sha256']
 and profile['serverName'] in reality.get('serverNames',[])
 and profile['shortId'] in reality.get('shortIds',[]))
if not unchanged or reality.get('dest')!='127.0.0.1:443' or inbound.get('listen')!='127.0.0.1':
    raise SystemExit('FAIL guest Xray config differs from the verified bootstrap Reality identity or expected isolation fields')
print('VLESS_CONFIG_DIFF dest='+sys.argv[3]+':443->127.0.0.1:443 listen=guest-default->127.0.0.1 outbound_fence=127.0.0.1/32 reality_identity=UNCHANGED master_profile=UNCHANGED')
PY
if ! /usr/local/bin/xray run -test -config "$G/vless-client.json" >"$G/xray-client-test.log" 2>&1 ||
   ! /usr/local/bin/xray run -test -config "$G/vless-second-client.json" >"$G/xray-client-test.log" 2>&1; then
  echo "FAIL official Xray rejected client config generated from Master URI"
  sed -E 's/[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}/[UUID_REDACTED]/g; s/[A-Za-z0-9_-]{43,}/[KEY_REDACTED]/g' "$G/xray-client-test.log" | tail -n 12
  exit 1
fi
echo "PASS official Xray validated the Master URI client config"
# Enable test-only Xray diagnostics without changing Reality transport parameters.
python3 - <<'PY'
import json
p='/etc/xray/config.json'
c=json.load(open(p))
c.setdefault('log',{})['loglevel']='debug'
json.dump(c,open(p,'w',encoding='utf-8'))
PY
echo "TEST_XRAY_LOGLEVEL=debug scope=disposable-guest-only Reality transport parameters unchanged"
systemctl restart xray.service
systemctl is-active --quiet xray.service
start_vless_client() {
  /usr/local/bin/xray run -config "${1:-$G/vless-client.json}" >"$G/xray-client.log" 2>&1 &
  VLESS_CLIENT_PID=$!
  for _ in $(seq 1 20); do
    if ss -ltn '( sport = :21081 )' | grep -q ':21081'; then return 0; fi
    kill -0 "$VLESS_CLIENT_PID" 2>/dev/null || return 1
    sleep 1
  done
  return 1
}
report_xray_diagnostics() {
  echo "VLESS_DIAGNOSTIC client-log-filtered-begin"
  tail -n 20 "$G/xray-client.log" 2>/dev/null | \
    sed -E 's/[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}/[UUID_REDACTED]/g; s/[A-Za-z0-9_-]{43,}/[KEY_REDACTED]/g; s/(AuthKey\[:16\]: )\[[^]]+\]/\1[KEY_REDACTED]/g; s/(ClientShortId: )\[[^]]+\]/\1[REDACTED]/g' || true
  echo "VLESS_DIAGNOSTIC server-journal-filtered-begin"
  journalctl -u xray.service -n 20 --no-pager -o cat 2>/dev/null | \
    sed -E 's/[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}/[UUID_REDACTED]/g; s/[A-Za-z0-9_-]{43,}/[KEY_REDACTED]/g; s/(AuthKey\[:16\]: )\[[^]]+\]/\1[KEY_REDACTED]/g; s/(ClientShortId: )\[[^]]+\]/\1[REDACTED]/g' || true
  echo "VLESS_DIAGNOSTIC Go-httptest-fixture-log-begin"
  tail -n 20 "$G/reality-dest.log" 2>/dev/null || true
  echo "VLESS_DIAGNOSTIC endpoint-connectivity"
  python3 - <<'PY'
import socket
for label,addr in [('reality',('127.0.0.1',443)),('target',('127.0.0.1',18082)),('server',('127.0.0.1',24443))]:
    try:
        s=socket.create_connection(addr,timeout=1); s.close(); print('VLESS_DIAGNOSTIC_CONNECT %s=PASS'%label)
    except Exception as e:
        print('VLESS_DIAGNOSTIC_CONNECT %s=FAIL %s'%(label,type(e).__name__))
PY
  echo "VLESS_DIAGNOSTIC tls-destination-filtered-begin"
  REALITY_TLS_ACCEPT_TOTAL="$(grep -c '^REALITY_DEST_TLS_ACCEPT ' "$G/reality-dest.log" || true)"
  REALITY_HTTP_GET_TOTAL="$(grep -c '^REALITY_DEST_REQUEST ' "$G/reality-dest.log" || true)"
  LOCAL_TARGET_GET_TOTAL="$(grep -c '^LOCAL_HTTP_TARGET_GET$' "$G/reality-dest.log" || true)"
  echo "VLESS_DIAGNOSTIC reality_fixture tls_accepts_total=$REALITY_TLS_ACCEPT_TOTAL tls_accepts_during_probe=$((REALITY_TLS_ACCEPT_TOTAL - REALITY_TLS_ACCEPT_BASELINE)) http_gets_total=$REALITY_HTTP_GET_TOTAL http_gets_during_probe=$((REALITY_HTTP_GET_TOTAL - REALITY_HTTP_GET_BASELINE)) local_http_target_gets=$LOCAL_TARGET_GET_TOTAL"
  tail -n 12 "$G/reality-dest.log" 2>/dev/null | \
    sed -E 's/[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}/[UUID_REDACTED]/g; s/[A-Za-z0-9_-]{43,}/[KEY_REDACTED]/g' || true
  echo "VLESS_DIAGNOSTIC listeners"
  ss -ltn '( sport = :443 or sport = :21081 )' || true
}
probe_socks_http() {
  /usr/local/bin/vless-node-add-probe probe \
    --socks 127.0.0.1:21081 --target 127.0.0.1:18082 --timeout 7s
}
probe_vless_profile() {
  start_vless_client "$1" || { report_xray_diagnostics; exit 1; }
  probe_socks_http || { report_xray_diagnostics; exit 1; }
  kill "$VLESS_CLIENT_PID" 2>/dev/null || true
  wait "$VLESS_CLIENT_PID" 2>/dev/null || true
  VLESS_CLIENT_PID=""
}
start_vless_client || { echo "FAIL Xray client SOCKS listener failed"; report_xray_diagnostics; exit 1; }
if probe_socks_http; then
  REALITY_HTTP_GET_TOTAL="$(grep -c '^REALITY_DEST_REQUEST ' "$G/reality-dest.log" || true)"
  LOCAL_TARGET_GET_TOTAL="$(grep -c '^LOCAL_HTTP_TARGET_GET$' "$G/reality-dest.log" || true)"
  (( LOCAL_TARGET_GET_TOTAL > LOCAL_TARGET_GET_BASELINE )) || { echo "FAIL Go httptest local HTTP target did not record the proxied GET"; report_xray_diagnostics; exit 1; }
  echo "VLESS_HTTPTEST_TRAFFIC reality_tls_gets=$((REALITY_HTTP_GET_TOTAL - REALITY_HTTP_GET_BASELINE)) local_http_target_gets=$((LOCAL_TARGET_GET_TOTAL - LOCAL_TARGET_GET_BASELINE))"
  echo "PASS VLESS_SOCKS_GET_AFTER_ISSUE status=200 body=local-vless-target"
else
  echo "FAIL VLESS_SOCKS_GET_AFTER_ISSUE"
  report_xray_diagnostics
  exit 1
fi
kill "$VLESS_CLIENT_PID" 2>/dev/null || true
wait "$VLESS_CLIENT_PID" 2>/dev/null || true
VLESS_CLIENT_PID=""
probe_vless_profile "$G/vless-second-client.json"
echo "PASS VLESS_TWO_SOCKS_GETS_AFTER_ISSUE status=200"

if [[ "$HAS_HYSTERIA" == true ]]; then
  printf "Authorization: Bearer %s\n" "$(cat /etc/avari-server-gate/token)" >"$G/gate.header"
  curl -fsS -H "@$G/gate.header" http://127.0.0.1:9081/v1/vless/clients >"$G/vless-clients-before-repeat.json"
  curl -fsS --cacert "$G/master-test.crt" -H "@$G/admin.header" \
    https://master.task099.test:18443/api/v1/admin/users >"$G/master-users-before-repeat.json"
  HY_USERS_PATH="$(systemctl show avari-slave.service -p Environment --value | tr ' ' '\n' | sed -n 's/^HYSTERIA_USERS_PATH=//p' | head -n 1)"
  HY_USERS_PATH="${HY_USERS_PATH:-/opt/avari-keys/hysteria_users.json}"
  python3 - "$G/vless-clients-before-repeat.json" "$HY_USERS_PATH" "$G/master-users-before-repeat.json" "$G/protocol-users-before-repeat.json" <<'PY'
import json,sys
vless=json.load(open(sys.argv[1])).get('clients',[])
hysteria=json.load(open(sys.argv[2]))
master=json.load(open(sys.argv[3]))
state={'vless_clients':sorted(vless),'hysteria_users':sorted(u.get('name','') for u in hysteria),'master_accounts':sorted([str(u.get('id','')),u.get('username','')] for u in master)}
if not state['vless_clients'] or not state['hysteria_users']:
    raise SystemExit('FAIL combined case did not create both protocol user records before repeat')
json.dump(state,open(sys.argv[4],'w',encoding='utf-8'),sort_keys=True)
print('PROTOCOL_USERS_BEFORE_REPEAT vless_clients=%d hysteria_users=%d master_accounts=%d' % (len(state['vless_clients']),len(state['hysteria_users']),len(state['master_accounts'])))
PY
  python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["token"])' "$G/admin-login-response.json" >"$G/admin-token"
  exec 5<"$G/admin-token"
  set +e
  /mnt/avari-cluster-ctl --node-add --host "$GUEST_IP" \
    --node-name "$NODE_NAME" --role direct --country TST \
    --domain "$NODE_DOMAIN" --api-url http://127.0.0.1:8081 \
    --port-profile classic_awg --protocols "$PROTOCOLS" \
    --master-url https://master.task099.test:18443 --master-token-fd 5 \
    --server-gate-archive /mnt/gate-archive --vless-port "$VLESS_PORT" \
    --vless-sni "$VLESS_SNI" --vless-xray-sha256 "$XRAY_SHA" \
    "${HYSTERIA_NODE_ARGS[@]}" >"$G/node-add-repeat.log" 2>&1
  REPEAT_RC=$?
  set -e
  [[ "$REPEAT_RC" == 0 ]] || { echo "NODE_ADD_REPEAT=FAIL exit=$REPEAT_RC"; sed -E 's/(password|token|secret)[^[:space:]]*/[REDACTED]/Ig' "$G/node-add-repeat.log"; exit "$REPEAT_RC"; }
  echo "NODE_ADD_REPEAT=PASS exit=0 protocols=$PROTOCOLS"
  curl -fsS --cacert "$G/master-test.crt" -H "@$G/admin.header" \
    https://master.task099.test:18443/api/v1/admin/nodes >"$G/nodes-repeat.json"
  NODE_ID_REPEAT="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); rows=d if isinstance(d,list) else d.get("nodes",[]); found=[x for x in rows if x.get("name")==sys.argv[2]]; print(found[0].get("id","") if len(found)==1 else "")' "$G/nodes-repeat.json" "$NODE_NAME")"
  [[ "$NODE_ID_REPEAT" == "$NODE_ID" ]] || { echo "FAIL Master node ID changed first=$NODE_ID second=$NODE_ID_REPEAT"; exit 1; }
  echo "MASTER_NODE_ID_SECOND=$NODE_ID_REPEAT"
  printf "Authorization: Bearer %s\n" "$(cat /etc/avari-server-gate/token)" >"$G/gate.header"
  curl -fsS -H "@$G/gate.header" http://127.0.0.1:9081/v1/vless/clients >"$G/vless-clients-after-repeat.json"
  curl -fsS --cacert "$G/master-test.crt" -H "@$G/admin.header" \
    https://master.task099.test:18443/api/v1/admin/users >"$G/master-users-after-repeat.json"
  python3 - "$G/vless-clients-after-repeat.json" "$HY_USERS_PATH" "$G/master-users-after-repeat.json" "$G/protocol-users-before-repeat.json" <<'PY'
import json,sys
before=json.load(open(sys.argv[4]))
vless=json.load(open(sys.argv[1])).get('clients',[])
hysteria=json.load(open(sys.argv[2]))
master=json.load(open(sys.argv[3]))
after={'vless_clients':sorted(vless),'hysteria_users':sorted(u.get('name','') for u in hysteria),'master_accounts':sorted([str(u.get('id','')),u.get('username','')] for u in master)}
if before!=after:
    import hashlib
    for key in ('vless_clients','hysteria_users','master_accounts'):
        left=json.dumps(before[key],separators=(',',':'),sort_keys=True).encode()
        right=json.dumps(after[key],separators=(',',':'),sort_keys=True).encode()
        print('PROTOCOL_USERS_DIFF '+key+' changed='+str(before[key]!=after[key]).lower()+
              ' before_count='+str(len(before[key]))+' after_count='+str(len(after[key]))+
              ' before_sha256='+hashlib.sha256(left).hexdigest()+' after_sha256='+hashlib.sha256(right).hexdigest())
    raise SystemExit('FAIL protocol users or Master accounts changed after repeated combined node-add')
print('PASS PROTOCOL_USERS_UNCHANGED_AFTER_REPEAT vless_clients=%d hysteria_users=%d master_accounts=%d' % (len(after['vless_clients']),len(after['hysteria_users']),len(after['master_accounts'])))
PY
  probe_vless_profile "$G/vless-client.json"
  probe_vless_profile "$G/vless-second-client.json"
  echo "PASS VLESS_TWO_SOCKS_GETS_AFTER_REPEAT status=200"
  probe_hysteria "$G/hysteria-client.yaml"
  probe_hysteria "$G/hysteria-second-client.yaml"
  echo "PASS HYSTERIA_TWO_QUIC_GETS_AFTER_REPEAT status=200"
  revoke_master_key "$G/hysteria-key-response.json"
  if probe_hysteria "$G/hysteria-client.yaml"; then
    echo "FAIL revoked Hysteria profile still fetched the loopback target"
    exit 1
  fi
  grep -qi 'authentication error' "$G/hysteria-client.log" || { echo "FAIL Hysteria client did not report auth rejection"; exit 1; }
  probe_hysteria "$G/hysteria-second-client.yaml"
  echo "PASS HYSTERIA_REVOKED_AUTH_DENIED survivor_status=200"
  revoke_master_key "$G/hysteria-second-response.json"

  systemctl stop hysteria-server.service
  for expected_load_state in loaded not-found; do
    [[ "$(systemctl show hysteria-server.service -p LoadState --value)" == "$expected_load_state" ]]
    [[ -s /etc/hysteria/config.yaml ]]
    [[ -z "$(ss -H -lun '( sport = :8443 )')" ]]
    curl -fsS http://127.0.0.1:8081/health | python3 -c \
      'import json,sys; assert json.load(sys.stdin).get("hysteria_available", False) is False'
    echo "PASS HYSTERIA_RELEASE_HEALTH load_state=$expected_load_state listener=false hysteria_available=false"
    if [[ "$expected_load_state" == loaded ]]; then
      # This unit belongs to the disposable VM. Preserve it for diagnostics.
      mv /etc/systemd/system/hysteria-server.service "$G/hysteria-server.service"
      systemctl daemon-reload
    fi
  done
fi

KEY_ID="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("id",""))' "$G/key-response.json")"
[[ -n "$KEY_ID" ]] || { echo "FAIL Master returned no VLESS key ID"; exit 1; }
revoke_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/key-revoke.json" -w '%{http_code}' \
  -H "@$G/user.header" -X DELETE "https://master.task099.test:18443/api/v1/keys/$KEY_ID")"
[[ "$revoke_code" == 200 ]] || { echo "FAIL VLESS key revoke HTTP=$revoke_code"; exit 1; }
get_code="$(curl -sS --cacert "$G/master-test.crt" -o "$G/key-after-revoke.json" -w '%{http_code}' \
  -H "@$G/user.header" "https://master.task099.test:18443/api/v1/keys/$KEY_ID")"
[[ "$get_code" == 404 ]] || { echo "FAIL revoked VLESS key still present HTTP=$get_code"; exit 1; }
echo "PASS synthetic VLESS key revoked through Master API"
printf "Authorization: Bearer %s\n" "$(cat /etc/avari-server-gate/token)" >"$G/gate.header"
curl -fsS -H "@$G/gate.header" http://127.0.0.1:9081/v1/vless/clients >"$G/vless-clients-after-revoke.json"
python3 - "$G/vless-clients-after-revoke.json" "$CLIENT_NAME" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); names=d.get('clients',[])
if sys.argv[2] in names: raise SystemExit('FAIL Gate still lists the revoked VLESS client')
print('PASS Gate no longer lists the revoked VLESS client')
PY
systemctl is-active --quiet xray.service
echo "PASS Xray remains active after key revoke"
start_vless_client || { echo "FAIL Xray client could not start for post-revoke probe"; report_xray_diagnostics; exit 1; }
if probe_socks_http >"$G/vless-revoked-probe.log" 2>&1; then
  echo "FAIL VLESS_REVOKE_NEW_CONNECTION_DENIED profile still fetched the loopback target"
  report_xray_diagnostics
  exit 1
fi
if ! grep -Eq '^VLESS_PROBE_ERROR=(socks-request|send-http-request|read-http-response) type=(RuntimeError|TimeoutError|ConnectionResetError|ConnectionAbortedError|BrokenPipeError|EOFError)' "$G/vless-revoked-probe.log"; then
  echo "FAIL revoked VLESS probe did not show a bounded remote transport denial"
  sed -E 's/[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}/[UUID_REDACTED]/g; s/[A-Za-z0-9_-]{43,}/[KEY_REDACTED]/g' "$G/vless-revoked-probe.log"
  report_xray_diagnostics
  exit 1
fi
awk -F'[ =]' '/^VLESS_PROBE_ERROR=/ { print "VLESS_REVOKE_PROBE_RESULT=DENIED stage=" $2 " error=" $4; found=1 } END { if (!found) exit 1 }' "$G/vless-revoked-probe.log"
echo "PASS VLESS_REVOKE_NEW_CONNECTION_DENIED Master key is 404, Gate client absent, and a fresh Xray SOCKS HTTP request is rejected"
kill "$VLESS_CLIENT_PID" 2>/dev/null || true
wait "$VLESS_CLIENT_PID" 2>/dev/null || true
VLESS_CLIENT_PID=""
probe_vless_profile "$G/vless-second-client.json"
echo "PASS VLESS_SURVIVOR_AFTER_REVOKE status=200"
revoke_master_key "$G/vless-second-response.json"
echo "VLESS_STAGING_RESULT=PASS"
