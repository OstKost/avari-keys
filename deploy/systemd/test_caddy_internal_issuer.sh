#!/usr/bin/env bash
set -euo pipefail

# Minimal Linux ARM64 Caddy internal-issuer path discovery smoke.
# The supplied Caddy executable must come from the verified official tarball.
CADDY_BIN=$1
[[ -x "$CADDY_BIN" ]] || { echo "FAIL executable Caddy binary required" >&2; exit 2; }
[[ "$(uname -s)" == Linux && "$(uname -m)" == aarch64 ]] || {
  echo "FAIL this smoke must run on Linux ARM64" >&2
  exit 2
}
command -v python3 >/dev/null || { echo "FAIL python3 is required" >&2; exit 2; }

ROOT=$(mktemp -d /tmp/avari-caddy-issuer.XXXXXX)
DATA="$ROOT/xdg-data"
HOME="$ROOT/home"
mkdir -p "$DATA" "$HOME"
export XDG_DATA_HOME="$DATA"
export HOME
PORT=18443
DOMAIN=caddy-internal-smoke.test
cat >"$ROOT/Caddyfile" <<EOF
{
	admin 127.0.0.1:2019
	storage file_system $ROOT/storage
}
$DOMAIN:$PORT {
	bind 127.0.0.1
	tls {
		issuer internal {
			lifetime 2m
		}
		renewal_window_ratio 0.9
	}
	respond "issuer-smoke"
}
EOF

"$CADDY_BIN" run --config "$ROOT/Caddyfile" --adapter caddyfile >"$ROOT/caddy.log" 2>&1 &
CADDY_PID=$!
cleanup() {
  kill "$CADDY_PID" 2>/dev/null || true
  wait "$CADDY_PID" 2>/dev/null || true
  rm -rf "$ROOT"
}
trap cleanup EXIT INT TERM

CERT="$ROOT/storage/certificates/local/$DOMAIN/$DOMAIN.crt"
issued=0
for _ in $(seq 1 50); do
  if ! kill -0 "$CADDY_PID" 2>/dev/null; then
    cat "$ROOT/caddy.log" >&2
    echo "FAIL Caddy exited before issuing a certificate" >&2
    exit 1
  fi
  if [[ -s "$CERT" ]]; then
    issued=1
    break
  fi
  sleep 0.2
done
[[ "$issued" == 1 ]] || {
  cat "$ROOT/caddy.log" >&2
  echo "FAIL internal issuance timeout; Caddy files written under separate app/storage roots:" >&2
  find "$ROOT" -type f -print >&2
  exit 1
}

[[ -n "$CERT" && -r "$CERT" ]] || { echo "FAIL Caddy certificate path not found" >&2; exit 1; }
KEY=$(printf '%s' "$CERT" | sed 's/\.crt$/.key/')
[[ -r "$KEY" ]] || { echo "FAIL matching Caddy key path not found" >&2; exit 1; }
SERIAL=$(openssl x509 -in "$CERT" -noout -serial | cut -d= -f2)
printf 'CADDY_CERT_PATH=%s\nCADDY_KEY_PATH=%s\nCADDY_PUBLIC_SERIAL=%s\n' "$CERT" "$KEY" "$SERIAL"
