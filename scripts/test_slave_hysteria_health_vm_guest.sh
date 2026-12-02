#!/usr/bin/env bash
set -euo pipefail

G=/run/task100-hysteria-smoke
SLAVE_UNIT=avari-task100-slave-health-smoke.service
HY_UNIT=hysteria-server.service
MASTER_UNIT=avari-task100-master-health-smoke.service
CERT="$G/cert.pem"
KEY="$G/key.pem"
mkdir -m 700 -p "$G" /etc/avari-keys
install -m 755 /media/artifacts/avari-slave /usr/local/bin/avari-slave
install -m 755 /media/artifacts/avari-master /usr/local/bin/avari-master
install -m 755 /media/artifacts/hysteria /usr/local/bin/hysteria

for unit in "$HY_UNIT" "$SLAVE_UNIT" "$MASTER_UNIT"; do
  load=$(systemctl show -p LoadState --value "$unit" 2>/dev/null || true)
  [[ -z "$load" || "$load" == not-found ]] || { echo "FAIL pre-existing test unit $unit LoadState=$load"; exit 1; }
done

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=hysteria-health-smoke.test' \
  -addext 'subjectAltName=DNS:hysteria-health-smoke.test' -keyout "$KEY" -out "$CERT" >/dev/null 2>&1
printf '[]\n' > "$G/hysteria-users.json"
cat > "$G/hysteria.yaml" <<EOF
listen: 127.0.0.1:30443
tls:
  cert: $CERT
  key: $KEY
auth:
  type: password
  password: local-smoke-only
logLevel: warn
EOF
cat > "$G/slave.env" <<EOF
SLAVE_HOST=127.0.0.1
SLAVE_PORT=18081
SLAVE_API_KEY=local-smoke-slave-key
AWG_USE_MOCK=1
HYSTERIA_ENABLED=true
HYSTERIA_SERVER=hysteria-health-smoke.test
HYSTERIA_PORT=30443
HYSTERIA_USERS_PATH=$G/hysteria-users.json
MIERU_ENABLED=false
VLESS_ENABLED=0
UPDATE_STATE_PATH=$G/update-mode.json
UPDATE_BINARY_PATH=/usr/local/bin/avari-slave
FIREWALL_STATE_PATH=$G/firewall-state.json
EOF
chmod 600 "$G/slave.env"
cat >/etc/systemd/system/$SLAVE_UNIT <<EOF
[Unit]
Description=Disposable local Slave health smoke
After=network.target
[Service]
Type=simple
EnvironmentFile=$G/slave.env
ExecStart=/usr/local/bin/avari-slave
Restart=on-failure
RestartSec=1
EOF
systemctl daemon-reload
systemctl start "$SLAVE_UNIT"
for i in $(seq 1 60); do
  systemctl is-active --quiet "$SLAVE_UNIT" && python3 -c 'import socket; socket.create_connection(("127.0.0.1",18081),timeout=.2).close()' 2>/dev/null && break
  sleep .25
done
systemctl is-active --quiet "$SLAVE_UNIT" || { journalctl -u "$SLAVE_UNIT" --no-pager -n 40; echo 'FAIL local Slave service startup'; exit 1; }

check_health() {
  python3 - "$1" "$2" <<'HEALTH'
import json,sys,urllib.request
stage,expected=sys.argv[1],sys.argv[2] == 'true'
with urllib.request.urlopen('http://127.0.0.1:18081/health',timeout=3) as r:
 health=json.load(r)
flags={k:bool(health.get(k,False)) for k in ('awg_available','hysteria_available','mieru_available','vless_available')}
if health.get('status')!='ok' or health.get('service')!='avari-slave': raise SystemExit('FAIL unexpected Slave /health identity: '+repr(health))
if flags['hysteria_available'] != expected: raise SystemExit('FAIL '+stage+' expected hysteria_available='+str(expected)+', got '+repr(flags))
if not flags['awg_available'] or flags['mieru_available'] or flags['vless_available']: raise SystemExit('FAIL unexpected non-Hysteria health flags: '+repr(flags))
print('HEALTH_STAGE='+stage+' /health_flags awg_available='+str(flags['awg_available']).lower()+' hysteria_available='+str(flags['hysteria_available']).lower()+' mieru_available='+str(flags['mieru_available']).lower()+' vless_available='+str(flags['vless_available']).lower())
HEALTH
}

