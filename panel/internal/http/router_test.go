package httpserver

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLongAnswerArrivesWhole(t *testing.T) {
	long := bytes.Repeat([]byte("a"), 1<<20)
	server := httptest.NewServer(readWholeRequest(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write(long)
	})))
	defer server.Close()
	for range 20 {
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		// As many clients do, the body follows in a packet of its own.
		_, _ = io.WriteString(conn, "POST / HTTP/1.1\r\nHost: panel\r\nConnection: close\r\nContent-Length: 2\r\n\r\n")
		time.Sleep(time.Millisecond)
		_, _ = io.WriteString(conn, "{}")
		time.Sleep(10 * time.Millisecond)
		got, err := io.ReadAll(conn)
		_ = conn.Close()
		if err != nil || len(got) < len(long) {
			t.Fatalf("%d of %d bytes: %v", len(got), len(long), err)
		}
	}
}
