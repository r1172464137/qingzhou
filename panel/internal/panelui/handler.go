// Package panelui serves the panel in front of either the local API or the Compose backend.
package panelui

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io/fs"
	"mime"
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

	// Compress the versioned Vite bundles once. API streams and range requests stay untouched.
	compressed := make(map[string][]byte)
	assets, _ := fs.Glob(web, "assets/*")
	writer := gzip.NewWriter(nil)
	for _, name := range assets {
		if ext := path.Ext(name); ext != ".js" && ext != ".css" {
			continue
		}
		data, err := fs.ReadFile(web, name)
		if err != nil {
			return nil, fmt.Errorf("read panel UI asset: %w", err)
		}
		if len(data) < 1024 {
			continue
		}
		var buf bytes.Buffer
		writer.Reset(&buf)
		writer.Write(data)
		writer.Close()
		compressed[name] = buf.Bytes()
	}
	static := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		prefix, _, nested := strings.Cut(name, "/")
		switch prefix {
		case "api", "s", "flow", "system-info", "status", "error":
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
			if data, ok := compressed[name]; ok {
				w.Header().Add("Vary", "Accept-Encoding")
				if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding")) {
					w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
					w.Header().Set("Content-Encoding", "gzip")
					http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
					return
				}
			}
		}
		if name == "manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		static.ServeHTTP(w, r)
	}), nil
}

func acceptsGzip(header string) bool {
	for coding := range strings.SplitSeq(header, ",") {
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			return true
		}
	}
	return false
}
