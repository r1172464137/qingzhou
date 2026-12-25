# AI Skill 使用指南

让大模型直接操作青舟面板的技能包。支持 OpenCode、OpenClaw、Claude Code 等工具。

## 安装

从仓库根目录运行安装脚本，将青舟 API 技能链接到 `~/.agents/skills/qingzhou-api`。

```bash
git clone https://github.com/r1172464137/qingzhou.git
cd qingzhou
node skills/qingzhou-api/install.cjs link
```

卸载时，在同一目录运行 `node skills/qingzhou-api/install.cjs unlink`。

## 配置

面板默认不开放给外部程序直接调用的接口。先给面板后端设置 `QINGZHOU_PLAIN_API=1`，见[常见问题](./guide/faq.md#plain-api)。

技能用账号密码登录，需要一个管理员账号。开启了登录验证码，或者关闭了管理员密码登录时无法使用。登录一次有效 7 天。

设置环境变量：

```bash
export QINGZHOU_BASE_URL="https://your-panel.example.com"
export QINGZHOU_USERNAME="admin"
export QINGZHOU_PASSWORD="your-password"
```

或使用凭证文件：

```bash
mkdir -p ~/.qingzhou
cat > ~/.qingzhou/.env << 'EOF'
export QINGZHOU_BASE_URL="https://panel.example.com"
export QINGZHOU_USERNAME="admin"
export QINGZHOU_PASSWORD="your-password"
EOF
chmod 600 ~/.qingzhou/.env
source ~/.qingzhou/.env
```

---

## 工具接入方法

### OpenCode

OpenCode 是命令行 AI 编程助手，支持通过 skills 扩展能力。

**安装 skill:**
```bash
node skills/qingzhou-api/install.cjs link
```

**使用:**
```bash
export QINGZHOU_BASE_URL="https://panel.example.com"
export QINGZHOU_USERNAME="admin"
export QINGZHOU_PASSWORD="your-password"

opencode
```

**示例对话:**
```
你: 检查服务器状态
你: 新建成员 alice，开一条每月 100 GB 的订阅
你: 近 30 天谁用的流量最多
你: 创建一个转发到 192.168.1.100:80 使用隧道 1
```

---

### OpenClaw

OpenClaw 同样支持 skills 机制。

**安装 skill:**
```bash
node skills/qingzhou-api/install.cjs link

# 或手动链接
mkdir -p ~/.openclaw/skills
ln -sf /path/to/qingzhou/skills/qingzhou-api ~/.openclaw/skills/qingzhou-api
```

**使用:**
```bash
openclaw

>>> 查看所有服务器状态
>>> 把 alice 的订阅延长一个月
>>> 把隧道 hk 的规则都暂停
>>> 导出系统备份
```

---

### Claude Code

Claude Code 是 Anthropic 官方的命令行工具，支持通过 CLAUDE.md 扩展。

#### 方式 1: 项目级 CLAUDE.md

在项目根目录创建 `CLAUDE.md`：

```markdown
# 青舟 API Skill

你可以通过 REST API 操作青舟面板。

## 环境变量
- QINGZHOU_BASE_URL: 面板地址
- QINGZHOU_USERNAME: 用户名
- QINGZHOU_PASSWORD: 密码

## 认证规则
- Authorization 头使用原始 JWT token，不加 "Bearer " 前缀
- 所有 API 使用 POST 方法，返回 {code, msg, data, ts}，code 为 0 表示成功

## 常用 API

### 登录获取 token
POST /api/v1/user/login
{"username": "...", "password": "..."}

### 查看服务器（data 就是列表）
POST /api/v1/node/list
Authorization: <token>
{}

### 查看成员和订阅（列表在 data.items）
POST /api/v1/member/list
{}
POST /api/v1/subscription/list
{}

### 近 30 天的订阅用量
POST /api/v1/subscription/traffic/summary
{"range": "day", "tzOffset": 480}

### 给成员换策略，0 表示不用策略
POST /api/v1/route-policy/assign
{"userId": 2, "policyId": 1, "confirmRemoval": false}

### 创建转发
POST /api/v1/forward/create
{"name": "xxx", "tunnelId": 1, "remoteAddr": "1.2.3.4:80"}
```

**使用:**
```bash
cd /path/to/your/project
claude
```

#### 方式 2: 全局 CLAUDE.md

```bash
mkdir -p ~/.claude
cat > ~/.claude/CLAUDE.md << 'EOF'
# Qingzhou Panel Operations

使用青舟 REST API 操作流量转发面板。

环境变量: QINGZHOU_BASE_URL, QINGZHOU_USERNAME, QINGZHOU_PASSWORD
调用方式: curl -X POST "$QINGZHOU_BASE_URL/api/v1/..." -H "Authorization: $TOKEN"
注意: Authorization 不要加 Bearer 前缀
EOF
```

#### 方式 3: 复制 SKILL.md

```bash
cat ~/.agents/skills/qingzhou-api/SKILL.md >> ~/.claude/CLAUDE.md
```

`SKILL.md` 里的链接指向同目录的 `references/`，字段说明和示例都在那里。

**示例对话:**
```
>>> 帮我查看青舟面板上有哪些服务器
>>> 把 bob 换到「日常分流」策略
>>> 创建一个名为 test 的转发，目标地址 10.0.0.1:80
```

---

## API 覆盖

| 模块 | 操作 |
|------|------|
| 认证 | 登录、修改自己的账号密码 |
| 成员 | 新建、改名、重置密码、停用、删除 |
| 订阅 | 新建、分配、续期、改上限、换链接、停用、删除 |
| 节点组 | 查看节点，新建、修改、删除节点组 |
| 策略 | 新建、修改、分配给成员、试算、删除 |
| 统计 | 按订阅查看小时、日、月用量，服务器本月流量 |
| 服务器 | 增删改查、安装、升级、状态 |
| 隧道 | 增删改查、诊断、重新下发 |
| 转发 | 增删改查、暂停/恢复、诊断 |
| 面板共享 | 共享服务器、导入别人共享的服务器 |
| 备份 | 导出/导入 |
| 系统设置 | 查看和修改 |

不包含安装内核、新建入站和客户端模板，这些请在面板里操作。

## 安全提示

- ⚠️ 环境变量在进程列表中可见
- 使用 `~/.qingzhou/.env` 文件并设置 `chmod 600`
- 添加 `export HISTIGNORE="*QINGZHOU_PASSWORD*"` 防止密码进入历史记录
- Token 仅在会话内存中缓存，不写入磁盘
