#!/usr/bin/env bash
set -euo pipefail

# Run only inside a disposable Ubuntu 24.04 VM with systemd as PID 1.
# This exercises real systemd path/service activation, but the restarted
# hysteria-server.service below is a test stub: no Hysteria daemon or QUIC.
if [[ "${1:-}" == "--help" ]]; then
  cat <<'HELP'
Usage: sudo bash test_hysteria_cert_systemd_vm.sh
Preflight: Ubuntu 24.04, systemd PID 1, root, openssl, systemctl, journalctl.
The runner refuses to replace an existing hysteria-server.service and writes
only under /run/systemd/system, /run/avari-cert-smoke, and /tmp.
HELP
  exit 0
fi
[[ $EUID -eq 0 ]] || { echo 'FAIL: run as root in disposable VM' >&2; exit 2; }
[[ -r /etc/os-release ]] || { echo 'FAIL: /etc/os-release missing' >&2; exit 2; }
. /etc/os-release
[[ "${ID:-}" == ubuntu && "${VERSION_ID:-}" == 24.04 ]] || { echo 'FAIL: requires Ubuntu 24.04' >&2; exit 2; }
[[ "$(ps -p 1 -o comm= | tr -d ' ')" == systemd ]] || { echo 'FAIL: systemd must be PID 1' >&2; exit 2; }
for bin in openssl systemctl journalctl; do command -v "$bin" >/dev/null || { echo "FAIL: missing $bin" >&2; exit 2; }; done
systemctl is-system-running >/dev/null 2>&1 || state=$?
if [[ -e /run/systemd/system/hysteria-server.service || -e /etc/systemd/system/hysteria-server.service ]]; then
  echo 'FAIL: hysteria-server.service already exists; refusing to replace it' >&2; exit 2
fi

RUN_ID="$(cat /proc/sys/kernel/random/uuid)"
TAG="avari-cert-smoke-${RUN_ID%%-*}"
BASE="/run/$TAG"
UNITDIR=/run/systemd/system
MARKER="$BASE/restart-count"
STUB_UNIT=hysteria-server.service
HOOK_UNIT="$TAG.service"
PATH_UNIT="$TAG.path"
HOOK_BIN="/usr/local/libexec/$TAG-reload-hook"
VENDOR_STATE="$(systemctl show "$STUB_UNIT" -p LoadState --value 2>/dev/null || true)"
[[ "$VENDOR_STATE" == not-found || -z "$VENDOR_STATE" ]] || {
  echo "FAIL: $STUB_UNIT already exists (LoadState=$VENDOR_STATE); refusing to shadow it" >&2; exit 2;
}
mkdir -m 700 "$BASE"
cleanup() {
  systemctl stop "$PATH_UNIT" "$HOOK_UNIT" "$STUB_UNIT" >/dev/null 2>&1 || true
  rm -f "$UNITDIR/$PATH_UNIT" "$UNITDIR/$HOOK_UNIT" "$UNITDIR/$STUB_UNIT"
  rm -f "$HOOK_BIN"
  systemctl daemon-reload >/dev/null 2>&1 || true
  rm -rf "$BASE"
}
trap cleanup EXIT INT TERM

openssl req -x509 -newkey rsa:2048 -nodes -keyout "$BASE/key.pem" -out "$BASE/cert.pem" -subj '/CN=avari-smoke.invalid' -days 1 >/dev/null 2>&1
install -m 600 "$BASE/cert.pem" "$BASE/cert-target.pem"
install -m 600 "$BASE/key.pem" "$BASE/key-target.pem"
install -d -m 755 /usr/local/libexec
printf 'CERT_PATH=%s\nKEY_PATH=%s\n' "$BASE/cert-target.pem" "$BASE/key-target.pem" > "$BASE/hook.env"
chmod 600 "$BASE/hook.env"
install -m 755 "$(dirname "$0")/avari-hysteria-cert-reload" "$HOOK_BIN"

cat > "$UNITDIR/hysteria-server.service" <<EOF
[Unit]
Description=Disposable certificate reload test stub (not Hysteria)
[Service]
Type=oneshot
RemainAfterExit=yes
Environment=MARKER=$MARKER
ExecStart=/bin/sh -c 'echo restart >> \$MARKER'
EOF
cat > "$UNITDIR/$HOOK_UNIT" <<EOF
[Unit]
Description=Run Avari certificate reload hook with disposable fixture
[Service]
Type=oneshot
EnvironmentFile=$BASE/hook.env
ExecStart=$HOOK_BIN
EOF
cat > "$UNITDIR/$PATH_UNIT" <<EOF
[Unit]
Description=Disposable path trigger for Avari certificate hook
[Path]
PathChanged=$BASE/cert-target.pem
PathChanged=$BASE/key-target.pem
Unit=$HOOK_UNIT
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl start hysteria-server.service
systemctl start "$PATH_UNIT"

wait_count() {
  local expected=$1 i
  for i in $(seq 1 40); do
    [[ "$(wc -l < "$MARKER" 2>/dev/null || echo 0)" -ge "$expected" ]] && return 0
    sleep .25
  done
  return 1
}
echo 'CHECK real systemd path activation using synthetic cert/key'
BASELINE="$(wc -l < "$MARKER")"
install -m 600 "$BASE/cert.pem" "$BASE/cert-target.pem"
wait_count "$((BASELINE + 1))" || { journalctl -u "$HOOK_UNIT" --no-pager -n 40; exit 1; }
for _ in $(seq 1 40); do
  [[ "$(systemctl show "$HOOK_UNIT" -p ActiveState --value)" != activating ]] && break
  sleep .25
done
[[ "$(systemctl show "$HOOK_UNIT" -p Result --value)" == success ]] || { journalctl -u "$HOOK_UNIT" --no-pager -n 40; exit 1; }
[[ "$(wc -l < "$MARKER")" -eq $((BASELINE + 1)) ]] || { echo 'FAIL expected exactly one restart' >&2; exit 1; }
echo 'PASS path unit activated hook; systemctl try-restart reached test stub'

echo 'CHECK unrelated file does not cause restart'
before=$(wc -l < "$MARKER")
touch "$BASE/unrelated.txt"
sleep 2
[[ "$(wc -l < "$MARKER")" == "$before" ]] || { echo 'FAIL unrelated file triggered restart' >&2; exit 1; }
echo 'PASS unrelated file caused no restart'

echo 'CHECK mismatched pair does not restart'
before=$(wc -l < "$MARKER")
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$BASE/replacement-key.pem" 2>/dev/null
install -m 600 "$BASE/replacement-key.pem" "$BASE/key-target.pem"
for _ in $(seq 1 40); do
  result="$(systemctl show "$HOOK_UNIT" -p Result --value 2>/dev/null || true)"
  active="$(systemctl show "$HOOK_UNIT" -p ActiveState --value 2>/dev/null || true)"
  [[ "$result" == exit-code && "$active" != activating ]] && break
  sleep 1
done
[[ "$result" == exit-code && "$active" != activating ]] || { echo 'FAIL mismatched-pair hook did not finish in failed state' >&2; journalctl -u "$HOOK_UNIT" --no-pager -n 40; exit 1; }
[[ "$(wc -l < "$MARKER")" == "$before" ]] || { echo 'FAIL mismatched pair restarted stub' >&2; exit 1; }
echo 'PASS mismatched pair did not restart test stub'
echo 'LIMIT: real systemd path/service behavior verified; stub only, no Caddy rotation and no Hysteria process/UDP QUIC handshake.'
