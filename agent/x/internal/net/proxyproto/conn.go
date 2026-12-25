package proxyproto

import (
	"net"

	proxyproto "github.com/pires/go-proxyproto"
)

// WrapClientConn puts the PROXY protocol header at the beginning of c. UDP is
// left alone: there the header would be a datagram of its own.
func WrapClientConn(ppv int, src, dst net.Addr, c net.Conn) net.Conn {
	if ppv <= 0 || src.Network() == "udp" {
		return c
	}

	header := proxyproto.HeaderProxyFromAddrs(byte(ppv), src, dst)
	header.WriteTo(c)
	return c
}
