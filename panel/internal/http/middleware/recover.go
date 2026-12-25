package middleware

import (
	"log"
	"net/http"
	"runtime/debug"

	"go-backend/internal/http/response"
)

// Recover answers a request whose handler broke down, and logs where.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec) // meant to end the connection
			}
			log.Printf("panic in %s %s: %v\n%s", r.Method, logRoute(r), rec, debug.Stack())
			response.WriteJSON(w, response.Err(-2, "面板内部错误，详情见面板日志"))
		}()
		next.ServeHTTP(w, r)
	})
}
