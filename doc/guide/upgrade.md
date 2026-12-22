# 升级

青舟从 `0.1.0` 开始独立发布。版本号按「主版本.次版本.修订号」递增。

| 改动 | 下一版示例 |
| --- | --- |
| 修复问题 | `0.1.1`、`0.1.2`、`0.1.3` |
| 小更新 | `0.2.0` |
| 大更新 | `1.0.0` |

开发阶段用 `0.1.1-alpha.1`，评审和测试阶段用 `0.1.1-beta.1`，通过后发布 `0.1.1`。每个阶段的后续构建递增末尾序号。预发布版需在 Releases 中手动选择，正式版更新通道和 `latest` 镜像只跟随正式版。

## 一体版和独立程序

在设置中检查更新，先备份数据。单文件部署时，停止原进程，再替换 `qingzhou`，从原目录启动，保留 `data/`。分开部署时同时替换 `paneld` 和同版本前端静态文件，保留原启动参数。

按[安装说明](./install.md)启动的一体版容器可用下列命令更新。自定义过端口、环境变量或数据卷时，重建容器时沿用原配置。

```bash
docker pull ghcr.io/r1172464137/qingzhou-allinone:latest
docker stop qingzhou && docker rm qingzhou
docker run -d --name qingzhou --restart unless-stopped -p 6365:6365 \
  -v qingzhou-data:/app/data ghcr.io/r1172464137/qingzhou-allinone:latest
```

## 双容器部署

原脚本安装的 `0.1.0` 可直接升级，前后端仍为两个服务。面板默认部署在 `/opt/qingzhou-panel`。更新前保留部署目录的 `.env`、`docker-compose.yml` 和数据备份。先升级面板，再升级节点。

### 面板内升级

**设置** → **系统与升级** → **面板自升级** → **检查更新** → **立即升级**。

升级会拉取新镜像并重建前后端容器，约 1 分钟后刷新页面即可。页面没有变化时，通常是浏览器或 CDN 缓存，刷新或清理缓存即可。

### 脚本升级

重新运行安装脚本，选 `2. 更新面板`。脚本会按运行中容器的标签找到部署目录（新安装默认为 `/opt/qingzhou-panel`）；找不到时，在部署目录（存放 `docker-compose.yml` 和 `.env` 的目录）里运行：

```bash
curl -L https://github.com/r1172464137/qingzhou/releases/latest/download/panel_install.sh -o panel_install.sh && chmod +x panel_install.sh && ./panel_install.sh
```

数据会保留，更新前会自动备份到部署目录的 `backups/`。

## 指定版本

在 [Releases](https://github.com/r1172464137/qingzhou/releases) 选择版本。以下命令安装 `0.1.0`。

```bash
curl -L https://github.com/r1172464137/qingzhou/releases/download/0.1.0/panel_install.sh -o panel_install.sh && chmod +x panel_install.sh && ./panel_install.sh
```

## agent 升级

**服务器管理** 页选择服务器 → **升级**，留空版本即使用最新版；点 **多选** 可以批量升级。也可以在服务器上重新运行服务器安装脚本。

面板升级后建议把 agent 也升级到同一版本：新功能（例如回程检测、订阅流量统计）需要新 agent，旧 agent 能照常转发，只是用不了这些功能。内核（Xray / sing-box / Snell）的版本在 **服务器管理 → 内核** 里单独更换，见 [内核与协议](./kernels.md)。

### 流量可靠上报

先升级面板，再升级 agent。新版 agent 将已采集、待确认的转发流量保存在工作目录的 `traffic-*.json` 中，网络失败或重启后继续重试；面板按批次去重，规则流量、共享用量和统计记录一起提交。请保留该目录及文件，容器部署需要保留 agent 数据卷。

缓冲保护已落盘的采样；进程突然退出前尚未采集或落盘的字节无法补回。

面板游标因旧备份恢复或数据库重建而丢失时，节点会保留当前待确认批次，重新建立上报流并继续发送。完整流量数据备份现在同时保存去重游标；导入旧格式完整备份会清理所恢复节点的旧游标，让节点自动重新建立上报流。部分数据导入不替换游标。已被节点确认并删除、但不在备份中的历史用量不能凭空恢复。

明确被面板拒绝的批次会拆分重试，正常条目继续入账。仍无效的单条记录或批次身份冲突会保存在同目录的 `traffic-*.json.rejected-*.json`，并打印日志；这些记录不自动重新入账，需要检查配置和账目后人工处理。留档或队列保存失败时保留原批次。普通网络错误、代理返回的错误页和无法识别的响应不会触发丢弃。
