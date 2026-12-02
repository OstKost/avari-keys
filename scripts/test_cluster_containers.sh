#!/usr/bin/env bash
set -euo pipefail

# Bounded Docker smoke only. This does NOT run cluster-ctl --node-add,
# Ubuntu/systemd, SSH known_hosts, protocol provisioning, or public TLS.
PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$PROJECT_ROOT"
command -v docker >/dev/null 2>&1 || { echo "Docker required" >&2; exit 1; }
docker info >/dev/null

TEST_ID="$(od -An -N4 -tu4 /dev/urandom | tr -d ' ')"
NET="avari-smoke-$TEST_ID"
MASTER="master-$TEST_ID"
SLAVE="slave-$TEST_ID"
PROXY="proxy-$TEST_ID"
OUT="$(mktemp -d "${TMPDIR:-/tmp}/avari-smoke.XXXXXX")"
ADMIN_PASS="smoke-$TEST_ID"
ADMIN_TOKEN=""
cleanup() {
  docker rm -f "$MASTER" "$SLAVE" "$PROXY" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  rm -rf "$OUT"
}
trap cleanup EXIT INT TERM

case "$(uname -m)" in arm64|aarch64) GOARCH=arm64;; *) GOARCH=amd64;; esac
echo "SMOKE SCOPE: local Linux containers; no published artifacts claimed."
echo "NOT COVERED: full Ubuntu provisioning, systemd units, SSH/known_hosts, protocol daemons, public HTTPS/TLS."
(cd apps/backend && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -o "$OUT/master" ./cmd/master)
(cd apps/backend && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -o "$OUT/slave" ./cmd/slave)
docker network create "$NET" >/dev/null
docker run -d --name "$MASTER" --network "$NET" \
  -v "$OUT/master:/usr/local/bin/master:ro" -e MASTER_PORT=8080 \
  -e ADMIN_USER=Forve -e ADMIN_PASSWORD="$ADMIN_PASS" \
  -e DB_PATH=/tmp/master.db -e JWT_SECRET="smoke-jwt-$TEST_ID" \
  alpine:3.20 /bin/sh -c 'exec /usr/local/bin/master' >/dev/null
docker run -d --name "$SLAVE" --network "$NET" \
  -v "$OUT/slave:/usr/local/bin/slave:ro" -e SLAVE_HOST=127.0.0.1 -e SLAVE_PORT=8081 \
  alpine:3.20 /bin/sh -c 'exec /usr/local/bin/slave' >/dev/null

echo "CHECK Master /health"
ready=0
for _ in $(seq 1 40); do
  if docker run --rm --network "$NET" alpine:3.20 wget -q -O- "http://$MASTER:8080/health" >/dev/null 2>&1; then ready=1; break; fi
  sleep .5
done
[[ "$ready" == 1 ]] || { docker logs "$MASTER"; exit 1; }
echo "PASS Master health (container network)"

echo "CHECK Slave loopback bind and local /health"
slave_ready=0
for _ in $(seq 1 40); do
  if docker exec "$SLAVE" wget -q -O- http://127.0.0.1:8081/health >/dev/null 2>&1; then slave_ready=1; break; fi
  sleep .5
done
[[ "$slave_ready" == 1 ]] || { docker logs "$SLAVE"; exit 1; }
if docker exec "$SLAVE" sh -c 'grep -q "0.0.0.0:1F91\|00000000:1F91" /proc/net/tcp /proc/net/tcp6'; then
  echo "FAIL Slave has wildcard TCP/8081 listener" >&2; exit 1
fi
echo "PASS Slave loopback /health; wildcard bind absent (proc net inspection)"

# Optional local Caddy reverse proxy smoke. It uses HTTP only and is not TLS.
if docker run -d --name "$PROXY" --network "container:$SLAVE" \
  caddy:2-alpine caddy reverse-proxy --from :8080 --to 127.0.0.1:8081 >/dev/null 2>&1; then
  proxy_ok=0
  for _ in $(seq 1 20); do
    if docker exec "$SLAVE" wget -q -O- http://127.0.0.1:8080/health >/dev/null 2>&1; then proxy_ok=1; break; fi
    sleep .5
  done
  if [[ "$proxy_ok" == 1 ]]; then
    echo "PASS Caddy HTTP reverse proxy /health from shared Slave network namespace (TLS not configured)"
  else
    echo "SKIP optional Caddy proxy: Caddy did not become reachable in shared Slave namespace"
  fi
else
  echo "SKIP optional Caddy proxy: image/network publishing unavailable"
fi

echo "CHECK two admin node bootstrap PUTs and stable identity"
LOGIN="$(docker run --rm --network "$NET" -e SMOKE_PASS="$ADMIN_PASS" alpine:3.20 sh -c \
  'wget -qO- --post-data="{\"username\":\"Forve\",\"password\":\"$SMOKE_PASS\"}" --header="Content-Type: application/json" "http://'$MASTER':8080/api/v1/auth/login"')"
ADMIN_TOKEN="$(printf '%s' "$LOGIN" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')"
[[ -n "$ADMIN_TOKEN" ]] || { echo "FAIL admin login" >&2; exit 1; }
BODY="{\"name\":\"smoke-$TEST_ID\",\"type\":\"direct\",\"country_code\":\"DEU\",\"api_url\":\"http://$SLAVE:8081\",\"api_key\":\"test-key-$TEST_ID\"}"
for n in 1 2; do
  code="$(docker run --rm --network "$NET" -e SMOKE_TOKEN="$ADMIN_TOKEN" -e SMOKE_BODY="$BODY" alpine:3.20 sh -c \
    'apk add --no-cache curl >/dev/null && curl -sS -o /dev/null -w "%{http_code}" -X PUT -H "Authorization: Bearer $SMOKE_TOKEN" -H "Content-Type: application/json" --data "$SMOKE_BODY" "http://'"$MASTER"':8080/api/v1/admin/nodes/bootstrap"')"
  [[ "$code" == 200 ]] || { echo "FAIL bootstrap PUT #$n HTTP $code" >&2; exit 1; }
done
NODES="$(docker run --rm --network "$NET" alpine:3.20 wget -qO- --header="Authorization: Bearer $ADMIN_TOKEN" "http://$MASTER:8080/api/v1/admin/nodes")"
COUNT="$(printf '%s' "$NODES" | grep -o "smoke-$TEST_ID" | wc -l | tr -d ' ')"
[[ "$COUNT" == 1 ]] || { echo "FAIL expected one registered node, found $COUNT" >&2; exit 1; }
ID="$(printf '%s' "$NODES" | sed -n 's/.*"id":\([0-9][0-9]*\),"name":"smoke-'"$TEST_ID"'".*/\1/p')"
echo "PASS two bootstrap PUTs; one node identity (id=${ID:-present})"
echo "LIMIT: endpoint idempotency verified; --node-add provisioning and TLS certificate hook require separate Ubuntu/systemd test."
