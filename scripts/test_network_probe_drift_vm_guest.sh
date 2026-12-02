#!/usr/bin/env bash
set -euo pipefail

# Disposable TASK-102 probe integration fixture; must run only inside the VM wrapper.
G=/run/task102-probe-drift
SLAVE_UNIT=avari-task102-slave.service
MASTER_UNIT=avari-task102-master.service
DOMAIN=probe-drift.test
FIRST=192.0.2.10
SECOND=192.0.2.11
PORT=18443
mkdir -m 700 -p "$G" /etc/avari-keys /mnt/artifacts
mount -o ro LABEL=ARTIFACTS /mnt/artifacts
install -m 755 /mnt/artifacts/avari-slave /usr/local/bin/avari-slave
install -m 755 /mnt/artifacts/avari-master /usr/local/bin/avari-master
for unit in "$SLAVE_UNIT" "$MASTER_UNIT"; do
  state=$(systemctl show -p LoadState --value "$unit" 2>/dev/null || true)
  [[ -z "$state" || "$state" == not-found ]] || { echo "FAIL pre-existing unit $unit"; exit 1; }
done
ip addr add "$FIRST/32" dev lo
ip addr add "$SECOND/32" dev lo
printf '%s %s\n' "$FIRST" "$DOMAIN" > /etc/hosts
cat > "$G/listener.py" <<PY
from http.server import BaseHTTPRequestHandler,HTTPServer
class H(BaseHTTPRequestHandler):
 def do_GET(self): self.send_response(200); self.end_headers(); self.wfile.write(b'test-probe')
 def log_message(self,*a): pass
HTTPServer(('0.0.0.0',$PORT),H).serve_forever()
PY
python3 "$G/listener.py" >"$G/listener.log" 2>&1 & LISTENER_PID=$!
echo "[{\"node_id\":1,\"domain\":\"$DOMAIN\",\"port\":$PORT}]" > "$G/targets.json"
cat > "$G/slave.env" <<ENV
SLAVE_HOST=127.0.0.1
SLAVE_PORT=18081
SLAVE_API_KEY=task102-local-key
AWG_USE_MOCK=1
NETWORK_PROBE_TARGETS='$(cat "$G/targets.json")'
FIREWALL_STATE_PATH=$G/firewall.json
ENV
chmod 600 "$G/slave.env"
cat > "/etc/systemd/system/$SLAVE_UNIT" <<EOF2
[Unit]
Description=Disposable TASK-102 Slave
After=network.target
[Service]
EnvironmentFile=$G/slave.env
ExecStart=/usr/local/bin/avari-slave
Restart=on-failure
EOF2
printf "NETWORK_PROBE_TARGETS='%s'\n" "$(cat "$G/targets.json")" > "$G/master.env"
cat > "/etc/systemd/system/$MASTER_UNIT" <<EOF2
[Unit]
Description=Disposable TASK-102 Master
After=network.target $SLAVE_UNIT
[Service]
Environment=MASTER_PORT=18080
Environment=DB_PATH=$G/master.sqlite
Environment=JWT_SECRET=task102-local-jwt
Environment=ADMIN_USER=task102-admin
Environment=ADMIN_PASSWORD=task102-password
Environment=HEALTHCHECK_INTERVAL_SEC=1
Environment=HEALTHCHECK_TIMEOUT_SEC=3
EnvironmentFile=$G/master.env
ExecStart=/usr/local/bin/avari-master
Restart=on-failure
EOF2
systemctl daemon-reload
systemctl start "$SLAVE_UNIT" "$MASTER_UNIT"
python3 - <<'PYENV'
import json,subprocess
for unit in ("avari-task102-slave.service","avari-task102-master.service"):
 pid=subprocess.check_output(["systemctl","show","-p","MainPID","--value",unit],text=True).strip()
 env=open(f"/proc/{pid}/environ","rb").read().split(b"\0")
 value=next((x.split(b"=",1)[1].decode() for x in env if x.startswith(b"NETWORK_PROBE_TARGETS=")),"")
 parsed=json.loads(value)
 if parsed != [{"node_id":1,"domain":"probe-drift.test","port":18443}]: raise SystemExit("FAIL probe target env mismatch for "+unit)
 print("PROCESS_TARGET_CONFIG="+unit+" "+json.dumps(parsed,separators=(",",":")),flush=True)