start_master_and_register_slave() {
  cat >"/etc/systemd/system/$MASTER_UNIT" <<EOF
[Unit]
Description=Disposable TASK-100 local Master health smoke
After=network.target
[Service]
Type=simple
Environment=MASTER_PORT=18080
Environment=DB_PATH=$G/master.sqlite
Environment=JWT_SECRET=task100-smoke-jwt-secret-only
Environment=ADMIN_USER=task100-smoke-admin
Environment=ADMIN_PASSWORD=task100-smoke-password-only
Environment=HEALTHCHECK_INTERVAL_SEC=1
Environment=HEALTHCHECK_TIMEOUT_SEC=2
ExecStart=/usr/local/bin/avari-master
Restart=on-failure
RestartSec=1
EOF
  systemctl daemon-reload
  systemctl start "$MASTER_UNIT"
  python3 - <<'MASTER_WAIT'
import time,urllib.request
for _ in range(80):
 try:
  with urllib.request.urlopen('http://127.0.0.1:18080/health',timeout=.5) as r:
   if r.status == 200: break
 except Exception: pass
 time.sleep(.25)
else: raise SystemExit('FAIL disposable Master API did not start')
MASTER_WAIT
  python3 - "$G/master-node-id" "$G/admin-token" <<'MASTER_REGISTER'
import json,sys,time,urllib.error,urllib.request
base='http://127.0.0.1:18080'
def call(method,path,body=None,token=None):
 data=None if body is None else json.dumps(body).encode()
 headers={'Content-Type':'application/json'}
 if token: headers['Authorization']='Bearer '+token
 request=urllib.request.Request(base+path,data=data,headers=headers,method=method)
 with urllib.request.urlopen(request,timeout=4) as response:
  return json.load(response)
login=call('POST','/api/v1/auth/login',{'username':'task100-smoke-admin','password':'task100-smoke-password-only'})
token=login.get('token')
if not token: raise SystemExit('FAIL Master admin login returned no token')
open(sys.argv[2],'w').write(token)
node=call('PUT','/api/v1/admin/nodes/bootstrap',{
 'name':'task100-hysteria-health-smoke','type':'direct','country_code':'TST',
 'provider_url':'local-only','api_url':'http://127.0.0.1:18081',
 'api_key':'local-smoke-slave-key','has_hysteria':True,'has_mieru':False,
 'has_vless':False,'port_profile':'custom','awg_port':30444,'hysteria_port':30443
},token)
if not node.get('id'): raise SystemExit('FAIL bootstrap response has no node ID: '+repr(node))
open(sys.argv[1],'w').write(str(node['id']))
print('MASTER_REGISTERED_NODE_ID='+str(node['id'])+' API_URL=http://127.0.0.1:18081 source=local-Slave-bootstrap')
MASTER_REGISTER
}

check_master() {
  python3 - "$G/master-node-id" "$1" "$2" "$3" <<'MASTER_HEALTH'
import json,sys,time,urllib.request
node_id=int(open(sys.argv[1]).read())
stage,expected,expected_server=sys.argv[2],sys.argv[3]=='true',sys.argv[4]
base='http://127.0.0.1:18080'
request=urllib.request.Request(base+'/api/v1/admin/nodes/'+str(node_id),headers={'Authorization':'Bearer '+open('/run/task100-hysteria-smoke/admin-token').read()})
last=None
for _ in range(50):
 try:
  with urllib.request.urlopen(request,timeout=4) as response: last=json.load(response)
  health=last.get('health') or {}
  api=last.get('api_status') or {}
  server=last.get('server_status') or {}
  actual_hysteria=health.get('hysteria_available')
  health_matches=(actual_hysteria is True) if expected else actual_hysteria in (None,False)
  if health_matches and api.get('state')=='available' and server.get('state')==expected_server:
   flags={k:bool(health.get(k,False)) for k in ('awg_available','hysteria_available','mieru_available','vless_available')}
   if not flags['awg_available'] or flags['mieru_available'] or flags['vless_available']:
    raise SystemExit('FAIL Master nested health flags unexpected: '+repr(flags))
   hysteria_field='omitted(omitempty)' if 'hysteria_available' not in health else str(flags['hysteria_available']).lower()
   print('MASTER_STAGE='+stage+' api_status='+api.get('state','')+' server_status='+server.get('state','')+' /health_flags awg_available='+str(flags['awg_available']).lower()+' hysteria_available='+hysteria_field+' mieru_available='+str(flags['mieru_available']).lower()+' vless_available='+str(flags['vless_available']).lower())
   break
 except Exception as exc:
  last={'error':repr(exc)}
 time.sleep(.25)
else: raise SystemExit('FAIL Master detail did not reflect '+stage+': '+repr(last))
MASTER_HEALTH
}

