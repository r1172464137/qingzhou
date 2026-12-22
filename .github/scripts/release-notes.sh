#!/usr/bin/env bash
# Prints the GitHub Release notes for a version: its section of
# doc/changelog.md (or, when it has none, the commits since the previous
# release), the images and the install commands.
#
# Usage: release-notes.sh VERSION REPO IMAGE_PREFIX [SHA]
#   REPO          owner/name, e.g. r1172464137/qingzhou
#   IMAGE_PREFIX  registry/owner, e.g. ghcr.io/r1172464137
#   SHA           the commit being released (default HEAD)
set -euo pipefail

VERSION="$1"
REPO="$2"
IMAGE_PREFIX="$3"
SHA="${4:-HEAD}"
CHANGELOG="${CHANGELOG:-doc/changelog.md}"

# The version's section: from "## VERSION" up to the next "## " heading,
# without the heading and the date line under it.
changes=""
if [ -f "$CHANGELOG" ]; then
  changes=$(awk -v v="$VERSION" '
    /^## / { if (found) exit; if ($2 == v) { found = 1; next } }
    found && !started && /^[0-9]{4}-[0-9]{2}-[0-9]{2}$/ { next }
    found && /[^[:space:]]/ { started = 1 }
    found && started { print }
  ' "$CHANGELOG")
  # Changelog links are relative to the docs; point them at the site.
  changes=$(printf '%s\n' "$changes" | sed -E \
    -e "s#\]\(\./guide/([^)#]+)\.md#](https://${REPO%%/*}.github.io/${REPO#*/}/guide/\1#g" \
    -e "s#\]\(\./([^)#]+)\.md#](https://${REPO%%/*}.github.io/${REPO#*/}/\1#g")
fi

prev=$(git describe --tags --abbrev=0 --exclude "$VERSION" --exclude '*-*' "$SHA" 2>/dev/null || true)

if [ -z "$(printf '%s' "$changes" | tr -d '[:space:]')" ]; then
  range="$SHA"
  [ -n "$prev" ] && range="$prev..$SHA"
  changes=$(git log --no-merges -n 50 --format='- %s' "$range")
  [ -n "$changes" ] || changes="- 没有新的提交"
fi

echo "## 更新内容"
echo
printf '%s\n' "$changes"
echo
if [ -n "$prev" ]; then
  echo "完整改动：[\`$prev...$VERSION\`](https://github.com/$REPO/compare/$prev...$VERSION) · [更新日志](https://${REPO%%/*}.github.io/${REPO#*/}/changelog)"
  echo
fi

cat <<EOF
## 安装青舟 $VERSION

### 一体版

同一个端口提供管理面板、API 和状态页。首次启动后访问 \`http://服务器IP:6365\`，初始账号和密码均为 \`admin_user\`，登录后立即修改。

\`\`\`bash
docker run -d --name qingzhou --restart unless-stopped -p 6365:6365 -v qingzhou-data:/app/data $IMAGE_PREFIX/qingzhou-allinone:$VERSION
\`\`\`

也可以下载 [Linux AMD64](https://github.com/$REPO/releases/download/$VERSION/qingzhou-allinone-$VERSION-linux-amd64.tar.gz) 或 [Linux ARM64](https://github.com/$REPO/releases/download/$VERSION/qingzhou-allinone-$VERSION-linux-arm64.tar.gz)，解压后运行 \`./qingzhou\`。请在固定目录启动，升级时保留 \`data/\`。

### 独立部署

- [前端静态包](https://github.com/$REPO/releases/download/$VERSION/qingzhou-frontend-$VERSION.zip) · 后端二进制 [AMD64](https://github.com/$REPO/releases/download/$VERSION/qingzhou-backend-$VERSION-linux-amd64.tar.gz) / [ARM64](https://github.com/$REPO/releases/download/$VERSION/qingzhou-backend-$VERSION-linux-arm64.tar.gz)
- 如需同时运行，解压前端至 \`web/\`，运行 \`QINGZHOU_WEB_DIR=./web ./paneld\`。单独运行 \`./paneld\` 仅提供后台接口和状态页。
- 以上压缩包均可用 \`SHA256SUMS\` 校验。

### 双容器安装与升级

使用原有安装脚本部署的面板可以继续在设置中升级正式版。首次安装运行以下命令。

\`\`\`bash
curl -fL https://github.com/$REPO/releases/download/$VERSION/panel_install.sh -o panel_install.sh && bash panel_install.sh
\`\`\`

添加节点时，在「服务器管理」复制对应服务器的安装命令。直接下载节点程序请按处理器架构选择 \`qingzhou-agent-amd64\` 或 \`qingzhou-agent-arm64\`，并使用同名的 \`.sha256\` 文件校验。

[快速上手](https://${REPO%%/*}.github.io/${REPO#*/}/guide/getting-started) · [升级说明](https://${REPO%%/*}.github.io/${REPO#*/}/guide/upgrade)
EOF
