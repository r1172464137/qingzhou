package socket

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	psnet "github.com/shirou/gopsutil/v3/net"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdout pipe: %v", err)
	}
	os.Stdout = w
	defer func() {
		os.Stdout = orig
		_ = w.Close()
		_ = r.Close()
	}()

	fn()

	_ = w.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return buf.String()
}

func TestBuildWebSocketCandidatesSecureFirst(t *testing.T) {
	candidates := buildWebSocketCandidates("panel.example.com:443", "2.0.2", 1, 0, 1, "")

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if !strings.HasPrefix(candidates[0], "wss://") {
		t.Fatalf("expected first candidate to start with wss://, got %s", candidates[0])
	}
	if !strings.HasPrefix(candidates[1], "ws://") {
		t.Fatalf("expected second candidate to start with ws://, got %s", candidates[1])
	}
}

func TestBuildWebSocketCandidatesUsesPreferredScheme(t *testing.T) {
	candidates := buildWebSocketCandidates("panel.example.com:443", "2.0.2", 1, 0, 1, "ws")

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if !strings.HasPrefix(candidates[0], "ws://") {
		t.Fatalf("expected preferred ws:// candidate first, got %s", candidates[0])
	}
	if !strings.HasPrefix(candidates[1], "wss://") {
		t.Fatalf("expected fallback wss:// candidate second, got %s", candidates[1])
	}
}

func TestSecureWebSocketAddressCannotDowngrade(t *testing.T) {
	for _, prefix := range []string{"https://", "wss://"} {
		urls := buildWebSocketCandidates(prefix+"panel.example.com:443/path?q=1", "2.0.2", 0, 0, 0, "ws")
		if len(urls) != 1 || !strings.HasPrefix(urls[0], "wss://panel.example.com:443/") || strings.Contains(urls[0], "secret=") {
			t.Fatalf("unexpected secure WebSocket candidates: %v", urls)
		}
	}
}

func TestDialWebSocketWithFallbackTriesWSAfterWSSFailure(t *testing.T) {
	orig := wsDial
	defer func() { wsDial = orig }()

	var attempts []string
	wsDial = func(_ *websocket.Dialer, rawURL string, headers http.Header) (*websocket.Conn, *http.Response, error) {
		if headers.Get("Authorization") != "abc" || strings.Contains(rawURL, "secret=") {
			t.Fatal("agent must authenticate via header")
		}
		attempts = append(attempts, rawURL)
		if strings.HasPrefix(rawURL, "wss://") {
			return nil, nil, errors.New("tls failed")
		}
		return &websocket.Conn{}, nil, nil
	}

	_, usedURL, err := dialWebSocketWithFallback(
		&websocket.Dialer{},
		[]string{
			"wss://panel.example.com/system-info?type=1",
			"ws://panel.example.com/system-info?type=1",
		}, "abc",
	)
	if err != nil {
		t.Fatalf("expected fallback success, got err=%v", err)
	}
	if !strings.HasPrefix(usedURL, "ws://") {
		t.Fatalf("expected fallback ws:// url, got %s", usedURL)
	}
	if len(attempts) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(attempts))
	}
	if !strings.HasPrefix(attempts[0], "wss://") || !strings.HasPrefix(attempts[1], "ws://") {
		t.Fatalf("unexpected attempt order: %#v", attempts)
	}
}

func TestDetectWebSocketScheme(t *testing.T) {
	if detectWebSocketScheme("wss://panel.example.com/system-info") != "wss" {
		t.Fatalf("expected wss detection")
	}
	if detectWebSocketScheme("ws://panel.example.com/system-info") != "ws" {
		t.Fatalf("expected ws detection")
	}
	if detectWebSocketScheme("http://panel.example.com/system-info") != "" {
		t.Fatalf("expected empty detection for non-websocket scheme")
	}
}

func TestSanitizeWebSocketURL(t *testing.T) {
	raw := "wss://panel.example.com/system-info?type=1&secret=abc&version=2.0.2"
	sanitized := sanitizeWebSocketURL(raw)

	if strings.Contains(sanitized, "secret=abc") {
		t.Fatalf("expected secret to be masked, got %s", sanitized)
	}
	if !strings.Contains(sanitized, "secret=%2A%2A%2A") {
		t.Fatalf("expected masked secret in url, got %s", sanitized)
	}
}

func TestNewWebSocketReporterUsesReducedMetricInterval(t *testing.T) {
	reporter := NewWebSocketReporter("panel.example.com:443", "abc")

	if reporter.pingInterval != defaultMetricReportInterval {
		t.Fatalf("expected metric interval %s, got %s", defaultMetricReportInterval, reporter.pingInterval)
	}
}

func TestFormatWebSocketDialErrorIncludesHTTPStatus(t *testing.T) {
	err := errors.New("websocket: bad handshake")
	resp := &http.Response{
		StatusCode: http.StatusForbidden,
		Body:       io.NopCloser(strings.NewReader("secret=echoed")),
	}

	msg := formatWebSocketDialError(err, resp)
	if !strings.Contains(msg, "HTTP 403 Forbidden") {
		t.Fatalf("expected status in message, got %s", msg)
	}
	if strings.Contains(msg, "echoed") {
		t.Fatal("the server can echo credentials in a handshake response")
	}
}

