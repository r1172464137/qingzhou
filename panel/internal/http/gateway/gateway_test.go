package gateway

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// testClient does what src/api/gateway.ts does in the browser.
type testClient struct {
	t      *testing.T
	url    string
	key    *ecdh.PrivateKey
	server *ecdh.PublicKey
}

func newTestClient(t *testing.T, url string) *testClient {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &testClient{t: t, url: url + Path, key: key}
	res := c.post(key.PublicKey().Bytes())
	c.learn(res)
	return c
}

func (c *testClient) post(body []byte) *http.Response {
	c.t.Helper()
	res, err := http.Post(c.url, "", bytes.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func (c *testClient) learn(res *http.Response) {
	c.t.Helper()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusAccepted || len(raw) != keySize {
		c.t.Fatalf("hello: status %d, %d bytes, err %v", res.StatusCode, len(raw), err)
	}
	if c.server, err = ecdh.X25519().NewPublicKey(raw); err != nil {
		c.t.Fatal(err)
	}
}

// seal returns the request and what opens its response.
func (c *testClient) seal(h requestHeader, body []byte) ([]byte, *exchange) {
	c.t.Helper()
	head := append(c.key.PublicKey().Bytes(), make([]byte, saltSize)...)
	_, _ = rand.Read(head[keySize:])
	shared, err := c.key.ECDH(c.server)
	if err != nil {
		c.t.Fatal(err)
	}
	ex := &exchange{shared: shared, salt: bytes.Join([][]byte{head[:keySize], c.server.Bytes(), head[keySize:]}, nil)}
	aead, err := ex.aead(infoRequest, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(head)
	raw, _ := json.Marshal(h)
	frames := &frameWriter{dst: &out, aead: aead}
	_ = frames.write(raw, len(body) == 0)
	for len(body) > 0 {
		n := min(len(body), chunkSize)
		_ = frames.write(body[:n], n == len(body))
		body = body[n:]
	}
	return out.Bytes(), ex
}

func (c *testClient) open(res *http.Response, ex *exchange) (responseHeader, io.Reader) {
	c.t.Helper()
	if res.StatusCode != http.StatusOK {
		c.t.Fatalf("status %d", res.StatusCode)
	}
	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(res.Body, salt); err != nil {
		c.t.Fatal(err)
	}
	aead, err := ex.aead(infoResponse, salt)
	if err != nil {
		c.t.Fatal(err)
	}
	frames := &frameReader{src: res.Body, aead: aead}
	first, err := frames.next()
	if err != nil {
		c.t.Fatal(err)
	}
	var h responseHeader
	if err := json.Unmarshal(first, &h); err != nil {
		c.t.Fatal(err)
	}
	if h.Gzip == 1 {
		z, err := gzip.NewReader(frames)
		if err != nil {
			c.t.Fatal(err)
		}
		return h, z
	}
	return h, frames
}

func (c *testClient) call(h requestHeader, body []byte) (responseHeader, []byte) {
	c.t.Helper()
	raw, ex := c.seal(h, body)
	head, r := c.open(c.post(raw), ex)
	out, err := io.ReadAll(r)
	if err != nil {
		c.t.Fatal(err)
	}
	return head, out
}

func serve(t *testing.T, next http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(New(next))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestCallReachesTheHandlerAsPlainRequest(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("body: %v", err)
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/node/list" || r.URL.Query().Get("q") != "香港 1" ||
			r.Header.Get("Authorization") != "the-token" || r.Header.Get("Content-Type") != "application/json" || string(body) != `{"a":1}` {
			t.Errorf("got %s %s %v %q", r.Method, r.URL, r.Header, body)
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "answer")
	})
	h, body := newTestClient(t, url).call(requestHeader{
		Method: "POST", URL: "/node/list?q=%E9%A6%99%E6%B8%AF%201", Token: "the-token", Type: "application/json", Gunzip: 1,
	}, []byte(`{"a":1}`))
	if h.Status != http.StatusTeapot || h.Type != "text/plain" || h.Gzip != 0 || string(body) != "answer" {
		t.Fatalf("got %+v %q", h, body)
	}
}

func TestCallWithoutTokenDropsTheOuterOne(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization")+"|"+r.Header.Get("X-Real-IP"))
	})
	c := newTestClient(t, url)
	raw, ex := c.seal(requestHeader{Method: "GET", URL: "x"}, nil)
	req, _ := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(raw))
	req.Header.Set("Authorization", "Basic proxy")
	req.Header.Set("X-Real-IP", "192.0.2.7")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, r := c.open(res, ex)
	if out, _ := io.ReadAll(r); string(out) != "|192.0.2.7" {
		t.Fatalf("got %q", out)
	}
}

