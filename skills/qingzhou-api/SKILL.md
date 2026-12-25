---
name: qingzhou-api
description: Operate a Qingzhou (青舟) panel via REST API. Covers servers, tunnels, forwarding rules, members, subscriptions, node groups, routing policies, traffic statistics, sharing servers between panels, and backups. Use when user wants to manage Qingzhou panel programmatically or via natural language.
metadata:
  author: Qingzhou
  version: "0.1.0"
  requires_env:
    - QINGZHOU_BASE_URL
    - QINGZHOU_USERNAME
    - QINGZHOU_PASSWORD
---

# Qingzhou API Operations

Configure the panel URL and credentials with `QINGZHOU_BASE_URL`, `QINGZHOU_USERNAME` and `QINGZHOU_PASSWORD`.

Operate Qingzhou panel through REST API. The endpoints below use POST and return JSON in a `{code, msg, data, ts}` envelope.

## Terms

The API kept its old names. What the user says and what it is called here:

| User says | Meaning | API |
|-----------|---------|-----|
| 服务器 | A machine with the agent | `node/*` |
| 节点 / 入站 / 入口 / 出口 | A proxy that clients or policies use | `inbound/*` |
| 隧道, 转发规则 | A path between servers, a port forwarded over it | `tunnel/*`, `forward/*` |
| 节点组 | The nodes that subscriptions list | `subscription/group/*` |
| 订阅 | One link with its own credentials, limit and expiry | `subscription/*` |
| 成员 / 用户 / 账号 | Someone who signs in | `member/*` |
| 策略 | Where the traffic of its members goes | `route-policy/*` |

## Supported AI Tools

| Tool | Installation | Notes |
|------|--------------|-------|
| **OpenCode** | `node skills/qingzhou-api/install.cjs link` | Auto-loads from `~/.agents/skills/` |
| **OpenClaw** | Same as OpenCode | Compatible skill format |
| **Claude Code** | Copy SKILL.md to CLAUDE.md or `~/.claude/CLAUDE.md` | Uses context file instead of skills |

## Prerequisites

The panel must accept direct API calls: its backend needs `QINGZHOU_PLAIN_API=1` (in `.env` for the two-service deployment, followed by `docker compose up -d --force-recreate backend`; `-e QINGZHOU_PLAIN_API=1` for the single container). Without it every endpoint below answers `404 page not found`; tell the user to turn it on instead of retrying.

Set environment variables before starting:

```bash
export QINGZHOU_BASE_URL="https://your-panel.example.com"
export QINGZHOU_USERNAME="admin"
export QINGZHOU_PASSWORD="your-password"
```

**Security tip:** Add to `~/.qingzhou/.env` and source on demand:
```bash
mkdir -p ~/.qingzhou && cat > ~/.qingzhou/.env << 'EOF'
export QINGZHOU_BASE_URL="https://panel.example.com"
export QINGZHOU_USERNAME="admin"
export QINGZHOU_PASSWORD="your-password"
EOF
chmod 600 ~/.qingzhou/.env
source ~/.qingzhou/.env
```

## Authentication Flow

### Session Token Cache

- Token is cached **only for the current conversation**
- New conversation = fresh login required
- Token is NOT written to disk (security)

### Auto-Login Pattern

```
Before ANY API call:
1. Check if TOKEN is cached in current session
   ├─ Yes → Use cached token, proceed
   └─ No → 
       1. Read QINGZHOU_USERNAME and QINGZHOU_PASSWORD from environment
       2. POST /api/v1/user/login with credentials
       3. Cache response.data.token in session memory
       4. Proceed with original request
```

### Login Request

