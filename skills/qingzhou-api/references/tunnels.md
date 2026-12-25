# Tunnel Management API

A tunnel is the path from the entry servers to the exit. Forwarding rules ([forwards](forwards.md)) are created on a tunnel.

Every call needs an administrator's token. Server IDs come from `POST /api/v1/node/list`.

A refused request has `code` -1 or -2 and says why in `msg` (Chinese). Batch calls answer `code` 0 even when some items failed: check `failCount`.

## POST /api/v1/tunnel/list

List all tunnels. There is no paging: `data` is the list.

**Request:**
```json
{}
```

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843400,
  "data": [
    {
      "id": 2,
      "name": "HK to LA",
      "type": 2,
      "status": 1,
      "inNodeId": [{"nodeId": 1, "chainType": 1, "inx": 1, "protocol": "tls", "strategy": "round"}],
      "chainNodes": [[{"nodeId": 2, "chainType": 2, "inx": 1, "protocol": "tls", "strategy": "round"}]],
      "outNodeId": [{"nodeId": 4, "chainType": 3, "inx": 1, "protocol": "tls", "strategy": "round"}],
      "inIp": "198.51.100.1",
      "ipPreference": "",
      "probeTargetHost": "",
      "probeTargetPort": 0,
      "engine": "",
      "inx": 0,
      "createdTime": 1798156843389
    }
  ]
}
```

The fields are those of `tunnel/create` below. `flow` and `trafficRatio` are left over from older versions and have no effect.

## POST /api/v1/tunnel/user/tunnel

List the enabled tunnels as choices for a forward: `id`, `name`, and the ports the entry servers allow (`portRangeMin`, `portRangeMax`).

**Request:**
```json
{}
```

## POST /api/v1/tunnel/get

Get one tunnel. `data` is an item like those of the list.

**Request:**
```json
{"id": 1}
```

## POST /api/v1/tunnel/create

Create a tunnel. Its servers must be online, and a server can have only one place in a tunnel.

A port forward: the entry server connects to the targets itself.

**Request:**
```json
{
  "name": "HK direct",
  "type": 1,
  "inNodeId": [{"nodeId": 1}]
}
```

A tunnel forward: traffic goes encrypted from the entry to the exit, which connects to the targets. `chainNodes` holds the hops in between, each a list of servers that share the load.

**Request:**
```json
{
  "name": "HK to LA over Asia",
  "type": 2,
  "inNodeId": [{"nodeId": 1}],
  "chainNodes": [
    [
      {"nodeId": 2, "protocol": "tls", "strategy": "round"},
      {"nodeId": 3, "protocol": "tls", "strategy": "round"}
    ]
  ],
  "outNodeId": [{"nodeId": 4, "protocol": "tls", "strategy": "round"}]
}
```

**Fields:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | Yes | Unique name |
| type | number | Yes | 1 = port forward, 2 = tunnel forward |
| inNodeId | object[] | Yes | Entry servers, `{"nodeId": 1}` each |
| outNodeId | object[] | Type 2 | Exit servers, see below |
| chainNodes | object[][] | No | Hops of a type 2 tunnel, from the entry to the exit |
| status | number | No | 1 = enabled (default), 0 = disabled |
| engine | string | No | `""` = the agent forwards (default), `"realm"` = realm, for type 1 only |
| ipPreference | string | No | Addresses the servers connect to each other by: `""` = automatic (default), `"v4"`, `"v6"` |
| inIp | string | No | Entry addresses to show, comma-separated. Default: those of the entry servers |
| probeTargetHost, probeTargetPort | string, number | No | What quality checks and diagnosis connect to, both or neither. Default: `www.bing.com`, 443 |

Fields of a server in `chainNodes` and `outNodeId`:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| nodeId | number | Yes | Server ID |
| protocol | string | No | How it is connected to: `tls` (default), `wss`, `tcp`, `mtls`, `mwss`, `mtcp`, `kcp` |
| strategy | string | No | How several servers of a group share the load, the same for the whole group: `round` (default), `fifo` = in order, the next one when one fails, `rand`. Exits also have `best` = lowest delay and loss |
| connectIp | string | No | Address to connect to, for a server with several. Only where the group has one server |

The panel picks the ports the servers of a tunnel listen on.

**Response:**
```json
{"code": 0, "msg": "操作成功", "ts": 1798156843400}
```

The new ID is not in the answer: look the name up in `tunnel/list`.

## POST /api/v1/tunnel/update

Change a tunnel. Send all of it, not only what changes: a missing `name`, `ipPreference`, `outNodeId` or `chainNodes` counts as empty. Take the item from `tunnel/get`, change it and send it back. Connections over the tunnel are interrupted.

**Request:**
```json
{
  "id": 1,
  "name": "HK and Tokyo direct",
  "type": 1,
  "inNodeId": [{"nodeId": 1}, {"nodeId": 2}]
}
```

## POST /api/v1/tunnel/update-order

Set the order of the list, lowest `inx` first.

**Request:**
```json
{
  "tunnels": [
    {"id": 2, "inx": 0},
    {"id": 1, "inx": 1}
  ]
}
```

## POST /api/v1/tunnel/diagnose

Check every section of a tunnel. This can take up to two minutes.

**Request:**
```json
{"tunnelId": 2}
```

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843407,
  "data": {
    "tunnelName": "HK to LA",
    "tunnelType": "隧道转发",
    "timestamp": 1798156843407,
    "results": [
      {
        "success": true,
        "description": "入口(HK)->出口(LA)",
        "message": "连接成功",
        "averageTime": 151.2,
        "packetLoss": 0,
        "nodeId": "1",
        "nodeName": "HK",
        "targetIp": "198.51.100.4",
        "targetPort": 35394,
        "fromChainType": 1,
        "toChainType": 3
      }
    ]
  }
}
```

