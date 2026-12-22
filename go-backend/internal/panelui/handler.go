// Package panelui serves the panel in front of either the local API or the Compose backend.
package panelui

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

func New(api http.Handler) (http.Handler, error) {
	web, err := files()
	if err != nil {
		return nil, fmt.Errorf("open panel UI: %w", err)
	}
	if web == nil {
		return api, nil
	}
	index, err := fs.ReadFile(web, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read panel UI index.html: %w", err)
	}

	static := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		prefix, _, nested := strings.Cut(name, "/")
		switch prefix {
		case "api", "flow", "system-info", "status", "error":
			api.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		if prefix != "assets" && prefix != "images" && (name == "index.html" || path.Ext(name) == "") {
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
			return
		}

		// Only expose UI files, even if the program starts inside the web directory.
		if !fs.ValidPath(name) || (nested && prefix != "assets" && prefix != "images") {
			http.NotFound(w, r)
			return
		}
		switch path.Ext(name) {
		case ".js", ".css", ".png", ".svg", ".ico", ".jpg", ".jpeg", ".webp", ".woff", ".woff2", ".webmanifest":
		default:
			http.NotFound(w, r)
			return
		}
		info, err := fs.Stat(web, name)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		if prefix == "assets" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if name == "manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		static.ServeHTTP(w, r)
	}), nil
}
