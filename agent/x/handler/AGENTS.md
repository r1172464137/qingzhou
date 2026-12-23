# GO-GOST/X HANDLERS KNOWLEDGE BASE

**Generated:** Fri Mar 20 2026
**Commit:** f45f960
**Branch:** main
**Tag:** 2.1.9-beta6

## OVERVIEW
Protocol handlers (server-side request handling) used by services defined in the GOST config.

## STRUCTURE
```
agent/x/handler/
├── http/     # handler.go + metadata.go (+ udp.go)
├── socks/    # SOCKS variants
├── tunnel/   # Tunnel forwarding
├── relay/    # Relay forwarding
├── redirect/ # TCP/UDP redirect handlers
├── router/   # Routing/association entrypoints
└── ...
```

## WHERE TO LOOK
| Task | Location | Notes |
|------|----------|-------|
| Find a protocol handler | `agent/x/handler/` | Subdir per protocol (`http`, `socks`, `tunnel`, ...) |
| HTTP specifics | `agent/x/handler/http/handler.go` | Implements HTTP proxy behavior |
| SOCKS specifics | `agent/x/handler/socks/` | v4/v5 implementations |

## CONVENTIONS
- Handler implementations typically live in `handler.go` with a paired `metadata.go` (e.g. `agent/x/handler/http/`).

## COMMANDS
```bash
cd agent/x
go test ./...
```
