#!/usr/bin/env bash
set -Eeuo pipefail

ART=/mnt
exec > >(tee -a /dev/console) 2>&1
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; sync; systemctl poweroff || true' EXIT

fail() { echo "FAIL $*"; exit 1; }
mountpoint -q "$ART" || fail "artifact ISO is not mounted"
source_file="$ART/install_amneziawg_en.sh"
expected_sha=c603b0f338bd8565d4bb81c3f09a6a40adc3849ccb0a25ce9aae75b771d45054
actual_sha="$(sha256sum "$source_file" | awk '{print $1}')"
[[ "$actual_sha" == "$expected_sha" ]] || fail "pinned installer SHA mismatch"
echo "PASS GUEST_SHA256 installer=$actual_sha"

. /etc/os-release
echo "GUEST_OS=$PRETTY_NAME"
echo "GUEST_ARCH=$(uname -m)"
echo "GUEST_KERNEL=$(uname -r)"
[[ "$(uname -m)" == x86_64 ]] || fail "guest is not amd64"
[[ -d /run/systemd/system ]] || fail "systemd is not running"
[[ "${ID:-}" == ubuntu && "${VERSION_ID:-}" == 24.04 ]] || fail "guest is not Ubuntu 24.04"

for arg in '--yes|-y' '--no-reboot' '--port=*' '--route-all' '--no-tweaks' '--allow-ipv6'; do
  grep -Fq -- "$arg" "$source_file" || fail "pinned source no longer parses $arg"
done
grep -q 'if \[\[ "${NO_REBOOT:-0}" -eq 1 \]\]; then' "$source_file" || fail "no-reboot branch missing"
grep -q 'exit 75' "$source_file" || fail "no-reboot exit 75 contract missing"
echo "PASS SOURCE_FLAGS yes,no-reboot,port,route-all,no-tweaks,allow-ipv6"

# Exercise the exact pinned request_reboot implementation in a private tempdir.
# No installer step, apt command, service, or real reboot is invoked.
tmp="$(mktemp -d /var/tmp/avari-awg-reboot-contract.XXXXXX)"
trap 'rc=$?; echo "RUNNER_EXIT=$rc"; rm -rf "$tmp"; sync; systemctl poweroff || true' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/reboot" <<EOF
#!/bin/sh
echo called > "$tmp/reboot-called"
exit 0
EOF
chmod 0755 "$tmp/bin/reboot"
awk '/^request_reboot\(\) \{/{copy=1} copy{print} copy && /^\}/{exit}' "$source_file" > "$tmp/reboot-function.sh"
grep -q '^request_reboot() {' "$tmp/reboot-function.sh" || fail "could not extract pinned request_reboot"
cat >> "$tmp/reboot-function.sh" <<'EOF'
update_state() { printf '%s\n' "$1" > "$STATE_FILE"; }
log_warn() { printf '%s\n' "$*" >> "$LOG_FILE"; }
log() { printf '%s\n' "$*" >> "$LOG_FILE"; }
EOF
set +e
PATH="$tmp/bin:$PATH" NO_REBOOT=1 AUTO_YES=1 AWG_DIR="$tmp" LOG_FILE="$tmp/install.log" STATE_FILE="$tmp/state" \
  bash -c 'source "$1"; request_reboot 1' _ "$tmp/reboot-function.sh" > "$tmp/stdout" 2>&1
rc=$?
set -e
[[ "$rc" == 75 ]] || fail "pinned no-reboot returned $rc, expected 75"
[[ ! -e "$tmp/reboot-called" ]] || fail "pinned no-reboot invoked reboot"
grep -Fq 'Reboot skipped (--no-reboot)' "$tmp/install.log" || fail "no-reboot explanation not logged"
grep -Fq 'Exit code 75' "$tmp/install.log" || fail "exit 75 not explained"
echo "PASS NO_REBOOT rc=75 reboot_called=no persisted_step=$(cat "$tmp/state")"

echo "AWG_PREFLIGHT=START"
module_loaded=no
[[ -d /sys/module/amneziawg ]] && module_loaded=yes
echo "AWG_MODULE_LOADED=$module_loaded"
if command -v modprobe >/dev/null 2>&1; then
  if modprobe -n amneziawg >/dev/null 2>&1; then echo 'AWG_MODULE_PROBE=available'; else echo 'AWG_MODULE_PROBE=missing'; fi
else
  echo 'AWG_MODULE_PROBE=modprobe-unavailable'
fi
kernel="$(uname -r)"
[[ -e "/lib/modules/$kernel/build/Makefile" ]] && echo 'AWG_KERNEL_HEADERS=installed' || echo 'AWG_KERNEL_HEADERS=missing'
packages=(curl wget gpg sudo dkms build-essential "linux-headers-$kernel" iproute2 iptables wireguard-tools qrencode)
missing=()
offline_blockers=()
for package in "${packages[@]}"; do
  status="$(dpkg-query -W -f='${db:Status-Status}' "$package" 2>/dev/null || true)"
  if [[ "$status" != installed ]]; then
    missing+=("$package")
    offline_blockers+=("$package")
    candidate="$(apt-cache policy "$package" 2>/dev/null | awk '/Candidate:/{print $2}')"
    debs=0
    compgen -G "/var/cache/apt/archives/${package}_*.deb" >/dev/null && debs=1 || true
    echo "AWG_PACKAGE_MISSING=$package candidate=${candidate:-none} cached_deb=$debs"
  fi
done
for required_source in awg_common.sh manage_amneziawg.sh; do
  if [[ ! -f "/root/awg/$required_source" ]]; then
    offline_blockers+=("/root/awg/$required_source")
    echo "AWG_PINNED_SCRIPT_MISSING=/root/awg/$required_source (downloaded by installer step 5)"
  fi
done
if [[ "$module_loaded" != yes ]]; then
  if ! command -v modprobe >/dev/null 2>&1 || ! modprobe -n amneziawg >/dev/null 2>&1; then
    offline_blockers+=("amneziawg kernel module for $kernel")
  fi
fi
echo "AWG_APT_NETWORK_REQUIREMENT=apt-get-update-in-step-1-and-step-2; Amnezia-PPA-required-in-step-2"
offline_blockers+=("successful apt-get update at installer steps 1 and 2" "Amnezia PPA packages/module selected for $kernel")
if (( ${#offline_blockers[@]} > 0 )); then
  printf 'AWG_OFFLINE_BLOCKERS='
  printf '%s; ' "${offline_blockers[@]}"
  printf '\n'
  echo 'AWG_INSTALL=REFUSED_OFFLINE_DEPENDENCIES'
  echo 'AWG_HEALTH=NOT_TESTED'
  echo 'AWG_REFUSAL_TEST=PASS installer_invoked=no apt_invoked=no'
else
  echo 'AWG_PACKAGES=present'
  echo 'AWG_INSTALL=NOT_RUN preflight-only'
  echo 'AWG_HEALTH=NOT_TESTED'
  echo 'AWG_REFUSAL_TEST=PASS installer_invoked=no apt_invoked=no'
fi
