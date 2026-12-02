#!/usr/bin/env bash
set -euo pipefail

# Real Hysteria v2.14.0 rotation smoke in a disposable Ubuntu ARM64 VM.
# This exercises synthetic CA-signed file rotation, not Caddy issuance.
BASE=$1
HY2=$2
BASE_SHA=50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e
HY2_SHA=e7c52241299fe85aba11e9d36e85d8d88ddbb5799ac0e33d272219d20e313bab
[[ "$(shasum -a 256 "$BASE" | awk '{print $1}')" == "$BASE_SHA" ]] || { echo "FAIL base SHA256"; exit 2; }
[[ "$(shasum -a 256 "$HY2" | awk '{print $1}')" == "$HY2_SHA" ]] || { echo "FAIL Hysteria SHA256"; exit 2; }
for x in qemu-system-aarch64 qemu-img hdiutil timeout python3; do command -v "$x" >/dev/null || { echo "FAIL missing $x"; exit 2; }; done
T=$(mktemp -d /tmp/avari-real-hy2.XXXXXX)
trap 'rm -rf "$T"' EXIT INT TERM
mkdir "$T/cidata"
qemu-img create -f qcow2 -F qcow2 -b "$BASE" "$T/overlay.qcow2" >/dev/null
base64 < "$HY2" | tr -d '\n' > "$T/hy2.b64"
base64 < "$(dirname "$0")/avari-hysteria-cert-reload" | tr -d '\n' > "$T/hook.b64"
base64 < "$(dirname "$0")/avari-hysteria-cert.path.in" | tr -d '\n' > "$T/path.b64"
base64 < "$(dirname "$0")/avari-hysteria-cert.service" | tr -d '\n' > "$T/unit.b64"

cat > "$T/guest.sh" <<'GUEST'
#!/bin/bash
set -euo pipefail
G=/run/hy2-rotate
mkdir -m 700 "$G" /etc/avari-keys
install -m 755 /root/hysteria /usr/local/bin/hysteria
install -m 755 /root/hook /usr/local/libexec/avari-hysteria-cert-reload
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj '/CN=CA1' -addext 'basicConstraints=critical,CA:TRUE' -keyout "$G/ca1.key" -out "$G/ca1.pem" >/dev/null 2>&1
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj '/CN=CA2' -addext 'basicConstraints=critical,CA:TRUE' -keyout "$G/ca2.key" -out "$G/ca2.pem" >/dev/null 2>&1
leaf() {
 openssl req -new -newkey rsa:2048 -nodes -subj '/CN=hysteria.test' -keyout "$G/$2.key" -out "$G/$2.csr" >/dev/null 2>&1
 printf 'subjectAltName=DNS:hysteria.test\nextendedKeyUsage=serverAuth\n' > "$G/$2.ext"
 openssl x509 -req -in "$G/$2.csr" -CA "$G/$1.pem" -CAkey "$G/$1.key" -set_serial "$3" -days 2 -extfile "$G/$2.ext" -out "$G/$2.pem" >/dev/null 2>&1
}
leaf ca1 first 0x10701
leaf ca2 second 0x10702
S1=$(openssl x509 -in "$G/first.pem" -noout -serial | cut -d= -f2)
S2=$(openssl x509 -in "$G/second.pem" -noout -serial | cut -d= -f2)
install -m 600 "$G/first.pem" "$G/cert.pem"
install -m 600 "$G/first.key" "$G/key.pem"
install -m 600 "$G/ca1.pem" "$G/trust.pem"
printf 'CERT_PATH=%s\nKEY_PATH=%s\n' "$G/cert.pem" "$G/key.pem" >/etc/avari-keys/hysteria-certificate.env
chmod 600 /etc/avari-keys/hysteria-certificate.env
sed "s|@CERT_PATH@|$G/cert.pem|g; s|@KEY_PATH@|$G/key.pem|g" /root/path.in >/etc/systemd/system/avari-hysteria-cert.path
cp /root/hook.service /etc/systemd/system/avari-hysteria-cert.service
cat > "$G/server.yaml" <<EOF
listen: 127.0.0.1:30443
tls:
  cert: $G/cert.pem
  key: $G/key.pem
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
  sni: hysteria.test
  insecure: false
  ca: $G/trust.pem
socks5:
  listen: 127.0.0.1:11080
  disableUDP: true
