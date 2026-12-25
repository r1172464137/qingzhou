# Backup & Restore API

## POST /api/v1/backup/export

**Request:**
```json
{"types": ["users", "nodes", "inbounds"]}
```

Without `types` everything is exported.

| Type | Contains |
|------|----------|
| `users` | Administrators and members |
| `nodes` | Servers, own and imported, with their service monitors and the shares with other panels |
| `tunnels` | Tunnels |
| `forwards` | Forwarding rules with their ports |
| `inbounds` | Kernels, nodes, relay lines, node groups, templates, subscriptions, policies |
| `configs` | Settings, without credentials |
| `userTunnels`, `speedLimits`, `tunnelGroups`, `userGroups`, `permissions` | Leftovers of older versions, needed to restore forwarding counters |

**Response:** the backup itself, not wrapped in an envelope. Parts without content are missing.

```json
{
  "version": "1.0",
  "exportedAt": 1706659200000,
  "users": [...],
  "nodes": [...],
  "tunnels": [...],
  "forwards": [...],
  "configs": {...},
  "inbounds": {"kernels": [...], "inbounds": [...], "nodeGroups": [...], "subscriptions": [...], "routePolicies": [...]}
}
```

An error does come as an envelope with `code` and `msg`: check for `version` before you keep the file.

⚠️ The file holds server secrets, password hashes, share tokens and subscription links.

## POST /api/v1/backup/import

`/api/v1/backup/restore` is the same.

**Request:** a backup with `types` added. Without `types` the answer is `请选择要导入的数据类型`.

```json
{
  "types": ["users", "nodes", "inbounds"],
  "version": "1.0",
  "exportedAt": 1706659200000,
  "users": [...],
  "nodes": [...],
  "inbounds": {...}
}
```

**Import Behavior:**
- Records are merged: same id → replaced, new id → created, others stay. Subscriptions are matched by their link, shares by their token
- All or nothing: a conflict cancels the whole import and `msg` names it
- Members' subscriptions and policies need `users`, `nodes` and `inbounds` together
- Importing `users` ends all sessions, the one in use too: sign in again

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "data": {
    "usersImported": 5,
    "nodesImported": 3,
    "tunnelsImported": 1,
    "forwardsImported": 10,
    "configsImported": 4,
    "inboundsImported": 6,
    "subscriptionsImported": 8
  }
}
```

---

## Workflow: Full System Backup

```bash
FILE="backup-$(date +%Y%m%d).json"
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/backup/export" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}' > "$FILE"
chmod 600 "$FILE"
jq -e '.version' "$FILE" > /dev/null || jq -r '.msg' "$FILE"
```

## Workflow: Restore from Backup

```bash
jq '. + {types: ["users","nodes","tunnels","forwards","userTunnels","speedLimits","tunnelGroups","userGroups","permissions","configs","inbounds"]}' backup-20260226.json |
curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/backup/import" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d @- | jq '{code, msg, data}'
```

Export the present state first: an import cannot be undone.

## Workflow: Migrate to New Panel

1. Export everything on the old panel
2. Import it on the new one as above, then sign in with an account of the old panel
3. Set `ip` to the new address with [config/update](config.md) and run the install command again on the servers that cannot reach the panel under the old address
