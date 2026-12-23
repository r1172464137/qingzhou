#!/usr/bin/env bash
# Use public pull tokens only, even when the workflow has logged in for pushes.
set -euo pipefail
owner=${1:?Image owner required}
version=${2:?Version required}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
accept='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json'
for name in qingzhou qingzhou-allinone; do
  repo="$owner/$name"
  echo "检查 ghcr.io/$repo 的匿名下载"
  token=$(curl -fsS "https://ghcr.io/token?service=ghcr.io&scope=repository:$repo:pull" | jq -er '.token')
  for tag in "${@:2}"; do
    curl -fsS -H "Authorization: Bearer $token" -H "Accept: $accept" \
      "https://ghcr.io/v2/$repo/manifests/$tag" -o "$tmp/$name-$tag.json"
    cmp "$tmp/qingzhou-$version.json" "$tmp/$name-$tag.json"
  done
done
jq -e '[.manifests[].platform | select(.os == "linux") | .architecture] | sort == ["amd64", "arm64"]' \
  "$tmp/qingzhou-$version.json"
sha256sum "$tmp"/*.json
