# 订阅与客户端

**订阅管理** 集中管理订阅链接、[节点组](./subscription-sources.md)和[客户端模板](./subscription-templates.md)。同一节点组可以给多人使用，每个人有独立的订阅编号、链接、凭据、配额和到期时间。

在 **用户管理** 选中账号，可以为这个人开通、续期或停用订阅。服务器上的出口和分流规则由[策略管理](./policies.md)统一分配。转交与撤销见[用户管理](./subscription-users.md)。

升级前的订阅链接继续有效，未分配的订阅不会自动交给管理员。旧版本的来源、筛选、命名和脚本会搬到同名节点组，订阅输出的节点不变。

## 管理订阅

订阅列表可按名称、成员和备注搜索，也可以按归属或状态筛选。重名时请核对编号和归属。需要同款订阅时点 **更多 → 复制配置**，新订阅从零开始计量。

编辑订阅时，四个页签都能保存。

- **基本**　名称、到期、流量上限、每月重置和备注。
- **节点**　选一个或多个[节点组](./subscription-sources.md)，按需要调整输出顺序。
- **客户端配置**　设置[客户端规则、按地区分组和链式代理](./subscription-rules.md)，也可以为不同客户端选择模板。只影响客户端收到的配置。
- **预览**　查看最终的节点和链式角色。

## 导入到客户端

点订阅打开详情，按客户端选择：**点客户端直接唤起 App 导入**，右侧按钮复制该格式的链接。也可以复制上面的通用链接，客户端按 UA 自动拿到对应格式。

| 客户端 | 格式 | 一键导入 | 链式代理 | 分流规则 |
|--------|------|----------|----------|----------|
| mihomo（Clash Verge Rev、Mihomo Party、FlClash 等） | Clash / Mihomo 配置 | `clash://` | ✓ | ✓（需 mihomo 内核） |
| sing-box（SFA / SFI / SFM） | sing-box 配置 | `sing-box://` | ✓ | ✓（需 1.12 及以上） |
| Shadowrocket | Clash 节点列表 | `shadowrocket://` | ✓（每个中转各生成一个“落地（经 中转）”节点） | ✓（下发完整配置） |
| Loon | Loon 节点 | `loon://` | ✗ | ✓（下发完整配置，复制链接导入） |
| Quantumult X | QX 节点 | `quantumult-x://` | ✗ | ✓（下发完整配置，复制链接导入） |
| Surge | Surge 配置 | `surge://` | ✓ | ✓ |
| Stash | Clash 配置 | `stash://` | ✓ | ✓（规则集用 YAML 格式） |
| 通用 | Base64 分享链接（v2rayN、NekoBox 等） | 仅复制 | ✗ | ✗ |

- 客户端不支持的协议会自动略过（完整列表见下表），例如 Loon 没有 TUIC，Quantumult X 没有 Hysteria2 / TUIC，Surge 没有 VLESS；VLESS Encryption 只在 Clash / Mihomo 和通用订阅里，WireGuard 只在 Clash / Mihomo、sing-box 和通用订阅里
- Loon 和 Quantumult X 的节点格式没有前置代理参数，订阅里的落地节点是直连
- 指定格式的链接：在订阅链接后加 `?format=clash`（或 `singbox`、`shadowrocket`、`loon`、`qx`、`surge`、`stash`、`base64`）

### 各格式不包含的协议

| 订阅格式 | 不包含 |
|----------|--------|
| Clash / Mihomo | XHTTP、Snell、NaïveProxy |
| sing-box | XHTTP、VLESS Encryption；Snell 只给 1.14 及以上的客户端 |
| Shadowrocket | XHTTP、Snell、NaïveProxy、WireGuard、VLESS Encryption |
| Loon | TUIC、gRPC、XHTTP、Snell、NaïveProxy、WireGuard、VLESS Encryption |
| Quantumult X | Hysteria2、TUIC、gRPC、XHTTP、ShadowTLS、Snell、NaïveProxy、WireGuard、VLESS Encryption |
| 通用 base64 | Snell、HTTP 代理 |
| Surge | VLESS、Reality、gRPC、XHTTP、NaïveProxy、WireGuard |

gRPC 的 multi 模式和 authority 只有通用 base64 订阅能带，其他格式没有对应的选项。

Snell 只在 Surge 和 sing-box 1.14+ 的订阅里，原因见 [Snell 用哪个内核 - 客户端和出站](./kernels.md#客户端和出站)。

## 其他

- 点订阅可以导入到客户端、复制各种格式的链接、编辑、重置链接或删除
- 所有订阅都包含在 [备份](./backup.md) 的“节点、订阅与策略”里
