# Forward Management API

A forward is a forwarding rule on a [tunnel](tunnels.md): what arrives at its port on the entry servers goes over the tunnel to the targets. TCP and UDP are both forwarded.

Every call needs an administrator's token. A refused request has `code` -1 or -2 and says why in `msg` (Chinese). Batch calls answer `code` 0 even when some items failed: check `failCount`.

## POST /api/v1/forward/list

List all forwards. There is no paging or filter: `data` is the list.

**Request:**
```json
{}
```

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843404,
  "data": [
    {
      "id": 2,
      "name": "web",
      "status": 1,
      "tunnelId": 2,
      "tunnelName": "HK to LA",
      "inIp": "198.51.100.1:30080",
      "inPort": 30080,
      "listenIp": "",
      "remoteAddr": "203.0.113.7:80,203.0.113.8:80",
      "strategy": "round",
      "proxyProtocolReceive": 0,
      "proxyProtocolSend": 2,
      "inFlow": 1073741824,
      "outFlow": 2147483648,
      "userId": 1,
      "userName": "admin_user",
      "inx": 0,
      "createdTime": 1798156843402
    }
  ]
}
```

| Field | Description |
|-------|-------------|
| status | 1 = running, 0 = paused |
| inIp | Where to connect to: `address:port` of every entry server, comma-separated |
| listenIp | Address chosen for the forward to listen on, `""` for the server's default |
| inFlow, outFlow | Bytes from and to the client, counted as they are. For GB divide by 1073741824. Stay 0 when the entry is another panel's server: that panel counts for the whole share only |

Further fields (`speedId`, `maxConn`, `ipMaxConn`, `tunnelTrafficRatio`, ...) are left over from older versions and have no effect.

## POST /api/v1/forward/create

Create a forward.

**Request:**
```json
{
  "name": "site",
  "tunnelId": 1,
  "remoteAddr": "203.0.113.7:443"
}
```

**Request:**
```json
{
  "name": "site-balanced",
  "tunnelId": 1,
  "inPort": 30443,
  "remoteAddr": "203.0.113.7:443,[2001:db8::10]:443",
  "strategy": "round",
  "proxyProtocolSend": 2
}
```

**Fields:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | Yes | Name |
| tunnelId | number | Yes | Tunnel, see `tunnel/list` |
| remoteAddr | string | Yes | Target `address:port`, several separated by commas. IPv6 as `[2001:db8::10]:443` |
| inPort | number | No | Port on the entry servers, within the range they allow. Left out or 0: the panel picks a free one |
| inIp | string | No | Address of the entry server to listen on. Not for tunnels with several entry servers |
| strategy | string | No | For several targets: `fifo` = in order, the next one when one fails (default), `round` = in turn, `rand` = random, `hash` = by the client's IP |
| proxyProtocolReceive | number | No | PROXY protocol expected from the client: 0 = none (default), 1 or 2 = version |
| proxyProtocolSend | number | No | PROXY protocol sent to the targets: 0 = none (default), 1 or 2 = version |

**Response:**
```json
{"code": 0, "msg": "操作成功", "ts": 1798156843402}
```

The new ID and port are not in the answer: look the name up in `forward/list`. If there is a `data.warnings`, the forward was saved, but a server could not do all of it: show the texts.

## POST /api/v1/forward/update

Change a forward. Fields that are left out stay as they are. With another `tunnelId` the forward moves to that tunnel, with its port if that is free there.

**Request:**
```json
{
  "id": 1,
  "remoteAddr": "203.0.113.9:443",
  "strategy": "fifo"
}
```

The answer is that of `forward/create`.

## POST /api/v1/forward/diagnose

Check every section from the entry servers to the targets. This can take up to two minutes.

**Request:**
```json
{"forwardId": 1}
```

`data` has `forwardName`, `timestamp` and `results`, described at [tunnel/diagnose](tunnels.md). The forward works when every result has `success`. `POST /api/v1/forward/diagnose/stream` takes the same request and sends one JSON object per line while it checks.

## POST /api/v1/forward/pause

Close the port but keep the forward.

**Request:**
```json
{"id": 1}
```

## POST /api/v1/forward/resume

**Request:**
```json
{"id": 1}
```

## POST /api/v1/forward/reset-flow

Set `inFlow` and `outFlow` to zero.

**Request:**
```json
{"id": 1}
```

## POST /api/v1/forward/update-order

Set the order of the list, lowest `inx` first.

**Request:**
```json
{
  "forwards": [
    {"id": 2, "inx": 0},
    {"id": 1, "inx": 1}
  ]
}
```

## POST /api/v1/forward/delete

Delete a forward and close its port.

**Request:**
```json
{"id": 1}
```

## POST /api/v1/forward/force-delete

Delete a forward from the panel only, when its server is gone for good or refuses the deletion. Try `forward/delete` first.

**Request:**
```json
{"id": 2}
```

## Batch Operations

Each takes a list of IDs and answers how many worked; `failures` is left out when there are none.

```json
{
  "code": 0,
  "msg": "操作成功",
  "ts": 1798156843428,
  "data": {
    "successCount": 1,
    "failCount": 1,
    "failures": [{"id": 9, "reason": "转发不存在"}]
  }
}
```

### POST /api/v1/forward/batch-pause

**Request:**
```json
{"ids": [3, 4]}
```

### POST /api/v1/forward/batch-resume

**Request:**
```json
{"ids": [3, 4]}
```

### POST /api/v1/forward/batch-redeploy

Send the forwards to their servers again.

**Request:**
```json
{"ids": [3, 4]}
```

### POST /api/v1/forward/batch-change-tunnel

Move forwards to another tunnel. They keep their ports; one whose port is taken there is in `failures`.

**Request:**
```json
{"forwardIds": [3, 4], "targetTunnelId": 2}
```

### POST /api/v1/forward/batch-delete

**Request:**
```json
{"ids": [3, 4]}
```

## Example: Forwards with Traffic

```bash
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/forward/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' | jq '.data[] | {
    name,
    tunnel: .tunnelName,
    entry: .inIp,
    target: .remoteAddr,
    status: (if .status == 1 then "running" else "paused" end),
    upload_gb: (.inFlow / 1073741824),
    download_gb: (.outFlow / 1073741824)
  }'
```
