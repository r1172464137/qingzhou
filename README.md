<img src="doc/public/qingzhou.svg" width="100%" alt="青舟 · Qingzhou — 小团队的节点与订阅管理面板" />

管理员统一维护节点、分配策略。成员登录后领取自己的订阅。

**[安装面板](https://r1172464137.github.io/qingzhou/guide/install)**　·　[在线演示](https://r1172464137.github.io/qingzhou/demo/)　·　[使用文档](https://r1172464137.github.io/qingzhou/)　·　[下载正式版](https://github.com/r1172464137/qingzhou/releases/latest)　·　[升级指南](https://r1172464137.github.io/qingzhou/guide/upgrade)

## 从第一条订阅开始

**已有成员账号？** 打开管理员给你的面板地址，登录「我的订阅」[领取订阅](https://r1172464137.github.io/qingzhou/guide/install#member)，无需安装面板。

<details open>
<summary><b>安装青舟面板</b>　准备一台 Linux 主机</summary>

[Docker 单容器](https://r1172464137.github.io/qingzhou/guide/install#docker)和 [Linux 单文件](https://r1172464137.github.io/qingzhou/guide/install#linux)都包含管理界面、API 和状态页，支持 AMD64 和 ARM64。

```bash
docker run -d --name qingzhou --restart unless-stopped -p 6365:6365 \
  -v qingzhou-data:/app/data ghcr.io/r1172464137/qingzhou:latest
```

打开 `http://服务器IP:6365`。初始用户名和密码均为 `admin_user`。按提示修改两者，再用新账号登录。

单容器和单文件在主机上手动更新。希望在面板内一键升级，选[双容器安装](https://r1172464137.github.io/qingzhou/guide/install#compose)，默认访问端口为 `6366`。

</details>

<details>
<summary><b>准备节点</b>　导入已有节点，或接入自己的服务器</summary>

- **已有节点**　在「节点管理 → 更多 → 导入节点」粘贴分享链接或订阅地址。导入节点沿用原有凭据，无需安装 Agent。
- **自己搭建**　先在「系统设置 → 基本」填写面板后端地址。在「服务器管理」新建服务器，把专属安装命令复制到目标主机运行。等服务器上线后安装内核，再去「节点管理」新建入站。

[接入步骤](https://r1172464137.github.io/qingzhou/guide/install#connect) · [Xray、sing-box 和 Snell](https://r1172464137.github.io/qingzhou/guide/kernels) · [配置中转](https://r1172464137.github.io/qingzhou/guide/relay) · [延迟与回程](https://r1172464137.github.io/qingzhou/guide/latency)

</details>

<details>
<summary><b>把订阅分给成员</b>　同一组节点，每人一条独立链接</summary>

在「订阅管理 → 节点组」选好节点。到「用户管理」新建账号，点用户名，选择「添加订阅」。管理员自用时直接选本人。

在「策略管理」给成员分配出口和分流规则。只有能识别成员的托管入口支持按人分流和独立计量。客户端规则随订阅下发，在「订阅管理」中配置。

[用户管理](https://r1172464137.github.io/qingzhou/guide/subscription-users) · [分流策略](https://r1172464137.github.io/qingzhou/guide/policies) · [客户端导入](https://r1172464137.github.io/qingzhou/guide/subscription) · [查看统计](https://r1172464137.github.io/qingzhou/guide/statistics)

</details>

## 开发与部署

| 目录 | 用途 |
| --- | --- |
| [panel/](panel) · [web/](web) | Go 面板、管理界面和状态页 |
| [agent/](agent) | 安装在托管服务器上的 Agent |
| [deploy/](deploy) · [tests/](tests) | 安装脚本、双容器配置与测试 |
| [doc/](doc) · [design/](design) | 使用文档、规格和实施计划 |
| [skills/](skills) | 青舟 API 技能 |

<details>
<summary><b>本地构建与调试</b></summary>

使用 Go 1.25、Node.js 22 和 pnpm 10。在 `panel/` 运行 `make panel` 构建含管理界面的 `./qingzhou`，`make build` 只构建独立后端 `./paneld`。

从项目根目录打开两个终端，分开调试后端和管理界面。

```bash
cd panel
data_dir="$HOME/.local/share/qingzhou-dev"
mkdir -p "$data_dir"
SERVER_ADDR=127.0.0.1:6365 DB_PATH="$data_dir/qingzhou.db" go run ./cmd/paneld
```

```bash
cd web
pnpm install --frozen-lockfile
VITE_API_BASE=http://127.0.0.1:6365 pnpm run dev --host 127.0.0.1
```

页面和后端之间的请求是加密的，浏览器里只看得到 `/gw`。调试接口时给后端设置 `QINGZHOU_PLAIN_API=1`、给前端设置 `VITE_PLAIN_API=1`，就能看到原来的地址和内容。订阅链接要用另一个域名时，构建前端时设置 `VITE_SUB_ORIGIN`。

访问[本地面板](http://127.0.0.1:3000)。调试公开状态页时，在 `web/` 运行 `pnpm run dev:status-theme`，打开 [localhost:3001/status/](http://localhost:3001/status/)。

</details>

## 许可

青舟以 [GPLv3](LICENSE) 发布。第三方代码的来源与许可见 [NOTICE](NOTICE) 和 [LICENSE-APACHE](LICENSE-APACHE)。

## 免责声明

本项目仅供个人学习与研究使用，仅限合法、合规用途。使用者须确保其使用行为符合所在国家或地区的法律法规，并自行承担使用本项目带来的一切风险。作者不对因使用本项目导致的任何后果承担责任，亦不提供任何形式的担保。禁止将本项目用于网络攻击、数据窃取、非法访问等任何违法或未经授权的行为。