```bash
curl -X POST "${QINGZHOU_BASE_URL}/api/v1/user/login" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"${QINGZHOU_USERNAME}\",\"password\":\"${QINGZHOU_PASSWORD}\"}"
```

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "data": {
    "token": "eyJhbGciOiJIbWFj...",
    "name": "admin",
    "role_id": 0,
    "requirePasswordChange": false
  },
  "ts": 1706659200000
}
```

## Authentication Rules

| Header | Value | Critical |
|--------|-------|----------|
| `Authorization` | `<jwt_token>` | ⚠️ NO "Bearer" prefix! |
| `Content-Type` | `application/json` | All requests use JSON |

## Quick Start Workflow

```
User request → Check env vars → Auto-login if needed → Call API → Return result
```

## Intent → API Mapping

| User Intent | API Endpoint | Reference |
|-------------|--------------|-----------|
| "登录" | `/api/v1/user/login` | [auth](references/auth.md) |
| "查看服务器" / "服务器状态" | `/api/v1/node/list` | [nodes](references/nodes.md) |
| "添加服务器" | `/api/v1/node/create` | [nodes](references/nodes.md) |
| "安装命令" / "部署服务器" | `/api/v1/node/install` | [nodes](references/nodes.md) |
| "升级服务器" | `/api/v1/node/upgrade` | [nodes](references/nodes.md) |
| "查看节点" / "有哪些入口" | `/api/v1/inbound/list` | [subscriptions](references/subscriptions.md) |
| "创建隧道" / "新建隧道" | `/api/v1/tunnel/create` | [tunnels](references/tunnels.md) |
| "创建转发" / "新建转发" / "添加转发" | `/api/v1/forward/create` | [forwards](references/forwards.md) |
| "暂停转发" | `/api/v1/forward/pause` | [forwards](references/forwards.md) |
| "恢复转发" | `/api/v1/forward/resume` | [forwards](references/forwards.md) |
| "删除转发" | `/api/v1/forward/delete` | [forwards](references/forwards.md) |
| "转发列表" / "规则流量" | `/api/v1/forward/list` | [forwards](references/forwards.md) |
| "诊断转发" / "测试连通性" | `/api/v1/forward/diagnose` | [forwards](references/forwards.md) |
| "有哪些成员" / "用户列表" | `/api/v1/member/list` | [members](references/members.md) |
| "新建账号" / "添加成员" | `/api/v1/member/create` | [members](references/members.md) |
| "改用户名" / "重置密码" / "停用账号" | `/api/v1/member/update` | [members](references/members.md) |
| "删除账号" | `/api/v1/member/delete` | [members](references/members.md) |
| "开通订阅" / "新建订阅" | `/api/v1/subscription/save` | [subscriptions](references/subscriptions.md) |
| "续期" / "改流量上限" / "分配订阅" / "停用订阅" | `/api/v1/subscription/assign` | [subscriptions](references/subscriptions.md) |
| "节点组" | `/api/v1/subscription/group/list` | [subscriptions](references/subscriptions.md) |
| "谁用了多少流量" / "流量统计" | `/api/v1/subscription/traffic/summary` | [subscriptions](references/subscriptions.md#traffic-statistics) |
| "换策略" / "分配策略" | `/api/v1/route-policy/assign` | [policies](references/policies.md) |
| "新建策略" / "改出口" / "分流规则" | `/api/v1/route-policy/save` | [policies](references/policies.md) |
| "共享服务器" / "面板共享" | `/api/v1/federation/share/create` | [federation](references/federation.md) |
| "导出备份" | `/api/v1/backup/export` | [backup](references/backup.md) |
| "恢复备份" | `/api/v1/backup/import` | [backup](references/backup.md) |

## HTTP Request Template

### Bash/curl (with auto-login)

```bash
#!/bin/bash
BASE_URL="${QINGZHOU_BASE_URL}"
USERNAME="${QINGZHOU_USERNAME}"
PASSWORD="${QINGZHOU_PASSWORD}"

# Login and get token
TOKEN=$(curl -s -X POST "${BASE_URL}/api/v1/user/login" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"${USERNAME}\",\"password\":\"${PASSWORD}\"}" | jq -r '.data.token')

if [ "$TOKEN" == "null" ] || [ -z "$TOKEN" ]; then
  echo "Login failed"
  exit 1
fi

# Use token for API calls - NOTE: NO "Bearer" prefix!
curl -s -X POST "${BASE_URL}/api/v1/node/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' | jq '.'
```

### Python (requests)

```python
import os
import requests

BASE_URL = os.environ.get("QINGZHOU_BASE_URL")
USERNAME = os.environ.get("QINGZHOU_USERNAME")
PASSWORD = os.environ.get("QINGZHOU_PASSWORD")

# Login
resp = requests.post(f"{BASE_URL}/api/v1/user/login", 
    headers={"Content-Type": "application/json"},
    json={"username": USERNAME, "password": PASSWORD})
result = resp.json()
if result["code"] != 0:
    raise Exception(f"Login failed: {result['msg']}")

TOKEN = result["data"]["token"]

# Authenticated request - NO "Bearer" prefix!
headers = {
    "Content-Type": "application/json",
    "Authorization": TOKEN
}
resp = requests.post(f"{BASE_URL}/api/v1/node/list", headers=headers, json={})
print(resp.json())
```

### Node.js (fetch)

```javascript
const BASE_URL = process.env.QINGZHOU_BASE_URL;
const USERNAME = process.env.QINGZHOU_USERNAME;
const PASSWORD = process.env.QINGZHOU_PASSWORD;

// Login
const loginRes = await fetch(`${BASE_URL}/api/v1/user/login`, {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ username: USERNAME, password: PASSWORD })
});
const loginData = await loginRes.json();
if (loginData.code !== 0) throw new Error(loginData.msg);
const TOKEN = loginData.data.token;