EOF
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
systemctl daemon-reload
systemctl start avari-hysteria-cert.path hysteria-server.service
for i in $(seq 1 40); do systemctl is-active --quiet hysteria-server.service && [[ -s "$G/starts" ]] && break; sleep .25; done
systemctl is-active --quiet hysteria-server.service || { journalctl -u hysteria-server.service --no-pager -n 40; echo 'FAIL server startup'; exit 1; }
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
echo "CHECK pre-rotation CA1 QUIC GET serial=$S1"
probe || { echo 'FAIL CA1 initial client GET'; exit 1; }
install -m 600 "$G/ca2.pem" "$G/trust.pem"
if probe; then echo 'FAIL CA2 accepted before rotation'; exit 1; fi
echo 'PASS CA1 trusted, CA2 rejected before rotation'
install -m 600 "$G/ca1.pem" "$G/trust.pem"
base=$(wc -l < "$G/starts")
install -m 600 "$G/second.pem" "$G/cert.new"
install -m 600 "$G/second.key" "$G/key.new"
mv "$G/cert.new" "$G/cert.pem"
mv "$G/key.new" "$G/key.pem"
for i in $(seq 1 60); do [[ "$(wc -l < "$G/starts")" -ge $((base+1)) ]] && break; sleep .25; done
[[ "$(wc -l < "$G/starts")" -eq $((base+1)) ]] || { journalctl -u avari-hysteria-cert.service --no-pager -n 60; echo 'FAIL automatic hook restart'; exit 1; }
systemctl is-active --quiet hysteria-server.service || { echo 'FAIL server inactive after rotation'; exit 1; }
install -m 600 "$G/ca1.pem" "$G/trust.pem"
if probe; then echo 'FAIL CA1 accepted after rotation'; exit 1; fi
install -m 600 "$G/ca2.pem" "$G/trust.pem"
echo "CHECK post-rotation CA2 QUIC GET serial=$S2"
probe || { echo 'FAIL CA2 post-rotation client GET'; exit 1; }
echo 'PASS CA1 -> CA2 trust transition; real QUIC GET succeeded on both sides; exactly one hook restart'
echo 'LIMIT: synthetic CA-signed pair replacement, not Caddy issuance'
GUEST
base64 < "$T/guest.sh" | tr -d '\n' > "$T/guest.b64"
python3 - "$T" <<'PY'
import pathlib,sys
p=pathlib.Path(sys.argv[1])
items=[("hy2","/root/hy2.b64"),("hook","/root/hook.b64"),("guest","/root/guest.b64"),("path","/root/path.b64"),("unit","/root/unit.b64")]
out=["#cloud-config","datasource_list: [ NoCloud, None ]","write_files:"]
for name,path in items:
 out += ["  - path: "+path,"    permissions: \"0600\"","    content: "+(p/(name+".b64")).read_text()]
out += ["  - path: /root/boot-test","    permissions: \"0700\"","    content: |",
 "      #!/bin/bash","      set -e",
 "      for n in hy2 hook guest path unit; do base64 -d /root/$n.b64 > /root/$n; done",
 "      install -m 755 /root/hy2 /root/hysteria; install -m 755 /root/hook /root/hook.bin; install -m 700 /root/guest /root/guest.sh",
 "      install -m 644 /root/path /root/path.in; install -m 644 /root/unit /root/hook.service",
 "      install -d -m 755 /usr/local/libexec; cp /root/hook.bin /usr/local/libexec/avari-hysteria-cert-reload",
 "      set +e; /root/guest.sh > /root/result.log 2>&1; rc=$?; set -e; echo RUNNER_EXIT=$rc >>/root/result.log; cat /root/result.log >/dev/ttyAMA0; systemctl poweroff",
 "runcmd:","  - /root/boot-test"]
(p/"cidata/user-data").write_text("\n".join(out)+"\n")
(p/"cidata/meta-data").write_text("instance-id: avari-hy2-rotation-2\nlocal-hostname: avari-hy2-rotation\n")
(p/"cidata/network-config").write_text('''version: 2\nethernets:\n  testnic:\n    match:\n      macaddress: "52:54:00:12:34:58"\n    set-name: eth0\n    dhcp4: true\n    dhcp6: false\n''')
PY
hdiutil makehybrid -o "$T/seed.iso" -iso -joliet -default-volume-name CIDATA "$T/cidata" >/dev/null 2>&1
set +e
timeout 240 qemu-system-aarch64 -machine virt,accel=hvf -cpu host -smp 4 -m 4096 \
 -drive if=pflash,format=raw,readonly=on,file=/opt/homebrew/share/qemu/edk2-aarch64-code.fd \
 -drive if=none,id=osdisk,file="$T/overlay.qcow2",format=qcow2 -device virtio-blk-pci,drive=osdisk,bootindex=1 \
 -drive file="$T/seed.iso",media=cdrom,if=virtio \
 -nic user,restrict=on,model=virtio-net-pci,mac=52:54:00:12:34:58 -nographic >"$T/console.log" 2>&1
qrc=$?
set -e
awk '/CHECK/{show=1} show{print} /RUNNER_EXIT=/{exit}' "$T/console.log" | tail -100
if [[ "$qrc" -eq 124 ]]; then echo "FAIL QEMU timeout at 240s"; exit 1; fi
rg -a 'RUNNER_EXIT=0' "$T/console.log" >/dev/null || { echo "FAIL guest runner; QEMU rc=$qrc"; exit 1; }
