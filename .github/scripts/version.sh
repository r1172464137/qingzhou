#!/usr/bin/env bash
# Run from the project root. Use --set when entering a new development or release stage.
set -euo pipefail
version=${1:?Usage: bash .github/scripts/version.sh VERSION [--set]}
number='(0|[1-9][0-9]*)'
if [[ ! "$version" =~ ^$number\.$number\.$number(-(alpha|beta)\.[1-9][0-9]*)?$ ]]; then
  echo '版本号应使用 0.1.1-alpha.1、0.1.1-beta.1 或 0.1.1' >&2
  exit 1
fi
if [[ ${2:-} == --set ]]; then
  sed -i -E "s/^const Version = .*$/const Version = \"$version\"/" go-backend/internal/config/config.go
  sed -i -E "s/^([[:space:]]+version = ).*$/\1\"$version\"/" go-gost/version.go
  sed -i -E "s/^  \"version\": .*$/  \"version\": \"$version\",/" vite-frontend/package.json
fi
grep -Fx "const Version = \"$version\"" go-backend/internal/config/config.go
grep -F "version = \"$version\"" go-gost/version.go
grep -Fx "  \"version\": \"$version\"," vite-frontend/package.json
