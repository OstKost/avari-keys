#!/usr/bin/env bash
set -euo pipefail

# Real Caddy internal renewal + Hysteria QUIC smoke in a disposable Ubuntu ARM64 VM.
BASE=$1
HY2=$2
CADDY=$3
BASE_SHA=50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e
HY2_SHA=e7c52241299fe85aba11e9d36e85d8d88ddbb5799ac0e33d272219d20e313bab
CADDY_SHA=762d7763ed8e303d50bf11fb0274627266907ea8c170720d7d9a6fd0b9bf5c65
[[ "$(shasum -a 256 "$BASE" | awk '{print $1}')" == "$BASE_SHA" ]] || { echo "FAIL base SHA256"; exit 2; }
[[ "$(shasum -a 256 "$HY2" | awk '{print $1}')" == "$HY2_SHA" ]] || { echo "FAIL Hysteria SHA256"; exit 2; }
[[ "$(shasum -a 256 "$CADDY" | awk '{print $1}')" == "$CADDY_SHA" ]] || { echo "FAIL Caddy SHA256"; exit 2; }
for x in qemu-system-aarch64 qemu-img hdiutil timeout python3; do command -v "$x" >/dev/null || { echo "FAIL missing $x"; exit 2; }; done
T=$(mktemp -d /tmp/avari-real-hy2.XXXXXX)
trap 'rm -rf "$T"' EXIT INT TERM
mkdir "$T/cidata" "$T/artifacts"
cp "$HY2" "$T/artifacts/hysteria"
cp "$CADDY" "$T/artifacts/caddy"
qemu-img create -f qcow2 -F qcow2 -b "$BASE" "$T/overlay.qcow2" >/dev/null
base64 < "$(dirname "$0")/avari-hysteria-cert-reload" | tr -d '\n' > "$T/hook.b64"
base64 < "$(dirname "$0")/avari-hysteria-cert.path.in" | tr -d '\n' > "$T/path.b64"
base64 < "$(dirname "$0")/avari-hysteria-cert.service" | tr -d '\n' > "$T/unit.b64"

cat > "$T/guest.sh" <<'GUEST'
#!/bin/bash
set -euo pipefail
G=/run/hy2-rotate
mkdir -m 700 "$G" /etc/avari-keys
install -m 755 /root/hook /usr/local/libexec/avari-hysteria-cert-reload
for u in hysteria-server.service avari-hysteria-cert.path avari-hysteria-cert.service; do
 state=$(systemctl show -p LoadState --value "$u" 2>/dev/null || true)
 [[ -z "$state" || "$state" == not-found ]] || { echo "FAIL existing unit $u LoadState=$state"; exit 1; }
done
cp /root/hook.service /etc/systemd/system/avari-hysteria-cert.service
cat >/etc/systemd/system/hysteria-server.service <<EOF
[Unit]
Description=Disposable real Hysteria test service
After=network.target
[Service]
Type=simple
ExecStart=/usr/local/bin/hysteria server -c $G/server.yaml
ExecStartPost=/bin/sh -c 'echo start >> $G/starts'
Restart=on-failure
RestartSec=1
EOF
python3 - "$G" <<'HTTP' >"$G/http.log" 2>&1 &
from http.server import BaseHTTPRequestHandler, HTTPServer
class Handler(BaseHTTPRequestHandler):
 def do_GET(self):
  body=b'local-hysteria-target'
  self.send_response(200)
  self.send_header('Content-Length', str(len(body)))
  self.end_headers()
  self.wfile.write(body)
 def log_message(self, *args): pass
HTTPServer(('127.0.0.1',18080),Handler).serve_forever()
HTTP
for i in $(seq 1 40); do
 python3 -c 'import socket; s=socket.create_connection(("127.0.0.1",18080),timeout=.2); s.close()' 2>/dev/null && break
 sleep .25
