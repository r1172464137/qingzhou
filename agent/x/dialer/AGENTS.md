# GO-GOST/X DIALERS KNOWLEDGE BASE

**Generated:** Fri Mar 20 2026
**Commit:** f45f960
**Branch:** main
**Tag:** 2.1.9-beta6

## OVERVIEW
Outbound dialers (client-side connection establishment) used by connectors/handlers.

## STRUCTURE
```
agent/x/dialer/
├── direct/   # Baseline dialer
├── tcp/
├── udp/
├── tls/
├── ws/
├── quic/
├── http2/
├── http3/
├── ssh/
├── wg/       # WireGuard dialer
└── ...
```

## WHERE TO LOOK
| Task | Location | Notes |
|------|----------|-------|
| Pick a dialer | `agent/x/dialer/` | One subdir per transport |
| TCP baseline | `agent/x/dialer/tcp/dialer.go` | Reference implementation |

## CONVENTIONS
- Dialer implementations typically live in `dialer.go` with a paired `metadata.go` (e.g. `agent/x/dialer/tcp/`).

## COMMANDS
```bash
cd agent/x
go test ./...
```
