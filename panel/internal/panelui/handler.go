// Package panelui serves the panel in front of either the local API or the Compose backend.
package panelui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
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
		case "gw", "api", "s", "flow", "system-info", "status", "error":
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
			serveCurrent(w, r, "index.html", index)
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
			static.ServeHTTP(w, r)
			return
		}
		data, err := fs.ReadFile(web, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if name == "manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		serveCurrent(w, r, name, data)
	}), nil
}

// serveCurrent sends a file whose name stays the same, unless the browser has
// this content already. A date would not do: when an older version is put back,
// or the new files were built before the old ones were copied, the browser
// would hear that nothing has changed.
func serveCurrent(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	sum := sha256.Sum256(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:12])+`"`)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func acceptsGzip(header string) bool {
	for coding := range strings.SplitSeq(header, ",") {
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			return true
		}
	}
	return false
}
