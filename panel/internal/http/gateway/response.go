package gateway

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strings"
)

// Answers from this size on are compressed: the proxy in front cannot do it
// any more once they are encrypted.
const gzipFrom = 1 << 10

// responseHeader holds what the panel's pages look at; other headers a
// handler sets do not reach them.
type responseHeader struct {
	Status int    `json:"s"`
	Type   string `json:"c,omitempty"`
	Gzip   int    `json:"z,omitempty"`
}

// responseWriter seals what a handler answers.
type responseWriter struct {
	outer  http.ResponseWriter
	ex     *exchange
	gunzip bool // the client can decompress

	header http.Header
	status int
	frames *frameWriter // nil until the header is out
	zip    *gzip.Writer
	body   bytes.Buffer // not sent yet; compressed when zip is set
	err    error
}

func (w *responseWriter) Header() http.Header { return w.header }

func (w *responseWriter) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
}

func (w *responseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.err != nil {
		return 0, w.err
	}
	if w.zip != nil {
		if _, err := w.zip.Write(p); err != nil {
			w.err = err
		}
	} else {
		w.body.Write(p)
	}
	if w.frames == nil && w.body.Len() >= gzipFrom {
		w.start(w.gunzip && compressible(w.header))
	}
	for w.frames != nil && w.err == nil && w.body.Len() > chunkSize {
		w.err = w.frames.write(w.body.Next(chunkSize), false)
	}
	if w.err != nil {
		return 0, w.err
	}
	return len(p), nil
}

// Flush sends what there is, for answers that arrive line by line.
func (w *responseWriter) Flush() {
	w.WriteHeader(http.StatusOK)
	if w.frames == nil {
		w.start(false)
	}
	if w.zip != nil && w.err == nil {
		w.err = w.zip.Flush()
	}
	if w.body.Len() > 0 && w.err == nil {
		w.err = w.frames.write(w.body.Next(w.body.Len()), false)
	}
	if f, ok := w.outer.(http.Flusher); ok && w.err == nil {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection's deadlines.
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.outer }

// finish sends the rest and marks the end.
func (w *responseWriter) finish() {
	w.WriteHeader(http.StatusOK)
	if w.frames == nil {
		w.start(false)
	}
	if w.zip != nil && w.err == nil {
		w.err = w.zip.Close()
	}
	for w.err == nil && w.body.Len() > chunkSize {
		w.err = w.frames.write(w.body.Next(chunkSize), false)
	}
	if w.err == nil {
		w.err = w.frames.write(w.body.Bytes(), true)
	}
}

// start sends the header frame; the body follows, compressed if zipped.
func (w *responseWriter) start(zipped bool) {
	salt, aead, err := w.ex.response()
	if err != nil {
		w.err = err
		http.Error(w.outer, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		w.frames = &frameWriter{}
		return
	}
	head := responseHeader{Status: w.status, Type: w.header.Get("Content-Type")}
	if zipped {
		head.Gzip = 1
	}
	raw, err := json.Marshal(head)
	if err != nil {
		w.err = err
	}
	setBinary(w.outer)
	// Addressed to the proxy, which only sees the outer response.
	if v := w.header.Get("X-Accel-Buffering"); v != "" {
		w.outer.Header().Set("X-Accel-Buffering", v)
	}
	w.frames = &frameWriter{dst: w.outer, aead: aead}
	if w.err == nil {
		_, w.err = w.outer.Write(salt)
	}
	if w.err == nil {
		w.err = w.frames.write(raw, false)
	}
	if zipped && w.err == nil {
		plain := bytes.Clone(w.body.Bytes())
		w.body.Reset()
		w.zip, _ = gzip.NewWriterLevel(&w.body, gzip.BestSpeed)
		_, w.err = w.zip.Write(plain)
	}
}

func compressible(h http.Header) bool {
	if h.Get("Content-Encoding") != "" {
		return false
	}
	kind := h.Get("Content-Type")
	return strings.HasPrefix(kind, "text/") || strings.Contains(kind, "json")
}

// setBinary marks a gateway answer: opaque, and nothing to keep in a cache.
func setBinary(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
}
