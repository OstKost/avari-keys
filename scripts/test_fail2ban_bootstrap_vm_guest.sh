#!/usr/bin/env bash
set -Eeuo pipefail
export LC_ALL=C DEBIAN_FRONTEND=noninteractive
[[ $(systemd-detect-virt) == qemu && $(hostname) == avari-fail2ban-bootstrap ]]
mountpoint -q /media/artifacts
trap 'rc=$?; echo "GUEST_EXIT=$rc"; sync; systemctl --no-block poweroff' EXIT

# Offline apt repository for the immutable, operator-supplied Ubuntu packages.
cp -R /media/artifacts/packages /opt/avari-test-packages
cd /opt/avari-test-packages
python3 - <<'PY'
import hashlib
from pathlib import Path
import subprocess

with Path("Packages").open("w") as index:
    for package in sorted(Path(".").glob("*.deb")):
        fields = subprocess.check_output(["dpkg-deb", "-f", package], text=True)
        data = package.read_bytes()
        index.write(fields.rstrip() + "\n")
        index.write(f"Filename: ./{package}\nSize: {len(data)}\nSHA256: {hashlib.sha256(data).hexdigest()}\n\n")
PY
mkdir /run/original-apt
find /etc/apt/sources.list.d -maxdepth 1 -type f -exec mv -t /run/original-apt -- {} +
if [[ -f /etc/apt/sources.list ]]; then mv /etc/apt/sources.list /run/original-apt/; fi
echo 'deb [trusted=yes] file:/opt/avari-test-packages ./' >/etc/apt/sources.list
apt-get update -qq

jail=/etc/fail2ban/jail.d/90-avari-sshd.local
payload=$(base64 -w0 /media/artifacts/configure-ssh-fail2ban.sh)
setup_jail() {
    systemd-run --quiet --wait --pipe --collect -p RuntimeMaxSec=240 -p TimeoutStopSec=90 \
        /bin/bash -c 'base64 -d <<< "$1" | /bin/bash' avari-ssh-fail2ban "$payload"
}
systemctl stop ssh.socket ssh.service
mkdir -p /run/sshd
systemd-run --quiet --unit=avari-fixture-sshd /usr/sbin/sshd -D -e -p 2222
for i in {1..10}; do ss -ltn | grep -q ':2222 ' && break; sleep 1; done
iptables -N avari-fixture
iptables -A avari-fixture -p tcp --dport 443 -j RETURN
iptables-save | grep -v "^#" >/run/firewall.before

mkdir -p /etc/avari-keys
touch /etc/avari-keys/slave.env
setup_jail | grep -qx 'AVARI_FAIL2BAN existing_configuration'
if dpkg-query -W fail2ban >/dev/null 2>&1; then
    echo 'FAIL fail2ban was installed on an existing Slave'
    exit 1
fi
rm /etc/avari-keys/slave.env
echo 'PASS an existing Slave is audited without installing fail2ban'

# Fail at the last operation, after the new jail was started and verified.
standard_payload=$payload
cat >/run/fail2ban-enable-failure.sh <<'SH'
systemctl() {
    if [[ "$1" == "enable" && "$2" == "fail2ban.service" ]]; then
        return 1
    fi
    command systemctl "$@"
}
SH
payload=$(cat /run/fail2ban-enable-failure.sh /media/artifacts/configure-ssh-fail2ban.sh | base64 -w0)
if setup_jail >/run/failed-setup; then
    cat /run/failed-setup
    echo 'FAIL expected rollback after late enable error'
    exit 1
fi
payload=$standard_payload
cat /run/failed-setup
grep -qx 'AVARI_FAIL2BAN rolled_back_enable' /run/failed-setup
[[ ! -e "$jail" && ! -e /run/systemd/system/fail2ban.service ]]
if systemctl is-active --quiet fail2ban.service || dpkg-query -W fail2ban >/dev/null 2>&1; then
    echo 'FAIL rollback left an active service or package'
    exit 1
fi
iptables-save | grep -v "^#" | diff -u /run/firewall.before -
echo 'PASS late failure rolls back the new jail, unit and fail2ban package'

setup_jail | tee /run/installed
grep -qx 'AVARI_FAIL2BAN installed' /run/installed
grep -Fxq 'port = 2222' "$jail"
systemctl is-enabled --quiet fail2ban.service
sha256sum "$jail" >/run/jail.sha
pid=$(systemctl show fail2ban.service -p MainPID --value)
inode=$(stat -c %i "$jail")
setup_jail | grep -qx 'AVARI_FAIL2BAN already_configured'
[[ $(systemctl show fail2ban.service -p MainPID --value) == "$pid" && $(stat -c %i "$jail") == "$inode" ]]
sha256sum -c /run/jail.sha
echo 'PASS effective SSH port 2222 and rerun keeps the file and process'

ip netns add avari-test
ip -n avari-test link set lo up
ip link add avari-host type veth peer name avari-client
ip link set avari-client netns avari-test
ip addr add 192.0.2.1/29 dev avari-host
ip link set avari-host up
ip -n avari-test addr add 192.0.2.2/29 dev avari-client
ip -n avari-test link set avari-client up
cat >/run/probe.py <<'PY'
import socket
import sys
import threading
import time

