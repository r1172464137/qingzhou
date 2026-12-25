#!/usr/bin/env bash
# Exercise the actual release archives before publishing them.
set -euo pipefail
version=${1:?Version required}
dist=$PWD/dist
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
unzip -q "$dist/qingzhou-frontend-$version.zip" -d web
test -s web/index.html
test -s web/sw.js
for arch in amd64 arm64; do
  mkdir "$arch"
  tar -xzf "$dist/qingzhou-$version-linux-$arch.tar.gz" -C "$arch"
  tar -xzf "$dist/qingzhou-backend-$version-linux-$arch.tar.gz" -C "$arch"
  for binary in paneld qingzhou; do
    "$arch/$binary" -V | grep -Fx "Qingzhou $version"
  done
done

check_panel() (
  binary=$1
  mkdir "$binary"
  cd "$binary"
  port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  addr="127.0.0.1:$port"
  url="http://$addr"
  if [[ "$binary" == paneld ]]; then export QINGZHOU_WEB_DIR="$tmp/web"; fi
  QINGZHOU_PLAIN_API=1 SERVER_ADDR="$addr" "$tmp/amd64/$binary" >panel.log 2>&1 &
  pid=$!
  trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true' EXIT
  curl --retry 10 --retry-all-errors --retry-delay 1 -fsS "$url/flow/test" | grep -Fx test || { cat panel.log; exit 1; }
  curl -fsS "$url/" | cmp - "$tmp/web/index.html"
  curl -fsS "$url/dashboard" | cmp - "$tmp/web/index.html"
  curl -fsS "$url/manifest.webmanifest" | cmp - "$tmp/web/manifest.webmanifest"
  bash "$dist/../.github/scripts/check-status.sh" "$url"
  curl -fsS "$url/api/v1/member/list" | grep -q '"code":401'
  # What the pages use: a stranger's 32 bytes are answered with the server's key.
  [[ $(head -c 32 /dev/urandom | curl -fsS --data-binary @- "$url/gw" | wc -c) -eq 32 ]]
  curl -fsS "$url/sw.js" | cmp - "$tmp/web/sw.js"
  asset=$(grep -oE '/assets/[^"]+\.js' "$tmp/web/index.html" | head -1)
  curl -fsS "$url$asset" | cmp - "$tmp/web$asset"
  curl -fsS -H 'Accept-Encoding: gzip' "$url$asset" | gzip -dc | cmp - "$tmp/web$asset"
  curl -fsS -H 'Accept-Encoding: gzip;q=0' "$url$asset" | cmp - "$tmp/web$asset"
  for path in /assets/missing.js /data/qingzhou.db /flow/unknown; do
    [[ $(curl -sS -o /dev/null -w '%{http_code}' "$url$path") == 404 ]]
  done
  echo "$binary $version passed"
)
check_panel qingzhou
check_panel paneld
