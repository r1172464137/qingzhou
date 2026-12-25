# curl Examples

Quick reference for common operations using curl.

## Setup

```bash
# Set environment variables
export QINGZHOU_BASE_URL="https://your-panel.example.com"
export QINGZHOU_USERNAME="admin"
export QINGZHOU_PASSWORD="your-password"

# Login and save token
TOKEN=$(curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/user/login" \
  -H "Content-Type: application/json" \
  -d "{\"username\":\"${QINGZHOU_USERNAME}\",\"password\":\"${QINGZHOU_PASSWORD}\"}" \
  | jq -r '.data.token')

echo "Token: ${TOKEN:0:20}..."
```

## Server Operations

```bash
# List servers with status
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/node/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' | jq '.data[] | {id, name, online: (.status == 1), ip: .serverIp}'

# Create server (returns no id, see the list)
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/node/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"name":"US-Node-1","serverIp":"203.0.113.10"}' | jq '.'

# Get install command
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/node/install" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"id":2}' | jq -r '.data // .msg'

# Upgrade agent to the latest stable version
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/node/upgrade" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"id":2}' | jq '.'

# Delete server and uninstall its agent
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/node/delete" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"id":2,"uninstall":true}' | jq '.'
```

## Tunnel Operations

```bash
# List tunnels
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/tunnel/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' | jq '.data[] | {id, name, type, status}'

# Port forward: entry server 1 connects to the targets itself
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/tunnel/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"name":"HK direct","type":1,"inNodeId":[{"nodeId":1}]}' | jq '.'

# Tunnel from server 1 to server 2
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/tunnel/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "HK-US",
    "type": 2,
    "inNodeId": [{"nodeId": 1}],
    "outNodeId": [{"nodeId": 2, "protocol": "tls"}]
  }' | jq '.'

# Can every server reach the next one?
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/tunnel/diagnose" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"tunnelId":1}' | jq '.data.results[] | {description, success, averageTime, packetLoss, message}'
```

## Forward Operations

```bash
# List forwards with traffic
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' | jq '.data[] | {
    id,
    name,
    tunnel: .tunnelName,
    entry: .inIp,
    target: .remoteAddr,
    status: (if .status == 1 then "running" else "paused" end),
    upload_gb: ((.inFlow / 1073741824) | floor),
    download_gb: ((.outFlow / 1073741824) | floor)
  }'

# Create forward
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "my-web-server",
    "tunnelId": 1,
    "remoteAddr": "192.168.1.100:80",
    "strategy": "fifo"
  }' | jq '.'

# Create forward with load balancing
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "web-cluster",
    "tunnelId": 1,
    "remoteAddr": "10.0.0.1:80,10.0.0.2:80,10.0.0.3:80",
    "strategy": "round"
  }' | jq '.'

# Pause forward
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/pause" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"id":1}' | jq '.'

# Resume forward
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/resume" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"id":1}' | jq '.'

# Diagnose forward
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/diagnose" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"forwardId":1}' | jq '.data.results[] | {description, success, averageTime, packetLoss, message}'

# Delete forward
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/delete" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"id":1}' | jq '.'

# Batch pause forwards
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/batch-pause" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"ids":[1,2,3]}' | jq '.'
```

## Members, Subscriptions and Policies

These use the function `api` from [below](#helper-functions).

```bash
# Accounts and who has what
api member/list | jq '.data.items[] | {id, username, roleId, enabled, subscriptionIds}'
api subscription/list | jq '.data.items[] | {id, name, userName, active, trafficLimit, expireTime, updatedTime}'

# Create a member
api member/create '{"username":"alice","password":"first-password"}' | jq '.data.id'

# Node groups to choose from, and a new one with nodes 2 and 3
api subscription/group/list | jq '.data.items[] | {id, name, nodeCount}'
api subscription/group/save '{"name":"Everyday","inboundIds":[2,3]}' | jq '.data.id'

# Subscription for account 2: 100 GB a month, no expiry
api subscription/save '{"name":"alice","groupIds":[1],"assignTo":2,"trafficLimit":107374182400,"resetDay":1}' | jq '.data | {id, path}'

# Extend subscription 2 by 30 days, keep limit and reset day
SUB=$(api subscription/list | jq '.data.items[] | select(.id == 2)')
api subscription/assign "$(echo "$SUB" | jq '{id, userId, expectedTime: .updatedTime, terms: {trafficLimit, resetDay, expireTime: (([.expireTime, now * 1000] | max | floor) + 30 * 86400000)}}')" | jq '{code, msg}'

# Move account 2 to policy 1
api route-policy/list | jq '.data[] | {id, name, memberIds}'
api route-policy/assign '{"userId":2,"policyId":1,"confirmRemoval":false}' | jq '{code, msg}'

# Rename account 2, everything else stays
MEMBER=$(api member/list | jq '.data.items[] | select(.id == 2)')
api member/update "$(echo "$MEMBER" | jq '{id, enabled, subscriptionIds, username: "alice2"}')" | jq '{code, msg}'
```

## Traffic Statistics

```bash
# Last 30 days by subscription, times of UTC+8
api subscription/traffic/summary '{"range":"day","tzOffset":480}' |
  jq '.data.items[] | select(.hasData) | {name, userName, gb: ((.up + .down) / 1073741824)}'

# One subscription by hour
api subscription/traffic '{"id":2,"range":"hour","tzOffset":480}' | jq '.data | {up, down, coverage}'
```

## Backup Operations

```bash
# Export all data
api backup/export > backup-$(date +%Y%m%d).json

# Export specific types
api backup/export '{"types":["users","tunnels"]}' > partial-backup.json

# Import the servers of a backup
jq '. + {types: ["nodes"]}' backup-20260226.json |
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/backup/import" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d @- | jq '{code, msg, data}'
```

## Helper Functions

```bash
# Add to ~/.bashrc or ~/.zshrc

qingzhou-login() {
  export QINGZHOU_BASE_URL="${1:-$QINGZHOU_BASE_URL}"
  TOKEN=$(curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/user/login" \
    -H "Content-Type: application/json" \
    -d "{\"username\":\"${QINGZHOU_USERNAME}\",\"password\":\"${QINGZHOU_PASSWORD}\"}" \
    | jq -r '.data.token')
  export QINGZHOU_TOKEN="$TOKEN"
  echo "Logged in. Token: ${TOKEN:0:20}..."
}

api() {
  local data="$2"
  [ -n "$data" ] || data='{}'
  curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/$1" \
    -H "Authorization: ${QINGZHOU_TOKEN:-$TOKEN}" \
    -H "Content-Type: application/json" \
    -d "$data"
}

# Usage:
# qingzhou-login
# api node/list | jq '.data[].name'
# api forward/pause '{"id":1}' | jq '.msg'
```
