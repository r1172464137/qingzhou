# AGENTS

Qingzhou — traffic forwarding panel: Go admin API + Vite/React UI + Go agent.

## Structure

| Dir | Role | Entry |
|-----|------|-------|
| `panel/` | Admin API (GORM + SQLite/PG, net/http) | `cmd/paneld/main.go` |
| `agent/` | Forwarding agent (forked GOST) | `main.go` |
| `agent/x/` | Protocol handlers/dialers/listeners (own module) | — |
| `web/` | React dashboard (shadcn bridge + Tailwind v4) | `src/App.tsx` |
| `web/src/status-theme/` | Built-in status page theme (separate Vite build, served by the backend at `/status/`) | `main.tsx` |
| `panel/internal/statustheme/` | Status page theme host: embedded default theme, install/serve `theme.tar.gz` | `theme.go` |
| `deploy/` | Release scripts and Compose templates | `panel/`, `agent/` |
| `tests/` | Installer and end-to-end checks | `install/`, `e2e/` |
| `design/` | Project specifications and implementation plans | `specs/`, `plans/` |
| `doc/` | User docs (VitePress, deployed to GitHub Pages) | `.vitepress/config.mts` |

`agent/go.mod` uses `replace github.com/go-gost/x => ./x`.

## Commands

```bash
# Backend
(cd panel && go run ./cmd/paneld)        # SERVER_ADDR defaults to :6365
(cd panel && make build)                # standalone backend: ./paneld
(cd panel && make panel)                # complete panel: ./qingzhou
(cd panel && go test ./...)

# Frontend
(cd web && pnpm install)
(cd web && pnpm run dev)             # host 0.0.0.0:3000
(cd web && pnpm run build)           # tsc && vite build
(cd web && pnpm run lint)            # eslint --fix (no typecheck command)
(cd web && pnpm run dev:status-theme) # status theme at :3001/status/, /api -> :6365
(cd panel && make status-theme)            # build the default theme into the embed dir

# Agent
(cd agent && go run .)

# Docs
(cd doc && npm ci && npm run dev)            # npm run build -> doc/.vitepress/dist
```

## Conventions

- **Auth**: raw JWT in `Authorization` header — **no `Bearer` prefix** (both frontend and backend).
- **API envelope**: all responses `{code, msg, data, ts}` (code 0 = success).
- **API transport**: the panel's pages only talk to `/gw`, sealed (`panel/internal/http/gateway`, `web/src/api/gateway.ts`; both sides change together). Other `/api/v1/*` addresses answer 404 from outside, except the ones `panelOnly` in `panel/internal/http/router.go` leaves open: add an endpoint there when agents, subscription clients, other panels or the status page call it. To read the traffic while debugging, set `QINGZHOU_PLAIN_API=1` (backend) and `VITE_PLAIN_API=1` (frontend).
- **Live kernel changes**: the agent passes changes of members, routes and single entries to a running Xray (`agent/x/kernel/xray_live.go`) instead of restarting it. Keep the tags in generated configurations stable: a renamed inbound or outbound drops its connections.
- **Frontend UI**: import from `src/shadcn-bridge/heroui/*`, never `@heroui/*` or `@nextui-org/*`.
- **Tailwind theme**: `globals.css` must import `tailwind-theme.pcss` or semantic classes break.
- **Backend DB**: handlers use Repository methods, never `repo.DB()` directly.
- **GORM models**: always define `TableName()` (GORM pluralizes by default).
- **GORM tags**: no `type:jsonb` or `type:serial` (SQLite incompatible).
- **Commits**: no `Co-Authored-By: Claude …` trailer — the owner doesn't want Claude listed as a contributor. Commit as the owner (set the repo's `user.name` / `user.email` to the owner's GitHub identity first; a Claude author makes GitHub add the co-author line back on squash merge).
- **Go versions**: `go.mod` says 1.25.0 for all three modules; CI and the Docker images build with Go 1.25.

## Releases

