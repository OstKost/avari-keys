#!/usr/bin/env bash
set -Eeuo pipefail

usage() {
  cat <<'EOF'
Run the TASK-085 recovery integration test inside a disposable Ubuntu 24.04 VM.

Usage:
  scripts/test_update_recovery_systemd_vm.sh [--help]
  scripts/test_update_recovery_systemd_vm.sh --preflight OLD_ELF NEW_ELF
  scripts/test_update_recovery_systemd_vm.sh --binaries OLD_ELF NEW_ELF

The runner builds two real Slave binaries unless --binaries is supplied,
creates a uniquely named temporary systemd Slave service plus a separate
recovery service and timer, then checks:
  1. a new version starts and confirms its pending status;
  2. a deliberately broken replacement fails, and the independent helper
     restores the previous binary, restarts the temporary service, and verifies
     its loopback /health version.

Pass --binaries to use two prebuilt Linux ARM64 Slave ELF files and avoid Go
inside the VM. --preflight validates those files without requiring Ubuntu,
systemd, or root. Requirements for the full runner: Ubuntu 24.04, systemd PID 1,
root, plus Go (unless --binaries), systemctl, curl, timeout, and python3.
Only units and files under a private mktemp directory are created. No production
unit names, ports, binary paths, or state files are changed.
EOF
}

