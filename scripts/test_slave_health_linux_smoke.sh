#!/usr/bin/env bash
set -euo pipefail

# Build a local Linux ARM64 Slave ELF and run it with loopback-only Gate status
# fixtures inside a new Docker container. This is not a published release test.
ROOT=$(cd "$(dirname "$0")/.." && pwd)
IMAGE=${SLAVE_HEALTH_SMOKE_IMAGE:-python:3.14-slim}
command -v docker >/dev/null || { echo 'SKIP: Docker is required for isolated Linux execution' >&2; exit 77; }
command -v go >/dev/null || { echo 'FAIL: Go toolchain is required' >&2; exit 2; }
if ! docker image inspect --platform linux/arm64 "$IMAGE" >/dev/null 2>&1; then
  echo "SKIP: image $IMAGE is not already cached; pull it separately before running this offline smoke" >&2
  exit 77
fi
image_arch=$(docker image inspect --platform linux/arm64 "$IMAGE" --format '{{.Os}}/{{.Architecture}}')
[[ "$image_arch" == linux/arm64 ]] || { echo "FAIL: expected cached linux/arm64 image, got $image_arch" >&2; exit 2; }

T=$(mktemp -d "${TMPDIR:-/tmp}/avari-slave-health.XXXXXX")
trap 'rm -rf "$T"' EXIT INT TERM
(
  cd "$ROOT/apps/backend"
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$T/avari-slave" ./cmd/slave
)
SLAVE_SHA=$(shasum -a 256 "$T/avari-slave" | awk '{print $1}')

cat > "$T/smoke.py" <<'PY'
import http.server
import json
import os
import pathlib
import signal
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request

binary = pathlib.Path("/input/avari-slave")
expected_sha = sys.argv[1]
work = pathlib.Path(tempfile.mkdtemp(prefix="slave-health-local-"))
mode_file = work / "gate-status-mode"
token_file = work / "gate-token"
token_file.write_text("smoke-gate-token-only\n")
token_file.chmod(0o600)
mode_file.write_text("false")
last_gate = {"mode": "not-called", "code": 0}

class GateHandler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/v1/status":
            self.send_error(404)
            return
        if self.headers.get("Authorization") != "Bearer smoke-gate-token-only":
            self.send_error(401)
            return
        mode = mode_file.read_text().strip()
        last_gate.update(mode=mode)
        if mode == "unavailable":
            last_gate["code"] = 503
            self.send_response(503)
            self.end_headers()
            return
        running = mode == "true"
        payload = json.dumps({"mita": {"proxy_running": running}}).encode()
        last_gate["code"] = 200
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def log_message(self, *_):
        pass

gate = http.server.ThreadingHTTPServer(("127.0.0.1", 19081), GateHandler)
threading.Thread(target=gate.serve_forever, daemon=True).start()

env = os.environ.copy()
env.update({
    "HOME": str(work / "home"),
    "SLAVE_HOST": "127.0.0.1",
    "SLAVE_PORT": "18081",
    "SLAVE_API_KEY": "smoke-slave-api-key-only",
    "AWG_USE_MOCK": "1",
    "HYSTERIA_ENABLED": "false",
    "MIERU_ENABLED": "1",
    "MIERU_SERVER": "mieru-smoke.invalid",
    "MIERU_USERS_PATH": str(work / "mieru-users.json"),
    "MIERU_ADMIN_URL": "http://127.0.0.1:19081/v1",
    "MIERU_TOKEN_PATH": str(token_file),
    "UPDATE_STATE_PATH": str(work / "update-mode.json"),
    "UPDATE_BINARY_PATH": str(work / "avari-slave"),
    "FIREWALL_STATE_PATH": str(work / "firewall-state.json"),
})
slave_log = (work / "slave.log").open("wb")
slave = subprocess.Popen([str(binary)], env=env, stdout=slave_log, stderr=subprocess.STDOUT)

def get_health():
    request = urllib.request.Request("http://127.0.0.1:18081/health")
    with urllib.request.urlopen(request, timeout=2) as response:
        if response.status != 200:
            raise RuntimeError(f"health status {response.status}")
        return json.load(response)

try:
    deadline = time.monotonic() + 15
    while True:
        if slave.poll() is not None:
            raise RuntimeError(f"Slave exited early with {slave.returncode}: {slave_log.name}")
        try:
            with socket.create_connection(("127.0.0.1", 18081), timeout=0.2):
                break
        except OSError:
            if time.monotonic() >= deadline:
                raise RuntimeError("Slave loopback listener did not start")
            time.sleep(0.1)

    print(f"SLAVE_ARTIFACT=local_build GOOS=linux GOARCH=arm64 SHA256={expected_sha} published_release=no")
    for mode, expected in (("false", False), ("true", True), ("unavailable", False)):
        mode_file.write_text(mode)
        health = get_health()
        mieru = bool(health.get("mieru_available", False))
        hysteria = bool(health.get("hysteria_available", False))
        awg = bool(health.get("awg_available", False))
        vless = bool(health.get("vless_available", False))
        if health.get("status") != "ok" or health.get("service") != "avari-slave":
            raise RuntimeError(f"unexpected /health identity: {health}")
        if mieru != expected:
            raise RuntimeError(f"Mieru flag for Gate fixture {mode} was {mieru}, expected {expected}: {health}")
        if hysteria or vless or not awg:
            raise RuntimeError(f"unexpected unrelated health flags: {health}")
        if mode == "false":
            source = "authorized loopback Gate status fixture HTTP 200 proxy_running=false"
        elif mode == "true":
            source = "authorized loopback Gate status fixture HTTP 200 proxy_running=true"
        else:
            source = "authorized loopback Gate status fixture HTTP 503 unavailable"
        print(f"STATE={mode} SOURCE={source} GATE_HTTP={last_gate['code']} /health_flags awg_available={awg} hysteria_available={hysteria} mieru_available={mieru} vless_available={vless}")

    print("LIMITATION=Mita/Gate is an explicit status fixture, not a running Mieru daemon; Hysteria is explicitly disabled; AWG health is MockRunner; no published Slave release was substituted")
finally:
    slave.send_signal(signal.SIGTERM)
    try:
        slave.wait(timeout=5)
    except subprocess.TimeoutExpired:
        slave.kill()
        slave.wait(timeout=5)
    slave_log.close()
    gate.shutdown()
    gate.server_close()
PY

echo "LOCAL_SLAVE_SHA256=$SLAVE_SHA"
docker run --rm --platform linux/arm64 --network none --pids-limit 64 --memory 1g \
  -v "$T:/input:ro" "$IMAGE" python3 /input/smoke.py "$SLAVE_SHA"
