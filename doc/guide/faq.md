# 常见问题

想先看看面板长什么样，可以打开 [在线演示](https://r1172464137.github.io/qingzhou/demo/)。这里没找到答案的话，可以在 GitHub [提交 issue](https://github.com/r1172464137/qingzhou/issues/new/choose)。

## 面板

### 登录时提示验证码校验失败？

启用 Cloudflare Turnstile 后，每次密码登录都要提交这次验证的 `captchaId`。令牌只能用一次，验证过期请刷新登录页。

### 登录时提示密码错误次数过多？ {#sign-in-limit}

同一个账号在同一个地址输错 10 次后，这个地址暂停登录该账号，最多 10 分钟。从其他地址登录不受影响，GitHub 和通行证密钥登录也不受影响。同一个地址用各种账号一共输错 50 次后，同样要等。

面板日志会记下被拒绝的登录，以 `sign-in refused` 开头，后面是账号和来源地址。

面板放在反向代理后面时，代理需要传递客户端地址。Caddy 默认会传递，nginx 需要加上：

```nginx
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
```

缺了这一行，nginx 会原样转交访问者自己写的同名请求头，任何人都能冒充别的地址，绕开次数限制。

面板只采信同一台机器上的代理和双容器自带的前端，局域网里其他设备自己写的地址不算数。Cloudflare Tunnel 与面板在同一台服务器上时不用另外设置。下面几种情况要把代理的地址告诉面板，否则经过它的人都算作同一个地址，日志里的来源也总是这个代理：

- 代理在另一台机器上：填那台机器的地址。
- 面板直接在服务器上运行，代理在容器里：填代理容器所在的网段。
- 面板在容器里，代理用服务器的局域网地址而不是 `localhost` 访问面板：填服务器自己的局域网地址。

```ini
QINGZHOU_TRUSTED_PROXIES=192.168.1.2,172.17.0.0/16
```

多个用英文逗号分隔。双容器写进部署目录的 `.env` 后运行 `docker compose up -d backend`，单容器重建时用 `-e` 传入，直接运行的程序设置环境变量后重启。只填代理的地址：填了整个办公网段，里面的人又能冒充别的地址。

### 退出登录后，其他设备会一起退出吗？

不会。退出登录只结束这台设备上的这一次登录，面板不再接受它的令牌。要让一个账号在所有设备上退出，请修改密码。没有点退出的登录最长保留 7 天。

### 订阅链接变短了，原来的还能用吗？

能。新链接采用 `/s/令牌`，原来的 `/api/v1/open_api/sub/令牌` 仍可刷新。换发后两种格式的旧链接一起失效。链接本身可用于读取订阅，请勿公开。青舟会在自己的访问日志中隐藏令牌，另行配置的反向代理和日志服务也需要单独设置。

### 旧用量查询返回 405 怎么办？ {#usage-query}

将 `/api/v1/open_api/sub_store` 改用 HTTPS POST，设置 `Content-Type: application/json`，在正文提交 `{"user":"账号","pwd":"密码","tunnel":"-1"}`。用量仍在响应头 `subscription-userinfo` 中。禁用管理员密码登录后，管理员密码不能用于该查询。

成员查到的是名下全部订阅的合计：

- `upload`、`download`：各条订阅的本期用量相加。
- `total`：各条上限之和。只要有一条不限流量就是 `0`，表示不限。
- `expire`：最早的到期时间（秒）。都不过期时为 `0`。

只看一条订阅时，请求它的订阅链接，响应头 `Subscription-Userinfo` 就是这一条的用量。管理员账号查到的是转发规则的计量，不含订阅。

旧工具暂时只能发 GET 时，可在面板进程设置 `QINGZHOU_LEGACY_USAGE_GET=1` 并重启。旧方式的密码会进入网址，迁移后请移除此设置。

### 安装脚本提示 "Docker command not found"？
请确保您的系统已安装 Docker 和 Docker Compose。
- Ubuntu/Debian 安装 Docker: `curl -fsSL https://get.docker.com | bash`

### 面板无法访问 (Connection Refused)？
1. 检查管理端口。单容器和 Linux 单文件默认 `6365`，双容器默认 `6366`。确认防火墙已放行实际端口。
2. Docker 部署时运行 `docker ps`，核对容器和端口映射。
3. 单容器默认用 `docker logs qingzhou` 看日志，双容器分别用 `docker logs qingzhou-panel-backend` 和 `docker logs qingzhou-panel-frontend`。单文件请查看启动终端或服务日志。

### 用 IP 访问时复制失败

浏览器只在 HTTPS 页面里完全开放复制功能。面板会自动改用兼容方式复制，仍失败时会提示；建议通过 HTTPS 域名访问面板，或长按文字手动复制。

### 面板自升级提示“部署docker-compose.yml不可用”

双容器安装可在原部署目录执行[脚本升级](./upgrade.md#脚本升级)。单容器和 Linux 单文件请按[原部署方式更新](./install.md#upgrade)。

### IPv6 无法使用？
面板安装脚本会自动尝试配置 Docker 的 IPv6。如果失败，请手动检查 `/etc/docker/daemon.json` 配置，确保 `ipv6: true` 且分配了正确的 `fixed-cidr-v6` 子网。

### 直接调用面板接口返回 404？ {#plain-api}

面板页面只通过一个加密地址 `/gw` 和后端通信。`/api/v1/` 下只给面板页面用的接口默认不对外开放，直接访问会得到 `404 page not found`。订阅链接、Agent、面板共享和状态页的公开接口不受影响。

脚本或 AI Skill 需要直接调用接口时，打开 `QINGZHOU_PLAIN_API`。

- 双容器：在部署目录的 `.env` 里加一行 `QINGZHOU_PLAIN_API=1`，再运行 `docker compose up -d --force-recreate backend`。
- 单容器：重建容器时加 `-e QINGZHOU_PLAIN_API=1`。
- 单独运行程序：设置同名环境变量后重启。

面板页面仍然走加密地址。不再需要时去掉这一项并重启后端。加密只是不让旁人直接看到接口，不能代替 HTTPS。每条加密请求只执行一次，被人录下后再发一遍会被拒绝。

## Agent

### 服务器显示离线？
1. 检查服务器与面板服务器之间的网络连通性。
2. 确认在服务器端安装时输入的 **面板地址** 和 **密钥** 是否正确。
3. 检查服务器端服务状态：`systemctl status qingzhou-agent`（Alpine 用 `rc-service qingzhou-agent status`）。
4. 查看服务器端日志：`journalctl -u qingzhou-agent -f`。

[nftables 模式的服务器](./agent.md#nftables-模式的服务器) 没有 Agent，离线表示面板不能通过 SSH 管理它。点开服务器可以看到原因，改好后用 **测试连接** 确认。

### 删除服务器时提示还有隧道在使用？

隧道少了入口或出口就不能转发。先到 **节点管理 → 中转 → 隧道** 把这台服务器换成别的，或删除这条隧道，再删除服务器。

### 部署或升级服务器提示 “API rate limit exceeded”？

面板要向 GitHub 查询最新版本号。不登录的查询每个 IP 每小时只有 60 次，VPS 的 IP 常常和别人共用，可能早就被用完。面板会把查询结果缓存 10 分钟，查询失败时用上次的结果，正式版还会改用不受这个限制的方式查询，所以一般不会再遇到。

测试版或面板刚启动时仍可能出现，等一小时再试，或者给面板配一个 GitHub token：在 GitHub 的 Settings → Developer settings → Personal access tokens 新建一个 fine-grained token（只需公开仓库只读，不用勾任何权限），写进部署目录的 `.env`：

```bash
GITHUB_TOKEN=github_pat_xxx
```

然后 `docker compose up -d` 重建后端，限额变为每小时 5000 次。旧版 `docker-compose.yml` 需要在 `backend.environment` 里加上 `GITHUB_TOKEN: ${GITHUB_TOKEN:-}`。

### 只有 TCP 能通，UDP 不通？
请检查服务器防火墙和安全组（AWS/阿里云/腾讯云等）是否同时放行了对应端口的 **TCP 和 UDP** 协议。

## 内核与入站

### 内核状态显示“异常”

在“内核”标签里点击该内核 → “日志”查看原因，常见的有端口被占用、证书路径不存在、IPv6 被禁用（见 [新建入站 - 监听地址](./nodes.md#监听地址)）。节点页的列表上方也会写出是哪台服务器、哪个节点、什么原因。

### 节点显示“没有启动”

服务器用不了这个节点的设置，点开节点能看到原因。最常见的是端口被服务器上的其他程序占用，或监听地址不属于这台服务器。换一个端口或地址，或先停用这个节点。

同一个内核上的其他节点：

- 内核还在运行时（例如服务器离线时改了节点，重新连上后新配置用不了），它们按原来的配置继续工作，不受影响；但最近的修改都没有生效，要等这个节点处理好
- 内核停下来以后（例如服务器重启后，端口先被别的程序占了），它们会一起停，显示“内核异常”；处理好这个节点就一起恢复。Snell 内核每个节点单独运行，不会互相影响

### 保存节点时提示“服务器不接受这个设置”

服务器会先检查新配置，不能用就继续运行原来的，面板也不保存这次修改，成员的连接不受影响。服务器离线时的修改会先保存，等它重新连上才检查：用不了时修改保留，节点显示 [“没有启动”](#节点显示-没有启动)。按提示的原因处理后再保存。最常见的是端口已被服务器上的其他程序（例如 Nginx）占用：换一个端口，或先停掉那个程序。

### Snell 用哪个版本、哪个内核

有两种：Snell 内核（官方 snell-server：5.x 支持 v4 / v5，含 v5 的 QUIC 代理模式；6.0.0 测试版只支持 v6）和 sing-box 1.14 起内置的 Snell（支持 v4 / v5 / v6、分流和链式出站，不支持 QUIC 模式）。对比和选择见 [Snell 用哪个内核](./kernels.md#snell-用哪个内核)。

用 Snell 内核时，入站的 Snell 版本要和服务器安装的版本对得上：v5 入站需要 Snell 5.x，v6 入站需要 Snell 6.0.0（测试版，只接受 v6 客户端）。

### sing-box 提示需要 1.14 及以上

自动申请证书（ACME）和内置 Snell 是 sing-box 1.14 才有的功能。在 **服务器管理 → 内核** 点该 sing-box → 更换版本，选最新版即可。已经有这类入站时，也不能把 sing-box 换回 1.14 以前的版本。

### ACME 一直申请不到证书

确认域名已解析到服务器；HTTP 验证时 80 端口不能被其他程序占用，并且要能从公网访问；也可以改用 DNS 验证。

### 新建的 Reality 节点所有客户端都连不上

保存 Reality 节点时，面板会经这个节点试连一次伪装网站，不行会提醒；之后每 3 分钟的检测也会试。节点显示“连不上 · 伪装网站不可用”时，可能是伪装域名写错、服务器打不开这个网站，或网站不支持 TLS 1.3，请换一个网站。

有一种情况检查不出来：`www.microsoft.com` 的证书链过长，能打开，但借用它握手会失败。请换成 `addons.mozilla.org` 等证书较短、支持 TLS 1.3 的网站，保存后更新订阅。

同时看一下旁边的 **目标地址**：留空时跟随伪装域名，不用填；里面若是另一个网站（例如以前只改过伪装域名，它还停在 `www.microsoft.com:443`），请清空再保存。

### Reality 用 Clash / Mihomo 连不上

Xray 26.7.11 起，Reality 未设置“最低客户端版本”时默认只接受 26.3.27 及以上的客户端，而 Mihomo（Clash Verge、Stash、FlClash 等）上报的版本是 1.8.2，会被拒绝。面板默认把最低客户端版本设为 `1.0.0`，所有客户端都能连接；如需调整，在 Reality 设置里修改“最低客户端版本”。也可以在安装内核时选择旧版本的 Xray。

服务器装的是 Xray 25.5.16 及以上时，Mihomo 订阅里的 VLESS Reality 节点会带上 `support-x25519mlkem768: true`，启用抗量子的 X25519MLKEM768 密钥交换。这个选项需要服务端支持，所以 sing-box 内核、更旧的 Xray 和导入的节点都不会加；导入的节点保留订阅源本身的设置。

## 订阅与流量

### 流量一直是 0

检查服务器是否安装了 nftables；流量每分钟左右同步一次。订阅流量还需要 Agent 和面板一起更新到最新版，Shadowsocks、Snell 等共用凭据的入站不按订阅计数，见 [凭据、到期与流量](./subscription-users.md#流量上限)。

### 某个客户端里少了几个节点

客户端不支持的协议会自动略过，例如 Surge 没有 VLESS，Clash 没有 Snell，1.14 以前的 sing-box 客户端也拿不到 Snell（升级客户端后重新更新订阅即可）。各格式不包含哪些协议见 [订阅与客户端](./subscription.md#各格式不包含的协议)。

## 延迟与回程

### 节点卡片上的延迟是从哪里测的

设置了 [延迟测试点](./latency.md) 时，是所在服务器到各测试点（各地运营商）的延迟；没设置时是面板服务器到入站的延迟，只能作为参考。导入的节点没有 Agent，只有面板发起的连通性检测。

### 回程提示“Agent 版本过旧”

回程检测需要新版 Agent。到 **服务器管理** 页点「升级 Agent」，升级后面板会马上重新检测，不用等第二天。

### 回程提示“没有 root / NET_RAW 权限”

路由追踪要发原始 ICMP 包，Agent 需要以 root 运行，或者有 `CAP_NET_RAW` 权限。用面板生成的命令安装的 Agent 默认是 root。

### 回程显示“未识别”

路由没有经过 CN2、163、9929、4837、CMI 这些骨干网（比如走的是普通 IX 或运营商没有回应），面板就认不出线路。点 **回程** 可以看每一跳的 IP。

## 数据库

### 如何切换到 PostgreSQL？
在 `.env` 文件中设置 `DB_TYPE=postgres`，并让 `DATABASE_URL` 与 `POSTGRES_*` 保持一致，然后执行 `docker compose up -d` 重启服务即可。使用安装脚本部署时，`POSTGRES_PASSWORD` 会自动随机生成并写入 `.env`。详见 [PostgreSQL](./postgresql.md)。

### 从 SQLite 迁移到 PostgreSQL 后数据丢失？
1. 确认迁移前已备份 SQLite 文件（`qingzhou.db.bak`）。
2. 确认 `pgloader` 命令执行成功，检查其输出是否有报错。
3. 确认 `.env` 中 `DATABASE_URL` 的密码与 `POSTGRES_PASSWORD` 一致。
4. 详细迁移步骤参考 [PostgreSQL](./postgresql.md)。

### PostgreSQL 容器启动失败？
1. 检查 `POSTGRES_PASSWORD` 是否已设置（不能为空）。
2. 查看容器日志：`docker logs qingzhou-panel-postgres`。
3. 首次启动后修改 `.env` 不会更改数据库中已有的密码。请将 `DATABASE_URL` 与 `POSTGRES_PASSWORD` 对齐到数据库实际使用的密码。双容器的 PostgreSQL 默认卷为 `qingzhou-postgres-data`，可用 `docker volume inspect qingzhou-postgres-data` 确认。
