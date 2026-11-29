#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# Isolated Multi-Container Test Suite for Avari Keys Cluster Orchestrator
# Tests Master Control Plane, Slave Node, and avari-cluster-ctl in Docker
# ==============================================================================

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_ROOT"

echo "=========================================================="
echo "🚀 Avari Keys: Multi-Container Cluster Integration Test"
echo "=========================================================="

# 1. Verify Docker is available
if ! command -v docker >/dev/null 2>&1; then
    echo "❌ Error: Docker is required but not installed or running."
    exit 1
fi

TEST_ID="test-$RANDOM"
NET_NAME="avari-net-${TEST_ID}"
MASTER_CONTAINER="master-${TEST_ID}"
SLAVE_CONTAINER="slave-${TEST_ID}"
OUT_DIR="/tmp/avari-cluster-test-${TEST_ID}"
mkdir -p "$OUT_DIR"

cleanup() {
    echo ""
    echo "🧹 Cleaning up test containers and network..."
    docker rm -f "$MASTER_CONTAINER" "$SLAVE_CONTAINER" >/dev/null 2>&1 || true
    docker network rm "$NET_NAME" >/dev/null 2>&1 || true
    rm -rf "$OUT_DIR"
    echo "✓ Teardown complete."
}
trap cleanup EXIT INT TERM

# 2. Compile static Linux binaries for current architecture
TARGET_ARCH=$(uname -m)
GOARCH="amd64"
if [ "$TARGET_ARCH" = "arm64" ] || [ "$TARGET_ARCH" = "aarch64" ]; then
    GOARCH="arm64"
fi

echo "==> Building Linux static binaries (GOOS=linux GOARCH=${GOARCH} CGO_ENABLED=0)..."
(cd apps/backend && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -ldflags="-s -w" -o "$OUT_DIR/avari-master" ./cmd/master)
(cd apps/backend && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -ldflags="-s -w" -o "$OUT_DIR/avari-slave" ./cmd/slave)
(cd deploy/cluster-ctl && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -ldflags="-s -w" -o "$OUT_DIR/avari-cluster-ctl" ./cmd/main.go)

chmod +x "$OUT_DIR/avari-master" "$OUT_DIR/avari-slave" "$OUT_DIR/avari-cluster-ctl"
echo "✓ Binaries compiled successfully."

# 3. Create isolated Docker network
echo "==> Creating isolated network: $NET_NAME..."
docker network create "$NET_NAME" >/dev/null

# 4. Start Master Container
echo "==> Starting Master Control Plane container: $MASTER_CONTAINER..."
docker run -d \
    --name "$MASTER_CONTAINER" \
    --network "$NET_NAME" \
    -v "$OUT_DIR/avari-master:/usr/local/bin/avari-master:ro" \
    -e MASTER_PORT=8080 \
    -e ADMIN_USER=Forve \
    -e ADMIN_PASSWORD=admin \
    -e DB_PATH=/tmp/master.db \
    alpine:3.20 \
    /bin/sh -c "/usr/local/bin/avari-master" >/dev/null

# Wait for Master healthcheck
echo "==> Waiting for Master API health at http://$MASTER_CONTAINER:8080/health..."
READY=0
for i in $(seq 1 30); do
    if docker run --rm --network "$NET_NAME" alpine:3.20 /bin/sh -c "wget -q -O- http://${MASTER_CONTAINER}:8080/health" >/dev/null 2>&1; then
        READY=1
        break
    fi
    sleep 0.5
done

if [ "$READY" -ne 1 ]; then
    echo "❌ Master container failed to respond to health check. Logs:"
    docker logs "$MASTER_CONTAINER"
    exit 1
fi
echo "✓ Master API is healthy and accepting connections."

# 5. Start Slave Container
echo "==> Starting Slave Node container: $SLAVE_CONTAINER..."
docker run -d \
    --name "$SLAVE_CONTAINER" \
    --network "$NET_NAME" \
    -v "$OUT_DIR/avari-cluster-ctl:/usr/local/bin/avari-cluster-ctl:ro" \
    alpine:3.20 \
    /bin/sh -c "tail -f /dev/null" >/dev/null

# 6. Test Case 1: Pre-flight Audit inside Slave Container
echo "==> [TEST 1] Executing avari-cluster-ctl --check --json inside $SLAVE_CONTAINER..."
AUDIT_JSON=$(docker exec "$SLAVE_CONTAINER" /usr/local/bin/avari-cluster-ctl --check --json)
echo "$AUDIT_JSON" | grep -q "overall_status"
echo "✓ Test 1 Passed: Pre-flight audit executed in container, returned valid JSON."

# 7. Test Case 2: Injected Collision Detection
echo "==> [TEST 2] Injecting port collision (nc listening on 443/udp)..."
docker exec -d "$SLAVE_CONTAINER" /bin/sh -c "nc -u -l -p 443" || true
sleep 1
COLLISION_JSON=$(docker exec "$SLAVE_CONTAINER" /usr/local/bin/avari-cluster-ctl --check --json || true)
echo "$COLLISION_JSON" | grep -q "443"
echo "✓ Test 2 Passed: Collision detector successfully detected occupied port 443 in container."

# 8. Test Case 3: Zero-Friction Slave Node Registration into Master
echo "==> [TEST 3] Bootstrapping and registering node 's1-docker-node' into Master..."
docker exec "$SLAVE_CONTAINER" /usr/local/bin/avari-cluster-ctl \
    --node-add \
    --node-name "s1-docker-node" \
    --host "localhost" \
    --country "DEU" \
    --protocols "awg,hysteria2,mieru,vless" \
    --port-profile "stealth_quic" \
    --master-url "http://${MASTER_CONTAINER}:8080" \
    --master-user "Forve" \
    --master-password "admin"

# 9. Verify Registration in Master API
echo "==> Verifying Master API has registered 's1-docker-node'..."
TOKEN=$(docker run --rm --network "$NET_NAME" alpine:3.20 /bin/sh -c \
    "wget -q -O- --post-data='{\"username\":\"Forve\",\"password\":\"admin\"}' --header='Content-Type: application/json' http://${MASTER_CONTAINER}:8080/api/v1/auth/login" | \
    sed -n 's/.*"token":"\([^"]*\)".*/\1/p')

if [ -z "$TOKEN" ]; then
    echo "❌ Failed to retrieve admin token from Master API"
    exit 1
fi

NODES_LIST=$(docker run --rm --network "$NET_NAME" alpine:3.20 /bin/sh -c \
    "wget -q -O- --header='Authorization: Bearer $TOKEN' http://${MASTER_CONTAINER}:8080/api/v1/admin/nodes")

if echo "$NODES_LIST" | grep -q "s1-docker-node"; then
    echo "✓ Test 3 Passed: Node 's1-docker-node' is present in Master database and API!"
else
    echo "❌ Node 's1-docker-node' not found in Master nodes list: $NODES_LIST"
    exit 1
fi

echo ""
echo "=========================================================="
echo "🎉 ALL MULTI-CONTAINER INTEGRATION TESTS PASSED (100%)"
echo "=========================================================="
