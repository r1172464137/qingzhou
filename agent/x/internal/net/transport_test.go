package net

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func tcpPair(t *testing.T) (a, b *net.TCPConn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(); s.Close() })
	return c.(*net.TCPConn), s.(*net.TCPConn)
}

// proxied connects a client and a target through Transport.
func proxied(t *testing.T) (client, target *net.TCPConn, done chan error) {
	t.Helper()
	client, in := tcpPair(t)
	out, target := tcpPair(t)
	done = make(chan error, 1)
	go func() {
		err := Transport(in, out)
		in.Close()
		out.Close()
		done <- err
	}()
	return client, target, done
}

func ended(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still connected")
	}
}

func TestTransportWaitsForTheAnswerAfterTheRequest(t *testing.T) {
	client, target, done := proxied(t)
	_, _ = client.Write([]byte("request"))
	_ = client.CloseWrite()
	got, err := io.ReadAll(target) // ends only when the target learns of the end
	if err != nil || string(got) != "request" {
		t.Fatalf("%q %v", got, err)
	}
	answer := strings.Repeat("answer", 100000)
	go func() { _, _ = target.Write([]byte(answer)); _ = target.Close() }()
	if got, err = io.ReadAll(client); err != nil || string(got) != answer {
		t.Fatalf("%d bytes, %v", len(got), err)
	}
	ended(t, done)
}

func TestTransportEndsWithTheConnections(t *testing.T) {
	client, target, done := proxied(t)
	_ = client.Close()
	if got, err := io.ReadAll(target); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	_ = target.Close()
	ended(t, done)
}

func TestTransportGivesUpOnSilence(t *testing.T) {
	idle := halfCloseIdle
	halfCloseIdle = 200 * time.Millisecond
	t.Cleanup(func() { halfCloseIdle = idle })
	client, target, done := proxied(t)
	_ = client.CloseWrite()
	// As long as something comes, the connection stays.
	for range 8 {
		time.Sleep(100 * time.Millisecond)
		if _, err := target.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-done:
		t.Fatal("ended during the answer:", err)
	default:
	}
	ended(t, done)
	if got, err := io.ReadAll(client); err != nil || len(got) != 8 {
		t.Fatal(len(got), err)
	}
}
