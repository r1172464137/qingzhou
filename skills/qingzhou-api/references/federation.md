# Sharing Servers Between Panels

One panel shares a server (面板共享), another one uses it like its own in tunnels. The panels talk to each other by themselves; the calls below only manage the shares.

## On the Panel That Shares

### POST /api/v1/federation/share/list

**Request:** `{}`

**Response:** `data` is the array of shares:
```json
{
  "code": 0,
  "data": [
    {
      "id": 1,
      "name": "Partner",
      "nodeId": 1,
      "token": "d98ea648ec7a...",
      "maxBandwidth": 107374182400,
      "currentFlow": 0,
      "expiryTime": 0,
      "portRangeStart": 10000,
      "portRangeEnd": 20000,
      "allowedDomains": "",
      "allowedIps": "",
      "isActive": 1,
      "usedPorts": [],
      "createdTime": 1706659200000
    }
  ]
}
```

The `token` is what the other panel needs to import the server. Treat it like a password.

### POST /api/v1/federation/share/create

**Request:**
```json
{
  "name": "Partner",
  "nodeId": 1,
  "maxBandwidth": 107374182400,
  "expiryTime": 1767225600000,
  "portRangeStart": 10000,
  "portRangeEnd": 20000,
  "allowedDomains": "other-panel.example.com",
  "allowedIps": "198.51.100.7"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | Yes | Share name |
| nodeId | number | Yes | Server to share, not an imported one |
| maxBandwidth | number | No | Traffic limit in bytes, in spite of its name (0 = unlimited) |
| expiryTime | number | No | Expiry in ms (0 = never) |
| portRangeStart, portRangeEnd | number | No | Ports the other panel may use |
| allowedDomains | string | No | Panels that may use it, by their setting `panel_domain`, comma-separated, empty = any |
| allowedIps | string | No | Their addresses or CIDRs, comma-separated, empty = any |

**Response:** no `data`. Read id and token from the list.

### POST /api/v1/federation/share/update

Same fields with `id` and without `nodeId`. Send all of them: those left out are emptied.

### POST /api/v1/federation/share/delete

What the other panel built with the server stops working.

**Request:**
```json
{"id": 1}
```

### POST /api/v1/federation/share/reset-flow

Set `currentFlow` to zero.

**Request:**
```json
{"id": 1}
```

## On the Panel That Uses It

### POST /api/v1/federation/node/import

**Request:**
```json
{
  "remoteUrl": "https://panel-a.example.com",
  "token": "d98ea648ec7a..."
}
```

The server appears in `node/list` with `isRemote: 1`, named by the other panel with ` (Remote)` behind it.

### POST /api/v1/federation/share/remote-usage/list

Imported servers with their limits, used traffic (`currentFlow`), ports and the tunnels on them. `syncError` tells why a panel could not be asked.

**Request:** `{}`

---

## Workflow: Share a Server with Another Panel

**On the sharing panel (Panel A):**

```bash
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/federation/share/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"name": "Share-HK", "nodeId": 1, "portRangeStart": 10000, "portRangeEnd": 20000}' | jq -r '.msg'

curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/federation/share/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' | jq -r '.data[] | select(.name == "Share-HK") | .token'
```

**On the receiving panel (Panel B):**

```bash
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/federation/node/import" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"remoteUrl": "https://panel-a.example.com", "token": "d98ea648ec7a..."}'

# Use it in tunnels like an own server
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/tunnel/create" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"name": "Over panel A", "type": 2, "inNodeId": [{"nodeId": 1}], "outNodeId": [{"nodeId": 2}]}'
```
