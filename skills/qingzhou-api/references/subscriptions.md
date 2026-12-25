# Subscriptions, Node Groups and Statistics

A subscription is one link with its own credentials, traffic limit and expiry. It lists the nodes of its node groups and can be assigned to one account. All endpoints need an administrator.

## Nodes

`POST /api/v1/inbound/list` with `{}` returns the array of all nodes (节点): entries that clients connect to and exits that policies use. The most useful fields:

```json
{
  "id": 2,
  "name": "HK Reality",
  "nodeId": 1,
  "nodeName": "HK-1",
  "protocol": "vless",
  "port": 443,
  "enabled": true,
  "external": false,
  "kernelStatus": "running",
  "relayOnly": false,
  "outboundId": 0,
  "uploadBytes": 0,
  "downloadBytes": 0,
  "tags": []
}
```

`nodeId` is the server it runs on. `external` marks imported nodes.

`kernelStatus` tells how the node stands: `running`, `stopped`, `pending` (waits to be sent), `error` (the kernel is down), `offline` (the server is), `failed` (this node cannot start and is what keeps its kernel from starting or from taking changes), or empty for imported nodes. `kernelProblem` holds the server's reason. A `running` node can have one too: then its kernel did not take the latest changes and goes on with the older configuration.
 The answer also holds the keys of the nodes: do not repeat them to the user.

## Node Groups

### POST /api/v1/subscription/group/list

**Request:** `{}`

**Response** (shortened):
```json
{
  "code": 0,
  "data": {
    "items": [
      {
        "id": 2,
        "name": "Everyday",
        "sourceAll": false,
        "inboundIds": [2, 3],
        "sourceIds": [],
        "options": {"include": "", "exclude": "", "rename": "", "sort": "", "...": "..."},
        "nodeCount": 2,
        "subscriptions": [{"id": 2, "name": "alice"}],
        "updatedTime": 1706659200000
      }
    ],
    "regions": ["🇭🇰 香港", "..."]
  }
}
```

### POST /api/v1/subscription/group/save

Create a group, or change it with `id`. The change reaches all its subscriptions at once.

**Create:**
```json
{"name": "Everyday", "inboundIds": [2, 3]}
```

| Field | Type | Description |
|-------|------|-------------|
| name | string | Required |
| sourceAll | boolean | All nodes, new ones too. Otherwise pick some below |
| inboundIds | number[] | Nodes |
| sourceIds | number[] | Imported subscriptions, with everything in them |
| options | object | Filter and rename nodes. Leave it out when creating |
| updatedTime | number | From the list: `code` 409 when somebody else changed the group |

⚠️ A change replaces everything: send `name`, `sourceAll`, `inboundIds`, `sourceIds` and `options` back as you read them, changed where needed. Without `options` all filters and names are lost.

**Response:** `data` is the saved group.

### POST /api/v1/subscription/group/delete

**Request:** `{"id": 2}`. Refused while a subscription uses the group.

## Subscriptions

### POST /api/v1/subscription/list

**Request:** `{}`

**Response** (shortened):
```json
{
  "code": 0,
  "data": {
    "items": [
      {
        "id": 2,
        "name": "alice",
        "path": "/s/0312c3be462a2aab0e8154c839f85667",
        "groupIds": [2],
        "userId": 2,
        "userName": "alice",
        "enabled": true,
        "active": true,
        "overQuota": false,
        "expireTime": 1830268800000,
        "trafficLimit": 107374182400,
        "resetDay": 1,
        "uploadBytes": 1048576,
        "downloadBytes": 52428800,
        "trafficSince": 1706659200000,
        "nodeCount": 2,
        "sharedIds": [],
        "remark": "",
        "options": {"...": "..."},
        "updatedTime": 1706659200000
      }
    ]
  }
}
```

| Field | Meaning |
|-------|---------|
| path | The link is `QINGZHOU_BASE_URL` + `path`. Anyone who has it can use the subscription |
| userId | Account it is assigned to, `0` = nobody |
| active | Works now: enabled, not expired, traffic left |
| uploadBytes, downloadBytes | Used since `trafficSince` |
| sharedIds | Nodes with one password for everybody: not counted, and not cut off with the subscription |

The link takes `?format=` with `clash`, `stash`, `singbox`, `surge`, `loon`, `shadowrocket`, `qx` or `base64`. Without it the client is recognized.

### POST /api/v1/subscription/save

Create a subscription.

