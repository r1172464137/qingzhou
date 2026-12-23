package service

import (
	"bytes"
	"context"
	"errors"
	"github.com/go-gost/x/config"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildReportURLCandidatesSecureFirst(t *testing.T) {
	upload, config := buildReportURLCandidates("panel.example.com:443")

	if len(upload) != 2 {
		t.Fatalf("expected 2 upload candidates, got %d", len(upload))
	}
	if len(config) != 2 {
		t.Fatalf("expected 2 config candidates, got %d", len(config))
	}

	if upload[0] != "https://panel.example.com:443/flow/upload" {
		t.Fatalf("unexpected upload[0]: %s", upload[0])
	}
	if upload[1] != "http://panel.example.com:443/flow/upload" {
		t.Fatalf("unexpected upload[1]: %s", upload[1])
	}
	if config[0] != "https://panel.example.com:443/flow/config" {
		t.Fatalf("unexpected config[0]: %s", config[0])
	}
	if config[1] != "http://panel.example.com:443/flow/config" {
		t.Fatalf("unexpected config[1]: %s", config[1])
	}
}

func TestSecureReportAddressCannotDowngrade(t *testing.T) {
	for _, scheme := range []string{"https", "wss"} {
		upload, config := buildReportURLCandidates(scheme + "://panel.example.com:8443/path")
		if len(upload) != 1 || upload[0] != "https://panel.example.com:8443/flow/upload" ||
			len(config) != 1 || config[0] != "https://panel.example.com:8443/flow/config" {
			t.Fatalf("unexpected secure report candidates: %v %v", upload, config)
		}
	}
}

func TestReportSecretStaysInHeaderAndIsNotRedirected(t *testing.T) {
	old := httpReportSecret
	httpReportSecret = "private-key"
	defer func() { httpReportSecret = old }()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("agent followed redirect")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "private-key" || r.URL.RawQuery != "" {
			t.Error("wrong authentication method")
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	if ok, _ := postJSONWithFallback(context.Background(), []string{source.URL}, []byte("{}"), "test", time.Second, nil); ok {
		t.Fatal("redirect was accepted as acknowledgement")
	}
}

func TestPostJSONWithFallbackUsesHTTPAfterHTTPSFailure(t *testing.T) {
	orig := reportDo
	defer func() { reportDo = orig }()

	var calls []string
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		calls = append(calls, req.URL.String())
		if strings.HasPrefix(req.URL.String(), "https://") {
			return nil, errors.New("tls handshake failed")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
		}, nil
	}

	ok, err := postJSONWithFallback(
		context.Background(),
		[]string{
			"https://panel.example.com:443/flow/upload",
			"http://panel.example.com:443/flow/upload",
		},
		[]byte(`[]`),
		"GOST-Traffic-Reporter/1.0",
		5*time.Second,
		nil,
	)
	if !ok || err != nil {
		t.Fatalf("expected fallback success, ok=%v err=%v", ok, err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(calls))
	}
	if !strings.HasPrefix(calls[0], "https://") || !strings.HasPrefix(calls[1], "http://") {
		t.Fatalf("unexpected call order: %#v", calls)
	}
}

func TestReportErrorsExcludeCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.RequestURI())
	}))
	defer server.Close()
	target := server.URL + "/flow/config?secret=report-private"
	for i := 0; i < 2; i++ {
		_, err := postJSONWithFallback(context.Background(), []string{target}, nil, "test", time.Second, nil)
		if err == nil || strings.Contains(err.Error(), "report-private") || !strings.Contains(err.Error(), "/flow/config") {
			t.Fatal("expected a report error containing only the public endpoint")
		}
		server.Close()
	}
}

func TestPostJSONWithFallbackRemembersDetectedURL(t *testing.T) {
	orig := reportDo
	defer func() { reportDo = orig }()

	targets := []string{
		"https://panel.example.com:443/flow/upload",
		"http://panel.example.com:443/flow/upload",
	}

	var preferred string
	var calls []string
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		calls = append(calls, req.URL.String())
		if strings.HasPrefix(req.URL.String(), "https://") {
			return nil, errors.New("tls handshake failed")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
		}, nil
	}

	ok, err := postJSONWithFallback(
		context.Background(),
		targets,
		[]byte(`[]`),
		"GOST-Traffic-Reporter/1.0",
		5*time.Second,
		&preferred,
	)
	if !ok || err != nil {
		t.Fatalf("expected first call success, ok=%v err=%v", ok, err)
	}
	if preferred != targets[1] {
		t.Fatalf("expected preferred url to be remembered as %s, got %s", targets[1], preferred)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls on first attempt, got %d", len(calls))
	}

	calls = nil
	ok, err = postJSONWithFallback(
		context.Background(),
		targets,
		[]byte(`[]`),
		"GOST-Traffic-Reporter/1.0",
		5*time.Second,
		&preferred,
	)
	if !ok || err != nil {
		t.Fatalf("expected second call success, ok=%v err=%v", ok, err)
	}
	if len(calls) != 1 {
		t.Fatalf("expected second call to use remembered url once, got %d calls", len(calls))
	}
	if !strings.HasPrefix(calls[0], "http://") {
		t.Fatalf("expected remembered http url first, got %s", calls[0])
	}
}

func TestConfigReportDoesNotPersistStaleRuntime(t *testing.T) {
	previous, path := config.Global(), config.PersistPath()
	defer config.Set(previous)
	defer config.SetPersistPath(path)
	config.Set(&config.Config{Services: []*config.ServiceConfig{{Name: "old-runtime"}}})
	filename := filepath.Join(t.TempDir(), "gost.json")
	candidate := []byte(`{"services":[{"name":"new-on-disk"}]}`)
	if err := os.WriteFile(filename, candidate, 0600); err != nil {
		t.Fatal(err)
	}
	config.SetPersistPath(filename)
	config.EnablePersist()
	report, err := getConfigData()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(report, []byte("old-runtime")) {
		t.Fatalf("unexpected report: %s", report)
	}
	saved, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, candidate) {
		t.Fatalf("report overwrote candidate config: %s", saved)
	}
}
