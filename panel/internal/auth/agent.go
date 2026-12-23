package auth

import (
	"net/http"
	"os"
	"strings"
)

// AgentSecret accepts URL credentials only for agents installed before 0.3.0.
func AgentSecret(r *http.Request) string {
	if credential := r.Header.Get("Authorization"); credential != "" {
		return strings.TrimSpace(credential)
	}
	if os.Getenv("QINGZHOU_LEGACY_AGENT_QUERY") == "0" {
		return ""
	}
	return r.URL.Query().Get("secret")
}