func TestLargeBodiesBothWays(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		// All of it first: over HTTP/1 a body cannot be read once the answer began.
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
		_, _ = w.Write(body)
	})
	c := newTestClient(t, url)
	random := make([]byte, 3*chunkSize+17)
	_, _ = rand.Read(random)
	text := []byte(strings.Repeat(`{"name":"香港"},`, 20000))
	for _, tt := range []struct {
		name, kind string
		body       []byte
		gunzip     int
		zipped     int
	}{
		{"binary", "image/png", random, 1, 0},
		{"json", "application/json", text, 1, 1},
		{"json, old browser", "application/json", text, 0, 0},
		{"short json", "application/json", text[:100], 1, 0},
		{"exactly one chunk", "image/png", random[:chunkSize], 1, 0},
		{"empty", "application/json", nil, 1, 0},
	} {
		h, got := c.call(requestHeader{Method: "POST", URL: "echo", Type: tt.kind, Gunzip: tt.gunzip}, tt.body)
		if h.Gzip != tt.zipped || !bytes.Equal(got, tt.body) {
			t.Errorf("%s: gzip %d, %d of %d bytes", tt.name, h.Gzip, len(got), len(tt.body))
		}
	}
}

func TestUnknownKeyIsToldTheRightOneAndRunsNothing(t *testing.T) {
	calls := 0
	url := serve(t, func(http.ResponseWriter, *http.Request) { calls++ })
	c := newTestClient(t, url)
	good := c.server
	other, _ := ecdh.X25519().GenerateKey(rand.Reader)
	c.server = other.PublicKey() // the key from before a restart
	raw, _ := c.seal(requestHeader{Method: "POST", URL: "node/delete"}, []byte(`{"id":1}`))
	c.learn(c.post(raw))
	if calls != 0 {
		t.Fatal("the handler ran")
	}
	if !c.server.Equal(good) {
		t.Fatal("got another key")
	}
	if c.call(requestHeader{Method: "POST", URL: "node/delete"}, []byte(`{"id":1}`)); calls != 1 {
		t.Fatalf("%d calls", calls)
	}
}

func TestSamePlaintextNeverSharesAnAnswerKey(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "same") })
	c := newTestClient(t, url)
	answer := func() []byte {
		raw, _ := c.seal(requestHeader{Method: "POST", URL: "x"}, nil)
		out, _ := io.ReadAll(c.post(raw).Body)
		return out
	}
	a, b := answer(), answer()
	if len(a) != len(b) || bytes.Equal(a[:saltSize], b[:saltSize]) || bytes.Equal(a[saltSize:], b[saltSize:]) {
		t.Fatal("a repeated request got a repeated answer")
	}
}

func TestARecordedMessageRunsOnlyOnce(t *testing.T) {
	calls := 0
	g := New(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ })).(*handler)
	g.maxSeen = 3
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	c := newTestClient(t, srv.URL)
	var recorded [][]byte
	send := func() *http.Response {
		raw, _ := c.seal(requestHeader{Method: "POST", URL: "node/create"}, []byte("{}"))
		recorded = append(recorded, raw)
		return c.post(raw)
	}
	for want := 1; want <= 2; want++ {
		if res := send(); res.StatusCode != http.StatusOK || calls != want {
			t.Fatalf("message %d: status %d, %d calls", want, res.StatusCode, calls)
		}
		if res := c.post(recorded[want-1]); res.StatusCode != http.StatusConflict || calls != want {
			t.Fatalf("message %d again: status %d, %d calls", want, res.StatusCode, calls)
		}
	}
	// The third one fills the list. A new key replaces it, and fits none of them.
	send()
	for _, raw := range recorded {
		if res := c.post(raw); res.StatusCode != http.StatusAccepted || calls != 3 {
			t.Fatalf("status %d, %d calls", res.StatusCode, calls)
		}
	}
	c.learn(send())
	if res := send(); res.StatusCode != http.StatusOK || calls != 4 {
		t.Fatalf("with the new key: status %d, %d calls", res.StatusCode, calls)
	}
}

func TestChangedOrShortBodyIsAnError(t *testing.T) {
	var got error
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) { _, got = io.ReadAll(r.Body) })
	c := newTestClient(t, url)
	sealed := func() []byte {
		raw, _ := c.seal(requestHeader{Method: "POST", URL: "x"}, make([]byte, 2*chunkSize))
		return raw
	}
	frame := 4 + chunkSize + 16

	raw := sealed()
	c.post(raw[:len(raw)-frame])
	if !errors.Is(got, io.ErrUnexpectedEOF) {
		t.Errorf("without the last frame: %v", got)
	}
	flipped := sealed()
	flipped[len(flipped)-1] ^= 1
	c.post(flipped)
	if !errors.Is(got, errFrame) {
		t.Errorf("changed: %v", got)
	}
	// The first body frame passed off as the last one.
	early := sealed()
	early = early[:len(early)-frame]
	early[len(early)-frame] |= 0x80
	c.post(early)
	if !errors.Is(got, errFrame) {
		t.Errorf("ended early: %v", got)
	}
}

