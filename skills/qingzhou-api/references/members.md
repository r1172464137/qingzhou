# Member Management API

Accounts (用户管理): administrators and members. A member signs in to see the own subscriptions, nothing else. All endpoints need an administrator.

## POST /api/v1/member/list

**Request:** `{}`

**Response:**
```json
{
  "code": 0,
  "data": {
    "items": [
      {"id": 1, "username": "admin", "roleId": 0, "enabled": true, "subscriptionIds": []},
      {"id": 2, "username": "alice", "roleId": 2, "enabled": true, "subscriptionIds": [2]}
    ],
    "selfId": 1,
    "adminPasswordDisabled": false
  }
}
```

`roleId` is `0` for an administrator, `2` for a member. `selfId` is the account you are signed in with.

## POST /api/v1/member/create

**Request:**
```json
{"username": "alice", "password": "first-password", "roleId": 2}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| username | string | Yes | 3–20 characters. Names that differ only in case count as the same |
| password | string | Yes | 6–20 characters |
| roleId | number | No | `2` = member (default), `0` = administrator. Cannot be changed later |
| subscriptionIds | number[] | No | Unassigned subscriptions to give to a member. They get a new link |

**Response:**
```json
{"code": 0, "msg": "操作成功", "data": {"id": 3}}
```

To create a subscription for the account, see [subscriptions](subscriptions.md#post-apiv1subscriptionsave).

## POST /api/v1/member/update

Rename an account, set a new password, switch it off or on. Not for the own account, see [updatePassword](auth.md#post-apiv1userupdatepassword).

⚠️ `enabled` and `subscriptionIds` are always needed and are the new state: a subscription missing from the list is taken away and gets a new link. Take both from `member/list`.

**Rename:**
```json
{"id": 2, "username": "alice2", "enabled": true, "subscriptionIds": [2]}
```

**New password:**
```json
{"id": 2, "password": "new-password", "enabled": true, "subscriptionIds": [2]}
```

**Switch off:** takes all subscriptions away and replaces their links, which cannot be undone. Switching on again does not bring them back.
```json
{"id": 2, "enabled": false, "subscriptionIds": []}
```

Add `"original": {"enabled": true, "subscriptionIds": [2]}` with what you read before, and the answer is `code` 409 when somebody else changed the account meanwhile.

Each of these ends the sessions of the account.

## POST /api/v1/member/delete

Only for an account without subscriptions, policy and forwarding rules. Otherwise `msg` names what has to go first:

| In the way | How to remove it |
|------------|------------------|
| Subscriptions | Unassign or delete them, see [subscriptions](subscriptions.md) |
| Policy | `route-policy/assign` with `policyId` 0, see [policies](policies.md) |
| Forwarding rules | [forward/delete](forwards.md), or switch the account off instead |

The own account and the last administrator stay.

**Request:**
```json
{"id": 2}
```

## Example: New Member with a Subscription

```bash
api() {
  curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/$1" \
    -H "Authorization: ${TOKEN}" -H "Content-Type: application/json" -d "$2"
}

GROUP=$(api subscription/group/list '{}' | jq '.data.items[0].id')
ID=$(api member/create '{"username":"alice","password":"first-password"}' | jq '.data.id')

# 100 GB a month, starting anew on the 1st
api subscription/save "{\"name\":\"alice\",\"groupIds\":[${GROUP}],\"assignTo\":${ID},\"trafficLimit\":107374182400,\"resetDay\":1}" |
  jq -r --arg base "$QINGZHOU_BASE_URL" '$base + .data.path'
```
