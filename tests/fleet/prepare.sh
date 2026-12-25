#!/bin/bash
# prepare.sh: puts what the tests run into .work: the panel, the agent and the pages of this checkout, the
# kernels (downloaded once), a certificate authority for the stand-ins of the internet, and the image.
set -euo pipefail
cd "$(dirname "$0")"; ROOT=$PWD; REPO=$(cd ../.. && pwd); W=$ROOT/.work; mkdir -p "$W"/{bin,kernels,ca,www,env}
case $(docker info -f '{{.Architecture}}') in aarch64 | arm64) GO=arm64 XRAY=arm64-v8a SNELL=aarch64 TLS=aarch64 ;; *) GO=amd64 XRAY=64 SNELL=amd64 TLS=x86_64 ;; esac

get() { # get <address> <file>: checked against kernels.sha256
  [ -s "$2" ] || { curl -fsSL --retry 5 --retry-delay 3 -o "$2.part" "$1" && mv "$2.part" "$2"; }
  local want; want=$(awk -v f="$(basename "$1") $3" '$2" "$3==f{print $1}' "$ROOT/kernels.sha256")
  [ "$(shasum -a 256 "$2" | cut -d' ' -f1)" = "$want" ] || { echo "unexpected content: $1" >&2; rm -f "$2"; return 1; }
}
xray() {
  local d=$W/www/https:/github.com/XTLS/Xray-core/releases f=Xray-linux-$XRAY.zip
  mkdir -p "$d/download/v$1"; get "https://github.com/XTLS/Xray-core/releases/download/v$1/$f" "$d/download/v$1/$f" "$1"
  printf 'SHA2-256= %s\n' "$(shasum -a 256 "$d/download/v$1/$f" | cut -d' ' -f1)" > "$d/download/v$1/$f.dgst"
  [ -x "$W/kernels/xray/$1/xray" ] || { mkdir -p "$W/kernels/xray/$1"; unzip -qo "$d/download/v$1/$f" -d "$W/kernels/xray/$1"; }
}
kernels() {
  xray 26.7.28; xray 26.12.22
  mkdir -p "$W/www/https:/github.com/XTLS/Xray-core/releases/latest"; rm -rf "$W/www/https:/github.com/XTLS/Xray-core/releases/latest/download"
  cp -R "$W/www/https:/github.com/XTLS/Xray-core/releases/download/v26.12.22" "$W/www/https:/github.com/XTLS/Xray-core/releases/latest/download"
  local k=$W/kernels v=1.14.11 s
  mkdir -p "$k/singbox/latest" "$k/snell/extra-shadow-tls-0.2.25" "$W/get"
  get "https://github.com/SagerNet/sing-box/releases/download/v$v/sing-box-$v-linux-$GO-musl.tar.gz" "$W/get/sing-box.tar.gz" "$v"
  tar -xzf "$W/get/sing-box.tar.gz" -C "$k/singbox/latest" --strip-components 1
  for s in 5.0.1 6.0.0; do
    mkdir -p "$k/snell/$s"; get "https://dl.nssurge.com/snell/snell-server-v$s-linux-$SNELL.zip" "$W/get/snell-$s.zip" "$s"
    unzip -qo "$W/get/snell-$s.zip" -d "$k/snell/$s"
  done
  s=$k/snell/extra-shadow-tls-0.2.25/shadow-tls
  get "https://github.com/ihciah/shadow-tls/releases/download/v0.2.25/shadow-tls-$TLS-unknown-linux-musl" "$s" 0.2.25; chmod +x "$s"
}
authority() {
  [ -s "$W/ca/bundle.pem" ] && return
  docker run --rm -v "$W/ca:/ca" -w /ca qingzhou-fleet bash -c '
    openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=Qingzhou tests" -keyout ca.key -out ca.pem 2>/dev/null
    openssl req -newkey rsa:2048 -nodes -subj /CN=github.com -keyout srv.key -out srv.csr 2>/dev/null
    printf "subjectAltName=DNS:github.com,DNS:api.github.com,DNS:api.telegram.org,DNS:challenges.cloudflare.com,DNS:raw.githubusercontent.com,DNS:gist.github.com,DNS:gcode.hostcentral.cc,DNS:ghcr.io\nextendedKeyUsage=serverAuth\n" > ext
    openssl x509 -req -in srv.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 3650 -extfile ext -out srv.pem 2>/dev/null
    chmod 644 srv.key; cat /etc/ssl/certs/ca-certificates.crt ca.pem > bundle.pem'
}
panel() {
  local src=$W/panel-src; mkdir -p "$src"
  rsync -a --delete --exclude internal/panelui/dist --exclude internal/statustheme/builtin/dist "$REPO/panel/" "$src/"
  (cd "$REPO/web" && node_modules/.bin/vite build --config vite.status-theme.config.ts --outDir "$W/theme" --emptyOutDir >/dev/null)
  mkdir -p "$src/internal/statustheme/builtin/dist"; cp -R "$W/theme/." "$src/internal/statustheme/builtin/dist/"
  (cd "$src" && CGO_ENABLED=0 GOOS=linux GOARCH=$GO go build -trimpath -ldflags='-s -w' -o "$W/bin/paneld" ./cmd/paneld)
}
agent() { (cd "$REPO/agent" && CGO_ENABLED=0 GOOS=linux GOARCH=$GO go build -trimpath -ldflags='-s -w -X main.version=0.3.0-local' -o "$W/bin/qingzhou-agent" .); cp "$REPO/deploy/agent/install.sh" "$W/install.sh"; }
pages() { (cd "$REPO/web" && node_modules/.bin/vite build --outDir "$W/html" --emptyOutDir >/dev/null); node system/bundle.mjs "$W/gateway.mjs" "$REPO/web" >/dev/null; }
sshd() { (cd lines/sshd && CGO_ENABLED=0 GOOS=linux GOARCH=$GO go build -trimpath -o "$W/bin/sshd" .); }

[ -d "$REPO/web/node_modules" ] || (cd "$REPO/web" && pnpm install --frozen-lockfile)
docker build -q -t qingzhou-fleet image >/dev/null; authority
jobs=(); for part in kernels panel agent pages sshd; do $part & jobs+=($!); done
for job in "${jobs[@]}"; do wait "$job"; done; echo "ready: $W"