// Authenticated request - NO "Bearer" prefix!
const res = await fetch(`${BASE_URL}/api/v1/node/list`, {
  method: 'POST',
  headers: { 
    'Content-Type': 'application/json',
    'Authorization': TOKEN
  },
  body: JSON.stringify({})
});
console.log(await res.json());
```

## Response Handling

**Success:**
```json
{"code": 0, "msg": "操作成功", "data": {...}, "ts": 1706659200000}
```

**Error:**
```json
{"code": -1, "msg": "账号或密码错误", "ts": 1706659200000}
```

**Pattern:**
```
1. HTTP 404 with "404 page not found" → the address is wrong, or QINGZHOU_PLAIN_API is off
2. Parse JSON response
3. If code === 0 → return data. A msg other than 操作成功 means: saved, but some servers
   do not have it yet. Show it to the user
4. If code === 401 → token expired or account changed, re-login and retry once
5. If code === 403 → permission denied, need admin
6. If code === 409 → somebody else changed it meanwhile, read it again before retrying
7. Else → show msg to user as error message
```

## Permission Model

Qingzhou supports multiple administrators and members. Use an administrator account (`role_id` 0) for management operations. Members can manage only their own subscriptions.

## Module Reference

| Module | Endpoints | Reference |
|--------|-----------|-----------|
| Auth | login, logout, own password | [auth.md](references/auth.md) |
| Members | list, create, rename, switch off, delete | [members.md](references/members.md) |
| Subscriptions | nodes, node groups, subscriptions, traffic statistics | [subscriptions.md](references/subscriptions.md) |
| Policies | save, assign, try out, delete | [policies.md](references/policies.md) |
| Nodes (servers) | CRUD, install, upgrade, status | [nodes.md](references/nodes.md) |
| Tunnels | CRUD, diagnose, redeploy | [tunnels.md](references/tunnels.md) |
| Forwards | CRUD, pause/resume, diagnose | [forwards.md](references/forwards.md) |
| Federation | Share servers, import shared ones | [federation.md](references/federation.md) |
| Backup | Export/import | [backup.md](references/backup.md) |
| Config | System settings | [config.md](references/config.md) |
| Types | TypeScript interfaces | [types.md](references/types.md) |
| Errors | Error codes | [errors.md](references/errors.md) |
| Examples | Code samples | [examples/](references/examples/) |

## Critical Rules

1. ⚠️ **NO "Bearer" prefix** - `Authorization: <token>`, NOT `Authorization: Bearer <token>`
2. **All endpoints use POST** - Including list/get operations
3. **code === 0 means success** - Any other value is an error
4. **`data` of a list call is the array itself** - Only `member/list`, `subscription/list`, `subscription/group/list` and `subscription/traffic/summary` wrap it as `data.items`. There is no paging and no keyword search: filter the answer
5. **Names are camelCase** - `serverIp`, `inPort`, `userName`. Only the sign-in answers `role_id`
6. **Updates replace** - Fields left out are emptied, not kept, unless the reference says otherwise. Read the record first, change it, send it back whole
7. **Many create calls return no id** - Read the list afterwards
8. **Traffic is in bytes**, timestamps are milliseconds since epoch, `0` means no limit / never
9. **Token is session-scoped**: Cache in memory only, not on disk. It lasts 7 days
10. **Ask before you delete, switch off or reset** - These cut off people who are connected

## Common Workflows

### Workflow 1: Add New Server
```
1. POST /api/v1/node/create → Register server in panel (returns no id)
2. POST /api/v1/node/list → Find its id by name
3. POST /api/v1/node/install → Get install command
4. Run install command on target server
5. POST /api/v1/node/list → status 1 means the agent is online
```

### Workflow 2: Create Forward
```
1. POST /api/v1/tunnel/list → Pick a tunnel
2. POST /api/v1/forward/create → Create forward on chosen tunnel
3. POST /api/v1/forward/list → Read its id and entry port
4. POST /api/v1/forward/diagnose → Verify connectivity
```

### Workflow 3: Server Maintenance
```
1. POST /api/v1/node/list → Check status and version
2. POST /api/v1/node/releases → Check available versions
3. POST /api/v1/node/upgrade or /batch-upgrade → Upgrade agents
4. POST /api/v1/node/rollback → Rollback if needed
```

### Workflow 4: Give Someone Access
```
1. POST /api/v1/subscription/group/list → Pick a node group
2. POST /api/v1/member/create → Create the account, returns data.id
3. POST /api/v1/subscription/save with assignTo → Create the subscription for it
4. POST /api/v1/route-policy/assign → Optional: choose where the traffic goes
5. Hand over QINGZHOU_BASE_URL + data.path as the subscription link
```
