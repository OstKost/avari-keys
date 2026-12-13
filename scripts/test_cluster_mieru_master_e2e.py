#!/usr/bin/env python3
"""Master/Slave/Gate assertions for the disposable TASK-099 Mieru VM.

Credentials stay in a root-only state file and are never printed. The script
verifies that the first Mieru key can be issued through the ordinary Master API
on a node whose Mita proxy is idle after bootstrap, and that each revocation
stops the empty proxy before the credential disappears from Gate.
"""

import argparse
import json
import os
import pathlib
import secrets
import socket
import sys
import time
import urllib.error
import urllib.request

MIERU_PORT = 28443


def request_json(base, method, path, *, token=None, body=None, timeout=20):
    data = None if body is None else json.dumps(body).encode()
    headers = {}
    if token:
        headers["Authorization"] = "Bearer " + token
    if body is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as response:
            raw = response.read()
            return response.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as error:
        raw = error.read()
        try:
            payload = json.loads(raw) if raw else {}
        except ValueError:
            payload = {}
        return error.code, payload
    except (urllib.error.URLError, TimeoutError) as error:
        raise RuntimeError(f"request failed for {base}{path}: {error}") from error


def gate_users(gate, token):
    status, config = request_json(gate, "GET", "/config", token=token)
    if status != 200 or not isinstance(config, dict):
        raise RuntimeError("Gate config is unavailable")
    users = config.get("users")
    if users is None:
        return []
    if not isinstance(users, list):
        raise RuntimeError("Gate users are malformed")
    names = []
    for user in users:
        if not isinstance(user, dict) or not isinstance(user.get("name"), str) or not user["name"]:
            raise RuntimeError("Gate user entry is malformed")
        names.append(user["name"])
    return names


def gate_proxy_running(gate, token):
    status, payload = request_json(gate, "GET", "/status", token=token)
    if status != 200 or not isinstance(payload, dict):
        raise RuntimeError("Gate status is unavailable")
    mita = payload.get("mita")
    if not isinstance(mita, dict) or type(mita.get("proxy_running")) is not bool:
        raise RuntimeError("Gate status lacks boolean mita.proxy_running")
    return mita["proxy_running"]


def slave_mieru_available(slave):
    status, payload = request_json(slave, "GET", "/health")
    if status != 200 or not isinstance(payload, dict):
        raise RuntimeError("Slave health is unavailable")
    return payload.get("mieru_available") is True


def listener_open(port=MIERU_PORT):
    try:
        with socket.create_connection(("127.0.0.1", port), timeout=0.5):
            return True
    except OSError:
        return False


def wait_for_state(gate, gate_token, slave, *, running, users, timeout):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            names = gate_users(gate, gate_token)
            current_running = gate_proxy_running(gate, gate_token)
            available = slave_mieru_available(slave)
            listening = listener_open()
            last = (names, current_running, available, listening)
            if names == users and current_running is running and available is running and listening is running:
                return
        except RuntimeError as error:
            last = (str(error),)
        time.sleep(0.5)
    raise RuntimeError(f"Mieru state did not converge to running={running} users={users}: {last}")


def admin_login(base):
    password = os.environ.get("ADMIN_PASSWORD", "")
    if not password:
        raise RuntimeError("ADMIN_PASSWORD is missing in the guest")
    status, payload = request_json(base, "POST", "/api/v1/auth/login", body={
        "username": os.environ.get("ADMIN_USER", "Forve"),
        "password": password,
    })
    if status != 200 or not payload.get("token"):
        raise RuntimeError(f"admin login failed with HTTP {status}")
    return payload["token"]


def ensure_admin(base, state):
    if state.get("admin_token"):
        status, _ = request_json(base, "GET", "/api/v1/admin/nodes", token=state["admin_token"])
        if status == 200:
            return state["admin_token"]
    token = admin_login(base)
    state["admin_token"] = token
    return token


def list_nodes(base, token):
    status, payload = request_json(base, "GET", "/api/v1/admin/nodes", token=token)
    if status != 200:
        raise RuntimeError(f"admin nodes failed with HTTP {status}")
    rows = payload if isinstance(payload, list) else payload.get("nodes", [])
    if not isinstance(rows, list):
        raise RuntimeError("admin nodes payload is malformed")
    return rows


