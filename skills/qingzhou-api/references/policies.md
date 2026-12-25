# Routing Policy API

A policy (策略) decides on the servers where the traffic of its members goes: the first rule that matches, else the default exit. An account has one policy or none. Without one, the settings of the node count. All endpoints need an administrator.

## POST /api/v1/route-policy/list

**Request:** `{}`

**Response:** `data` is the array of policies:
```json
{
  "code": 0,
  "data": [
    {
      "id": 1,
      "name": "Everyday",
      "outboundId": 0,
      "splitRules": [
        {"categories": ["openai"], "memberScope": "all", "inboundScope": "all", "action": "proxy", "outboundId": 4}
      ],
      "memberIds": [2],
      "updatedTime": 1706659200000
    }
  ]
}
```

`outboundId` is the default exit: `0` = directly from the server the member is connected to, otherwise the id of a node from `inbound/list`. `exitProblems` appears when an exit cannot carry traffic now, `overridden` lists nodes whose own exit the policy replaces.

## POST /api/v1/route-policy/assign

Give one account another policy in one step, or none with `policyId` 0.

**Request:**
```json
{"userId": 2, "policyId": 1, "confirmRemoval": false}
```

When rules of the old policy were made for this account, the answer is `解除分配将影响第 … 条指定成员规则，请确认后重试`. Tell the user which rules those are, and send `"confirmRemoval": true` after a yes: the account is taken out of these rules, and a rule for nobody else is deleted.

**Response:** no `data`

## POST /api/v1/route-policy/save

**Create:**
```json
{
  "name": "Everyday",
  "outboundId": 0,
  "memberIds": [2, 3],
  "splitRules": [
    {"categories": ["openai", "anthropic"], "action": "proxy", "outboundId": 4},
    {"domains": ["example.com"], "fullDomains": ["docs.example.org"], "action": "direct"},
    {"allTargets": true, "network": "udp", "ports": "443", "action": "block"}
  ]
}
```

**Change:** the whole policy with `id`, and `updatedTime` as you read it (`code` 409 when it is outdated). ⚠️ Rules and members left out are removed. For one member use `assign`.

**Response:** `{"code": 0, "data": {"id": 1, "updatedTime": 1706659200000}}`

An account that has another policy is refused, and so is an exit that is switched off. When a server does not accept the result, nothing is saved and `msg` gives its reason.

### Rules

One of the targets has to match, and all of the conditions.

| Target | Matches |
|--------|---------|
| categories | `netflix`, `disney`, `youtube`, `hbo`, `primevideo`, `spotify`, `tiktok`, `openai`, `anthropic`, `gemini`, `google`, `telegram`, `ads`, `bt` (downloads), `cn` (sites and addresses in China) |
| domains | The domain and everything below it |
| fullDomains | Exactly this name |
| keywords | Names that contain it |
| regexps | Names by regular expression |
| geosite, geoip | Lists of the server's rule files, e.g. `google@cn`, `jp` |
| ips | Addresses and networks, e.g. `192.0.2.0/24` |
| allTargets | `true` = everything. Needs a condition besides members |

| Condition | Values |
|-----------|--------|
| memberScope, memberIds | `"selected"` and some members of the policy, default all |
| inboundScope, inboundIds | `"selected"` and the nodes the member is connected to, default all |
| network | `tcp` or `udp` |
| ports | Target ports, e.g. `443` or `25,465,8000-8100` |
| protocols | `http`, `tls`, `quic`, `bittorrent` |
| sources, sourcePorts | Where the connection comes from |

`action` is `direct`, `block` or `proxy`. `proxy` needs `outboundId`. `disabled` true keeps a rule without using it, `remark` is a note.

Order matters: put exceptions first. A rule that never gets its turn is refused with the number of the one that covers it.

## POST /api/v1/route-policy/targets

Sort pasted lines into the fields above, without saving anything.

**Request:**
```json
{"text": "openai.com\nfull:docs.example.com\n1.1.1.0/24"}
```

**Response `data`:**
```json
{
  "targets": {"domains": ["openai.com"], "fullDomains": ["docs.example.com"], "ips": ["1.1.1.0/24"], "action": ""},
  "lines": ["domain:openai.com", "full:docs.example.com", "1.1.1.0/24"],
  "changes": [], "errors": [], "count": 3
}
```

## POST /api/v1/route-policy/inspect

Which rule a connection would hit. `rules` are those to try, saved or not, `id` is the policy of the member.

**Request:**
```json
{
  "id": 1,
  "rules": [{"categories": ["openai"], "action": "proxy", "outboundId": 4}],
  "trial": {"memberId": 2, "inboundId": 2, "target": "openai.com", "network": "tcp"}
}
```

`data.hits` lists the rules by `position`, starting at 1. With `possible` true it depends on the server's rule files.

`POST /api/v1/route-policy/entries` with `{}` tells for each node whether policies work there (`eligible`, else `reason`) and which accounts use it.

## POST /api/v1/route-policy/delete

Only without members: assign them elsewhere first.

**Request:**
```json
{"id": 1}
```

## Example: Send One Member's AI Traffic over Another Node

```bash
api() {
  curl -s -X POST "${QINGZHOU_BASE_URL}/api/v1/$1" \
    -H "Authorization: ${TOKEN}" -H "Content-Type: application/json" -d "$2"
}

EXIT=$(api inbound/list '{}' | jq '.data[] | select(.name == "SG exit") | .id')
ALICE=$(api member/list '{}' | jq '.data.items[] | select(.username == "alice") | .id')

POLICY=$(api route-policy/save "{\"name\":\"AI over SG\",\"outboundId\":0,\"memberIds\":[],\"splitRules\":[{\"categories\":[\"openai\",\"anthropic\"],\"action\":\"proxy\",\"outboundId\":${EXIT}}]}" | jq '.data.id')
api route-policy/assign "{\"userId\":${ALICE},\"policyId\":${POLICY},\"confirmRemoval\":false}" | jq -r '.msg'
```
