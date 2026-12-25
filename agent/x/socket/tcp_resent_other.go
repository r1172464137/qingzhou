//go:build !linux

package socket

import "net"

func resent(net.Conn) bool { return false }
