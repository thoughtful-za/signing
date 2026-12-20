#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
if [[ -z "${SIGNUP_CODE:-}" ]]; then
  echo "Set SIGNUP_CODE before starting the local API."
  exit 1
fi
export LOCAL_MODE=true
export COOKIE_SECURE=false
export STORE=memory
export PUBLIC_ORIGIN="${PUBLIC_ORIGIN:-http://localhost:5173}"
export SIGNUP_CODE_SALT="${SIGNUP_CODE_SALT:-local-dev-salt}"
export SIGNUP_CODE_HASH
SIGNUP_CODE_HASH="$(SIGNUP_CODE="$SIGNUP_CODE" SIGNUP_CODE_SALT="$SIGNUP_CODE_SALT" python3 - <<'PY'
import hashlib, os
print(hashlib.sha256((os.environ["SIGNUP_CODE_SALT"] + ":" + os.environ["SIGNUP_CODE"]).encode()).hexdigest())
PY
)"
export SESSION_SECRET="${SESSION_SECRET:-local-dev-session-secret-change-me}"
export OTP_PEPPER="${OTP_PEPPER:-local-dev-otp-pepper}"
export TOTP_KEY="${TOTP_KEY:-local-dev-totp-key-32-bytes-pad}"
export LISTEN_ADDR="${LISTEN_ADDR:-:8080}"
cd "$ROOT/backend"
exec go run ./cmd/api
