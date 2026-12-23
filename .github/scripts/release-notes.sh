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

download="https://github.com/$REPO/releases/download/$VERSION"
guide="https://${REPO%%/*}.github.io/${REPO#*/}/guide"
cat <<EOF
## 安装青舟 $VERSION

管理界面、API 和状态页共用一个端口。已有面板请先[备份数据]($guide/backup)，按[原部署方式升级]($guide/upgrade)。

### Docker 单容器

在装有 Docker 的 Linux 主机上运行。这个命令固定安装 $VERSION，默认端口为 \`6365\`。

\`\`\`bash
docker run -d --name qingzhou --restart unless-stopped \\
  -p 6365:6365 -v qingzhou-data:/app/data \\
  $IMAGE_PREFIX/qingzhou:$VERSION
\`\`\`

### Linux 单文件

在主机上运行 \`uname -m\`。按输出下载，解压后在固定目录运行 \`./qingzhou\`，默认端口为 \`6365\`。升级时保留 \`data/\`。

| 主机架构 | 下载 |
| --- | --- |
| \`x86_64\` | [青舟 $VERSION · AMD64]($download/qingzhou-$VERSION-linux-amd64.tar.gz) |
| \`aarch64\` | [青舟 $VERSION · ARM64]($download/qingzhou-$VERSION-linux-arm64.tar.gz) |

### Docker 双容器

用 [面板脚本]($download/panel_install.sh) 部署，支持面板内升级。首次安装选「1. 安装面板」，默认管理端口为 \`6366\`。已有双容器可在原部署目录选「2. 更新面板」。

\`\`\`bash
curl -fL -o panel_install.sh $download/panel_install.sh && bash panel_install.sh
\`\`\`

**首次登录**　访问 \`http://服务器IP:管理端口\`，用户名和密码都是 \`admin_user\`。按提示更改用户名和密码，再重新登录。

[安装指南]($guide/install) · [升级说明]($guide/upgrade) · [开通第一条订阅]($guide/getting-started)

<details>
<summary>单独下载前端、后端</summary>

- [前端静态包]($download/qingzhou-frontend-$VERSION.zip)
- 后端程序 [Linux AMD64]($download/qingzhou-backend-$VERSION-linux-amd64.tar.gz) · [Linux ARM64]($download/qingzhou-backend-$VERSION-linux-arm64.tar.gz)

将同版前端解压到 \`web/\`，解压后端后运行 \`QINGZHOU_WEB_DIR=./web ./paneld\`。单独运行 \`./paneld\` 仅提供后端接口和状态页。[分开部署说明]($guide/install#split)

</details>

<details>
<summary>接入服务器或更新 Agent</summary>

在「服务器管理」复制对应服务器的安装命令。[install.sh]($download/install.sh) 仅用于安装 Agent。已有成员账号可直接登录面板[领取订阅]($guide/install#member)。

| 服务器架构 | Agent 程序 | 校验 |
| --- | --- | --- |
| AMD64 | [qingzhou-agent-amd64]($download/qingzhou-agent-amd64) | [SHA-256]($download/qingzhou-agent-amd64.sha256) |
| ARM64 | [qingzhou-agent-arm64]($download/qingzhou-agent-arm64) | [SHA-256]($download/qingzhou-agent-arm64.sha256) |

</details>

<details>
<summary>校验下载文件</summary>

把 [SHA256SUMS]($download/SHA256SUMS) 放到下载目录中，确认已下载的每个目标文件都通过校验。

\`\`\`bash
sha256sum --ignore-missing -c SHA256SUMS
\`\`\`

</details>
EOF
