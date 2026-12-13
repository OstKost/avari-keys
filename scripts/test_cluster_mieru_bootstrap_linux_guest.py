#!/usr/bin/env python3
"""Disposable Linux guest smoke for TASK-099 Mieru cold-start behavior.

Run only in a fresh throwaway Ubuntu guest with verified Server Gate/Mita and
the isolated avari-slave service already installed. This script uses the exact
provision helper embedded by cluster-ctl and creates one temporary account via
the authenticated Slave API; it never creates or registers a Master account.
"""

import argparse
import json
import os
import pathlib
import secrets
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


def request_json(url, *, headers=None, body=None, timeout=5):
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(
        url,
        data=data,
        headers={"Content-Type": "application/json", **(headers or {})},
        method="GET" if body is None else "POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            raw = response.read()
            return response.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as error:
        error.read()
        raise RuntimeError(f"HTTP {error.code} for {url}") from error


def read_env_value(path, key):
    for line in pathlib.Path(path).read_text(encoding="utf-8").splitlines():
        name, sep, value = line.partition("=")
        if sep and name == key:
            return value.strip().strip("\"'")
    raise RuntimeError(f"{key} is missing from {path}")


def gate_call(base, token, method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(
        base + path,
        data=data,
        method=method,
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
    )
    with urllib.request.urlopen(req, timeout=10) as response:
        raw = response.read()
        return json.loads(raw) if raw else {}


def gate_config(base, token):
    return gate_call(base, token, "GET", "/config")


def gate_status(base, token):
    return gate_call(base, token, "GET", "/status")


def assert_mieru_health(gate, token, slave, expected, timeout):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        status = gate_status(gate, token).get("mita", {})
        _, health = request_json(slave + "/health", timeout=3)
        listener = bool(subprocess.check_output(
            ["ss", "-H", "-ltn", "( sport = :28443 )"], text=True
        ).strip())
        if (status.get("proxy_running") is expected
                and health.get("mieru_available", False) is expected
                and listener is expected):
            state = str(expected).lower()
            print(f"MIERU_HEALTH=PASS proxy_running={state} listener={state} slave_mieru_available={state}")
            return
        time.sleep(0.5)
    raise RuntimeError(f"Gate proxy, TCP listener and Slave health did not converge to {expected}")


def run_provision(script, timeout=240):
    return subprocess.run(
        [sys.executable, "-"],
        input=script.read_bytes(),
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        timeout=timeout,
        check=False,
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--provision-script", required=True, type=pathlib.Path)
    parser.add_argument("--gate-token-file", default="/etc/avari-server-gate/token")
    parser.add_argument("--slave-env-file", default="/etc/avari-keys/slave.env")
    parser.add_argument("--slave-url", default="http://127.0.0.1:8081")
    parser.add_argument("--health-timeout", type=int, default=60)
    args = parser.parse_args()

    if os.geteuid() != 0:
        raise RuntimeError("run this guest smoke as root in its disposable Ubuntu VM")
    if not pathlib.Path("/run/systemd/system").is_dir():
        raise RuntimeError("systemd is not running; this smoke requires a real disposable Ubuntu guest")
    if not args.provision_script.is_file():
        raise RuntimeError("embedded Mieru provision helper file is missing")

    token = pathlib.Path(args.gate_token_file).read_text(encoding="utf-8").strip()
    if not token:
        raise RuntimeError("Gate token is empty")
    slave_key = read_env_value(args.slave_env_file, "SLAVE_API_KEY")
    if not slave_key:
        raise RuntimeError("Slave API key is empty")
    script = args.provision_script
    gate = "http://127.0.0.1:9081/v1"
    slave = args.slave_url.rstrip("/")

    config = gate_config(gate, token)
    users = config.get("users")
    if users is not None and (not isinstance(users, list) or users):
        raise RuntimeError("guest is not clean: Gate users must be an empty array before the zero-user case")
    status = gate_status(gate, token).get("mita", {})
    if status.get("proxy_running") is not False:
        raise RuntimeError("guest is not clean: Mita must be stopped before the zero-user case")
    assert_mieru_health(gate, token, slave, False, args.health_timeout)

    # This is the exact Python source embedded and executed by cluster-ctl.
    zero_user = run_provision(script)
    if zero_user.returncode == 0 or b"registered user" not in zero_user.stdout:
        raise RuntimeError("zero-user Mieru provision did not fail closed as expected")
    after_empty_failure = gate_config(gate, token).get("users")
    if after_empty_failure not in (None, []):
        raise RuntimeError("zero-user failure created or changed Gate credentials")
    if gate_status(gate, token).get("mita", {}).get("proxy_running") is not False:
        raise RuntimeError("zero-user failure unexpectedly started Mita")
    print("EMPTY_USERS=EXPECTED_FAIL credentials_created=no")
    print("MASTER_REGISTRATION=NOT_CALLED; failure occurs before cluster-ctl's Master step")

    test_name = "task099-mieru-smoke-" + secrets.token_hex(5)
    status_code, _ = request_json(
        slave + "/api/v1/clients",
        headers={"X-API-Key": slave_key},
        body={"name": test_name, "protocol": "mieru"},
    )
    if status_code != 201:
        raise RuntimeError(f"authenticated Slave API Mieru create returned HTTP {status_code}")

    try:
        provision = run_provision(script)
        if provision.returncode != 0:
            raise RuntimeError("seeded Mieru provision failed: " + provision.stdout.decode(errors="replace")[-500:])

        assert_mieru_health(gate, token, slave, True, args.health_timeout)

        after_start = gate_config(gate, token).get("users")
        if not isinstance(after_start, list) or not any(user.get("name") == test_name for user in after_start if isinstance(user, dict)):
            raise RuntimeError("the authorized test user is missing from Gate after Mita start")
        count_after_start = len(after_start)

        repeat = run_provision(script)
        if repeat.returncode != 0:
            raise RuntimeError("repeat Mieru provision failed: " + repeat.stdout.decode(errors="replace")[-500:])
        after_repeat = gate_config(gate, token).get("users")
        if after_repeat != after_start:
            raise RuntimeError("repeat provisioning changed the Gate users list")
        status = gate_status(gate, token).get("mita", {})
        _, health = request_json(slave + "/health")
        if status.get("proxy_running") is not True or health.get("mieru_available") is not True:
            raise RuntimeError("Mita or Slave Mieru health regressed after repeat")
        print(f"SEEDED_USER=created_via_authenticated_Slave_API users_preserved={count_after_start}")
        print("MITA_START=PASS GATE_PROXY_RUNNING=true SLAVE_HEALTH_MIERU=true")
        print("REPEAT=PASS users_unchanged=true")
    finally:
        # Revoke the one-time test user through the same authenticated API.
        path = "/api/v1/clients/" + urllib.parse.quote(test_name, safe="") + "?protocol=mieru"
        req = urllib.request.Request(slave + path, method="DELETE", headers={"X-API-Key": slave_key})
        with urllib.request.urlopen(req, timeout=10) as response:
            if response.status != 200:
                raise RuntimeError(f"test-user revoke returned HTTP {response.status}")
        if gate_config(gate, token).get("users") not in (None, []):
            raise RuntimeError("Gate still lists the test user after revoke")
        print("CLEANUP=one_time_test_user_revoked credentials_not_logged=yes")

    assert_mieru_health(gate, token, slave, True, args.health_timeout)
    gate_call(gate, token, "POST", "/service", {"action": "stop"})
    assert_mieru_health(gate, token, slave, False, args.health_timeout)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(f"FAIL: {error}", file=sys.stderr)
        sys.exit(1)