done
python3 -c 'import socket; s=socket.create_connection(("127.0.0.1",18080),timeout=1); s.close()' || { cat "$G/http.log"; echo 'FAIL local HTTP target startup'; exit 1; }
probe() {
 timeout 12 hysteria client -c "$G/client.yaml" >"$G/client.log" 2>&1 &
 cp=$!
  if python3 - "$G/body" <<'PROBE'
import socket,struct,sys,time
for _ in range(40):
 try:
  s=socket.create_connection(('127.0.0.1',11080),timeout=.5); break
 except OSError: time.sleep(.2)
else: raise SystemExit('SOCKS listener did not start')
s.settimeout(4)
s.sendall(b'\x05\x01\x00')
if s.recv(2)!=b'\x05\x00': raise SystemExit('SOCKS auth negotiation failed')
host=b'127.0.0.1'
s.sendall(b'\x05\x01\x00\x03'+bytes([len(host)])+host+struct.pack('!H',18080))
head=s.recv(4)
if len(head)!=4 or head[1]!=0: raise SystemExit('SOCKS CONNECT failed: '+repr(head))
alen={1:4,4:16}.get(head[3])
if alen: s.recv(alen)
elif head[3]==3: s.recv(s.recv(1)[0])
s.recv(2)
s.sendall(b'GET / HTTP/1.0\r\nHost: local.test\r\nConnection: close\r\n\r\n')
data=b''
while True:
 chunk=s.recv(4096)
 if not chunk: break
 data+=chunk
open(sys.argv[1],'wb').write(data)
if b'local-hysteria-target' not in data: raise SystemExit('unexpected local HTTP response: '+repr(data[-100:]))
PROBE
  then
   kill "$cp" 2>/dev/null || true; wait "$cp" 2>/dev/null || true
   return 0
  fi
  cat "$G/client.log"
  journalctl -u hysteria-server.service --no-pager -n 30
  kill "$cp" 2>/dev/null || true; wait "$cp" 2>/dev/null || true
  return 1
}
DOMAIN=caddy-hysteria-renew.test
CERT="$G/caddy-data/certificates/local/$DOMAIN/$DOMAIN.crt"
KEY="$G/caddy-data/certificates/local/$DOMAIN/$DOMAIN.key"
ROOT_CERT="$G/caddy-data/pki/authorities/local/root.crt"
mkdir -m 700 "$G/caddy-data" "$G/caddy-xdg" "$G/caddy-home"
state=$(systemctl show -p LoadState --value avari-test-caddy-renew.service 2>/dev/null || true)
[[ -z "$state" || "$state" == not-found ]] || { echo "FAIL existing Caddy test unit LoadState=$state"; exit 1; }
cat > "$G/Caddyfile" <<EOF
{
 admin 127.0.0.1:2019
 storage file_system $G/caddy-data
 auto_https disable_redirects
 renew_interval 5s
}
$DOMAIN:18443 {
 bind 127.0.0.1
 tls {
  issuer internal {
   lifetime 2m
  }
  renewal_window_ratio 0.9
 }
 respond "caddy-internal-renewal"
}
EOF
cat >/etc/systemd/system/avari-test-caddy-renew.service <<EOF
[Unit]
Description=Disposable Caddy internal issuer
After=network.target
[Service]
Type=simple
Environment=XDG_DATA_HOME=$G/caddy-xdg
Environment=HOME=$G/caddy-home
ExecStart=/usr/local/bin/caddy run --config $G/Caddyfile --adapter caddyfile
Restart=on-failure
EOF
systemctl daemon-reload
systemctl start avari-test-caddy-renew.service
for i in $(seq 1 80); do [[ -s "$ROOT_CERT" ]] && break; sleep .25; done
[[ -s "$ROOT_CERT" ]] || { journalctl -u avari-test-caddy-renew.service --no-pager -n 40; echo 'FAIL Caddy local CA startup'; exit 1; }
python3 - "$DOMAIN" <<'ISSUE'
import socket,ssl,sys,time
d=sys.argv[1]; ctx=ssl._create_unverified_context()
for _ in range(50):
 try:
  with socket.create_connection(('127.0.0.1',18443),timeout=1) as raw:
   with ctx.wrap_socket(raw,server_hostname=d) as tls:
    tls.sendall(('GET / HTTP/1.0\r\nHost: '+d+'\r\nConnection: close\r\n\r\n').encode()); tls.recv(1024)
  break
 except OSError: time.sleep(.2)
