#!/bin/bash
set -Eeuo pipefail
export LC_ALL=C DEBIAN_FRONTEND=noninteractive

unit=fail2ban.service
jail=/etc/fail2ban/jail.d/90-avari-sshd.local
report() { printf 'AVARI_FAIL2BAN %s\n' "$1"; }
present() { [[ -e "$1" || -L "$1" ]]; }
package_known() { dpkg-query -W fail2ban >/dev/null 2>&1; }

# Lock the ownership check and the complete install or rollback.
exec 9>/run/lock/avari-ssh-fail2ban.lock
flock -w 15 9 || { report busy; exit 1; }

ssh_ports() {
    local sockets service
    sockets=$(ss -H -ltnp) || return
    awk '/"sshd",/ { address=$4; sub(/^.*:/, "", address); print address }' <<<"$sockets"
    for service in ssh.socket sshd.socket; do
        if systemctl is-active --quiet "$service"; then
            systemctl show "$service" -p Listen --value |
                awk '{ for (i=2; i<=NF; i++) if ($i=="(Stream)") { address=$(i-1); sub(/^.*:/,"",address); print address } }' || return
        fi
    done
}

read_live_jail() {
    local action=$1
    [[ $(fail2ban-client get sshd actions) == $'The jail sshd has the following actions:\n'"$action" &&
       $(fail2ban-client get sshd action "$action" port) == "$port" &&
       $(fail2ban-client get sshd action "$action" protocol) == tcp &&
       $(fail2ban-client get sshd action "$action" type) == multiport ]]
}

if present "$jail"; then
    # Verify managed configuration in place. The existing file is never rewritten.
    if [[ -f "$jail" && ! -L "$jail" ]] && grep -Fxq '# Managed by cluster-ctl SSH bootstrap' "$jail"; then
        ports=$(ssh_ports | sort -u) || ports=
        port=$ports
        if [[ "$port" =~ ^[0-9]{1,5}$ ]] && command -v fail2ban-client >/dev/null &&
            { read_live_jail nftables || read_live_jail iptables-multiport; } 2>/dev/null; then
            report already_configured
        else
            report managed_jail_unverified
        fi
    else
        report existing_configuration
    fi
    exit 0
fi

if present /etc/avari-keys/slave.env || present /usr/local/bin/avari-slave ||
   present /etc/fail2ban || present /etc/fail2ban.conf ||
   present /var/lib/fail2ban || present /run/fail2ban ||
   compgen -G "/var/log/fail2ban*" >/dev/null || package_known || command -v fail2ban-client >/dev/null; then
    report existing_configuration
    exit 0
fi
slave_state=$(systemctl show avari-slave.service -p LoadState --value 2>/dev/null || :)
if [[ "$slave_state" != not-found ]]; then
    report existing_configuration
    exit 0
fi
service_state=$(systemctl show "$unit" -p LoadState --value 2>/dev/null || :)
if [[ "$service_state" != not-found ]]; then
    report existing_configuration
    exit 0
fi
if [[ -n $(systemctl show "$unit" -p DropInPaths --value) ]] ||
   present /etc/systemd/system/fail2ban.service.d || present /run/systemd/system/fail2ban.service.d; then
    report existing_configuration
    exit 0
fi

ports=$(ssh_ports | sort -u) || ports=
port=$ports
if [[ ! "$port" =~ ^[1-9][0-9]{0,4}$ ]] || (( port > 65535 )); then
    report ssh_port_unverified
    exit 0
fi

if command -v nft >/dev/null && nft list tables >/dev/null 2>&1; then
    banaction='nftables[type=multiport]'
    action=nftables
elif command -v iptables >/dev/null && iptables -w 2 -S INPUT >/dev/null 2>&1; then
    banaction=iptables-multiport
    action=iptables-multiport
else
    report firewall_backend_unavailable
    exit 0
fi

# Download before changing the unit or jail. Offline nodes keep their original
# state and can report the missing package source to the operator.
apt_options=(-o DPkg::Lock::Timeout=15 -o Acquire::Retries=0 -o Acquire::http::Timeout=10 -o Acquire::https::Timeout=10)
package_options=(install -y --no-install-recommends --no-upgrade)
packages=(fail2ban python3-systemd)
if ! apt-get "${apt_options[@]}" "${package_options[@]}" --download-only "${packages[@]}" >/dev/null 2>&1; then
    if ! apt-get "${apt_options[@]}" -o APT::Update::Error-Mode=any update >/dev/null 2>&1 ||
        ! apt-get "${apt_options[@]}" "${package_options[@]}" --download-only "${packages[@]}" >/dev/null 2>&1; then
        report package_unavailable
        exit 0
    fi
