package httpserver

import (
	"io"
	"net/http"
	"path"
	"strings"

	"go-backend/internal/http/gateway"
	"go-backend/internal/http/handler"
	"go-backend/internal/http/middleware"
)

type Options struct {
	// PlainAPI also answers the panel's own API as plain HTTP, for scripts
	// and debugging. Otherwise only the gateway reaches it.
	PlainAPI bool
}

func NewRouter(h *handler.Handler, jwtSecret string, opts Options) http.Handler {
	mux := http.NewServeMux()
	h.Register(mux)
	mux.Handle("/system-info", h.WebSocketHandler())

	wrapped := middleware.Recover(mux)
	wrapped = middleware.JWT(middleware.AuthOptions{JWTSecret: jwtSecret, GetUserAuthState: h.GetUserAuthState})(wrapped)
	wrapped = middleware.RequestLog(wrapped)

	sealed := gateway.New(wrapped)
	hidden := middleware.RequestLog(http.NotFoundHandler())
	return middleware.CORS(readWholeRequest(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == gateway.Path:
			sealed.ServeHTTP(w, r)
		case !opts.PlainAPI && panelOnly(r):
			hidden.ServeHTTP(w, r)
		default:
			wrapped.ServeHTTP(w, r)
		}
	})))
}

// readWholeRequest reads what a handler has left of a request. When the
// connection is to be closed, Go does so with that unread, and the reset cuts
// off a long answer.
func readWholeRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if r.Close && r.ContentLength != 0 {
			_, _ = io.CopyN(io.Discard, r.Body, 256<<10)
		}
	})
}

// panelOnly reports whether only the panel's own pages call this address.
// Agents, subscription clients, other panels and the status page do not
// speak the gateway's protocol, so what they call stays reachable.
func panelOnly(r *http.Request) bool {
	p := path.Clean("/" + r.URL.Path)
	switch {
	case p == "/system-info":
		return r.URL.Query().Get("type") != "1" // 1 is an agent
	case p != "/api" && !strings.HasPrefix(p, "/api/"):
		return false
	case strings.HasPrefix(p, "/api/v1/open_api/"),
		p == "/api/v1/public/bootstrap", // name and pictures for the status page
		p == "/api/v1/public/status",
		strings.HasPrefix(p, "/api/v1/public/status/"),
		p == "/api/v1/federation/connect",
		p == "/api/v1/federation/tunnel/create",
		strings.HasPrefix(p, "/api/v1/federation/runtime/"):
		return false
	default:
		return true
	}
}
