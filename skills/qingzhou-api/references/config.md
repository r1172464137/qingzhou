# System Configuration API

Panel-wide settings. All values are strings.

## POST /api/v1/config/list

All settings that were ever saved. Missing keys have their default.

**Request:** `{}`

**Response:**
```json
{
  "code": 0,
  "data": {
    "app_name": "青舟",
    "ip": "panel.example.com",
    "hide_footer_brand": "false"
  }
}
```

The answer contains secrets such as `cloudflare_secret_key`. Do not repeat them to the user.

## POST /api/v1/config/get

One setting.

**Request:**
```json
{"name": "app_name"}
```

**Response:**
```json
{
  "code": 0,
  "data": {"id": 1, "name": "app_name", "value": "青舟", "time": 1706659200000}
}
```

Without a token only the names and pictures of the sign-in page can be read (`app_name`, `app_logo`, `app_favicon`, `app_bg_image`, `cloudflare_site_key` and a few more). Others answer `code` 401. A setting that was never saved answers `code` -1, `配置不存在`.

## POST /api/v1/config/update

Change several settings. Only send the keys to change.

**Request:**
```json
{
  "app_name": "Company Panel",
  "notify_daily_hour": "9"
}
```

**Response:**
```json
{"code": 0, "msg": "操作成功"}
```

An unknown key is saved without an error and does nothing, so check the spelling.

## POST /api/v1/config/update-single

Change one setting.

**Request:**
```json
{"name": "app_name", "value": "Company Panel"}
```

---

## Common Configuration Keys

| Key | Description | Example |
|-----|-------------|---------|
| `app_name` | Panel display name | `"Company Panel"` |
| `ip` | Address the agents connect to (面板后端地址), needed for install commands | `"https://panel.example.com"` |
| `panel_domain` | Domain other panels know this one by | `"panel.example.com"` |
| `captcha_enabled` | Cloudflare Turnstile at sign-in, needs both keys below | `"true"` or `"false"` |
| `cloudflare_site_key`, `cloudflare_secret_key` | Turnstile keys | `"0x4..."` |
| `monitor_retention_days` | Days to keep monitoring details | `"7"` |
| `notify_enabled` | Send notifications | `"true"` or `"false"` |
| `notify_webhook_url` | Where to send them | `"https://hooks.example.com/x"` |
| `notify_telegram_bot_token`, `notify_telegram_chat_id` | Telegram instead of or besides a webhook | |
| `notify_events` | Comma-separated events, empty = all: `node_offline`, `inbound_down`, `latency_bad`, `route_change`, `kernel_error`, `node_expiry`, `user_quota`, `backup_failed`, `daily_report` | `"node_offline,user_quota"` |
| `notify_daily_hour` | Hour of the daily summary, 0–23 | `"9"` |

⚠️ Turning on captcha locks this skill out: it cannot solve one.

## POST /api/v1/notify/test

Send a test message. Empty fields use the saved settings.

**Request:**
```json
{"webhookUrl": "", "telegramToken": "", "telegramChatId": ""}
```
