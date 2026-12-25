//go:build !panelui

package panelui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/http/gateway"
)

// Both the single program and the frontend container route with this handler:
// an address missing here answers with the page, or 405, instead of the API.
func TestBackendAddressesPassThePages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("page"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QINGZHOU_WEB_DIR", dir)
	h, err := New(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "backend") }))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ method, target, want string }{
		{http.MethodPost, gateway.Path, "backend"},
		{http.MethodGet, gateway.Path + "?sealed", "backend"},
		{http.MethodPost, "/api/v1/open_api/sub_store", "backend"},
		{http.MethodGet, "/s/token", "backend"},
		{http.MethodGet, "/system-info?type=1", "backend"},
		{http.MethodPost, "/flow/upload/v2", "backend"},
		{http.MethodGet, "/status/", "backend"},
		{http.MethodGet, "/dashboard", "page"},
		{http.MethodGet, "/gwx", "page"},
		{http.MethodPost, "/dashboard", ""},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, nil))
		if rec.Body.String() != tt.want {
			t.Errorf("%s %s: %d %q, want %q", tt.method, tt.target, rec.Code, rec.Body, tt.want)
		}
	}
}

func TestReplacedFilesReachTheBrowser(t *testing.T) {
	dir := t.TempDir()
	built := time.Now()
	write := func(content string, age time.Duration) {
		t.Helper()
		for _, name := range []string{"index.html", "sw.js"} {
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, built.Add(-age), built.Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
	}
	ask := func(name string, browser http.Header) *httptest.ResponseRecorder {
		t.Helper()
		h, err := New(http.NotFoundHandler()) // as after a restart
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, name, nil)
		req.Header = browser
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	t.Setenv("QINGZHOU_WEB_DIR", dir)
	for _, name := range []string{"/", "/sw.js"} {
		write("new version", 0)
		first := ask(name, http.Header{})
		browser := http.Header{"If-None-Match": first.Header()["Etag"], "If-Modified-Since": {built.UTC().Format(http.TimeFormat)}}
		if first.Code != http.StatusOK || first.Body.String() != "new version" {
			t.Fatalf("%s: %d %q", name, first.Code, first.Body)
		}
		if again := ask(name, browser); again.Code != http.StatusNotModified {
			t.Errorf("%s is sent again: %d", name, again.Code)
		}
		write("old version", 72*time.Hour)
		if back := ask(name, browser); back.Code != http.StatusOK || back.Body.String() != "old version" {
			t.Errorf("%s after going back: %d %q", name, back.Code, back.Body)
		}
	}
}
