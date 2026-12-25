package socket

import (
	"net"

	"golang.org/x/sys/unix"
)

// resent tells whether the kernel had to send something again to make the
// connection. It does so after a second, which looks like a slow line but is a
// lost packet.
func resent(conn net.Conn) bool {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return false
	}
	raw, err := tcp.SyscallConn()
	if err != nil {
		return false
	}
	var info *unix.TCPInfo
	var infoErr error
	err = raw.Control(func(fd uintptr) {
		info, infoErr = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
	})
	return err == nil && infoErr == nil && info.Total_retrans > 0
}