[[ -s "$G/hysteria.yaml" && -s "$CERT" && -s "$KEY" ]] || { echo 'FAIL Hysteria test config/certificate missing'; exit 1; }
LOAD=$(systemctl show -p LoadState --value "$HY_UNIT" 2>/dev/null || true)
[[ "$LOAD" == not-found ]] || { echo "FAIL expected unit absent, got LoadState=$LOAD"; exit 1; }
echo "LOCAL_ARTIFACT=Slave_build_linux_arm64_SHA256=$(sha256sum /usr/local/bin/avari-slave | awk '{print $1}') Hysteria_verified_SHA256=$(sha256sum /usr/local/bin/hysteria | awk '{print $1}')"
echo "LOCAL_ARTIFACT=Master_build_linux_arm64_SHA256=$(sha256sum /usr/local/bin/avari-master | awk '{print $1}') SQLite=$G/master.sqlite"
echo "STATE=unit-absent config_exists=true cert_key_exists=true UNIT_LOAD_STATE=$LOAD listener=absent"
check_health unit-absent false
start_master_and_register_slave
check_master unit-absent false yellow

cat > "/etc/systemd/system/$HY_UNIT" <<EOF
[Unit]
Description=Disposable Hysteria health test service
After=network.target
[Service]
Type=simple
ExecStart=/usr/local/bin/hysteria server -c $G/hysteria.yaml
Restart=on-failure
RestartSec=1
EOF
systemctl daemon-reload
LOAD=$(systemctl show -p LoadState --value "$HY_UNIT")
ACTIVE=$(systemctl show -p ActiveState --value "$HY_UNIT")
[[ "$LOAD" == loaded && "$ACTIVE" == inactive ]] || { echo "FAIL expected loaded inactive unit, got LoadState=$LOAD ActiveState=$ACTIVE"; exit 1; }
echo "STATE=unit-stopped config_exists=true cert_key_exists=true UNIT_LOAD_STATE=$LOAD UNIT_ACTIVE_STATE=$ACTIVE listener=absent"
check_health unit-stopped false
check_master unit-stopped false yellow

systemctl start "$HY_UNIT"
for i in $(seq 1 80); do
  systemctl is-active --quiet "$HY_UNIT" && ss -H -lunp 'sport = :30443' | grep -q . && break
  sleep .25
done
ACTIVE=$(systemctl show -p ActiveState --value "$HY_UNIT")
LISTENER=$(ss -H -lunp 'sport = :30443' || true)
[[ "$ACTIVE" == active && -n "$LISTENER" ]] || { journalctl -u "$HY_UNIT" --no-pager -n 50; echo "FAIL active service/listener; ActiveState=$ACTIVE listener=$LISTENER"; exit 1; }
echo "STATE=unit-active UNIT_LOAD_STATE=$LOAD UNIT_ACTIVE_STATE=$ACTIVE MAIN_PID=$(systemctl show -p MainPID --value "$HY_UNIT") LISTENER=$LISTENER"
check_health unit-active true
check_master unit-active true green

systemctl stop "$HY_UNIT" "$SLAVE_UNIT" "$MASTER_UNIT"
echo 'PASS real Hysteria systemd unit source and loopback UDP listener matched Slave /health in absent, stopped, active states'
echo 'PASS registered local Slave health flags and documented Master server-status aggregate matched absent, stopped, active states'
echo 'SCOPE=local Slave/Master builds and verified Hysteria artifact in disposable Ubuntu ARM64 VM; local test SQLite/bootstrap only, no published release or production node'