def find_node(base, token, name):
    matches = [row for row in list_nodes(base, token) if isinstance(row, dict) and row.get("name") == name]
    if len(matches) != 1:
        raise RuntimeError(f"expected one node named {name!r}, found {len(matches)}")
    return matches[0]


def load_state(path):
    if not path.is_file():
        return {}
    with path.open(encoding="utf-8") as handle:
        state = json.load(handle)
    if not isinstance(state, dict):
        raise RuntimeError("state file is malformed")
    return state


def save_state(path, state):
    tmp = path.with_name(".e2e-state.tmp")
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            json.dump(state, handle)
        os.chmod(tmp, 0o600)
        os.replace(tmp, path)
    except BaseException:
        try:
            os.unlink(tmp)
        except FileNotFoundError:
            pass
        raise


def ensure_user(base, state):
    if state.get("user_token") and state.get("username"):
        status, payload = request_json(base, "GET", "/api/v1/keys", token=state["user_token"])
        if status == 200:
            return state["user_token"]
    admin_token = ensure_admin(base, state)
    if not state.get("username"):
        username = "task099-mieru-" + secrets.token_hex(4)
        password = secrets.token_urlsafe(24)
        status, _ = request_json(base, "POST", "/api/v1/auth/register", body={"username": username, "password": password})
        if status != 201:
            raise RuntimeError(f"user registration failed with HTTP {status}")
        status, payload = request_json(base, "GET", "/api/v1/admin/users", token=admin_token)
        if status != 200:
            raise RuntimeError(f"admin users failed with HTTP {status}")
        rows = payload if isinstance(payload, list) else payload.get("users", [])
        user = next((row for row in rows if isinstance(row, dict) and row.get("username") == username), None)
        if user is None:
            raise RuntimeError("registered user is missing from admin users")
        status, _ = request_json(base, "POST", f"/api/v1/admin/users/{user['id']}/activate", token=admin_token)
        if status != 200:
            raise RuntimeError(f"user activation failed with HTTP {status}")
        state.update({"username": username, "password": password})
    status, payload = request_json(base, "POST", "/api/v1/auth/login", body={
        "username": state["username"],
        "password": state["password"],
    })
    if status != 200 or not payload.get("token"):
        raise RuntimeError(f"user login failed with HTTP {status}")
    state["user_token"] = payload["token"]
    return state["user_token"]


def run_initial(args, state):
    admin_token = ensure_admin(args.master, state)
    node = find_node(args.master, admin_token, args.node_name)
    if node.get("has_mieru") is not True:
        raise RuntimeError("Master node does not report the configured Mieru capability")
    if node.get("is_active") is not True:
        raise RuntimeError("Master node is not active after bootstrap")
    gate_token = args.gate_token_file.read_text(encoding="utf-8").strip()
    if not gate_token:
        raise RuntimeError("Gate token is empty")
    wait_for_state(args.gate, gate_token, args.slave, running=False, users=[], timeout=args.timeout)
    state.update({"node_id": node["id"], "gate_token": gate_token})
    save_state(args.state, state)
    print(f"NODE_ID={node['id']}")
    print("NODE_HAS_MIERU=true")
    print("INITIAL_MIERU=idle gate_users=0 proxy_running=false slave_mieru_available=false")


def run_node_id(args, state):
    admin_token = ensure_admin(args.master, state)
    node = find_node(args.master, admin_token, args.node_name)
    if node.get("has_mieru") is not True:
        raise RuntimeError("repeat bootstrap lost the Mieru capability")
    state["node_id"] = node["id"]
    save_state(args.state, state)
    print(f"NODE_ID_AFTER_REPEAT={node['id']}")