**Request:**
```json
{
  "name": "alice",
  "groupIds": [2],
  "assignTo": 2,
  "trafficLimit": 107374182400,
  "resetDay": 1,
  "expireTime": 1830268800000,
  "remark": ""
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | Yes | |
| groupIds | number[] | Yes | Node groups, in this order |
| assignTo | number | No | Account id. Only when creating |
| trafficLimit | number | No | Bytes, up and down together (0 = unlimited) |
| resetDay | number | No | Day of the month the traffic starts anew, 1–28 (0 = never) |
| expireTime | number | No | In ms (0 = never) |
| enabled | boolean | No | Default true |
| remark | string | No | Note for administrators |
| options | object | No | Client rules, templates and chains |

**Response:** `data` is the subscription as in the list, with its `id` and `path`.

With `id` the same call changes the name, groups and client settings. ⚠️ It replaces them all: read the subscription first and send `name`, `groupIds`, `options`, `trafficLimit`, `resetDay`, `expireTime` and `remark` back, with `updatedTime` as `expectedTime`. For everything else use the next call.

### POST /api/v1/subscription/assign

Extend, change the limit, assign, take away, switch off or on. Nothing else is touched. `userId` is the present owner and `expectedTime` the `updatedTime` from the list, both needed: `code` 409 means they are outdated.

**New terms** (all three are set):
```json
{
  "id": 2, "userId": 2, "expectedTime": 1706659200000,
  "terms": {"trafficLimit": 214748364800, "expireTime": 1861804800000, "resetDay": 1}
}
```

**Assign** a subscription nobody has:
```json
{"id": 5, "userId": 0, "expectedTime": 1706659200000, "assignTo": 2}
```

**Take away:**
```json
{"id": 5, "userId": 2, "expectedTime": 1706659200000, "assignTo": 0}
```

**Switch off or on:**
```json
{"id": 2, "userId": 2, "expectedTime": 1706659200000, "enabled": false}
```

Assigning and taking away replace the link and the credentials. To pass a subscription on, take it away first, then assign it.

**Response:** `data` is the subscription with its new `updatedTime`.

### POST /api/v1/subscription/reset-traffic

Set the used traffic to zero. The history stays.

**Request:** `{"id": 2}`

### POST /api/v1/subscription/reset

New link and credentials, for a link that got into wrong hands. The old ones stop working at once.

**Request:** `{"id": 2}`

### POST /api/v1/subscription/delete

⚠️ The history goes too and is missing from the statistics. Switching off keeps it.

**Request:** `{"id": 2}`

## Traffic Statistics

### POST /api/v1/subscription/traffic/summary

Traffic of all subscriptions in the last 24 hours (`hour`), 30 days (`day`) or 12 months (`month`).

**Request:**
```json
{"range": "day", "tzOffset": 480}
```

`tzOffset` is the user's offset from UTC in minutes, 480 = UTC+8.

**Response:**
```json
{
  "code": 0,
  "data": {
    "items": [
      {"id": 2, "name": "alice", "userName": "alice", "up": 12166769, "down": 40201817, "hasData": true, "estimated": false, "coverage": ""}
    ],
    "up": 12166769,
    "down": 40201817
  }
}
```

- `hasData` false: nothing was measured, which is not the same as no traffic. `coverage` says why, or that only some nodes count
- `estimated`: old hourly records were split at the edge of the range
- `userName` is who has the subscription now, not who used it all the time

### POST /api/v1/subscription/traffic

One subscription in the same ranges, by hour, day or month.

**Request:**
```json
{"id": 2, "range": "day", "tzOffset": 480}
```

**Response:**
```json
{
  "code": 0,
  "data": {
    "range": "day",
    "points": [{"time": 1706572800000, "up": 1048576, "down": 52428800}],
    "up": 1048576,
    "down": 52428800,
    "hasData": true,
    "coverage": "",
    "estimated": false,
    "since": 1706659200000
  }
}
```

`points` has 24, 30 or 12 entries, `time` is when each begins.

Traffic of whole servers: [node/traffic/month](nodes.md#post-apiv1nodetrafficmonth). Traffic of forwards: `inFlow` and `outFlow` in [forward/list](forwards.md).

## Example: Who Used How Much This Month

```bash
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/subscription/traffic/summary" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"range":"day","tzOffset":480}' |
  jq -r '.data.items | sort_by(-(.up + .down))[] | select(.hasData)
    | "\(.userName)\t\(.name)\t\((.up + .down) / 1073741824 * 100 | round / 100) GB"'
```
