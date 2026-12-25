package contract_test

import (
	"bytes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	httpserver "go-backend/internal/http"
	"go-backend/internal/http/handler"
	"go-backend/internal/store/repo"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/chacha20poly1305"
)

// The router as the panel runs it: the panel's own API answers through the
// gateway only (QINGZHOU_PLAIN_API is not set).
func setupClosedRouter(t *testing.T) (http.Handler, *repo.Repository) {
	t.Helper()
	r, err := repo.Open(filepath.Join(t.TempDir(), "gateway.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return httpserver.NewRouter(handler.New(r, "gateway-secret"), "gateway-secret", httpserver.Options{}), r
}

func TestPanelAPILooksLikeAnUnknownAddress(t *testing.T) {
	router, r := setupClosedRouter(t)
	if err := r.UpsertConfig("status_page_enabled", "true", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	ask := func(method, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/", strings.NewReader("{}"))
		req.URL, _ = url.Parse("http://panel" + target)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	unknown := ask(http.MethodPost, "/no-such-page")
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown address: %d", unknown.Code)
	}
	for _, target := range []string{
		"/api", "/api/", "/api/v1/", "/api/v1/no-such-call", "/api/v2/node/list",
		"/api/v1/user/login", "/api/v1/node/list", "/api/v1/config/get", "/api/v1/public/config/get",
		"/api/v1/realtime/ticket", "/api/v1/dashboard", "/api/v1/member/list",
		"/api/v1/public/statuses", "/api/v1/captcha/check", "/api/v1/federation/share/list", "/api/v1/federation/connect/x",
		"/api/v1/open_api", "/api/v1/open_api/../node/list", "//api/v1/node/list", "/api/v1//node/list",
		"/system-info", "/system-info?type=0&secret=x", "/system-info/?type=0", "/gw",
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			got := ask(method, target)
			if got.Code != unknown.Code || got.Body.String() != unknown.Body.String() || len(got.Header()) != len(unknown.Header()) {
				t.Errorf("%s %s stands out: %d %v %q", method, target, got.Code, got.Header(), got.Body)
			}
		}
	}

	// Called by agents, subscription clients, other panels and the status page.
	for target, want := range map[string]int{
		"/flow/test":                           http.StatusOK,
		"/system-info?type=1&secret=x":         http.StatusForbidden,
		"/api/v1/open_api/sub_store":           http.StatusMethodNotAllowed,
		"/api/v1/public/bootstrap":             http.StatusOK,
		"/api/v1/public/status":                http.StatusOK,
		"/api/v1/public/status/history?node=1": http.StatusOK,
		"/api/v1/federation/connect":           http.StatusOK,
		"/api/v1/federation/runtime/command":   http.StatusOK,
	} {
		if got := ask(http.MethodGet, target); got.Code != want {
			t.Errorf("%s: %d, want %d (%q)", target, got.Code, want, got.Body)
		}
	}
	// Not built into a development checkout: 503 there, 200 in a release.
	if got := ask(http.MethodGet, "/status/"); got.Code == http.StatusNotFound {
		t.Error("/status/ is hidden")
	}
	if got := ask(http.MethodGet, "/s/unknown"); got.Header().Get("Referrer-Policy") == "" {
		t.Error("/s/ does not reach the subscriptions")
	}
}

func TestPanelThroughTheGateway(t *testing.T) {
	router, r := setupClosedRouter(t)
	srv := httptest.NewServer(router)
	defer srv.Close()
	gw := newGatewayClient(t, srv.URL+"/gw")

	var login struct {
		Code int
		Data struct{ Token string }
	}
	gw.call("user/login", "", `{"username":"admin_user","password":"admin_user"}`, &login)
	if login.Code != 0 || login.Data.Token == "" {
		t.Fatalf("login: %+v", login)
	}

	nodeID := insertContractNode(t, r, "gateway-node", "192.0.2.1", "30000-30010", "gateway-node-secret", 0)
	var list struct {
		Code int
		Msg  string
		Data []struct{ ID int64 }
	}
	gw.call("node/list", login.Data.Token, `{}`, &list)
	if list.Code != 0 || len(list.Data) != 1 || list.Data[0].ID != nodeID {
		t.Fatalf("node list: %+v", list)
	}
	list.Data = nil
	if gw.call("node/list", "", `{}`, &list); list.Code != 401 || list.Data != nil {
		t.Fatalf("without a token: %+v", list)
	}
	if gw.call("node/list", login.Data.Token+"x", `{}`, &list); list.Code != 401 || list.Data != nil {
		t.Fatalf("with a wrong token: %+v", list)
	}

	// Realtime: an agent connects, the browser is told, nothing is readable.
	const origin = "https://panel.example.test"
	ticket := func() string {
		t.Helper()
		var out struct{ Data struct{ Ticket string } }
		gw.origin = origin
		gw.call("realtime/ticket", login.Data.Token, `{}`, &out)
		if out.Data.Ticket == "" {
			t.Fatal("no ticket")
		}
		return out.Data.Ticket
	}
	refused := func(what, ticket string) {
		t.Helper()
		if _, res, err := gw.dial(ticket); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
			t.Fatalf("socket with %s: %v %v", what, res, err)
		}
	}
	refused("a login token", login.Data.Token)
	stolen := ticket()
	gw.origin = "https://other.example.test"
	refused("a ticket of another site", stolen)

	used := ticket()
	conn, res, err := gw.dial(used)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if got := res.Header.Get("Sec-WebSocket-Protocol"); got != "" {
		t.Fatalf("a browser that asked for no subprotocol drops the connection over %q", got)
	}
	read := func() []byte {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		kind, raw, err := conn.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			t.Fatalf("read: kind %d, %v", kind, err)
		}
		return raw
	}
	open := gw.aead("s2c", read())
	refused("a used ticket", used)
	stop := startMockNodeSession(t, srv.URL, "gateway-node-secret")
	defer stop()
	raw := read()
	if bytes.Contains(raw, []byte("status")) {
		t.Fatalf("readable: %q", raw)
	}
	plain, err := open.Open(nil, gatewayNonce(0, false), raw, nil)
	var msg struct{ Type string }
	if err != nil || json.Unmarshal(plain, &msg) != nil || msg.Type != "status" {
		t.Fatalf("message %q, %v", plain, err)
	}
}

