package socket

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/go-gost/core/dialer"
	"github.com/go-gost/core/logger"
	"github.com/go-gost/relay"
	"github.com/go-gost/x/config"
	net_dialer "github.com/go-gost/x/internal/net/dialer"
	"github.com/go-gost/x/metadata"
	"github.com/go-gost/x/registry"
)

// udpPingMaxTimeout keeps a dead tunnel from using up the panel's patience.
const udpPingMaxTimeout = 5000

// UdpPingRequest asks whether the other end of a tunnel over UDP answers.
type UdpPingRequest struct {
	TcpPingRequest
	Dialer *config.DialerConfig `json:"dialer"` // as in the tunnel's chain
}

// UdpPingResponse says with Answered that success means an answer: older agents
// call every UDP port reachable.
type UdpPingResponse struct {
	TcpPingResponse
	Answered bool `json:"answered"`
}

func (w *WebSocketReporter) handleUdpPing(data interface{}) (UdpPingResponse, error) {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return UdpPingResponse{}, fmt.Errorf("序列化UDP ping数据失败: %v", err)
	}
	var req UdpPingRequest
	if err := json.Unmarshal(jsonData, &req); err != nil {
		return UdpPingResponse{}, fmt.Errorf("解析UDP ping请求失败: %v", err)
	}

	res := UdpPingResponse{TcpPingResponse: TcpPingResponse{IP: req.IP, Port: req.Port, RequestId: req.RequestId}}
	switch {
	case net.ParseIP(req.IP) == nil && !isValidHostname(req.IP):
		res.ErrorMessage = "无效的IP地址或主机名"
		return res, nil
	case req.Port <= 0 || req.Port > 65535:
		res.ErrorMessage = "无效的端口号，范围应为1-65535"
		return res, nil
	case req.Dialer == nil:
		res.ErrorMessage = "无法检测 UDP 隧道：面板版本过旧，升级后可用"
		return res, nil
	}
	if req.Count <= 0 {
		req.Count = 4
	}
	if req.Timeout <= 0 || req.Timeout > udpPingMaxTimeout {
		req.Timeout = udpPingMaxTimeout
	}

	res.AverageTime, res.PacketLoss, err = tunnelPing(req.Dialer, req.IP, req.Port, req.Count, time.Duration(req.Timeout)*time.Millisecond)
	if err != nil {
		res.ErrorMessage = err.Error()
		return res, nil
	}
	res.Success, res.Answered = true, true
	return res, nil
}

// tunnelPing opens a tunnel the way its chain does and times the answers to
// requests. It returns the average in milliseconds and the failure rate.
func tunnelPing(cfg *config.DialerConfig, ip string, port, count int, timeout time.Duration) (float64, float64, error) {
	newDialer := registry.DialerRegistry().Get(cfg.Type)
	if newDialer == nil {
		return 0, 100, fmt.Errorf("不支持的隧道协议: %s", cfg.Type)
	}
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return 0, 100, fmt.Errorf("DNS解析失败: %v", err)
	}
	// Closing the tunnel does not close the socket it was given.
	socket, err := net.ListenUDP("udp", nil)
	if err != nil {
		return 0, 100, err
	}
	defer socket.Close()
	tunnel := newDialer(dialer.LoggerOption(logger.Default()))
	if err := tunnel.Init(metadata.NewMetadata(cfg.Metadata)); err != nil {
		return 0, 100, err
	}
	if closer, ok := tunnel.(io.Closer); ok {
		defer closer.Close()
	}
	netDialer := &net_dialer.Dialer{DialFunc: func(context.Context, string, string) (net.Conn, error) { return socket, nil }}

	ask := func() (time.Duration, error) {
		conn, err := tunnel.Dial(context.Background(), addr.String(), dialer.NetDialerDialOption(netDialer))
		if err != nil {
			return 0, err
		}
		defer conn.Close()
		start := time.Now()
		conn.SetDeadline(start.Add(timeout))
		// It names no target and is refused, which is an answer too.
		if _, err := (&relay.Request{Version: relay.Version1, Cmd: relay.CmdConnect}).WriteTo(conn); err != nil {
			return 0, err
		}
		_, err = new(relay.Response).ReadFrom(conn)
		return time.Since(start), err
	}
	var total time.Duration
	answers := 0
	for i := 0; i < count; i++ {
		elapsed, err := ask()
		if err == nil {
			total += elapsed
			answers++
		} else if answers == 0 {
			return 0, 100, fmt.Errorf("对端没有响应: %v", err)
		}
	}
	return total.Seconds() * 1000 / float64(answers), float64(count-answers) / float64(count) * 100, nil
}