address = "192.0.2.1"
mode = sys.argv[1]
if mode == "serve":
    def listen(port, kind):
        with socket.socket(socket.AF_INET, kind) as server:
            server.bind((address, port))
            if kind == socket.SOCK_STREAM:
                server.listen()
                while True:
                    conn, _ = server.accept()
                    conn.close()
            while True:
                data, peer = server.recvfrom(1024)
                server.sendto(data, peer)
    for port, kind in [(443, socket.SOCK_STREAM), (8443, socket.SOCK_STREAM), (51820, socket.SOCK_DGRAM)]:
        threading.Thread(target=listen, args=(port, kind), daemon=True).start()
    while True:
        time.sleep(60)
for port in (2222, 443, 8443):
    connected = True
    try:
        with socket.create_connection((address, port), timeout=1):
            pass
    except OSError:
        connected = False
    assert connected == (port != 2222 or mode == "allowed"), f"unexpected TCP result on {port} with mode={mode}"
with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as probe:
    probe.settimeout(1)
    probe.sendto(b"fixture", (address, 51820))
    assert probe.recv(64) == b"fixture"
PY
python3 /run/probe.py serve &
for i in {1..10}; do ss -ltn | grep -q ':8443 ' && break; sleep 1; done
probe() {
    for attempt in {1..10}; do
        if ip netns exec avari-test python3 /run/probe.py "$1" >/run/probe.result 2>&1; then
            return
        fi
        sleep 1
    done
    cat /run/probe.result
    journalctl -u fail2ban.service -n 12 --no-pager
    tail -25 /var/log/fail2ban.log
    return 1
}
# The actual Slave API lives in the node namespace. The actual Master health
# collector and its loopback Telegram fixture run from the banned namespace.
control=/run/avari-task117-monitor
mkdir "$control"
printf '192.0.2.1 fail2ban-node.test\n' >>/etc/hosts
start_slave_api() {
    SLAVE_HOST=192.0.2.1 SLAVE_PORT=18081 SLAVE_API_KEY=fixture-slave-key AWG_USE_MOCK=1 \
        HYSTERIA_ENABLED=0 MIERU_ENABLED=0 VLESS_ENABLED=0 FIREWALL_STATE_PATH=$control/firewall \
        UPDATE_STATE_PATH=$control/update /media/artifacts/avari-slave >"$control/slave.log" 2>&1 &
    slave_pid=$!
    for attempt in {1..50}; do
        if ss -H -ltn 'sport = :18081' | grep -q 18081; then
            return
        fi
        sleep 0.1
    done
    cat "$control/slave.log"
    return 1
}
start_slave_api
ip netns exec avari-test env TEST_SSH_BAN_VM_CONTROL="$control" \
    /media/artifacts/monitor.test -test.run '^TestSSHBanHealthAndAlertsVM$' -test.v >"$control/monitor.log" 2>&1 &
monitor_pid=$!
monitor_phase() {
    touch "$control/$1.ready"
    for attempt in {1..120}; do
        if [[ -f "$control/$1.done" ]]; then
            return
        fi
        kill -0 "$monitor_pid" 2>/dev/null || break
        sleep 0.1
    done
    cat "$control/monitor.log"
    return 1
}
ban_count() {
    for attempt in {1..10}; do
        if [[ $(fail2ban-client status sshd | awk '/Currently banned/ {print $NF}') == "$1" ]]; then
            return
        fi
        sleep 0.2
    done
    return 1
}
probe allowed
monitor_phase baseline
fail2ban-client set sshd banip 192.0.2.2 >/dev/null
ban_count 1
probe blocked
monitor_phase one-ban
fail2ban-client set sshd banip 192.0.2.3 >/dev/null
ban_count 2
probe blocked
monitor_phase two-bans
fail2ban-client set sshd unbanip 192.0.2.2 192.0.2.3 >/dev/null
ban_count 0
probe allowed
monitor_phase unban
kill "$slave_pid"
wait "$slave_pid" || true
monitor_phase api-stop
start_slave_api
monitor_phase api-restart
wait "$monitor_pid" || { cat "$control/monitor.log"; exit 1; }
kill "$slave_pid"
wait "$slave_pid" || true
echo 'PASS rising SSH bans preserve Slave and network health without alerts; API stop and restart deliver local down and recovery alerts'
iptables-save | grep -v -e "^#" -e "f2b-sshd" | diff -u /run/firewall.before -
echo 'PASS ban and unban affect only SSH on 2222 and preserve the other firewall rules'

# Confirm the same detection on a socket-activated sshd before the first connection.
systemctl stop avari-fixture-sshd
mkdir -p /etc/systemd/system/ssh.socket.d
printf '[Socket]\nListenStream=\nListenStream=2222\n' >/etc/systemd/system/ssh.socket.d/test-port.conf
systemctl daemon-reload
systemctl start ssh.socket
setup_jail | grep -qx 'AVARI_FAIL2BAN already_configured'
echo 'PASS socket-activated SSH port 2222 is discovered'

# An existing jail and rule stay byte-for-byte unchanged.
mv "$jail" /etc/fail2ban/jail.d/95-operator.local
sha256sum /etc/fail2ban/jail.d/95-operator.local >/run/operator.sha
setup_jail | grep -qx 'AVARI_FAIL2BAN existing_configuration'
sha256sum -c /run/operator.sha
[[ ! -e "$jail" && $(systemctl show fail2ban.service -p MainPID --value) == "$pid" ]]
echo 'PASS operator-owned jail and running service are left in place'
