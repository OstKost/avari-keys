#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

ART=/mnt/artifacts
G=/run/avari-vless-linux-compat
mkdir -m 0700 "$G"
exec > >(tee /dev/console) 2>&1
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; sync; shutdown -h now || true' EXIT

[[ -d /run/systemd/system ]] || { echo "FAIL systemd not running in Ubuntu guest"; exit 1; }
mountpoint -q "$ART" || { echo "FAIL artifacts ISO not mounted at /mnt"; exit 1; }
for spec in xray master-test gate-test; do
  expected="$(cat "$ART/$spec.sha256")"
  case "$spec" in
    xray) payload="$ART/xray-linux-amd64" ;;
    master-test) payload="$ART/master-compat.test" ;;
    gate-test) payload="$ART/gate-harness.test" ;;
  esac
  actual="$(sha256sum "$payload" | awk '{print $1}')"
  [[ "$actual" == "$expected" ]] || { echo "FAIL digest mismatch for $spec"; exit 1; }
done
echo "GUEST_OS=$(lsb_release -ds 2>/dev/null || cat /etc/os-release | head -1)"
echo "GUEST_ARCH=$(uname -m)"
[[ "$(uname -m)" == x86_64 ]] || { echo "FAIL expected x86_64 guest"; exit 1; }
install -m 0755 "$ART/xray-linux-amd64" /usr/local/bin/xray
XRAY_VERSION="$(/usr/local/bin/xray version | head -n 1)"
[[ "$XRAY_VERSION" == *"26.11.9"* ]] || { echo "FAIL unexpected Xray version"; exit 1; }
echo "XRAY_RUNTIME=$XRAY_VERSION SHA256=$(cat "$ART/xray.sha256")"

install -m 0755 "$ART/master-compat.test" /usr/local/bin/master-compat.test
mkdir -p /mnt/gate-source
cp "$ART/gate-source/go.mod" "$ART/gate-source/go.sum" /mnt/gate-source/
cat >/usr/local/bin/go <<'SH'
#!/bin/sh
set -eu
[ "${1:-}" = test ] && [ "${2:-}" = -c ] || { echo "go shim only accepts the precompiled Gate harness request" >&2; exit 90; }
output=
while [ "$#" -gt 0 ]; do
  if [ "$1" = -o ]; then shift; output="${1:-}"; fi
  shift
done
[ -n "$output" ] || { echo "Gate harness -o path missing" >&2; exit 91; }
install -m 0700 /mnt/artifacts/gate-harness.test "$output"
touch /run/gate-harness-precompiled-used
SH
chmod 0755 /usr/local/bin/go
export PATH="/usr/local/bin:/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin"
export TEST_VLESS_MASTER_GATE=1
export TEST_SERVER_GATE_DIR=/mnt/gate-source
export TEST_REAL_XRAY=/usr/local/bin/xray

echo "COMPAT_TEST_FUNCTION=TestVlessMasterSlaveGateCRUDAndRevocation"
echo "COMPAT_TEST_SCOPE=real-staged-Gate-Xray-loopback-TLS1.3-SOCKS-GET-and-revocation"
echo "NOTE TestVlessRealityClientTrafficAndRevocation is absent; running the existing opt-in Master/Gate traffic and revocation test"
set +e
timeout 240s /usr/local/bin/master-compat.test \
  -test.run='^TestVlessMasterSlaveGateCRUDAndRevocation$' \
  -test.v -test.timeout=210s >"$G/go-test.log" 2>&1
test_rc=$?
set -e
if [[ -e /run/gate-harness-precompiled-used ]]; then
  echo "PASS Gate opt-in harness used its Linux/amd64 precompiled test binary"
else
  echo "FAIL Gate opt-in harness did not use the staged precompiled binary"
  test_rc=1
fi
sed -E \
  -e 's/[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}/[UUID_REDACTED]/g' \
  -e 's/[A-Za-z0-9_-]{43,}/[KEY_REDACTED]/g' \
  -e 's/(password|token|secret)[=: ]+[^[:space:]]+/\1=[REDACTED]/Ig' \
  "$G/go-test.log" | tail -n 120
if [[ "$test_rc" == 0 ]]; then
  echo "VLESS_COMPAT_TEST=PASS"
  echo "PASS Master-issued Alice/Bob VLESS GETs succeeded before and after Alice revoke; Alice was denied after revoke"
else
  echo "VLESS_COMPAT_TEST=FAIL exit=$test_rc"
  exit "$test_rc"
fi
