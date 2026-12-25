package proxyproto

import (
	"bytes"
	"net"
	"strings"
	"testing"
)

type recordingConn struct {
	net.Conn
	written bytes.Buffer
}

func (c *recordingConn) Write(b []byte) (int, error) { return c.written.Write(b) }

func TestWrapClientConnLeavesUDPAlone(t *testing.T) {
	ip := net.IPv4(192, 0, 2, 1)
	for version, want := range map[int]string{0: "", 1: "PROXY TCP4 192.0.2.1 192.0.2.1 1000 80\r\n", 2: "\r\n\r\n\x00\r\nQUIT\n"} {
		tcp := &recordingConn{}
		WrapClientConn(version, &net.TCPAddr{IP: ip, Port: 1000}, &net.TCPAddr{IP: ip, Port: 80}, tcp)
		if got := tcp.written.String(); !strings.HasPrefix(got, want) || want == "" && got != "" {
			t.Errorf("version %d over TCP: %q", version, got)
		}
		udp := &recordingConn{}
		WrapClientConn(version, &net.UDPAddr{IP: ip, Port: 1000}, &net.UDPAddr{IP: ip, Port: 80}, udp)
		if udp.written.Len() > 0 {
			t.Errorf("version %d over UDP: %q", version, udp.written.String())
		}
	}
}
