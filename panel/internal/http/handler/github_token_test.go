package handler

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/repo"
)

// fakePrivateGitHub serves a private repository: github.com pages and
// downloads 404, the API answers only with the token.
func fakePrivateGitHub(t *testing.T, token string) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authed := r.Header.Get("Authorization") == "Bearer "+token
		switch r.URL.Path {
		case "/repos/r1172464137/qingzhou":
			if !authed {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"private":true}`))
		case "/repos/r1172464137/qingzhou/releases/latest":
			if authed {
				t.Error("anonymous mirror sent administrator token")
			}
			http.NotFound(w, r)
		case "/repos/r1172464137/qingzhou/releases/tags/3.5.6":
			if !authed {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"assets":[{"name":"qingzhou-agent-amd64","url":"` + srv.URL + `/repos/r1172464137/qingzhou/releases/assets/7"}]}`))
		case "/repos/r1172464137/qingzhou/releases/assets/7":
			if !authed || r.Header.Get("Accept") != "application/octet-stream" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte("private-agent"))
		default:
			http.NotFound(w, r) // github.com pages of a private repository
		}
	}))
	t.Cleanup(srv.Close)

	oldBases, oldDir, oldHTTP, oldAPI := ghMirrorBases, ghMirrorDir, ghMirrorHTTP, releaseAPIBase
	ghMirrorBases.github, ghMirrorBases.api, ghMirrorBases.raw = srv.URL, srv.URL, srv.URL
	releaseAPIBase = srv.URL
	ghMirrorDir = t.TempDir()
	ghMirrorHTTP = &http.Client{Timeout: 10 * time.Second}
	resetGithubCaches()
	t.Cleanup(func() {
		ghMirrorBases, ghMirrorDir, ghMirrorHTTP, releaseAPIBase = oldBases, oldDir, oldHTTP, oldAPI
		resetGithubCaches()
	})
}

func useGithubToken(t *testing.T, token string) {
	t.Helper()
	githubTokenMu.Lock()
	old := githubTokenSource
	githubTokenSource = func() string { return token }
	githubTokenMu.Unlock()
	t.Cleanup(func() {
		githubTokenMu.Lock()
		githubTokenSource = old
		githubTokenMu.Unlock()
	})
}

func TestGithubMirrorDoesNotPublishPrivateReleases(t *testing.T) {
	fakePrivateGitHub(t, "tok")
	useGithubToken(t, "tok")
	data, err := (&Handler{}).downloadReleaseAsset("3.5.6", "qingzhou-agent-amd64")
	if err != nil || string(data) != "private-agent" {
		t.Fatalf("authenticated upgrade download: %v", err)
	}
	const asset = "/r1172464137/qingzhou/releases/download/3.5.6/qingzhou-agent-amd64"
	oldCache := fmt.Sprintf("%x", sha256.Sum256([]byte(ghMirrorBases.github+asset)))
	if err := os.WriteFile(filepath.Join(ghMirrorDir, oldCache), []byte("private-agent"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		"https://github.com" + asset,
		"https://github.com/r1172464137/qingzhou/releases/latest/download/qingzhou-agent-amd64",
		"https://github.com/r1172464137/qingzhou/releases/latest",
		"https://api.github.com/repos/r1172464137/qingzhou/releases/latest",
	} {
		rec := mirrorGet(t, target)
		if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "private-agent") {
			t.Fatalf("%s: %d %q", target, rec.Code, rec.Body.String())
		}
	}
}

func TestKernelVersionsUseAdminTokenOnlyOnDirectRequests(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	useGithubToken(t, "")
	db, err := repo.Open(filepath.Join(t.TempDir(), "kernel-releases.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Handler{repo: db}
	if enabled, _ := h.getGithubProxyConfig(); enabled {
		t.Fatal("third-party mirror enabled without a choice")
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("sent token to proxy")
		}
		_, _ = w.Write([]byte(`[{"tag_name":"v1.2.3"}]`))
	}))
	defer proxy.Close()
	seedConfigValue(t, db, "github_proxy_enabled", "true")
	seedConfigValue(t, db, "github_proxy_url", proxy.URL)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer admin-secret" {
			t.Error("missing token on GitHub")
		}
		_, _ = w.Write([]byte(`[{"tag_name":"v1.2.4"}]`))
	}))
	defer direct.Close()
	original := releaseAPIBase
	releaseAPIBase = direct.URL
	defer func() { releaseAPIBase = original; resetGithubCaches() }()
	info := kernel.Info{Type: "test-version", ReleaseRepo: "XTLS/Xray-core"}
	for _, tc := range []struct{ token, version string }{{"", "1.2.3"}, {"admin-secret", "1.2.4"}} {
		useGithubToken(t, tc.token)
		resetGithubCaches()
		items, err := h.kernelReleaseVersions(context.Background(), info)
		if err != nil || len(items) != 1 || items[0].Version != tc.version {
			t.Fatalf("kernel releases: %v, %v", items, err)
		}
	}
}

func TestCheckGithubToken(t *testing.T) {
	fakePrivateGitHub(t, "tok")
	ctx := context.Background()
	if err := checkGithubToken(ctx, "tok"); err != nil {
		t.Fatalf("a token that reads the repository must pass: %v", err)
	}
	if err := checkGithubToken(ctx, "other"); err == nil {
		t.Fatal("a token without access must be refused")
	}
}

func TestGithubTokenIsNeverSentBack(t *testing.T) {
	if !repo.IsSensitiveConfigKey(githubTokenConfig) || !repo.IsSystemManagedConfigKey(githubTokenConfig) {
		t.Fatal("github_token must be sensitive and set only through its own endpoint")
	}
}