// gatewayClient follows the protocol from its description, not from the
// server's code, so a change there that would lock out browsers fails here.
type gatewayClient struct {
	t      *testing.T
	url    string
	origin string
	shared []byte
	salt   []byte // client key, server key; the request salt is added per request
	last   []byte // the salt of the last request
}

func newGatewayClient(t *testing.T, url string) *gatewayClient {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(url, "", bytes.NewReader(key.PublicKey().Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	server, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil || res.StatusCode != http.StatusAccepted {
		t.Fatalf("hello: %d %q %v", res.StatusCode, raw, err)
	}
	shared, err := key.ECDH(server)
	if err != nil {
		t.Fatal(err)
	}
	return &gatewayClient{t: t, url: url, shared: shared, salt: append(key.PublicKey().Bytes(), raw...)}
}

func (c *gatewayClient) aead(info string, more []byte) cipher.AEAD {
	c.t.Helper()
	key, err := hkdf.Key(sha256.New, c.shared, append(bytes.Clone(c.last), more...), info, 32)
	if err != nil {
		c.t.Fatal(err)
	}
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		c.t.Fatal(err)
	}
	return aead
}

func gatewayNonce(n uint64, last bool) []byte {
	nonce := make([]byte, 12)
	if last {
		nonce[0] = 1
	}
	binary.BigEndian.PutUint64(nonce[4:], n)
	return nonce
}

func (c *gatewayClient) seal(frames ...string) []byte {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	c.last = append(bytes.Clone(c.salt), salt...)
	aead := c.aead("c2s", nil)
	out := append(bytes.Clone(c.salt[:32]), salt...)
	for n, frame := range frames {
		last := n == len(frames)-1
		size := uint32(len(frame) + 16)
		if last {
			size |= 1 << 31
		}
		out = binary.BigEndian.AppendUint32(out, size)
		out = aead.Seal(out, gatewayNonce(uint64(n), last), []byte(frame), nil)
	}
	return out
}

func (c *gatewayClient) call(path, token, body string, into any) {
	c.t.Helper()
	head, _ := json.Marshal(map[string]any{"m": "POST", "u": path, "t": token, "c": "application/json"})
	req, err := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(c.seal(string(head), body)))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Origin", c.origin)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || len(raw) < 16 {
		c.t.Fatalf("%s: %d %q %v", path, res.StatusCode, raw, err)
	}
	aead := c.aead("s2c", raw[:16])
	var plain []byte
	for n, rest := uint64(0), raw[16:]; len(rest) > 0; n++ {
		size := binary.BigEndian.Uint32(rest)
		last := size>>31 == 1
		size &^= 1 << 31
		frame, err := aead.Open(nil, gatewayNonce(n, last), rest[4:4+size], nil)
		if err != nil {
			c.t.Fatalf("%s: frame %d: %v", path, n, err)
		}
		if n > 0 {
			plain = append(plain, frame...)
		}
		if rest = rest[4+size:]; last != (len(rest) == 0) {
			c.t.Fatalf("%s: frame %d has the wrong end mark", path, n)
		}
	}
	if err := json.Unmarshal(plain, into); err != nil {
		c.t.Fatalf("%s: %q: %v", path, plain, err)
	}
}

func (c *gatewayClient) dial(ticket string) (*websocket.Conn, *http.Response, error) {
	head, _ := json.Marshal(map[string]any{"t": ticket})
	query := base64.RawURLEncoding.EncodeToString(c.seal(string(head)))
	return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(c.url, "http")+"?"+query, http.Header{"Origin": {c.origin}})
}
