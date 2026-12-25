package local

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/go-gost/core/chain"
	"github.com/go-gost/core/handler"
	"github.com/go-gost/core/selector"
	xlogger "github.com/go-gost/x/logger"
	xmd "github.com/go-gost/x/metadata"
)

type failoverRouter struct {
	proxyProtocolTestRouter
	dial func() (net.Conn, error)
}

func (r failoverRouter) Dial(context.Context, string, string) (net.Conn, error) { return r.dial() }

// refusingConn is a target behind a tunnel that turns out to be unreachable.
type refusingConn struct{ net.Conn }

func (c refusingConn) Read([]byte) (int, error) { return 0, errors.New("5 host unreachable") }

// A client that hangs up says nothing about the target. Marked as failed, it
// would be left out for ten minutes.
func TestOnlyTheTargetsOwnFailureCounts(t *testing.T) {
	for name, tc := range map[string]struct {
		refuses bool
		marks   int64
	}{
		"the client breaks off":   {false, 0},
		"the target is not there": {true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			target := chain.NewNode("target", "192.0.2.1:80")
			far, near := net.Pipe()
			defer far.Close()
			h := NewHandler(handler.RouterOption(failoverRouter{dial: func() (net.Conn, error) {
				if tc.refuses {
					return refusingConn{near}, nil
				}
				return near, nil
			}}), handler.LoggerOption(xlogger.Nop()))
			h.(handler.Forwarder).Forward(proxyProtocolTestHop{node: target})
			if err := h.Init(xmd.NewMetadata(nil)); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			client, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			server, err := ln.Accept()
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- h.Handle(context.Background(), server) }()
			if !tc.refuses {
				time.Sleep(50 * time.Millisecond)
				_ = client.(*net.TCPConn).SetLinger(0) // a reset, as when an app is closed
				_ = client.Close()
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("no error to judge")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("still connected")
			}
			if got := target.Marker().(selector.Marker).Count(); got != tc.marks {
				t.Fatalf("%d failures counted, want %d", got, tc.marks)
			}
			_ = client.Close()
		})
	}
}
