#!/usr/bin/env bash
# ==============================================================================
# deploy_slave_nodes.sh — Build and deploy avari-slave to cluster nodes
# ==============================================================================
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BACKEND_DIR="${ROOT_DIR}/apps/backend"
SSH_USER="${SSH_USER:-root}"
SSH_PORT="${SSH_PORT:-22}"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=10)
SMOKE_SCRIPT="${ROOT_DIR}/scripts/deploy_smoke.py"
HOSTS=()
NODE_IDS=()
if [[ $# -gt 0 || -n "${SLAVE_HOSTS:-}" ]]; then
    read -r -a HOSTS <<< "${1:-$SLAVE_HOSTS}"
    for index in "${!HOSTS[@]}"; do
        NODE_IDS+=("$((index + 1))")
    done
else
    MATRIX=$(TARGET_NODE_ID= python3 "$SMOKE_SCRIPT" matrix)
    for node in $(python3 -c 'import json, sys; print(*json.load(sys.stdin))' <<< "$MATRIX"); do
        HOSTS+=("$(NODE_ID="$node" python3 "$SMOKE_SCRIPT" target)")
        NODE_IDS+=("$node")
    done
fi
[[ ${#HOSTS[@]} -gt 0 ]]
for index in "${!HOSTS[@]}"; do
    if ! ssh "${SSH_OPTS[@]}" -p "$SSH_PORT" "$SSH_USER@${HOSTS[index]}" true >/dev/null 2>&1; then
        echo "stage=ssh-preflight node=${NODE_IDS[index]} result=connection_or_host_key_failed" >&2
        exit 1
    fi
done

# 1. Build Linux amd64 static binary
TMP_BIN=$(mktemp)
trap 'rm -f -- "$TMP_BIN"' EXIT
echo "[1/3] Building linux/amd64 static binary..."
(
    cd "${BACKEND_DIR}"
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o "${TMP_BIN}" ./cmd/slave
)
ls -lh "${TMP_BIN}"

# 2. Deploy to each target host
for index in "${!HOSTS[@]}"; do
    HOST="${HOSTS[index]}"
    NODE_ID="${NODE_IDS[index]}"
    echo "Deploying Slave node ${NODE_ID}"

    scp "${SSH_OPTS[@]}" -P "$SSH_PORT" "$TMP_BIN" "$SSH_USER@$HOST:/usr/local/bin/avari-slave.new"
    ssh "${SSH_OPTS[@]}" -p "$SSH_PORT" "$SSH_USER@$HOST" 'bash -se' << 'REMOTE_EOF'
chmod +x /usr/local/bin/avari-slave.new
mv /usr/local/bin/avari-slave.new /usr/local/bin/avari-slave
mkdir -p /usr/local/libexec
ln -sf /usr/local/bin/avari-slave /usr/local/libexec/avari-egress
systemctl restart avari-slave
systemctl is-active --quiet avari-slave
REMOTE_EOF
    ssh "${SSH_OPTS[@]}" -p "$SSH_PORT" "$SSH_USER@$HOST" "python3 - listeners $NODE_ID" < "$SMOKE_SCRIPT"
done

echo "Deployment finished!"
echo "=========================================================="