fi
if package_known || present /etc/fail2ban || present /run/fail2ban; then
    report existing_configuration
    exit 0
fi

temporary=
apt_transaction=
masked=0
stage=mask
rollback() {
    local status=$? cleanup=0
    trap - EXIT
    if (( status != 0 )); then
        trap '' HUP INT TERM
        if [[ -n "$apt_transaction" && -f "$apt_transaction/installing" ]] && package_known; then
            systemctl stop "$unit" >/dev/null 2>&1 || cleanup=1
            systemctl disable "$unit" >/dev/null 2>&1 || cleanup=1
        fi
        if [[ -n "$temporary" ]]; then
            if [[ "$jail" -ef "$temporary" ]]; then
                rm -- "$jail" || cleanup=1
            fi
            rm -- "$temporary" || cleanup=1
            temporary=
        fi
        if [[ -n "$apt_transaction" && -f "$apt_transaction/installing" ]] && package_known; then
            dpkg --purge fail2ban >/dev/null 2>&1 || cleanup=1
            for directory in /etc/fail2ban/jail.d /etc/fail2ban /var/lib/fail2ban /run/fail2ban; do
                if [[ -d "$directory" ]]; then
                    rmdir -- "$directory" || cleanup=1
                fi
            done
        fi
        if (( masked )); then
            systemctl --runtime unmask "$unit" >/dev/null 2>&1 || cleanup=1
        fi
        if (( cleanup )); then
            report "rollback_failed_$stage"
        else
            report "rolled_back_$stage"
        fi
    fi
    if [[ -n "$temporary" ]]; then
        rm -f -- "$temporary"
    fi
    if [[ -n "$apt_transaction" ]]; then
        rm -f -- "$apt_transaction/installing"
        rmdir -- "$apt_transaction"
    fi
    exit "$status"
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM

# Mask only a previously absent unit so an apt maintainer script cannot start
# the vendor jail before the SSH-only configuration is ready.
masked=1
systemctl --runtime mask "$unit" >/dev/null 2>&1
stage=package
apt_transaction=$(mktemp -d /run/avari-fail2ban-apt.XXXXXX)
export AVARI_FAIL2BAN_APT_WITNESS="$apt_transaction/installing"
# Apt holds its frontend lock when it invokes this hook. If another package
# manager installed fail2ban first, this transaction must not purge that package.
apt-get "${apt_options[@]}"     -o 'DPkg::Pre-Invoke::=if [ ! -e "$AVARI_FAIL2BAN_APT_WITNESS" ]; then ! dpkg-query -W fail2ban >/dev/null 2>&1 && : >"$AVARI_FAIL2BAN_APT_WITNESS"; fi'     "${package_options[@]}" "${packages[@]}" >/dev/null 2>&1
[[ -f "$AVARI_FAIL2BAN_APT_WITNESS" ]]

stage=configuration
temporary=$(mktemp /etc/fail2ban/jail.d/.avari-sshd.XXXXXX)
printf '# Managed by cluster-ctl SSH bootstrap\n[sshd]\nenabled = true\nbackend = systemd\nport = %s\nprotocol = tcp\nbanaction = %s\n' "$port" "$banaction" >"$temporary"
chmod 0644 "$temporary"
# Make the completed file visible atomically and fail if the path already exists.
ln -T -- "$temporary" "$jail"
fail2ban-client -t >/dev/null 2>&1
jails=$(fail2ban-client -d 2>/dev/null | grep -F "['add', ")
[[ "$jails" == "['add', 'sshd', 'systemd']" ]]

stage=start
systemctl --runtime unmask "$unit" >/dev/null 2>&1
masked=0
systemctl start "$unit" >/dev/null 2>&1
for (( attempt=0; attempt<20; attempt++ )); do
    if read_live_jail "$action" 2>/dev/null; then
        break
    fi
    sleep 1
done
(( attempt < 20 ))
stage=enable
systemctl enable "$unit" >/dev/null 2>&1
report installed