else: raise SystemExit('FAIL loopback TLS issuance request')
ISSUE
for i in $(seq 1 80); do [[ -s "$CERT" && -s "$KEY" ]] && break; sleep .25; done
[[ -s "$CERT" && -s "$KEY" ]] || { echo 'FAIL Caddy certificate/key paths'; find "$G/caddy-data" -type f; exit 1; }
S1=$(openssl x509 -in "$CERT" -noout -serial | cut -d= -f2)
printf 'CADDY_CERT_PATH=%s\nCADDY_KEY_PATH=%s\nCADDY_ROOT_PATH=%s\nCADDY_INITIAL_PUBLIC_SERIAL=%s\n' "$CERT" "$KEY" "$ROOT_CERT" "$S1"
openssl verify -CAfile "$ROOT_CERT" -untrusted "$G/caddy-data/pki/authorities/local/intermediate.crt" -verify_hostname "$DOMAIN" "$CERT"
cat > "$G/server.yaml" <<EOF
listen: 127.0.0.1:30443
tls:
  cert: $CERT
  key: $KEY
  sniGuard: strict
auth:
  type: password
  password: smoke-only
logLevel: warn
EOF
cat > "$G/client.yaml" <<EOF
server: 127.0.0.1:30443
auth: smoke-only
tls:
  sni: $DOMAIN
  insecure: false
  ca: $ROOT_CERT
socks5:
  listen: 127.0.0.1:11080
  disableUDP: true
EOF
printf 'CERT_PATH=%s\nKEY_PATH=%s\n' "$CERT" "$KEY" >/etc/avari-keys/hysteria-certificate.env
chmod 600 /etc/avari-keys/hysteria-certificate.env
sed "s|@CERT_PATH@|$CERT|g; s|@KEY_PATH@|$KEY|g" /root/path.in >/etc/systemd/system/avari-hysteria-cert.path
systemctl daemon-reload
systemctl start hysteria-server.service
for i in $(seq 1 40); do systemctl is-active --quiet hysteria-server.service && break; sleep .25; done
systemctl is-active --quiet hysteria-server.service || { journalctl -u hysteria-server.service --no-pager -n 40; echo 'FAIL Caddy-backed Hysteria start'; exit 1; }
systemctl start avari-hysteria-cert.path
echo "CHECK initial Caddy QUIC GET serial=$S1"
probe || { echo 'FAIL initial real QUIC GET'; exit 1; }
baseline=$(wc -l < "$G/starts")
echo "CHECK waiting automatic Caddy renewal timeout=180s baseline_restarts=$baseline"
for i in $(seq 1 180); do S2=$(openssl x509 -in "$CERT" -noout -serial 2>/dev/null | cut -d= -f2 || true); [[ -n "$S2" && "$S2" != "$S1" ]] && break; sleep 1; done
[[ -n "${S2:-}" && "$S2" != "$S1" ]] || { journalctl -u avari-test-caddy-renew.service --no-pager -n 80; echo "FAIL automatic Caddy renewal timeout serial=$S1 current=${S2:-missing}"; exit 1; }
for i in $(seq 1 60); do [[ "$(wc -l < "$G/starts")" -ge $((baseline+1)) ]] && break; sleep 1; done
restarts=$(wc -l < "$G/starts")
[[ "$restarts" -ge $((baseline+1)) ]] || { journalctl -u avari-hysteria-cert.service --no-pager -n 80; echo 'FAIL path hook restart'; exit 1; }
systemctl is-active --quiet hysteria-server.service || { echo 'FAIL Hysteria inactive after renewal'; exit 1; }
openssl verify -CAfile "$ROOT_CERT" -untrusted "$G/caddy-data/pki/authorities/local/intermediate.crt" -verify_hostname "$DOMAIN" "$CERT"
echo "CHECK renewed Caddy QUIC GET serial=$S2 restarts=$restarts"
probe || { echo 'FAIL renewed real QUIC GET'; exit 1; }
echo "PASS automatic Caddy renewal serial $S1 -> $S2; real systemd hook and QUIC GET before/after; CA trust verified"
echo 'SCOPE: Caddy internal issuer; no public CA issuance or production service'
exit 0
GUEST
base64 < "$T/guest.sh" | tr -d '\n' > "$T/guest.b64"
python3 - "$T" <<'PY'
import pathlib,sys
p=pathlib.Path(sys.argv[1])
items=[("hook","/root/hook.b64"),("guest","/root/guest.b64"),("path","/root/path.b64"),("unit","/root/unit.b64")]
out=["#cloud-config","datasource_list: [ NoCloud, None ]","write_files:"]
for name,path in items:
 out += ["  - path: "+path,"    permissions: \"0600\"","    content: "+(p/(name+".b64")).read_text()]
