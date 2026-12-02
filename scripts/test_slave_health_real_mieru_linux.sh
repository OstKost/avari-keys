#!/usr/bin/env bash
set -euo pipefail

# Real, locally built Slave against verified Gate v1.0.0 + Mita 3.38.0 in an
# isolated amd64 Linux container. No systemd unit or external network is used.
ROOT=$(cd "$(dirname "$0")/.." && pwd)
GATE_ARCHIVE=${1:?usage: $0 VERIFIED_GATE_V1_TARBALL MITA_3_38_AMD64_DEB}
MITA_DEB=${2:?usage: $0 VERIFIED_GATE_V1_TARBALL MITA_3_38_AMD64_DEB}
IMAGE=${SLAVE_HEALTH_AMD64_IMAGE:-python:3.13-bookworm}
GATE_SHA=e37dce552a171b7f62e9f9a809931fee7f9bcfe771869021e8bd81ace02e230e
MITA_SHA=5170555aace38f76862541587b632d61848bba12f2e845b057977c9f9257e59a
[[ "$(shasum -a 256 "$GATE_ARCHIVE" | awk '{print $1}')" == "$GATE_SHA" ]] || { echo 'FAIL: Gate archive SHA-256 mismatch' >&2; exit 2; }
[[ "$(shasum -a 256 "$MITA_DEB" | awk '{print $1}')" == "$MITA_SHA" ]] || { echo 'FAIL: Mita package SHA-256 mismatch' >&2; exit 2; }
command -v docker >/dev/null || { echo 'SKIP: Docker is required' >&2; exit 77; }
command -v go >/dev/null || { echo 'FAIL: Go toolchain is required' >&2; exit 2; }
if ! docker image inspect --platform linux/amd64 "$IMAGE" >/dev/null 2>&1; then
  echo "SKIP: linux/amd64 image $IMAGE is not cached; pull it separately before running this offline smoke" >&2
  exit 77
fi

T=$(mktemp -d "${TMPDIR:-/tmp}/avari-slave-mieru-real.XXXXXX")
trap 'rm -rf "$T"' EXIT INT TERM
tar -xOf "$GATE_ARCHIVE" avari-server-gate > "$T/avari-server-gate"
chmod 755 "$T/avari-server-gate"
cp "$MITA_DEB" "$T/mita.deb"
(
  cd "$ROOT/apps/backend"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$T/avari-slave" ./cmd/slave
)
SLAVE_SHA=$(shasum -a 256 "$T/avari-slave" | awk '{print $1}')

cat > "$T/smoke.py" <<'PY'
import http.server
import json
import os
import pathlib
import secrets
import signal
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request

work = pathlib.Path(tempfile.mkdtemp(prefix="slave-real-mieru-"))
pkg = work / "mita-pkg"
subprocess.run(["dpkg-deb", "-x", "/input/mita.deb", str(pkg)], check=True)
mita = pkg / "usr/bin/mita"
gate = pathlib.Path("/input/avari-server-gate")
config = work / "server_config.json"
config.write_text(json.dumps({
    "portBindings": [{"port": 28443, "protocol": "TCP"}],
    "users": [{"name": "health-smoke", "password": secrets.token_hex(16)}],
    "loggingLevel": "INFO",
    "mtu": 1400,
    "dns": {"dualStack": "PREFER_IPv4"},
}))
token = work / "gate-token"
token.write_text("verified-test-gate-token-only\n")
token.chmod(0o600)
pathlib.Path("/var/run/mita").mkdir(parents=True, exist_ok=True)
pathlib.Path("/var/lib/mita").mkdir(parents=True, exist_ok=True)

base_env = os.environ.copy()
base_env.update({
    "PATH": f"{mita.parent}:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
    "MITA_CONFIG_JSON_FILE": str(config),
    "MITA_INSECURE_UDS": "1",
})
gate_log = (work / "gate.log").open("wb")
gate_proc = subprocess.Popen([
    str(gate), "serve", "--listen", "127.0.0.1:19081",
    "--token-file", str(token), "--config-file", str(config),
], env=base_env, stdout=gate_log, stderr=subprocess.STDOUT)