def run_create(args, state):
    token = ensure_user(args.master, state)
    admin_token = ensure_admin(args.master, state)
    node = find_node(args.master, admin_token, args.node_name)
    status, payload = request_json(args.master, "POST", "/api/v1/keys", token=token, body={
        "node_id": node["id"],
        "device_name": args.device,
        "protocol": "mieru",
    })
    if status != 201:
        raise RuntimeError(f"Mieru key creation failed with HTTP {status}: {payload.get('error', '')}")
    if payload.get("protocol") != "mieru":
        raise RuntimeError("Master returned a non-Mieru key")
    uri = payload.get("vpn_uri", "")
    if not isinstance(uri, str) or not uri.startswith("mierus://"):
        raise RuntimeError("Master did not return a mierus:// URI")
    client_name = payload.get("client_name")
    if not isinstance(client_name, str) or not client_name:
        raise RuntimeError("Master did not return a client name")
    state.setdefault("devices", {})[args.device] = {
        "id": payload["id"],
        "client_name": client_name,
    }
    save_state(args.state, state)
    gate_token = state["gate_token"]
    wait_for_state(args.gate, gate_token, args.slave, running=True, users=[client_name], timeout=args.timeout)
    print(f"KEY_CREATED={args.device} MIERU_RUNNING=true GATE_USERS=1 SLAVE_MIERU_AVAILABLE=true LISTENER=28443")


def run_verify(args, state):
    token = ensure_user(args.master, state)
    device = state.get("devices", {}).get(args.device)
    if not device:
        raise RuntimeError(f"no key state for {args.device}")
    status, _ = request_json(args.master, "GET", f"/api/v1/keys/{device['id']}", token=token)
    if status != 200:
        raise RuntimeError(f"key verification failed with HTTP {status}")
    wait_for_state(args.gate, state["gate_token"], args.slave, running=True, users=[device["client_name"]], timeout=args.timeout)
    print(f"KEY_VERIFIED={args.device} MIERU_RUNNING=true GATE_USERS=1")


def run_revoke(args, state):
    token = ensure_user(args.master, state)
    device = state.get("devices", {}).get(args.device)
    if not device:
        raise RuntimeError(f"no key state for {args.device}")
    status, payload = request_json(args.master, "DELETE", f"/api/v1/keys/{device['id']}", token=token)
    if status != 200:
        raise RuntimeError(f"key revocation failed with HTTP {status}: {payload.get('error', '')}")
    wait_for_state(args.gate, state["gate_token"], args.slave, running=False, users=[], timeout=args.timeout)
    del state["devices"][args.device]
    save_state(args.state, state)
    print(f"KEY_REVOKED={args.device} MIERU_STOPPED=true GATE_USERS=0 SLAVE_MIERU_AVAILABLE=false")


def run_bootstrap_token(args, state):
    ensure_admin(args.master, state)
    save_state(args.state, state)
    print("BOOTSTRAP_ADMIN_TOKEN=ready")


def run_final(args, state):
    wait_for_state(args.gate, state["gate_token"], args.slave, running=False, users=[], timeout=args.timeout)
    print("FINAL_MIERU=idle gate_users=0 proxy_running=false slave_mieru_available=false")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--master", default="http://127.0.0.1:18080")
    parser.add_argument("--slave", default="http://127.0.0.1:8081")
    parser.add_argument("--gate", default="http://127.0.0.1:9081/v1")
    parser.add_argument("--gate-token-file", type=pathlib.Path, default=pathlib.Path("/etc/avari-server-gate/token"))
    parser.add_argument("--node-name", required=True)
    parser.add_argument("--state", type=pathlib.Path, default=pathlib.Path("/run/avari-task099-mieru-smoke/e2e-state.json"))
    parser.add_argument("--timeout", type=int, default=45)
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("bootstrap-token")
    sub.add_parser("initial")
    sub.add_parser("node-id")
    for name in ("create", "verify", "revoke"):
        command = sub.add_parser(name)
        command.add_argument("--device", required=True)
    sub.add_parser("final")
    args = parser.parse_args()

    state = load_state(args.state)
    if args.command == "bootstrap-token":
        run_bootstrap_token(args, state)
    elif args.command == "initial":
        run_initial(args, state)
    elif args.command == "node-id":
        run_node_id(args, state)
    elif args.command == "create":
        run_create(args, state)
    elif args.command == "verify":
        run_verify(args, state)
    elif args.command == "revoke":
        run_revoke(args, state)
    elif args.command == "final":
        run_final(args, state)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:  # noqa: BLE001 - report a bounded VM failure
        print(f"FAIL: {error}", file=sys.stderr)
        sys.exit(1)