func TestAgentUpgradeRestartsOnlyOwnService(t *testing.T) {
	script := buildAgentRestartScript("/tmp/qingzhou-agent.new", "/etc/qingzhou-agent/qingzhou-agent")

	if !strings.Contains(script, "systemctl stop qingzhou-agent") {
		t.Fatalf("expected script to stop qingzhou-agent, got %s", script)
	}
	if !strings.Contains(script, "mv '/tmp/qingzhou-agent.new' '/etc/qingzhou-agent/qingzhou-agent'") {
		t.Fatalf("expected script to replace the qingzhou-agent binary, got %s", script)
	}
	if strings.Contains(script, "stop gost") || strings.Contains(script, "rm -f") {
		t.Fatalf("upgrade must leave other services alone: %s", script)
	}
	if !strings.Contains(script, "systemctl start qingzhou-agent") {
		t.Fatalf("expected script to restart qingzhou-agent, got %s", script)
	}
	if runtime.GOARCH == "" {
		t.Fatalf("unexpected empty runtime arch")
	}
}

func TestStartWebSocketReporterWithConfigPreservesProtocolDefaultsWithoutConfigFile(t *testing.T) {
	origDial := wsDial
	defer func() { wsDial = origDial }()

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatalf("change working directory: %v", err)
	}

	urls := make(chan string, 1)
	wsDial = func(_ *websocket.Dialer, rawURL string, headers http.Header) (*websocket.Conn, *http.Response, error) {
		select {
		case urls <- rawURL:
		default:
		}
		return nil, nil, errors.New("dial failed")
	}

	reporter := StartWebSocketReporterWithConfig("panel.example.com:443", "abc", 1, 0, 1, "2.0.2")
	defer reporter.Stop()

	select {
	case rawURL := <-urls:
		if !strings.Contains(rawURL, "http=1&tls=0&socks=1") {
			t.Fatalf("expected reconnect URL to preserve startup protocol values, got %s", rawURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for websocket dial")
	}
}

func TestStartWebSocketReporterWithConfigLogsSanitizedURL(t *testing.T) {
	origDial := wsDial
	defer func() { wsDial = origDial }()

	ready := make(chan struct{}, 1)
	wsDial = func(_ *websocket.Dialer, rawURL string, headers http.Header) (*websocket.Conn, *http.Response, error) {
		select {
		case ready <- struct{}{}:
		default:
		}
		return nil, nil, errors.New("dial failed")
	}

	output := captureStdout(t, func() {
		reporter := StartWebSocketReporterWithConfig("panel.example.com:443", "abc123", 1, 0, 1, "2.0.2")
		select {
		case <-ready:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for websocket dial")
		}
		reporter.Stop()
	})

	if strings.Contains(output, "abc123") || strings.Contains(output, "secret=") {
		t.Fatal("connection logs exposed agent credentials")
	}
}

func TestCollectSystemInfoReportsCapacity(t *testing.T) {
	info := (&WebSocketReporter{}).collectSystemInfo()
	if info.CPUCores <= 0 {
		t.Fatalf("cpu_cores = %d", info.CPUCores)
	}
	if info.MemTotal == 0 || info.MemUsed > info.MemTotal {
		t.Fatalf("memory = %d / %d", info.MemUsed, info.MemTotal)
	}
	if info.DiskTotal == 0 || info.DiskUsed > info.DiskTotal {
		t.Fatalf("disk = %d / %d", info.DiskUsed, info.DiskTotal)
	}
	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"cpu_cores"`, `"mem_used"`, `"mem_total"`, `"disk_used"`, `"disk_total"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("report lacks %s: %s", key, raw)
		}
	}
}

func TestSumTrafficCountsEveryByteOnce(t *testing.T) {
	counters := []psnet.IOCountersStat{
		{Name: "lo", BytesRecv: 900, BytesSent: 900},
		{Name: "ens33", BytesRecv: 1000, BytesSent: 500},
		{Name: "br-86e47c67eb25", BytesRecv: 300, BytesSent: 200},
		{Name: "vethc4572f2", BytesRecv: 200, BytesSent: 300},
		{Name: "tun0", BytesRecv: 50, BytesSent: 40},
	}
	if in, out := sumTraffic(counters, func(name string) bool { return name == "ens33" }); in != 1000 || out != 500 {
		t.Fatalf("with a card: %d in, %d out", in, out)
	}
	container := []psnet.IOCountersStat{{Name: "lo", BytesRecv: 9}, {Name: "eth0", BytesRecv: 70, BytesSent: 30}}
	if in, out := sumTraffic(container, func(string) bool { return false }); in != 70 || out != 30 {
		t.Fatalf("without a card: %d in, %d out", in, out)
	}
}