slave_env = base_env.copy()
slave_env.update({
    "HOME": str(work / "home"),
    "SLAVE_HOST": "127.0.0.1",
    "SLAVE_PORT": "18081",
    "SLAVE_API_KEY": "local-smoke-slave-key",
    "AWG_USE_MOCK": "1",
    "HYSTERIA_ENABLED": "false",
    "MIERU_ENABLED": "1",
    "MIERU_SERVER": "mieru-smoke.invalid",
    "MIERU_USERS_PATH": str(work / "mieru-users.json"),
    "MIERU_ADMIN_URL": "http://127.0.0.1:19081/v1",
    "MIERU_TOKEN_PATH": str(token),
    "UPDATE_STATE_PATH": str(work / "update-mode.json"),
    "UPDATE_BINARY_PATH": str(work / "avari-slave"),
    "FIREWALL_STATE_PATH": str(work / "firewall-state.json"),
})
slave_log = (work / "slave.log").open("wb")
slave_proc = subprocess.Popen(["/input/avari-slave"], env=slave_env, stdout=slave_log, stderr=subprocess.STDOUT)
mita_log = (work / "mita.log").open("wb")
mita_proc = None

def wait_port(port, process, seconds=15):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if process and process.poll() is not None:
            raise RuntimeError(f"process exited early ({process.returncode})")
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=.2):
                return
        except OSError:
            time.sleep(.1)
    raise RuntimeError(f"loopback port {port} did not open")

def json_get(url, bearer=None):
    headers = {"Authorization": "Bearer verified-test-gate-token-only"} if bearer else {}
    request = urllib.request.Request(url, headers=headers)
    with urllib.request.urlopen(request, timeout=5) as response:
        return json.load(response)

def state(label, expected):
    gate_status = json_get("http://127.0.0.1:19081/v1/status", bearer=True)
    health = json_get("http://127.0.0.1:18081/health")
    mita_status = gate_status.get("mita", {})
    mieru = bool(health.get("mieru_available", False))
    flags = {name: bool(health.get(name, False)) for name in (
        "awg_available", "hysteria_available", "mieru_available", "vless_available")}
    if bool(mita_status.get("proxy_running")) != expected or mieru != expected:
        raise RuntimeError(f"state mismatch {label}: Gate={mita_status} /health={health}")
    if flags["hysteria_available"] or flags["vless_available"] or not flags["awg_available"]:
        raise RuntimeError(f"unexpected unrelated health flags: {health}")
    print(f"STATE={label} SOURCE=actual Gate GET /v1/status; Mita version={mita_status.get('version')} systemd_active={mita_status.get('systemd_active')} daemon_running={mita_status.get('daemon_running')} proxy_running={mita_status.get('proxy_running')} /health_flags {flags}")

try:
    wait_port(19081, gate_proc)
    wait_port(18081, slave_proc)
    version = subprocess.run([str(mita), "version"], env=base_env, check=True, text=True, capture_output=True).stdout.strip()
    print(f"ARTIFACTS=verified Gate_SHA256=e37dce552a171b7f62e9f9a809931fee7f9bcfe771869021e8bd81ace02e230e Mita_version={version} Mita_SHA256=5170555aace38f76862541587b632d61848bba12f2e845b057977c9f9257e59a")
    print("SLAVE_ARTIFACT=local_build GOOS=linux GOARCH=amd64 SHA256=" + sys.argv[1] + " published_release=no")
    state("mita-stopped", False)

    mita_proc = subprocess.Popen([str(mita), "run"], env=base_env, stdout=mita_log, stderr=subprocess.STDOUT)
    try:
        wait_port(28443, mita_proc, seconds=20)
    except Exception:
        mita_log.flush()
        print("MITA_RUN_LOG=" + (work / "mita.log").read_text(errors="replace"))
        raise
    state("mita-running-listener-open", True)

    mita_proc.send_signal(signal.SIGTERM)
    try:
        mita_proc.wait(timeout=10)
    except subprocess.TimeoutExpired:
        mita_proc.kill()
        mita_proc.wait(timeout=5)
    mita_proc = None
    state("mita-stopped-again", False)
    print("LIMITATION=Gate and Mita are real verified artifacts, but run as foreground processes in a network-none container without systemd; Slave is local build, not published release; AWG is MockRunner and Hysteria explicitly disabled")
finally:
    for proc in (mita_proc, slave_proc, gate_proc):
        if proc and proc.poll() is None:
            proc.send_signal(signal.SIGTERM)
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=5)
    for stream in (mita_log, slave_log, gate_log):
        stream.close()
PY

echo "LOCAL_SLAVE_SHA256=$SLAVE_SHA"
docker run --rm --platform linux/amd64 --network none --pids-limit 96 --memory 1g \
  -v "$T:/input:ro" "$IMAGE" python3 /input/smoke.py "$SLAVE_SHA"
