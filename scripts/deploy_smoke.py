#!/usr/bin/env python3
"""Deployment checks. Reports contain only stage, method, node ID and result."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid


class Failed(Exception):
    pass


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def require(condition):
    if not condition:
        raise Failed()


def request(stage, base, path, *, node="-", method="GET", headers=None, payload=None):
    status = "-"
    try:
        req = urllib.request.Request(
            base.rstrip("/") + path,
            data=None if payload is None else json.dumps(payload).encode(),
            headers={"Content-Type": "application/json", **(headers or {})},
            method=method,
        )
        with HTTP.open(req, timeout=20) as response:
            status = response.status
            require(status == 200)
            limit = 4 * 1024 * 1024
            body = response.read(limit + 1)
            require(len(body) <= limit)
            result = json.loads(body)
        reason = "ok"
    except urllib.error.HTTPError as error:
        status = error.code
        error.close()
        reason = "slave_upstream_failed" if status == 502 and node != "-" else "http_error"
    except (OSError, ValueError, Failed):
        reason = "transport_or_invalid_response"
    print(f"stage={stage} method={method} node={node} status={status} result={reason}", flush=True)
    require(reason == "ok")
    return result


def inventory():
    rows = json.loads(os.environ["DEPLOY_NODE_INVENTORY"])
    require(isinstance(rows, list) and rows)
    by_id = {}
    for row in rows:
        node = row["id"]
        require(type(node) is int and node > 0 and node not in by_id)
        require(re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*", row["ssh_host"]))
        require(type(row["cascade"]) is bool)
        require(urllib.parse.urlsplit(row["api_url"]).hostname)
        by_id[node] = row
    return by_id


def target():
    rows = inventory()
    node = int(os.environ["NODE_ID"])
    print(rows[node]["ssh_host"])


def process_environment(service):
    pid = int(subprocess.check_output(
        ["systemctl", "show", "-p", "MainPID", "--value", service], text=True
    ))
    require(pid > 0)
    root = Path(f"/proc/{pid}")
    env = dict(item.split(b"=", 1) for item in (root / "environ").read_bytes().split(b"\0") if item)
    return root, env


def master():
    root, env = process_environment("avari-master")
    os.chdir((root / "cwd").resolve())
    binary = sys.argv[2]
    os.execve(binary, [binary, "check-slaves"], env)


def listeners():
    node = int(sys.argv[2])
    services = ["avari-slave"]
    premium = "avari-slave-premium.service"
    units = subprocess.check_output(
        ["systemctl", "list-unit-files", "--no-legend", "--no-pager", "--type=service"], text=True
    )
    if any(line.startswith(premium + " ") for line in units.splitlines()):
        services.append(premium)
    for service in services:
        process, env = process_environment(service)
        port = int(env.get(b"SLAVE_PORT", b"8081"))
        require(0 < port < 65536)
        expected = f"127.0.0.1:{port}"
        for attempt in range(10):
            sockets = subprocess.check_output(
                ["ss", "-H", "-ltnp", f"sport = :{port}"], text=True
            )
            addresses = [line.split()[3] for line in sockets.splitlines()]
            if addresses == [expected] and f"pid={process.name}," in sockets:
                print(f"stage={service}-loopback node={node} result=ok")
                break
            if addresses or attempt == 9:
                print(f"stage={service}-loopback node={node} result=unexpected_listener")
                raise Failed()
            time.sleep(0.5)
        health = request(service + "-health", "http://" + expected, "/health", node=node)
        require(health.get("status") == "ok" and health.get("service") == "avari-slave")


def panel(write=False):
    base = os.environ["PANEL_SMOKE_URL"]
    url = urllib.parse.urlsplit(base)
    require(url.scheme == "https" and url.hostname and not url.username
            and url.path in ("", "/") and not url.query and not url.fragment)
    username = os.environ["PANEL_SMOKE_USER"]
    login = request("login", base, "/api/v1/auth/login", method="POST",
                    payload={"username": username, "password": os.environ["PANEL_SMOKE_PASSWORD"]})
    headers = {"Authorization": "Bearer " + login["token"]}
    nodes = request("nodes", base, "/api/v1/admin/nodes", headers=headers)
    expected = inventory()
    active = {node["id"]: node for node in nodes if node["is_active"]}
    require(sum(row["cascade"] for row in expected.values()) >= 2)
    for node in sorted(active.keys() - expected.keys()):
        print(f"stage=inventory method=GET node={node} status=200 result=unexpected_node")
    require(active.keys() <= expected.keys())
    for node, row in expected.items():
        current = active.get(node)
        matches = current and (
            current["api_url"].rstrip("/") == row["api_url"].rstrip("/")
            and (current["type"] == "cascade") == row["cascade"]
        )
        print(f"stage=inventory method=GET node={node} status=200 result={'ok' if matches else 'drift'}")
        require(matches)
        if row["cascade"]:
            egress = request("egress", base, f"/api/v1/admin/nodes/{node}/egress",
                             headers=headers, node=node)
            if not egress.get("active_interface"):
                print(f"stage=egress method=GET node={node} status=200 result=no_active_interface")
                raise Failed()
    if write:
        path = "/api/v1/auth/profile"
        temporary = "smoke-" + uuid.uuid4().hex[:12]
        try:
            updated = request("write", base, path, method="PUT", headers=headers,
                              payload={"username": temporary})
            require(updated["user"]["username"] == temporary)
        finally:
            restored = request("restore", base, path, method="PUT", headers=headers,
                               payload={"username": username})
            require(restored["user"]["username"] == username)


def main():
    mode = sys.argv[1]
    if mode == "matrix":
        nodes = inventory()
        hosts = {row["ssh_host"]: node for node, row in reversed(sorted(nodes.items()))}
        selected = os.environ.get("TARGET_NODE_ID")
        if selected:
            require(int(selected) in nodes)
            nodes = [hosts[nodes[int(selected)]["ssh_host"]]]
        else:
            nodes = sorted(hosts.values())
        print(json.dumps(list(nodes)))
    elif mode == "target":
        target()
    elif mode == "master":
        master()
    elif mode == "listeners":
        listeners()
    elif mode in ("panel", "staging-panel-write"):
        panel(write=mode == "staging-panel-write")
    else:
        raise Failed()


if __name__ == "__main__":
    try:
        main()
    except (Failed, OSError, ValueError, KeyError, TypeError, AttributeError,
            IndexError, subprocess.SubprocessError):
        sys.exit("Deployment check failed. See stage results or verify private configuration.")
