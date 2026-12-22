#!/usr/bin/env bash
# Build the web zip and both Linux variants from the same layers used by the images.
set -euo pipefail
version=${1:?Usage: bash .github/scripts/package-panel.sh VERSION}
bash .github/scripts/version.sh "$version"
repo=${GITHUB_REPOSITORY:-r1172464137/qingzhou}
out=$PWD/dist
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$out"
docker buildx build --platform linux/amd64,linux/arm64 \
  --target packages --build-arg GITHUB_REPO="$repo" \
  --output "type=local,dest=$tmp" -f go-backend/Dockerfile .
test -s "$tmp/linux_amd64/web/index.html"
cmp "$tmp/linux_amd64/web/index.html" "$tmp/linux_arm64/web/index.html"
(cd "$tmp/linux_amd64/web" && zip -q -r "$tmp/qingzhou-frontend-$version.zip" .)
zip -q "$tmp/qingzhou-frontend-$version.zip" LICENSE LICENSE-APACHE NOTICE
mv "$tmp/qingzhou-frontend-$version.zip" "$out/"
for arch in amd64 arm64; do
  for type in backend allinone; do
    binary=paneld
    if [[ "$type" == allinone ]]; then binary=qingzhou; fi
    tar -czf "$out/qingzhou-$type-$version-linux-$arch.tar.gz" LICENSE LICENSE-APACHE NOTICE \
      -C "$tmp/linux_$arch" "$binary"
  done
done
