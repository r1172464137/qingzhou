---
title: 青舟使用指南
description: 安装或升级青舟面板，接入自己的服务器或导入节点，领取个人订阅。
aside: false
outline: false
---

<script setup>
import SetupGuide from "../.vitepress/components/SetupGuide.vue";
</script>

<SetupGuide>

<span id="反向代理-可选"></span>

::: details 通过域名和 HTTPS 访问面板

可以用 Caddy 自动获取 HTTPS 证书。将下例端口换成你的管理端口。单容器、单文件默认为 `6365`，双容器默认为 `6366`。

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
    reverse_proxy localhost:6365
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
- 换用 nginx 等其他反向代理时，请[传递客户端地址](./faq.md#sign-in-limit)，面板用它区分登录来源。代理不在面板这台机器上时，还要登记代理的地址。
- 双容器使用 Caddy 反向代理后，可以在 `.env` 中将前端端口改为仅监听本地，避免直接暴露：
  ```
  FRONTEND_PORT=127.0.0.1:6366
  ```

:::

</SetupGuide>
