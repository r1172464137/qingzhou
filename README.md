<div align="center">

<img src="doc/public/logo.png" width="88" alt="青舟" />

# 青舟 · Qingzhou

小团队的节点与订阅管理面板

管理员统一管理服务器、节点和分流策略，每位成员使用独立的订阅链接。支持 Xray、sing-box 和 Snell。

[在线演示](https://r1172464137.github.io/qingzhou/demo/) · [使用文档](https://r1172464137.github.io/qingzhou/) · [快速上手](https://r1172464137.github.io/qingzhou/guide/getting-started) · [下载](https://github.com/r1172464137/qingzhou/releases)

</div>

## 功能

- **多内核节点**：Xray、sing-box、Snell v4 / v5 按服务器安装；VLESS Reality、Hysteria2（端口跳跃）、TUIC、AnyTLS、NaïveProxy、ShadowTLS 等模板一键创建
- **证书**：自签、服务器上的证书文件，或由 sing-box 自动申请（ACME，HTTP / Cloudflare / 阿里云 DNS 验证）
- **对接中转**：端口转发、隧道转发，或“前置 → IX → 落地”多跳线路；入站白名单、真实客户端 IP
- **导入节点**：粘贴分享链接、Clash / sing-box / Surge 配置或订阅地址，别处搭好的节点也能对接中转
- **订阅**：参考 Sub-Store，节点组统一挑选节点、过滤、改名，多个订阅自由组合、加国旗、按地区分组，可分享给他人（独立凭据、到期自动断开）；按客户端自动返回 Clash / Mihomo、sing-box、Surge 或通用 base64
- **流量转发**：TCP / UDP 端口转发与隧道转发，realm、nftables 引擎，按规则统计上下行流量
- **[多用户与个人订阅](doc/guide/subscription-users.md)**　管理员共管服务器和节点，按成员分配订阅。成员可以查看自己的用量、导入客户端和重置链接。
- **成员路由**　管理员为成员指定默认出口和分流规则。共用同一入口时，Xray 和 sing-box 通过独立凭据匹配各自的策略。
- **状态页**：不用登录的公开页面，显示服务器在线情况、近 30 天可用率、负载与流量，不显示 IP、用户和协议
- **面板内升级**：检查更新、一键升级

## 一体版

一个 Go 程序提供管理面板、API 和状态页。Linux AMD64 和 ARM64 均可直接运行。

```bash
docker run -d --name qingzhou --restart unless-stopped -p 6365:6365 \
  -v qingzhou-data:/app/data ghcr.io/r1172464137/qingzhou-allinone:latest
```

打开 `http://服务器IP:6365`。首次登录的用户名和密码均为 `admin_user`，登录后立即修改。升级时保留 `qingzhou-data` 数据卷。

也可从 [Releases](https://github.com/r1172464137/qingzhou/releases/latest) 下载一体版 `qingzhou-allinone` 压缩包，解压后执行 `./qingzhou`。需要分开部署时，下载 `qingzhou-frontend` 静态包和 `qingzhou-backend` 后端包，按[安装说明](doc/guide/install.md)运行。

## 双容器安装

安装脚本和面板内升级均使用[青舟正式版](https://github.com/r1172464137/qingzhou/releases/latest)，包含多用户、成员策略和个人订阅。

```bash
curl -fL https://github.com/r1172464137/qingzhou/releases/latest/download/panel_install.sh -o panel_install.sh && bash panel_install.sh
```

选 `1. 安装面板`，完成后访问 `http://服务器IP:6366`，默认账号 `admin_user` / `admin_user`，登录后请立即修改密码。

在 **服务器管理** 新建服务器，复制安装命令到目标服务器执行，即可接入 Agent。

更多说明见 [使用文档](https://r1172464137.github.io/qingzhou/)：[安装面板](https://r1172464137.github.io/qingzhou/guide/install) · [安装 agent](https://r1172464137.github.io/qingzhou/guide/agent) · [内核与协议](https://r1172464137.github.io/qingzhou/guide/kernels) · [新建入站](https://r1172464137.github.io/qingzhou/guide/nodes) · [对接中转](https://r1172464137.github.io/qingzhou/guide/relay) · [延迟与回程](https://r1172464137.github.io/qingzhou/guide/latency) · [订阅](https://r1172464137.github.io/qingzhou/guide/subscription) · [升级](https://r1172464137.github.io/qingzhou/guide/upgrade) · [常见问题](https://r1172464137.github.io/qingzhou/guide/faq)

## 本地开发

构建一体版可在 `go-backend` 下运行 `make allinone`，生成 `./qingzhou`。分开调试时按下面的步骤启动。

从仓库根目录打开两个终端。以下命令使用 Bash、Go 1.25 或更高版本、Node.js 和 pnpm。后端首次启动会在 `~/.local/share/qingzhou-dev` 中创建 SQLite 数据库和登录密钥。

```bash
cd go-backend
data_dir="$HOME/.local/share/qingzhou-dev"
mkdir -p "$data_dir/logs"
SERVER_ADDR=127.0.0.1:6365 DB_PATH="$data_dir/qingzhou.db" LOG_DIR="$data_dir/logs" go run ./cmd/paneld
```

在另一个终端启动前端。

```bash
cd vite-frontend
pnpm install --frozen-lockfile
VITE_API_BASE=http://127.0.0.1:6365 pnpm run dev --host 127.0.0.1
```

访问 [本地面板](http://127.0.0.1:3000)。新数据库的初始账号和密码都是 `admin_user`。首次登录后修改账号和密码，在 **用户管理** 新建账号，在 **策略管理** 分配出口。详见[配置步骤与协议限制](doc/guide/subscription-users.md)。

## 许可

以 GPLv3 发布，见 [LICENSE](LICENSE)；所含第三方代码的来源与许可见 [NOTICE](NOTICE)。

## 免责声明

本项目仅供个人学习与研究使用，仅限合法、合规用途。使用者须确保其使用行为符合所在国家或地区的法律法规，并自行承担使用本项目带来的一切风险。作者不对因使用本项目导致的任何后果承担责任，亦不提供任何形式的担保。禁止将本项目用于网络攻击、数据窃取、非法访问等任何违法或未经授权的行为。
