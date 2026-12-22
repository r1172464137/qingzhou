# 小团队个人订阅实施计划

按 Superpowers 的 subagent-driven-development 分项实施。目标是让管理员在订阅页分配个人订阅和路由策略，成员登录后只管理本人订阅。

**架构**　复用 Go、net/http、GORM、SQLite/PostgreSQL、React 和 TypeScript。管理端用原有订阅列表，成员端用单独的受限视图。沿用原 JWT、响应信封及 Agent 下发流程。

**规格**　[小团队共用面板与个人订阅](../specs/2026-12-21-shared-subscriptions-design.md)

## 约束

沿用角色 0，新成员角色 2，旧角色 1 保持禁用。只改面板，保留旧数据与协议。所有请求使用 /api/v1 前缀和原有 Authorization 头。

## 账号和归属

- [x] 在 `go-backend/tests/contract/member_contract_test.go` 经真实路由提交以下请求。先运行 `go test ./tests/contract -run TestMember` 观察缺少接口导致的失败。

```json
{"username":"alice","password":"alice-password","roleId":2,"subscriptionIds":[1]}
```

- [x] 在 `internal/http/handler/members.go`、`handler.go` 和 `internal/store/repo/repository_members.go` 实现以下 POST 接口。管理员列表不返回密码或订阅密钥。用户名 3–20 个字符，密码 6–20 个字符。仅创建时指定角色，管理其他账号时按 ID 操作。

```ts
type Member = { id: number; username: string; roleId: 0 | 2; enabled: boolean; subscriptionIds: number[] }
// /member/list → {items: Member[], selfId: number, adminPasswordDisabled: boolean}
// /member/create ← {username, password, roleId, subscriptionIds}
// /member/update ← {id: number, enabled: boolean, password?: string, subscriptionIds: number[], original?: Pick<Member, "enabled" | "subscriptionIds">}
```

- [x] 在事务内校验目标与归属，复用 CreateUser 和现有凭据生成逻辑。变更时只更新涉及的行，事务外调用 applyKernelsForInbounds。验证拒绝抢占、停用后重新启用、密码变更和无效请求回滚。

## 登录和个人订阅

- [x] 在 `go-backend/tests/contract/user_subscription_contract_test.go` 让两名成员使用同一个节点组，验证管理接口拒绝、本人链接重置、跨账号读取和重置失败。先运行 `go test ./tests/contract -run TestUserSubscription`。
- [x] 在 `internal/http/middleware/auth.go`、`handler/handler.go`、`handler/github_login.go` 使用角色和路径白名单。恢复 f12456c 的 `handler/user_subscription.go` 及原流量处理。重置按 id、user_id 和原 token 条件更新，不回写整条订阅。

```text
POST /user/subscription/list    {} → UserSubscription[]
POST /user/subscription/reset   {id} → UserSubscription
POST /user/subscription/traffic {id,range,tzOffset} → SubTraffic
POST /user/updatePassword       原接口
```

- [x] 运行 `go test ./internal/http/... ./tests/contract`，确认历史角色与管理员行为仍受保护。

## 管理界面与个人页

- [x] 在 `vite-frontend/src/pages/subscription.tsx` 增加成员标签，`pages/subscription/members.tsx` 使用 `api/members.ts` 调用账号接口。展示归属、停用影响、共用凭据限制和下发失败。更改后重新读取列表。
- [x] 在 `src/App.tsx` 分流，恢复 `src/pages/my-subscriptions.tsx`、`src/api/index.ts` 和 `pages/subscription/traffic-stats.tsx` 的个人视图。角色 2 只能进入个人页与修改密码页。

```tsx
if (!isAdmin() && pathname !== "/my-subscriptions" && pathname !== "/change-password") {
  return <Navigate replace to="/my-subscriptions" />;
}
```

- [x] 在 vite-frontend 运行 `pnpm run build` 与修改文件的 ESLint。使用桌面和手机宽度验证创建、分配、个人订阅二维码、重置及退出。

## 服务端路由

- [x] 在 `internal/kernel/split_test.go` 验证 Xray 与 sing-box 的成员默认出口、分流优先级、无 mark 模式及其他成员继承。运行 `go test ./internal/kernel -run TestMemberRouting`。
- [x] 在 `internal/kernel/split.go` 与 `internal/http/handler/kernel.go` 根据订阅身份生成成员专用规则，复用原有的匹配、出站和计数逻辑。
- [x] 在 `internal/store/model/model.go`、`internal/store/repo/repository.go`、`repository_route_policy.go` 和 `repository_inbound_backup.go` 持久化并备份路由。通过 `internal/http/handler/route_policy.go` 的三个 POST 接口校验成员与出口，重新下发受影响的内核。测试保存、修改、取消、删除和路由生成。
- [x] 在 `src/pages/subscription/routing-policies.tsx` 复用 SplitRulesEditor 和 TargetPicker，验证成员选择和出口选择。

```ts
type RoutePolicy = {id: number; name: string; outboundId: number; splitRules: SplitRule[]; memberIds: number[]}
// /route-policy/list → RoutePolicy[]
// /route-policy/save ← RoutePolicy
// /route-policy/delete ← {id}
```

## 集成验收

- [x] 运行后端 `go test ./...`、`go vet ./...`，用临时数据库和本地 Xray 验证旧、新凭据及另一账号的连接。更新 `README.md` 和 `doc/guide/subscription-users.md`，记录使用方法及验证范围。

### 验收记录

- Ubuntu 上 `go test ./... -count=1` 与 `go vet ./...` 均通过。Windows 上成员、订阅、备份和路由的定向测试通过。原版部分测试依赖 Linux 权限、命令和文件行为，Windows 全量测试未通过。
- 前端通过 TypeScript 检查、生产构建及本次修改文件的 ESLint 检查。
- 本地 Chromium 连接临时 SQLite 面板，验证管理员创建成员、分配订阅、选择出口、设置域名阻断、保存策略，以及成员查看流量、生成二维码、重置链接、修改账号、重新登录及退出。覆盖桌面与 390 像素宽的视口。
- WebSocket 测试 Agent 收到按订阅身份匹配的内核配置，取消分配后恢复入站路由。本机分别运行 Xray 和 sing-box，用两份 VLESS 凭据从同一入口走不同出口。加载重置后的配置后，甲的旧凭据失效，新凭据和乙的原凭据可用。
- 验证使用本地服务，没有部署远端服务器，也未实测 PostgreSQL。
