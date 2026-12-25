# Server Management API

`node` is what the panel calls 服务器: a machine with the agent. The proxies running on it (节点) are in [subscriptions](subscriptions.md#nodes). All endpoints need an administrator.

## POST /api/v1/node/list

**Request:** `{}`

**Response:** `data` is the array of all servers (shortened):

```json
{
  "code": 0,
  "data": [
    {
      "id": 1,
      "name": "HK-1",
      "status": 1,
      "version": "0.3.0",
      "serverIp": "203.0.113.10",
      "serverIpV4": "203.0.113.10",
      "serverIpV6": null,
      "extraIPs": null,
      "port": "1000-65535",
      "remark": null,
      "expiryTime": null,
      "renewalCycle": null,
      "isRemote": 0,
      "forwardMode": "agent",
      "nftError": "",
      "inx": 0
    }
  ]
}
```

| Field | Values |
|-------|--------|
| status | `1` = agent online, `0` = offline |
| isRemote | `1` = shared by another panel, see [federation](federation.md) |
| port | Ports that tunnels and forwards may use |
| nftError | Why traffic cannot be counted there, empty = fine |
| live | CPU, memory and network readings, only while online |

`POST /api/v1/node/check-status` with `{}` returns the same array without the readings.

## POST /api/v1/node/create

**Request:**
```json
{
  "name": "US-1",
  "serverIp": "203.0.113.20",
  "serverIpV4": "203.0.113.20",
  "serverIpV6": "2001:db8::2",
  "port": "1000-65535",
  "remark": "",
  "expiryTime": 1767225600000,
  "renewalCycle": "month"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | Yes | Server name |
| serverIp | string | Yes | IP or domain that clients and other servers reach it by |
| serverIpV4, serverIpV6 | string | No | Addresses, when it has both |
| port | string | No | Allowed ports (default: "1000-65535") |
| remark | string | No | Note |
| expiryTime | number | No | Paid until, in ms. The panel reminds 3 days before |
| renewalCycle | string | No | `month`, `quarter` or `year`. `expiryTime` may then be the last payment: the panel moves it on to the next one |

**Response:** no `data`. Read the id from `node/list`.

## POST /api/v1/node/install

Installation command for a server. The setting `ip` must hold the panel's address, and the panel asks GitHub for the latest release.

**Request:**
```json
{"id": 2}
```

**Response:** `data` is the command itself:
```json
{"code": 0, "data": "curl -fL 'https://github.com/.../install.sh' -o ./install.sh && chmod +x ./install.sh && ... ./install.sh -a 'panel.example.com' -s '<secret>'"}
```

`"mode": "docker"` or `"docker-compose"` gives those commands instead. The command contains the server's secret: show it only to the user.

## POST /api/v1/node/update

⚠️ Replaces the whole record: `name`, `serverIp`, `serverIpV4`, `serverIpV6`, `extraIPs`, `port`, `interfaceName`, `tcpListenAddr`, `udpListenAddr`, `remark`, `expiryTime`, `renewalCycle` and `forwardMode` are emptied or reset when left out. Take them from `node/list`, change what you need and send all of them.

```json
{
  "id": 2,
  "name": "US-1 new",
  "serverIp": "203.0.113.20",
  "serverIpV4": "203.0.113.20",
  "serverIpV6": "2001:db8::2",
  "extraIPs": "",
  "port": "1000-65535",
  "interfaceName": "",
  "tcpListenAddr": "[::]",
  "udpListenAddr": "[::]",
  "remark": "",
  "expiryTime": 1767225600000,
  "renewalCycle": "month",
  "forwardMode": "agent"
}
```

## POST /api/v1/node/delete

Delete a server with its nodes. With `"uninstall": true` the agent on the server is also
uninstalled (kernels, nftables rules and tuning are cleaned up); without it only
the panel record is removed. Refused while a tunnel runs over the server or while one of
its nodes is an exit: `msg` names what is in the way.

**Request:**
```json
{"id": 2, "uninstall": true}
```

**Response `data`:**
```json
{"uninstall": "done"}
```

`uninstall` is `done` (the online agent confirmed), `pending` (the server was
offline; its agent uninstalls when it next connects) or `unsupported` (the agent
is too old; uninstall it on the server). It is absent when not requested.
`warnings` lists what else went wrong, if anything did.

## POST /api/v1/node/batch-delete

**Request:**
```json
{"ids": [2, 3, 4], "uninstall": true}
```

**Response `data`:**
```json
{"deleted": 2, "failed": 1, "failures": [{"id": 4, "name": "SG", "reason": "..."}], "uninstalled": 1, "pending": 1, "unsupported": 0}
```

## POST /api/v1/node/update-order

**Request:**
```json
{"nodes": [{"id": 1, "inx": 0}, {"id": 2, "inx": 1}]}
```

## POST /api/v1/node/releases

Agent releases on GitHub.

**Request:** `{}` for stable ones, `{"channel": "dev"}` for test versions.

**Response:**
```json
{
  "code": 0,
  "data": [
    {"version": "0.3.0", "name": "0.3.0", "publishedAt": "2026-12-24T06:00:00Z", "prerelease": false, "channel": "stable"}
  ]
}
```

## POST /api/v1/node/upgrade

Without `version` the latest stable one. The server must be online. Forwards on it are interrupted for a moment.

**Request:**
```json
{"id": 2, "version": "0.3.0"}
```

**Response `data`:** `{"version": "0.3.0", "message": "..."}`

## POST /api/v1/node/batch-upgrade

**Request:**
```json
{"ids": [1, 2, 3], "version": "0.3.0"}
```

**Response `data`:**
```json
{"version": "0.3.0", "results": [{"id": 1, "success": true, "message": "..."}, {"id": 2, "success": false, "message": "服务器不在线"}]}
```

## POST /api/v1/node/rollback

Go back to the agent version before the last upgrade.

**Request:**
```json
{"id": 2}
```

## POST /api/v1/node/traffic/month

Traffic of each server since the first of the month, in bytes: received, sent.

**Request:** `{"tzOffset": 480}` (minutes from UTC, 480 = UTC+8)

**Response:**
```json
{"code": 0, "data": {"1": [73400320, 524288000], "2": [0, 0]}}
```

## Example: Full Server Setup Workflow

```bash
api() {
  curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/$1" \
    -H "Authorization: ${TOKEN}" -H "Content-Type: application/json" -d "$2"
}

# 1. Create the server, find its id
api node/create '{"name":"SG-1","serverIp":"203.0.113.30"}' | jq -r '.msg'
ID=$(api node/list '{}' | jq '.data[] | select(.name == "SG-1") | .id')

# 2. Get install command
api node/install "{\"id\":${ID}}" | jq -r '.data // .msg'

# 3. Run it on the target server (manual step)

# 4. Verify the server is online
api node/list '{}' | jq ".data[] | select(.id == ${ID}) | {name, status, version}"
```