PYENV
python3 -u - <<'PY'
import json,time,urllib.request
print('WAIT_SERVICES=18081,18080',flush=True)
for port in (18081,18080):
 for _ in range(80):
  try:
   urllib.request.urlopen(f'http://127.0.0.1:{port}/health',timeout=.5); break
  except Exception: time.sleep(.25)
 else: raise SystemExit(f'FAIL service startup port={port}')
base='http://127.0.0.1:18080'
def call(method,path,body=None,token=None):
 data=None if body is None else json.dumps(body).encode(); headers={'Content-Type':'application/json'}
 if token: headers['Authorization']='Bearer '+token
 req=urllib.request.Request(base+path,data=data,headers=headers,method=method)
 with urllib.request.urlopen(req,timeout=5) as r: return json.load(r)
print('MASTER_LOGIN=start',flush=True)
token=call('POST','/api/v1/auth/login',{'username':'task102-admin','password':'task102-password'})['token']
print('MASTER_LOGIN=ok',flush=True)
node=call('PUT','/api/v1/admin/nodes/bootstrap',{'name':'task102-gateway','type':'cascade','country_code':'TST','provider_url':'local-only','api_url':'http://127.0.0.1:18081','api_key':'task102-local-key'},token)
print('MASTER_BOOTSTRAP=ok node_id='+str(node.get('id')),flush=True)
open('/run/task102-probe-drift/token','w').write(token); open('/run/task102-probe-drift/node','w').write(str(node['id']))
PY
python3 -u - <<'PY'
import json,time,urllib.request
G='/run/task102-probe-drift'; base='http://127.0.0.1:18080'; nid=open(G+'/node').read(); token=open(G+'/token').read()
def detail():
 q=urllib.request.Request(base+'/api/v1/admin/nodes/'+nid,headers={'Authorization':'Bearer '+token})
 with urllib.request.urlopen(q,timeout=5) as r: return json.load(r)
def await_samples(ip, previous=None, timeout=190):
 last=[]
 end=time.time()+timeout
 while time.time()<end:
  d=detail(); probes=d.get('network_probes',[])
  m0=[p for p in probes if p.get('source')=='M0']; s0=[p for p in probes if p.get('source')=='S0']
  if m0 and s0:
   a,b=m0[-1],s0[-1]; last=[a,b]
   def good(p):
    checks={c.get('kind'):c for c in p.get('checks',[])}
    return p.get('checked_at') and p.get('source') in ('M0','S0') and checks.get('dns',{}).get('target')=='probe-drift.test' and checks.get('dns',{}).get('ok') is True and checks.get('ip_icmp',{}).get('target')==ip and checks.get('ip_tcp',{}).get('target')==ip+':18443' and checks.get('ip_icmp',{}).get('ok') is True and checks.get('ip_tcp',{}).get('ok') is True
   if good(a) and good(b) and (previous is None or a.get('checked_at')>previous[0] and b.get('checked_at')>previous[1]): return a.get('checked_at'),b.get('checked_at')
  time.sleep(2)
 print('LAST_SAMPLE='+json.dumps(last,separators=(',',':')),flush=True)
 raise SystemExit('FAIL no fresh M0/S0 DNS/ICMP/TCP samples for '+ip)
first=await_samples('192.0.2.10')
print('SAMPLES_STAGE=initial source=M0,S0 checked_at='+','.join(first)+' target=192.0.2.10')
with open('/etc/hosts','w') as f: f.write('192.0.2.11 probe-drift.test\n')
second=await_samples('192.0.2.11',first)
print('SAMPLES_STAGE=dns-changed source=M0,S0 checked_at='+','.join(second)+' target=192.0.2.11 old_target=absent')
PY
systemctl stop "$MASTER_UNIT" "$SLAVE_UNIT"
kill "$LISTENER_PID" 2>/dev/null || true
echo 'PASS TASK-102 disposable loopback DNS target drift M0/S0'
echo 'SCOPE=private VM SQLite, RFC5737 loopback aliases, no external DNS or inventory'