func TestEmptyNonLastFrameIsRejected(t *testing.T) {
	var got error
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) { _, got = io.ReadAll(r.Body) })
	c := newTestClient(t, url)

	head := append(c.key.PublicKey().Bytes(), make([]byte, saltSize)...)
	_, _ = rand.Read(head[keySize:])
	shared, err := c.key.ECDH(c.server)
	if err != nil {
		t.Fatal(err)
	}
	ex := &exchange{shared: shared, salt: bytes.Join([][]byte{head[:keySize], c.server.Bytes(), head[keySize:]}, nil)}
	aead, err := ex.aead(infoRequest, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(head)
	rawHead, _ := json.Marshal(requestHeader{Method: "POST", URL: "x"})
	frames := &frameWriter{dst: &out, aead: aead}
	_ = frames.write(rawHead, false)
	_ = frames.write(nil, false)
	_ = frames.write([]byte("{}"), true)

	c.post(out.Bytes())
	if !errors.Is(got, errFrame) {
		t.Errorf("empty non-last frame: got %v, want %v", got, errFrame)
	}
}

func TestOnlyTheAPIIsReachable(t *testing.T) {
	var seen string
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) { seen = r.URL.Path })
	c := newTestClient(t, url)
	for in, want := range map[string]string{
		"node/list":                  "/api/v1/node/list",
		"//node//list":               "/api/v1/node/list",
		"api/v1//backup/export":      "/api/v1/api/v1/backup/export",
		"monitor/nodes/":             "/api/v1/monitor/nodes/",
		"open_api/../user/login":     "/api/v1/user/login",
		"open_api/%2e%2e/user/login": "/api/v1/user/login",
	} {
		seen = ""
		if c.call(requestHeader{Method: "POST", URL: in}, nil); seen != want {
			t.Errorf("%s reached %q, want %q", in, seen, want)
		}
	}
	for _, in := range []string{"", "../../flow/test", "%2e%2e/%2e%2e/system-info?type=0", "..", "node\nlist"} {
		seen = ""
		raw, _ := c.seal(requestHeader{Method: "POST", URL: in}, nil)
		if res := c.post(raw); res.StatusCode != http.StatusNotFound || seen != "" {
			t.Errorf("%q: status %d, reached %q", in, res.StatusCode, seen)
		}
	}
}

func TestStrangersSeeAnUnknownAddress(t *testing.T) {
	url := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("the handler ran") })
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, url+Path, nil),
		httptest.NewRequest(http.MethodPost, url+Path, nil),
		httptest.NewRequest(http.MethodPost, url+Path, strings.NewReader(`{"username":"a"}`)),
		httptest.NewRequest(http.MethodPut, url+Path, strings.NewReader(strings.Repeat("x", 100))),
	} {
		req.RequestURI = ""
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNotFound || string(body) != "404 page not found\n" {
			t.Errorf("%s: %d %q", req.Method, res.StatusCode, body)
		}
	}
}

func TestFlushedLinesArriveOneByOne(t *testing.T) {
	next := make(chan struct{})
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("X-Accel-Buffering", "no")
		for _, line := range []string{"one\n", "two\n"} {
			_, _ = io.WriteString(w, line)
			w.(http.Flusher).Flush()
			<-next
		}
	})
	c := newTestClient(t, url)
	raw, ex := c.seal(requestHeader{Method: "POST", URL: "stream", Gunzip: 1}, nil)
	res := c.post(raw)
	if res.Header.Get("X-Accel-Buffering") != "no" {
		t.Error("the proxy would hold the lines back")
	}
	_, r := c.open(res, ex)
	lines := bufio.NewReader(r)
	for _, want := range []string{"one\n", "two\n"} {
		got := make(chan string, 1)
		go func() { line, _ := lines.ReadString('\n'); got <- line }()
		select {
		case line := <-got:
			if line != want {
				t.Fatalf("got %q, want %q", line, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q did not arrive", want)
		}
		next <- struct{}{}
	}
	if rest, err := io.ReadAll(lines); err != nil || len(rest) != 0 {
		t.Fatalf("rest %q, err %v", rest, err)
	}
}

func TestSocketHidesTheTicket(t *testing.T) {
	var target string
	var sealer *SocketSealer
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		target, sealer = r.URL.String()+" "+r.Header.Get("Sec-WebSocket-Protocol"), SealerFrom(r.Context())
	})
	c := newTestClient(t, url)
	raw, ex := c.seal(requestHeader{Token: "TICKET"}, nil)
	dial := func(query string) int {
		req, _ := http.NewRequest(http.MethodGet, c.url+"?"+query, nil)
		req.Header.Set("Upgrade", "websocket")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	dial(base64.RawURLEncoding.EncodeToString(raw))
	if target != "/system-info realtime, TICKET" || sealer == nil {
		t.Fatalf("got %q, sealer %v", target, sealer)
	}
	aead, err := ex.aead(infoResponse, sealer.Salt())
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range []string{"first", "second"} {
		got, err := aead.Open(nil, nonce(uint64(n), false), sealer.Seal([]byte(want)), nil)
		if err != nil || string(got) != want {
			t.Fatalf("message %d: %q, %v", n, got, err)
		}
	}
	target = ""
	raw[len(raw)-1] ^= 1
	for _, bad := range []string{"", "type=0&secret=x", base64.RawURLEncoding.EncodeToString(raw)} {
		if status := dial(bad); status != http.StatusNotFound || target != "" {
			t.Errorf("%q: status %d, reached %q", bad, status, target)
		}
	}
}
