# Error Codes & Handling

## Response Code Field

| code | Meaning | Action |
|------|---------|--------|
| `0` | Success | Use `data` field. A `msg` other than `操作成功` is a warning: saved, but some servers do not have it yet |
| `-1` | Business error | Show `msg` to user |
| `-2` | Server/DB error, or a server refused or did not answer | Show `msg`, retry once at most |
| `401` | Unauthorized | Token expired, wrong or ended by a change of the account: re-login |
| `403` | Forbidden | Need an administrator |
| `409` | Changed by somebody else meanwhile | Read again, compare, retry |
| `429` | Too many wrong passwords | Wait as long as `msg` says |
| `500` | Request body incomplete (sign-in, backup) | Check request body format |

HTTP status is 200 for all of these. HTTP 404 with the text `404 page not found` is no envelope: the address does not exist, or the backend runs without `QINGZHOU_PLAIN_API=1`.

## Common Error Messages (Chinese)

| msg | Cause | Solution |
|-----|-------|----------|
| 账号或密码错误 | Wrong credentials | Check username/password |
| 账号被停用 | Account switched off | Use another account |
| 已禁止密码登录，请使用 GitHub 或通行证密钥登录 | Password sign-in is off for administrators | Cannot be used from here, tell the user |
| 未登录或token已过期 / 无效的token或token已过期 | No token, expired, or sent with `Bearer` | Re-login, check the header |
| 仅管理员可操作 | Token of a member | Use an administrator account (`role_id` 0) |
| 请求参数错误 / Invalid JSON | Field missing, of the wrong type or unknown | Compare with the reference, unknown fields are refused |
| 用户名已存在 | Taken, also when only the case differs | Choose different username |
| 入口不能为空 / 出口不能为空 | Tunnel servers sent as numbers | Send `[{"nodeId": 1}]` |
| 部分服务器不在线 | A server of the tunnel is offline | Check status, run install command |
| 服务器不在线 | Agent not connected | Same |
| 请先在「系统设置 → 基本」填写面板后端地址 | Setting `ip` is empty | See [config](config.md) |
| 隧道「…」还在使用这台服务器，请先更换或删除隧道 | Server in use | Change or delete the tunnel first |
| 「…」正在使用中，… | Node is the exit of another node or a policy | Change what uses it first |
| 订阅已变更，请刷新后重试 | `expectedTime` or `userId` is outdated | Read the subscription again |

## Error Handling Pattern

### JavaScript/TypeScript

```typescript
async function callApi<T>(endpoint: string, data: object = {}, retry = true): Promise<T> {
  if (!TOKEN) TOKEN = await login();
  const res = await fetch(`${BASE_URL}${endpoint}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "Authorization": TOKEN },
    body: JSON.stringify(data),
  });
  if (res.status === 404) throw new Error("接口不存在，或面板没有打开 QINGZHOU_PLAIN_API");
  const result = await res.json();

  if (result.code === 401 && retry) {
    TOKEN = undefined;
    return callApi(endpoint, data, false);
  }
  if (result.code !== 0) throw new Error(result.msg);
  if (result.msg !== "操作成功") console.warn(result.msg);
  return result.data;
}
```

### Bash

```bash
call_api() {
  local response
  response=$(curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/$1" \
    -H "Authorization: ${TOKEN}" \
    -H "Content-Type: application/json" \
    -d "$2")
  if [ "$(echo "$response" | jq -r '.code' 2>/dev/null)" != "0" ]; then
    echo "Error: $(echo "$response" | jq -r '.msg' 2>/dev/null || echo "$response")" >&2
    return 1
  fi
  echo "$response" | jq '.data'
}

call_api node/list '{}'
```

Python: see the client in [http-client](examples/http-client.md#python).

## Batch Calls

`batch-*` calls answer `code` 0 even when some or all items failed. Look at the counts:

```json
{"successCount": 2, "failCount": 1, "failures": [{"id": 99, "reason": "转发不存在"}]}
```
