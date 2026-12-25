# Authentication API

## POST /api/v1/user/login

Authenticate and obtain JWT token.

**Request:**
```json
{
  "username": "admin",
  "password": "secret",
  "captchaId": "only-when-captcha-is-on"
}
```

**Response:**
```json
{
  "code": 0,
  "msg": "操作成功",
  "data": {
    "token": "eyJhbGciOiJIbWFj...",
    "name": "admin",
    "role_id": 0,
    "requirePasswordChange": false
  },
  "ts": 1706659200000
}
```

**Response Fields:**

| Field | Type | Description |
|-------|------|-------------|
| token | string | JWT token for subsequent requests |
| name | string | User name of the account |
| role_id | number | 0 = administrator, 2 = member |
| requirePasswordChange | boolean | The account still has the default password |

User names are case-sensitive here. After ten wrong passwords for one account from the same address the answer is `code` 429 for up to ten minutes.

A panel with captcha or without password sign-in for administrators cannot be used this way. `POST /api/v1/user/login/methods` with `{}` tells:

```json
{"code": 0, "data": {"captcha": false, "github": false, "passkey": false, "password": true}}
```

## JWT Token Details

**Lifetime:** 7 days. Signing out ends the token it is called with. Changing the name or password of an account, switching it off, and restoring accounts from a backup end all its tokens at once.

**Token Claims:**
```json
{
  "jti": "Q7M2K9XW4T6HZB3NRVYCJD5FPA",
  "sub": "1",
  "user": "admin",
  "name": "admin",
  "role_id": 0,
  "iat": 1706659200,
  "iat_ms": 1706659200000,
  "exp": 1707264000
}
```

## Token Usage

Include the token in all authenticated requests:

```bash
curl -X POST "${QINGZHOU_BASE_URL}/api/v1/node/list" \
  -H "Authorization: ${TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{}'
```

⚠️ **CRITICAL: Do NOT add "Bearer " prefix!**

```
✅ Correct:   Authorization: eyJhbGciOiJIbWFj...
❌ Incorrect: Authorization: Bearer eyJhbGciOiJIbWFj...
```

## POST /api/v1/user/updatePassword

Change the name and password of the account that is signed in. All four fields are needed: send the present name to keep it. For other accounts see [members](members.md).

**Request:**
```json
{
  "newUsername": "admin",
  "currentPassword": "current-password",
  "newPassword": "new-password",
  "confirmPassword": "new-password"
}
```

Names have 3–20 characters, passwords 6–20. The token stops working: sign in again.

## POST /api/v1/user/logout

End the session the token belongs to; send `{}`. Other tokens of the account keep working.

## What Members Can Call

A token with `role_id` 2 gets `code` 403 everywhere but here:

| Endpoint | Request | Answer |
|----------|---------|--------|
| `/api/v1/user/subscription/list` | `{}` | Array of the own subscriptions: `id`, `name`, `path`, `status` (`ok`, `disabled`, `expired`, `over_quota`), `expireTime`, `trafficLimit`, `uploadBytes`, `downloadBytes`, `nextResetTime` |
| `/api/v1/user/subscription/traffic` | `{"id": 2, "range": "day", "tzOffset": 480}` | See [traffic statistics](subscriptions.md#traffic-statistics) |
| `/api/v1/user/subscription/reset` | `{"id": 2}` | New link and credentials, the old ones stop working |
| `/api/v1/user/updatePassword` | see above | |
| `/api/v1/user/logout` | `{}` | |