`averageTime` is in milliseconds, `packetLoss` in percent. The tunnel works when every result has `success`. `POST /api/v1/tunnel/diagnose/stream` takes the same request and sends one JSON object per line while it checks: `start`, an `item` per section, `done`.

## POST /api/v1/tunnel/batch-redeploy

Set tunnels and their forwards up again on the servers.

**Request:**
```json
{"ids": [1, 2]}
```

**Response** (the same for `batch-delete`; `failures` is left out when there are none):
```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843423,
  "data": {
    "successCount": 1,
    "failCount": 1,
    "failures": [{"id": 9, "reason": "隧道不存在"}]
  }
}
```

## Deleting tunnels

Deleting a tunnel deletes its forwards, on the servers too. Ask before deleting: the preview says how many forwards go with it. To keep them, move them to another tunnel in the same call.

### POST /api/v1/tunnel/delete-preview

**Request:**
```json
{"id": 2}
```

**Response** (`sampleForwards` has the first five):
```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843409,
  "data": {
    "tunnelId": 2,
    "tunnelName": "HK to LA",
    "forwardCount": 1,
    "sampleForwards": [{"id": 2, "name": "web", "userId": 1, "userName": "admin_user", "inPort": 30080}]
  }
}
```

### POST /api/v1/tunnel/delete-with-forwards

`action` is `replace` to move the forwards to `targetTunnelId`, or `delete_forwards` (default). They keep their ports: when one is taken on the new entry servers, nothing is deleted and the answer has `code` -2 with `data.failures`.

**Request:**
```json
{"id": 2, "action": "replace", "targetTunnelId": 1}
```

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843890,
  "data": {"forwardCount": 1, "migratedCount": 1, "deletedForwardCount": 0, "portAdjustedCount": 0}
}
```

### POST /api/v1/tunnel/delete

Delete one tunnel and its forwards.

**Request:**
```json
{"id": 3}
```

### POST /api/v1/tunnel/batch-delete-preview

**Request:**
```json
{"ids": [4, 5]}
```

`data` has `tunnelCount`, `totalForwardCount` and `items`, a preview for each tunnel.

### POST /api/v1/tunnel/batch-delete-with-forwards

Takes `ids` instead of `id`. `data` adds `successCount`, `failCount` and `failures` to the counts above.

**Request:**
```json
{"ids": [4], "action": "delete_forwards"}
```

### POST /api/v1/tunnel/batch-delete

Delete several tunnels and their forwards.

**Request:**
```json
{"ids": [5]}
```
