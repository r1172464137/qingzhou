# GO-GOST/X LISTENERS KNOWLEDGE BASE

**Generated:** Fri Mar 20 2026
**Commit:** f45f960
**Branch:** main
**Tag:** 2.1.9-beta6

## OVERVIEW
Inbound listeners (transport-level accept loops) used by services defined in the GOST config.

## STRUCTURE
```
agent/x/listener/
├── tcp/      # listener.go + metadata.go
├── udp/
├── tls/
├── ws/
├── quic/
├── redirect/ # tcp/ + udp/
├── tun/      # TUN device listener
├── tap/      # TAP device listener
└── ...
```

## WHERE TO LOOK
| Task | Location | Notes |
|------|----------|-------|
| Listener registry | `agent/x/listener/` | One subdir per transport |
| TCP baseline | `agent/x/listener/tcp/listener.go` | Reference for other transports |
| Redirect listeners | `agent/x/listener/redirect/` | Per-protocol accept + redirect |
| TUN/TAP | `agent/x/listener/tun/`, `agent/x/listener/tap/` | Virtual interface listeners |

## CONVENTIONS
- Listener implementations typically live in `listener.go` with a paired `metadata.go` (e.g. `agent/x/listener/tcp/`).

## COMMANDS
```bash
cd agent/x
go test ./...
```
