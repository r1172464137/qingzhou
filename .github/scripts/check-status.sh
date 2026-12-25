#!/usr/bin/env bash
# Only used with a fresh local CI instance started with QINGZHOU_PLAIN_API=1.
set -euo pipefail
url=${1:?Panel URL required}
test "$(curl -sS -o /dev/null -w '%{http_code}' "$url/status/")" = 404
token=$(curl -fsS --json '{"username":"admin_user","password":"admin_user"}' \
  "$url/api/v1/user/login" | jq -er '.data.token')
set_status() {
  curl -fsS -H "Authorization: $token" --json "{\"status_page_enabled\":\"$1\"}" \
    "$url/api/v1/config/update" | jq -e '.code == 0' >/dev/null
}
set_status true
page=$(curl -fsS "$url/status/")
asset=$(grep -oE '/status/assets/[^"]+\.js' <<<"$page" | head -1)
test -n "$asset"
curl -fsS -o /dev/null "$url$asset"
set_status false
test "$(curl -sS -o /dev/null -w '%{http_code}' "$url$asset")" = 404
echo "Built-in status page and visibility switch passed"
