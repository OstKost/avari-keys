#!/usr/bin/env bash
set -Eeuo pipefail

ART=/mnt
STATE=/var/lib/avari-task099-awg-smoke
mkdir -p "$STATE"
exec > >(tee -a /dev/console) 2>&1
finish() {
  local rc=$?
  echo "RUNNER_EXIT=$rc"
  sync
  systemctl poweroff || true
}
trap finish EXIT

fail() { echo "FAIL $*"; exit 1; }
mountpoint -q "$ART" || fail "artifact ISO is not mounted"
source_file="$ART/install_amneziawg_en.sh"
installer_sha=c603b0f338bd8565d4bb81c3f09a6a40adc3849ccb0a25ce9aae75b771d45054
actual="$(sha256sum "$source_file" | awk '{print $1}')"
[[ "$actual" == "$installer_sha" ]] || fail "installer SHA mismatch"
slave_sha="$(cat "$ART/slave.sha256")"
actual="$(sha256sum "$ART/avari-slave" | awk '{print $1}')"
[[ "$actual" == "$slave_sha" ]] || fail "Slave ELF SHA mismatch"
echo "PASS GUEST_SHA installer=$installer_sha slave=$slave_sha"

. /etc/os-release
echo "GUEST_OS=$PRETTY_NAME GUEST_ARCH=$(uname -m) GUEST_KERNEL=$(uname -r)"
[[ "${ID:-}" == ubuntu && "${VERSION_ID:-}" == 24.04 && "$(uname -m)" == x86_64 ]] || fail "unexpected Ubuntu amd64 guest"
[[ -d /run/systemd/system ]] || fail "systemd unavailable"

# Use ordinary QEMU user NAT for public repositories, but force every outbound
# request through this FQDN allowlist proxy. The guest cannot connect directly
# to the host/LAN or arbitrary node IPs, and QEMU has no host forwarding.
cat > "$STATE/official-proxy.py" <<'PY'
import ipaddress, select, socket
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit

ALLOW = {
    'archive.ubuntu.com', 'security.ubuntu.com', 'ppa.launchpadcontent.net',
    'launchpadlibrarian.net', 'raw.githubusercontent.com', 'github.com',
    'codeload.github.com', 'objects.githubusercontent.com',
}
def allowed(host):
    host = host.rstrip('.').lower()
    return host in ALLOW or host.endswith('.archive.ubuntu.com')
def connect(host, port):
    if not allowed(host) or port not in (80, 443):
        raise ValueError('destination is outside official repository allowlist')
    addresses = socket.getaddrinfo(host, port, socket.AF_INET, socket.SOCK_STREAM)
    last = None
    for _, _, _, _, addr in addresses:
        if not ipaddress.ip_address(addr[0]).is_global:
            raise ValueError(f'non-public repository address refused: {addr[0]}')
        try:
            return socket.create_connection(addr, timeout=30)
        except OSError as exc:
            last = exc
    raise OSError(str(last or 'no public IPv4 address'))
