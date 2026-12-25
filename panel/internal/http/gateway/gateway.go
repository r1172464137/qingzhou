// Package gateway carries the panel's own API through one encrypted address.
//
// The panel's pages used to call some 200 readable paths with readable JSON,
// all of it listed in the browser's network tab and in the logs of every
// proxy in between. Through the gateway there is only POST /gw with opaque
// bytes: method, path, token, body and answer are inside.
//
// The encryption runs in plain JavaScript, since browsers offer WebCrypto on
// https and localhost only and the panel is installed as http://IP:port. It
// hides the API from onlookers; it does not replace https (someone who can
// change the traffic can change the page's script too), and whoever debugs
// their own browser can still follow the script. What a user may do is
// decided by the API's permission checks, not here.
package gateway

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
)

const (
	// Path is the address the panel's pages call.
	Path = "/gw"

	apiRoot    = "/api/v1/"
	socketPath = "/system-info"
)

type requestHeader struct {
	Method string `json:"m"`
	// URL is what follows /api/v1/, with the query.
	URL    string `json:"u"`
	Token  string `json:"t"`
	Type   string `json:"c"`
	Gunzip int    `json:"z"`
}

// maxSeen keeps the list of messages under some 10 MB.
const maxSeen = 100_000

type handler struct {
	next    http.Handler
	maxSeen int

	mu  sync.Mutex
	key *ecdh.PrivateKey
	// seen are the messages opened with key. Each one runs once: over plain
	// http somebody on the way can record it and send it again.
	seen map[messageID]struct{}
}

// messageID is how a message starts: the client's key and the salt.
type messageID [keySize + saltSize]byte

var errSeen = errors.New("gateway: message was used before")

// New answers Path. next receives the opened requests under their own paths.
//
// The key lives until maxSeen messages were opened with it, at most as long as
// the process. Then the browser is told the new one and repeats its request.
func New(next http.Handler) http.Handler {
	g := &handler{next: next, maxSeen: maxSeen}
	g.renewKey()
	return g
}

// renewKey starts over with a key that none of the messages so far fits.
func (g *handler) renewKey() {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		panic("gateway: " + err.Error()) // no random numbers: nothing works
	}
	g.key, g.seen = key, make(map[messageID]struct{})
}

func (g *handler) currentKey() *ecdh.PrivateKey {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.key
}

// useOnce notes that a message was opened with key.
func (g *handler) useOnce(key *ecdh.PrivateKey, head []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if key != g.key {
		return errFrame // Its list is gone, so this could be a second time.
	}
	id := messageID(head)
	if _, ok := g.seen[id]; ok {
		return errSeen
	}
	g.seen[id] = struct{}{}
	if len(g.seen) >= g.maxSeen {
		g.renewKey()
	}
	return nil
}

func (g *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost:
		g.serveCall(w, r)
	case r.Method == http.MethodGet && strings.EqualFold(r.Header.Get("Upgrade"), "websocket"):
		g.serveSocket(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (g *handler) serveCall(w http.ResponseWriter, r *http.Request) {
	head := make([]byte, keySize+saltSize)
	if n, _ := io.ReadFull(r.Body, head); n < keySize {
		http.NotFound(w, r)
		return
	}
	ex, body, first, err := g.open(head, r.Body)
	if errors.Is(err, errSeen) {
		http.Error(w, http.StatusText(http.StatusConflict), http.StatusConflict)
		return
	}
	if err != nil {
		// Sealed for another key (the browser has none yet, or the one from
		// before a restart). Nothing has run, so it can simply try again.
		setBinary(w)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write(g.currentKey().PublicKey().Bytes())
		return
	}

	var h requestHeader
	if json.Unmarshal(first, &h) != nil {
		http.NotFound(w, r)
		return
	}
	target := apiURL(h.URL)
	if target == nil {
		http.NotFound(w, r)
		return
	}
	// The outer headers stay: they tell the client's address and browser.
	in := r.Clone(r.Context())
	in.Method = h.Method
	in.URL = target
	in.RequestURI = target.RequestURI()
	in.Body = io.NopCloser(body)
	in.ContentLength = -1
	in.Header.Del("Content-Length")
	setOrDelete(in.Header, "Content-Type", h.Type)
	setOrDelete(in.Header, "Authorization", h.Token)

	out := &responseWriter{outer: w, ex: ex, gunzip: h.Gunzip == 1, header: make(http.Header)}
	g.next.ServeHTTP(out, in)
	out.finish()
}

// serveSocket opens the realtime connection. The query is a sealed message
// with the one-time ticket, which a browser would otherwise send readable as a
// subprotocol.
func (g *handler) serveSocket(w http.ResponseWriter, r *http.Request) {
	raw, err := base64.RawURLEncoding.DecodeString(r.URL.RawQuery)
	if err != nil || len(raw) < keySize+saltSize {
		http.NotFound(w, r)
		return
	}
	ex, _, first, err := g.open(raw[:keySize+saltSize], bytes.NewReader(raw[keySize+saltSize:]))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var h requestHeader
	if json.Unmarshal(first, &h) != nil {
		http.NotFound(w, r)
		return
	}
	salt, aead, err := ex.response()
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	in := r.Clone(context.WithValue(r.Context(), sealerKey{}, &SocketSealer{salt: salt, aead: aead}))
	in.URL = &url.URL{Path: socketPath}
	in.RequestURI = socketPath
	in.Header.Set("Sec-WebSocket-Protocol", "realtime, "+h.Token)
	g.next.ServeHTTP(w, in)
}

// open reads the header frame; the reader continues with the body.
func (g *handler) open(head []byte, src io.Reader) (*exchange, *frameReader, []byte, error) {
	key := g.currentKey()
	ex, err := newExchange(key, head)
	if err != nil {
		return nil, nil, nil, err
	}
	aead, err := ex.aead(infoRequest, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	frames := &frameReader{src: src, aead: aead}
	first, err := frames.next()
	if err != nil {
		return nil, nil, nil, err
	}
	if err := g.useOnce(key, head); err != nil {
		return nil, nil, nil, err
	}
	return ex, frames, first, nil
}

// apiURL returns the address below /api/v1/, nil when it leads elsewhere.
func apiURL(rest string) *url.URL {
	u, err := url.ParseRequestURI(apiRoot + strings.TrimLeft(rest, "/"))
	if err != nil {
		return nil
	}
	clean := path.Clean(u.Path)
	if !strings.HasPrefix(clean, apiRoot) {
		return nil
	}
	if strings.HasSuffix(u.Path, "/") {
		clean += "/"
	}
	u.Path, u.RawPath = clean, ""
	return u
}

func setOrDelete(h http.Header, name, value string) {
	if value == "" {
		h.Del(name)
		return
	}
	h.Set(name, value)
}

type sealerKey struct{}

// SocketSealer encrypts the messages the panel sends over a socket. The
// first message is Salt, then every message is sealed on its own; their
// order is part of the encryption, so Seal and the write belong under the
// same lock.
type SocketSealer struct {
	salt []byte
	aead cipher.AEAD
	n    uint64
}

// SealerFrom returns nil for a socket that was not opened by the gateway.
func SealerFrom(ctx context.Context) *SocketSealer {
	s, _ := ctx.Value(sealerKey{}).(*SocketSealer)
	return s
}

// Salt is the message the browser needs before the sealed ones.
func (s *SocketSealer) Salt() []byte { return s.salt }

func (s *SocketSealer) Seal(message []byte) []byte {
	sealed := s.aead.Seal(nil, nonce(s.n, false), message, nil)
	s.n++
	return sealed
}