mode=build
old_input= new_input=
if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then usage; exit 0; fi
if [[ "${1:-}" == --preflight || "${1:-}" == --binaries ]]; then
  mode="${1#--}"
  [[ $# -eq 3 ]] || { usage >&2; exit 2; }
  old_input="$(cd "$(dirname "$2")" && pwd)/$(basename "$2")"
  new_input="$(cd "$(dirname "$3")" && pwd)/$(basename "$3")"
elif [[ $# -ne 0 ]]; then usage >&2; exit 2
fi

validate_arm64_elf() {
  python3 - "$1" <<'PY'
import os,struct,sys
p=sys.argv[1]
with open(p,'rb') as f: h=f.read(64)
if not os.path.isfile(p) or not os.access(p,os.X_OK): raise SystemExit(f'FAIL: not executable: {p}')
if len(h)<64 or h[:4]!=b'\x7fELF' or h[4]!=2 or h[5]!=1 or struct.unpack_from('<H',h,18)[0]!=183:
 raise SystemExit(f'FAIL: expected executable Linux ELF64 AArch64: {p}')
print(f'PASS: Linux ELF64 AArch64 {p}')
PY
}
if [[ "$mode" == preflight ]]; then
  command -v python3 >/dev/null || { echo 'FAIL: python3 required for ELF preflight' >&2; exit 2; }
  validate_arm64_elf "$old_input"
  validate_arm64_elf "$new_input"
  if command -v sha256sum >/dev/null; then sha256sum "$old_input" "$new_input"; else shasum -a 256 "$old_input" "$new_input"; fi
  exit 0
fi
if [[ "$mode" == binaries ]]; then
  command -v python3 >/dev/null || { echo 'FAIL: python3 required for ELF preflight' >&2; exit 2; }
  validate_arm64_elf "$old_input"
  validate_arm64_elf "$new_input"
fi
[[ "$(id -u)" -eq 0 ]] || { echo 'FAIL: run only as root inside a disposable VM' >&2; exit 2; }
[[ -r /etc/os-release ]] || { echo 'FAIL: /etc/os-release is unavailable' >&2; exit 2; }
# shellcheck disable=SC1091
source /etc/os-release
[[ "${ID:-}" == ubuntu && "${VERSION_ID:-}" == 24.04 ]] || { echo 'FAIL: requires Ubuntu 24.04' >&2; exit 2; }
[[ "$(ps -p 1 -o comm= | tr -d ' ')" == systemd ]] || { echo 'FAIL: systemd must be PID 1' >&2; exit 2; }
for tool in systemctl curl timeout python3; do command -v "$tool" >/dev/null || { echo "FAIL: missing $tool" >&2; exit 2; }; done
[[ "$mode" == binaries ]] || command -v go >/dev/null || { echo 'FAIL: missing go (or pass --binaries)' >&2; exit 2; }

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d /var/tmp/avari-update-it.XXXXXX)"
unit_suffix="$(basename "$work" | tr -cd '[:alnum:]')"
service="avari-update-it-${unit_suffix}.service"
recovery="avari-update-it-recovery-${unit_suffix}.service"
timer="avari-update-it-recovery-${unit_suffix}.timer"
port="$(shuf -i 20000-45000 -n 1)"
unit_dir=/run/systemd/system
state="$work/update-mode.json"
binary="$work/avari-slave"
helper="$work/avari-update-recovery"
old="$work/old-slave"
new="$work/new-slave"
health="http://127.0.0.1:${port}/health"
cleanup() {
  systemctl disable --now "$timer" >/dev/null 2>&1 || true
  systemctl stop "$service" "$recovery" >/dev/null 2>&1 || true
  rm -f "$unit_dir/$service" "$unit_dir/$recovery" "$unit_dir/$timer"
  systemctl daemon-reload >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

if [[ "$mode" == binaries ]]; then
  old_input="$(realpath "$old_input")"
  new_input="$(realpath "$new_input")"
  old="$old_input"
  new="$new_input"
else
  cd "$repo_root/apps/backend"
  version_pkg=github.com/OstKost/avari-keys-mvp/apps/backend/internal/version
  CGO_ENABLED=0 go build -ldflags="-X ${version_pkg}.Version=v99.0.1" -o "$old" ./cmd/slave
  CGO_ENABLED=0 go build -ldflags="-X ${version_pkg}.Version=v99.0.2" -o "$new" ./cmd/slave
fi
install -o root -g root -m 755 "$old" "$binary"
install -o root -g root -m 755 "$old" "$helper"

cat >"$unit_dir/$service" <<EOF
[Unit]
Description=Disposable Avari update recovery test Slave ${unit_suffix}
After=network.target

[Service]
Type=simple
User=root
Environment=AWG_USE_MOCK=1
Environment=SLAVE_HOST=127.0.0.1
Environment=SLAVE_PORT=${port}
Environment=UPDATE_STATE_PATH=${state}
Environment=UPDATE_BINARY_PATH=${binary}
Environment=FIREWALL_STATE_PATH=${work}/firewall.json
ExecStart=${binary}
Restart=on-failure
RestartSec=1s
EOF
cat >"$unit_dir/$recovery" <<EOF
[Unit]
Description=Disposable Avari update recovery test helper ${unit_suffix}

[Service]
Type=oneshot
User=root
Environment=AVARI_UPDATE_STATE_PATH=${state}
Environment=AVARI_UPDATE_BINARY_PATH=${binary}
Environment=AVARI_UPDATE_HEALTH_URL=${health}
Environment=AVARI_UPDATE_SERVICE_NAME=${service}
ExecStart=${helper} update-recover
EOF
cat >"$unit_dir/$timer" <<EOF
[Unit]
Description=Disposable Avari update recovery test timer ${unit_suffix}

[Timer]
OnActiveSec=2s
OnUnitActiveSec=1h
Unit=${recovery}

[Install]
WantedBy=timers.target
EOF
systemctl daemon-reload
systemctl start "$service"

# Successful transition: promote v2 to confirmed after its own loopback health.
install -o root -g root -m 755 "$new" "${binary}.next"
mv "${binary}.next" "$binary"
cp "$old" "${binary}.update-backup"
printf '{"mode":"auto"}' >"$state"
python3 - "$state.status" <<'PY'
import json,sys,datetime
now=datetime.datetime.now(datetime.timezone.utc).isoformat()
with open(sys.argv[1],"w") as f:
 json.dump({"state":"pending","previous_version":"v99.0.1","target_version":"v99.0.2","updated_at":now},f)
PY
systemctl restart "$service"
for _ in $(seq 1 50); do
  grep -q '"state":"confirmed"' "$state.status" 2>/dev/null && break
  sleep .2
done
grep -q '"state":"confirmed"' "$state.status" || { echo 'FAIL: successful update did not confirm' >&2; exit 1; }
for _ in $(seq 1 50); do
  [[ ! -e "${binary}.update-backup" ]] && break
  sleep .2
done
[[ ! -e "${binary}.update-backup" ]] || { echo 'FAIL: confirmed update retained rollback backup' >&2; exit 1; }
echo 'PASS: new binary started and confirmed'

# Failed transition: invalid replacement cannot serve; independent helper restores v2.
cp "$new" "${binary}.update-backup"
printf '{"state":"pending","previous_version":"v99.0.2","target_version":"v99.0.3","updated_at":"2000-01-01T00:00:00Z"}' >"$state.status"
printf '#!/bin/sh\nexit 127\n' >"${binary}.next"
mv "${binary}.next" "$binary"
chmod 755 "$binary"
timeout 12 systemctl restart "$service" || true
systemctl start "$timer"
systemctl is-active --quiet "$timer" || { echo 'FAIL: emergency recovery timer did not activate' >&2; exit 1; }
recovered=0
deadline=$((SECONDS + 75))
while (( SECONDS < deadline )); do
  last_trigger="$(systemctl show --property=LastTriggerUSec --value "$timer" 2>/dev/null || true)"
  if [[ -n "$last_trigger" && "$last_trigger" != n/a ]] && grep -q '"state":"failed"' "$state.status" 2>/dev/null; then
    if curl --fail --silent --connect-timeout .2 --max-time .5 "$health" >"$work/health.json" && grep -q '"version":"v99.0.2"' "$work/health.json"; then
      recovered=1
      break
    fi
  fi
  sleep .2
done
[[ "$recovered" -eq 1 ]] || { echo 'FAIL: timer did not recover and expose the persisted old version within 75s' >&2; systemctl status "$timer" "$recovery" "$service" --no-pager >&2 || true; journalctl -u "$recovery" -n 40 --no-pager >&2 || true; exit 1; }
[[ ! -e "${binary}.update-backup" ]] || { echo 'FAIL: rollback backup was not finalized' >&2; exit 1; }
echo "PASS: timer triggered at ${last_trigger}; rollback persisted and old /health returned v99.0.2"