out += ["  - path: /root/boot-test","    permissions: \"0700\"","    content: |",
 "      #!/bin/bash","      set -e",
 "      mkdir -p /mnt/artifacts; mount -o ro /dev/disk/by-label/ARTIFACTS /mnt/artifacts",
 "      install -m 755 /mnt/artifacts/hysteria /usr/local/bin/hysteria; install -m 755 /mnt/artifacts/caddy /usr/local/bin/caddy",
 "      for n in hook guest path unit; do base64 -d /root/$n.b64 > /root/$n; done",
 "      install -m 755 /root/hook /root/hook.bin; install -m 700 /root/guest /root/guest.sh",
 "      install -m 644 /root/path /root/path.in; install -m 644 /root/unit /root/hook.service",
 "      install -d -m 755 /usr/local/libexec; cp /root/hook.bin /usr/local/libexec/avari-hysteria-cert-reload",
 "      set +e; /root/guest.sh > /root/result.log 2>&1; rc=$?; set -e; echo RUNNER_EXIT=$rc >>/root/result.log; cat /root/result.log >/dev/ttyAMA0; systemctl poweroff",
 "runcmd:","  - /root/boot-test"]
(p/"cidata/user-data").write_text("\n".join(out)+"\n")
(p/"cidata/meta-data").write_text("instance-id: avari-caddy-renewal-test-v1\nlocal-hostname: avari-caddy-renewal-test\n")
(p/"cidata/network-config").write_text('''version: 2\nethernets:\n  testnic:\n    match:\n      macaddress: "52:54:00:12:34:5a"\n    set-name: eth0\n    dhcp4: true\n    dhcp6: false\n''')
PY
hdiutil makehybrid -o "$T/seed.iso" -iso -joliet -default-volume-name CIDATA "$T/cidata" >/dev/null 2>&1
hdiutil makehybrid -o "$T/artifacts.iso" -iso -joliet -default-volume-name ARTIFACTS "$T/artifacts" >/dev/null 2>&1
set +e
timeout 360 qemu-system-aarch64 -machine virt,accel=hvf -cpu host -smp 4 -m 4096 \
 -drive if=pflash,format=raw,readonly=on,file=/opt/homebrew/share/qemu/edk2-aarch64-code.fd \
 -drive if=none,id=osdisk,file="$T/overlay.qcow2",format=qcow2 -device virtio-blk-pci,drive=osdisk,bootindex=1 \
 -drive file="$T/seed.iso",media=cdrom,if=virtio -drive file="$T/artifacts.iso",media=cdrom,if=virtio \
 -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:12:34:5a -nographic >"$T/console.log" 2>&1
qrc=$?
set -e
awk '/CADDY_CERT_PATH=/{show=1} show{print} /RUNNER_EXIT=/{exit}' "$T/console.log" | tail -100
if [[ "$qrc" -eq 124 ]]; then echo "FAIL QEMU timeout at 360s"; exit 1; fi
rg -a 'RUNNER_EXIT=0' "$T/console.log" >/dev/null || { echo "FAIL guest runner; QEMU rc=$qrc"; exit 1; }
