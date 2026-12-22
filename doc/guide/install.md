# 安装面板

想用一个端口管理面板、API 和状态页，选一体版。需要在设置中一键升级，选双容器安装。服务器端另见[安装 agent](./agent.md)。

## 一体版

Linux AMD64 和 ARM64 都可以用下面的命令启动。容器会根据主机架构选择镜像。

```bash
docker run -d --name qingzhou --restart unless-stopped -p 6365:6365 \
  -v qingzhou-data:/app/data ghcr.io/r1172464137/qingzhou-allinone:latest
```

不用 Docker 时，从 [Releases](https://github.com/r1172464137/qingzhou/releases/latest) 下载对应架构的 `qingzhou-allinone-版本-linux-架构.tar.gz`，解压到固定目录，进入该目录执行 `./qingzhou`。数据默认保存在当前目录的 `data/`，日志在 `logs/`。可以设置 `SERVER_ADDR` 修改监听地址和端口。

打开 `http://服务器IP:6365`，用户名和密码均为 `admin_user`，首次登录后立即修改。公开状态页的地址为 `/status/`，在设置中启用。

## 单独下载前端和后端

在同一个 Release 中选择 `qingzhou-frontend-版本.zip` 和 `qingzhou-backend-版本-linux-架构.tar.gz`。校验时，将下载的文件与 `SHA256SUMS` 放在同一个目录，执行 `sha256sum --ignore-missing -c SHA256SUMS`。

后端程序 `./paneld` 默认只提供 API 和状态页。想由它托管独立的静态包时，解压前端到单独的 `web/` 目录，确认 `web/index.html` 存在后运行下列命令。

```bash
QINGZHOU_WEB_DIR=./web ./paneld
```

管理面板同样使用 `6365` 端口。替换静态包后重启程序。自行托管静态文件时，需要将同域的 `/api/`、`/flow/`、`/status/`、`/system-info` 和 `/error` 转发到后端，保留 WebSocket 升级请求。

## 双容器安装

- Linux（推荐 Debian 10+ / Ubuntu 20.04+）
- 已安装 Docker 和 Docker Compose（没装可以用 `curl -fsSL https://get.docker.com | bash`）

### 一键安装

使用以下命令即可快速安装面板：

```bash
curl -L https://github.com/r1172464137/qingzhou/releases/latest/download/panel_install.sh -o panel_install.sh && chmod +x panel_install.sh && ./panel_install.sh
```

**安装过程中会提示输入以下信息：**
- **前端端口**: 默认为 `6366`
- **后端端口**: 默认为 `6365`

端口已被占用时，脚本会建议下一个空闲端口。默认部署到 `/opt/qingzhou-panel`，可通过 `PANEL_DEPLOY_DIR=/path ./panel_install.sh` 指定其他目录。

脚本会自动检测系统是否支持 IPv6，并自动配置 Docker 的 IPv6 支持。

### 访问面板

安装完成后，访问：
`http://<服务器IP>:<前端端口>` (默认: `http://<服务器IP>:6366`)

**默认管理员账号：**
- 用户名: `admin_user`
- 密码: `admin_user`

::: warning
首次登录后请立即在“我的 / 个人资料”里修改默认密码。
:::

### 维护菜单

再次运行 `./panel_install.sh` 脚本可以看到管理菜单：
1. 安装面板
2. 更新面板
3. 卸载面板
4. 迁移到 PostgreSQL（见 [PostgreSQL](./postgresql.md)）
5. 退出

## 下一步

1. **设置 → 基本** 里填写“面板后端地址”（`ip:port` 或 `域名:port`），服务器用它连接面板，可以套 CDN / HTTPS
2. [安装 agent](./agent.md)

## 反向代理（可选）

如果需要通过域名访问面板并自动获取 HTTPS 证书，可以使用 Caddy 作为反向代理。

### 安装 Caddy

```bash
# Debian / Ubuntu
sudo apt install -y debian-keyring debian-archive-keyring apt-transport-https curl
curl -1sLf 'https://dl.cloudflare.com/content/v1/e2qwFJ2fRP2b2q/stable/gpg.key' | sudo gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
curl -1sLf 'https://dl.cloudflare.com/content/v1/e2qwFJ2fRP2b2q/stable/debian.deb.txt' | sudo tee /etc/apt/sources.list.d/caddy-stable.list
sudo apt update
sudo apt install caddy
```

其他系统请参考 [Caddy 官方安装文档](https://caddyserver.com/docs/install)。

### 配置 Caddyfile

编辑 Caddy 配置文件：

```bash
sudo nano /etc/caddy/Caddyfile
```

#### 面板域名配置

将 `panel.example.com` 替换为你自己的域名：

```txt
panel.example.com {
    reverse_proxy localhost:6366
}
```

Caddy 会自动为域名申请和续期 HTTPS 证书，无需额外配置。

### 重启 Caddy

```bash
sudo systemctl restart caddy
```

### 注意事项

- 确保域名已正确解析到服务器 IP。
- 确保服务器防火墙放行了 **80** 和 **443** 端口（Caddy 自动申请证书需要）。
- 使用 Caddy 反向代理后，可以在 `.env` 中将前端端口改为仅监听本地，避免直接暴露：
  ```
  FRONTEND_PORT=127.0.0.1:6366
  ```

升级见 [升级](./upgrade.md)。

