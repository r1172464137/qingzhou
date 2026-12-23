# GO-GOST/X API KNOWLEDGE BASE

**Generated:** Fri Mar 20 2026
**Commit:** f45f960
**Branch:** main
**Tag:** 2.1.9-beta6

## OVERVIEW
Gin-based management API for reading/writing config and controlling services at runtime.

## WHERE TO LOOK
| Task | Location | Notes |
|------|----------|-------|
| Route registration | `agent/x/api/api.go` | `Register(*gin.Engine, *Options)` |
| Auth gating | `agent/x/api/middleware.go` | Drops non-BasicAuth requests; optional auther check |
| Service CRUD + pause/resume | `agent/x/api/config_service.go` | Uses registry + `config.OnUpdate(...)` |
| Swagger spec | `agent/x/api/swagger.yaml` | Served at `/docs` via embedded FS |

## CONVENTIONS
- CORS is `AllowAllOrigins: true` (see `agent/x/api/api.go`).
- Requests without a valid Basic `Authorization` header are silently dropped (connection hijack + close) by `GlobalInterceptor()`.
- Many operations mutate the in-memory config via `config.OnUpdate(...)` after starting/stopping services.

## COMMANDS
```bash
cd agent/x
go test ./...
```