Increment the patch for fixes (0.1.1, 0.1.2), the minor for small updates (0.2.0) and the major for major updates (1.0.0). Use the intended release version throughout development. Run `bash .github/scripts/version.sh 0.2.1-alpha.1 --set` at kickoff, `0.2.1-beta.1` for review and testing, and `0.2.1` after tests and review pass. For each target version, start alpha and beta independently at 1. Increment a stage number only after publishing its previous number on GitHub Releases. Internal builds, reviews, retries and drafts keep the same number. Tags have no v prefix. Alpha and beta are prereleases and never update latest.

- From the repository root, `bash .github/scripts/package-panel.sh VERSION` produces the frontend zip and Linux amd64/arm64 backend (`qingzhou-backend-<version>-linux-<arch>.tar.gz`) and panel (`qingzhou-<version>-linux-<arch>.tar.gz`) archives. Run `bash .github/scripts/check-panel.sh VERSION` with QEMU registered. The Go frontend image keeps the two-service upgrade path. The `qingzhou` image serves the same UI in-process.

- Before triggering a release (`docker-build.yml`, input `version`), add a `## <version>` section to `doc/changelog.md` (Chinese, user-facing, date line under the heading, a **升级** line when node agents must be upgraded) and merge it: the release notes take that section, falling back to the commit list since the previous tag (`.github/scripts/release-notes.sh`).

## Anti-patterns

- `deploy/agent/install.sh` / `deploy/panel/panel_install.sh`: `REPO` must stay `r1172464137/qingzhou` (this repo is independent of upstream; don't sync it back). The release job rewrites `REPO`, the version and `PINNED_VERSION` in the release copies, so don't hand-edit those for a release.
- Don't edit `agent/x/internal/util/grpc/proto/*.pb.go` (generated).
- Don't add frontend tests (no Vitest/Jest configured).
- Don't reintroduce `@heroui/*` or `@nextui-org/*` packages.

## Testing

- Backend: `(cd panel && go test ./...)` — includes contract tests in `tests/contract/`.
- What concerns several servers (exits, relays, allowlists, members) is tested with fake agents that keep what the panel sent them: `newFleet` / `newCompany` in `panel/internal/http/handler/fleet_test.go`; `expectFresh` compares it with what the panel would send now. `nftFleet` in `nftables_server_test.go` does the same for servers in nftables mode.
- Frontend: no test infrastructure.
- Whole system: `tests/fleet/run.sh` — panel, agents, real clients and pages in containers, about five minutes (see its README). Not part of CI.
- CI runs `gofmt -l`, `go vet` and `go test ./...` on `panel`, `eslint .` on the frontend, builds all three panel images (amd64, not pushed) and checks the UI, API and built-in status theme, plus one PostgreSQL contract test (env var `QINGZHOU_POSTGRES_TEST_DSN`).

## Build quirks

- `web` uses `rolldown-vite` (Rust bundler), not standard Vite.
- `vite.config.ts`: PWA via `vite-plugin-pwa`; build uses default minify and treeshake, no sourcemaps.
- The backend image is built from the repo root (`docker build -f panel/Dockerfile .`, ignore file `panel/Dockerfile.dockerignore`): a Node stage builds the status theme, which `go:embed` picks up from `internal/statustheme/builtin/dist` (git-ignored; a plain `go build` serves a "not built" notice at `/status/`).
- The panel images set `QINGZHOU_CONTAINER=1`: there the container's own networks count as proxies whose `X-Forwarded-For` is believed (`trustedProxies` in `internal/http/handler/federation_auth.go`). Elsewhere only this machine and `QINGZHOU_TRUSTED_PROXIES` do.
- SQLite: existing `node` / `tunnel` / `forward` tables are not AutoMigrated; `prepareSQLiteLegacyColumns` adds any model field missing from them. The panel has a single connection to it; statistics that read a lot use `Repository.statsDB`, so that nobody waits for them.
- CI builds `agent` with `CGO_ENABLED=0` then compresses with UPX `--best --lzma`.
- The release also pushes the node agent image `ghcr.io/<owner>/qingzhou-agent` from `agent/docker/` (same UPX binaries). In the container (`QINGZHOU_AGENT_CONTAINER=1`) there is no systemd: upgrade/rollback swap the running agent binary (`/etc/qingzhou-agent/qingzhou-agent`) and stop the agent so the restart policy brings it back.