class Handler(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'
    def log_message(self, *_): pass
    def do_CONNECT(self):
        host, sep, rawport = self.path.rpartition(':')
        try:
            if not sep or int(rawport) != 443: raise ValueError('only HTTPS CONNECT is allowed')
            upstream = connect(host.strip('[]'), 443)
            self.send_response_only(200, 'Connection Established')
            self.end_headers(); self.wfile.flush()
            self.connection.setblocking(False); upstream.setblocking(False)
            peers = (self.connection, upstream)
            while True:
                readable, _, _ = select.select(peers, (), (), 300)
                if not readable: break
                for src in readable:
                    data = src.recv(65536)
                    if not data: return
                    dst = upstream if src is self.connection else self.connection
                    dst.sendall(data)
        except Exception as exc:
            print(f'PROXY_CONNECT_BLOCKED host={host} port={rawport} reason={exc}', flush=True)
            try: self.send_error(403, str(exc))
            except Exception: pass
        finally:
            try: upstream.close()
            except Exception: pass
    def do_GET(self): self.forward()
    def do_HEAD(self): self.forward()
    def do_POST(self): self.forward()
    def forward(self):
        upstream = None
        try:
            uri = urlsplit(self.path)
            host = uri.hostname or self.headers.get('Host', '').split(':')[0]
            port = uri.port or (443 if uri.scheme == 'https' else 80)
            path = uri.path or '/'
            if uri.query: path += '?' + uri.query
            if uri.scheme not in ('http', 'https'): raise ValueError('unsupported proxy URI')
            upstream = connect(host, port)
            request = [f'{self.command} {path} {self.request_version}\r\n']
            for key, value in self.headers.items():
                if key.lower() not in ('proxy-connection', 'connection', 'keep-alive'):
                    request.append(f'{key}: {value}\r\n')
            request.append('Connection: close\r\n\r\n')
            upstream.sendall(''.join(request).encode())
            length = int(self.headers.get('Content-Length', '0'))
            while length:
                chunk = self.rfile.read(min(length, 65536))
                if not chunk: break
                upstream.sendall(chunk); length -= len(chunk)
            while True:
                data = upstream.recv(65536)
                if not data: break
                self.wfile.write(data); self.wfile.flush()
        except Exception as exc:
            if not self.wfile.closed:
                try: self.send_error(403, str(exc))
                except Exception: pass
        finally:
            if upstream is not None: upstream.close()
ThreadingHTTPServer(('127.0.0.1', 3128), Handler).serve_forever()
PY
chmod 0644 "$STATE/official-proxy.py"
proxy_uid="$(id -u nobody)"
iptables -F OUTPUT
iptables -P OUTPUT DROP
iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -m owner --uid-owner "$proxy_uid" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
iptables -A OUTPUT -d 10.0.2.3 -p udp --dport 53 -j ACCEPT
iptables -A OUTPUT -d 10.0.2.3 -p tcp --dport 53 -j ACCEPT
iptables -A OUTPUT -m owner --uid-owner "$proxy_uid" -p tcp -m multiport --dports 80,443 -j ACCEPT
runuser -u nobody -- python3 "$STATE/official-proxy.py" > "$STATE/proxy.log" 2>&1 &
for _ in $(seq 1 30); do
  if python3 -c 'import socket;s=socket.create_connection(("127.0.0.1",3128),timeout=.2);s.close()' 2>/dev/null; then break; fi
  sleep .2
done
python3 -c 'import socket;s=socket.create_connection(("127.0.0.1",3128),timeout=1);s.close()' || fail 'official repository proxy did not start'
export http_proxy=http://127.0.0.1:3128 https_proxy=http://127.0.0.1:3128
export HTTP_PROXY="$http_proxy" HTTPS_PROXY="$https_proxy" ALL_PROXY="$https_proxy" all_proxy="$https_proxy"
cat > /etc/apt/apt.conf.d/99-avari-awg-smoke-proxy <<'APT'
Acquire::http::Proxy "http://127.0.0.1:3128/";
Acquire::https::Proxy "http://127.0.0.1:3128/";
APT
echo 'PASS EGRESS_POLICY direct=blocked proxy=FQDN-allowlist host-forwarding=disabled'
ppa_dns="$(getent ahostsv4 ppa.launchpadcontent.net | awk 'NF && !ip {ip=$1} END {print ip}' || true)"
echo "AWG_DNS_PPA_IPV4=${ppa_dns:-unresolved}"

kernel="$(uname -r)"
packages=(curl wget gpg sudo dkms build-essential "linux-headers-$kernel" iproute2 iptables wireguard-tools qrencode amneziawg-dkms amneziawg-tools)
for package in "${packages[@]}"; do
  status="$(dpkg-query -W -f='${db:Status-Status}' "$package" 2>/dev/null || true)"
  candidate="$(apt-cache policy "$package" 2>/dev/null | awk '/Candidate:/{print $2}')"
  cached=no
  compgen -G "/var/cache/apt/archives/${package}_*.deb" >/dev/null && cached=yes || true
  echo "AWG_DEP package=$package installed=${status:-missing} candidate=${candidate:-none} cached_deb=$cached"
done
[[ -e "/lib/modules/$kernel/build/Makefile" ]] && echo 'AWG_KERNEL_HEADERS=present' || echo 'AWG_KERNEL_HEADERS=missing'
if modprobe -n amneziawg >/dev/null 2>&1; then echo 'AWG_MODULE_PREINSTALL=available'; else echo 'AWG_MODULE_PREINSTALL=missing'; fi
common_sha_expected=02724c04afcf2d80b4b9601a22328d015d3b7202e0177e0b2925067f61fffda9
manage_sha_expected=76e8bc9b6435ff7e60e98b1e54e482ade370d73c5e28b939245caa7c6986eb78
set +e
ppa_code="$(curl -sSI -o "$STATE/ppa-release.headers" -w '%{http_code}' --max-time 30 \
  https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/dists/noble/Release 2> "$STATE/ppa-release.error")"
ppa_rc=$?
set -e
echo "AWG_PPA_RELEASE_HTTP=$ppa_code curl_rc=$ppa_rc"
if [[ "$ppa_rc" != 0 || ! "$ppa_code" =~ ^2[0-9][0-9]$ ]]; then
  echo 'AWG_BLOCKER_ARTIFACT=https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/dists/noble/Release'
  [[ ! -s "$STATE/ppa-release.error" ]] || sed -n '1,2p' "$STATE/ppa-release.error"
  [[ ! -s "$STATE/proxy.log" ]] || sed -n '1,5p' "$STATE/proxy.log"
  fail "official Amnezia PPA Release unavailable (HTTP ${ppa_code:-none})"
fi
echo 'PASS OFFICIAL_SOURCE ppa.launchpadcontent.net/amnezia/ppa noble Release reachable'
curl -fLso "$STATE/awg_common_en.sh" --max-time 60 https://raw.githubusercontent.com/bivlked/amneziawg-installer/v6.4.0/awg_common_en.sh || fail 'pinned awg_common_en.sh unavailable'
curl -fLso "$STATE/manage_amneziawg_en.sh" --max-time 60 https://raw.githubusercontent.com/bivlked/amneziawg-installer/v6.4.0/manage_amneziawg_en.sh || fail 'pinned manage_amneziawg_en.sh unavailable'
[[ "$(sha256sum "$STATE/awg_common_en.sh" | awk '{print $1}')" == "$common_sha_expected" ]] || fail 'pinned common script SHA mismatch'
[[ "$(sha256sum "$STATE/manage_amneziawg_en.sh" | awk '{print $1}')" == "$manage_sha_expected" ]] || fail 'pinned management script SHA mismatch'
echo "PASS OFFICIAL_SOURCE helper_sha common=$common_sha_expected manage=$manage_sha_expected"
echo 'AWG_PROFILE=classic_awg port=443 protocol=installer-default (kernel-gated)'
echo 'AWG_INSTALL_FLAGS=--yes --no-reboot --no-tweaks --allow-ipv6 --port=443 --route-all'

# The upstream installer downloads official, checksum-pinned management scripts
# and installs packages from signed Ubuntu/Amnezia apt repositories in this VM.
# No Master endpoint, deployed node address, or production credential is present.
mkdir -p /var/log/avari-task099-awg-smoke
set +e
bash "$source_file" --yes --no-reboot --no-tweaks --allow-ipv6 --port=443 --route-all \
  > /var/log/avari-task099-awg-smoke/installer.log 2>&1
rc=$?
set -e
echo "AWG_INSTALL_RC=$rc"
if [[ "$rc" == 75 ]]; then
  step="$(cat /root/awg/setup_state 2>/dev/null || echo unknown)"
  echo "AWG_REBOOT_REQUIRED=guest-step-$step"
  echo "AWG_INSTALL=REBOOT_REQUIRED step=$step"
  exit 0
fi
if [[ "$rc" != 0 ]]; then
  step="$(cat /root/awg/setup_state 2>/dev/null || echo unknown)"
  echo "AWG_INSTALL=FAILED rc=$rc step=$step"
  if [[ "$step" =~ ^[0-5]$ ]]; then
    grep -iE 'error|failed|failure|could not|unable|not found|unavailable|dependency|404|resolve|timeout|candidate|apt update' \
      /var/log/avari-task099-awg-smoke/installer.log | tail -n 15 \
      | sed -E 's/(PrivateKey|PresharedKey|Token|Password)[=:][^[:space:]]+/\1=[redacted]/Ig'
  fi
  exit 1
fi
echo 'AWG_INSTALL=PASS'

[[ -x /root/awg/manage_amneziawg.sh ]] || fail "verified management script missing"
expected_common=02724c04afcf2d80b4b9601a22328d015d3b7202e0177e0b2925067f61fffda9
expected_manage=76e8bc9b6435ff7e60e98b1e54e482ade370d73c5e28b939245caa7c6986eb78
common_sha="$(sha256sum /root/awg/awg_common.sh | awk '{print $1}')"
manage_sha="$(sha256sum /root/awg/manage_amneziawg.sh | awk '{print $1}')"
[[ "$common_sha" == "$expected_common" && "$manage_sha" == "$expected_manage" ]] || fail "management script checksum mismatch"
echo "PASS AWG_MANAGEMENT_SHA common=$common_sha manage=$manage_sha"
bash /root/awg/manage_amneziawg.sh status >/dev/null 2>&1 || fail "management status failed"
systemctl is-active --quiet awg-quick@awg0 || fail "awg-quick@awg0 is not active"
listen_port="$(awg show awg0 listen-port 2>/dev/null || true)"
[[ "$listen_port" == 443 ]] || fail "awg0 listen port is ${listen_port:-unavailable}, expected 443"
ss -H -lun | grep -Eq '(^|[[:space:]])(\*|0\.0\.0\.0|\[::\]|::):443([[:space:]]|$)' || fail "UDP 443 listener not found"
echo 'PASS AWG_SERVICE unit=active interface=awg0 port=443/udp'

install -m 0755 "$ART/avari-slave" /usr/local/bin/avari-slave
mkdir -p /etc/avari-keys
python3 - <<'PY'
import pathlib, secrets
p = pathlib.Path('/etc/avari-keys/awg-smoke.env')
p.write_text('\n'.join([
    'SLAVE_API_KEY=' + secrets.token_urlsafe(32),
    'SLAVE_HOST=127.0.0.1',
    'SLAVE_PORT=18081',
    'AWG_USE_MOCK=0',
    'AWG_SCRIPT_PATH=/root/awg/manage_amneziawg.sh',
    'AWG_CONFIGS_DIR=/root/awg/clients',
    'UPDATE_STATE_PATH=/run/avari-task099-awg-smoke/update-state.json',
    'UPDATE_BINARY_PATH=/usr/local/bin/avari-slave',
    'FIREWALL_STATE_PATH=/run/avari-task099-awg-smoke/firewall-state.json',
]) + '\n')
p.chmod(0o600)
PY
grep -qx 'AWG_USE_MOCK=0' /etc/avari-keys/awg-smoke.env || fail "Slave mock mode not explicitly disabled"
cat > /etc/systemd/system/avari-slave-awg-smoke.service <<'UNIT'
[Unit]
Description=Disposable TASK-099 AWG Slave health check
After=network.target awg-quick@awg0.service
Requires=awg-quick@awg0.service

[Service]
Type=simple
EnvironmentFile=/etc/avari-keys/awg-smoke.env
ExecStart=/usr/local/bin/avari-slave
Restart=on-failure
RestartSec=1

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl start avari-slave-awg-smoke.service
ready=no
for _ in $(seq 1 60); do
  if curl --noproxy '*' --silent --show-error --fail --max-time 5 http://127.0.0.1:18081/health -o "$STATE/health.json" 2>/dev/null; then
    if python3 - "$STATE/health.json" <<'PY'
import json, sys
with open(sys.argv[1], encoding='utf-8') as f: health = json.load(f)
raise SystemExit(0 if health.get('status') == 'ok' and health.get('awg_available') is True else 1)
PY
    then ready=yes; break; fi
  fi
  sleep 1
done
if [[ "$ready" != yes ]]; then
  if [[ -s "$STATE/health.json" ]]; then
    sed -E 's/"version":"[^"]*"/"version":"[redacted]"/' "$STATE/health.json"
  fi
  fail "Slave health did not report awg_available=true"
fi
systemctl is-active --quiet avari-slave-awg-smoke.service || fail "disposable Slave unit is not active"
echo 'PASS SLAVE_HEALTH AWG_USE_MOCK=0 awg_available=true Master_registration=none'
echo 'AWG_SMOKE=PASS'
