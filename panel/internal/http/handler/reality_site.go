package handler

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"strings"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// siteUnusable is shown for a Reality node whose borrowed site does not answer.
const siteUnusable = "伪装网站不可用"

var siteRetry = 2 * time.Second

// borrowedSite is the name under which a Reality node passes strangers on to a
// public site, "" for other nodes. One that waits for the PROXY protocol does
// not listen to the panel, also when only the extra settings say so.
func borrowedSite(row *model.NodeInbound) string {
	in, err := inboundFromModel(*row)
	if err != nil || isExternalInbound(row) || in.Security.Type != kernel.SecurityReality ||
		in.AcceptProxyProtocol || strings.Contains(row.Extra, "acceptProxyProtocol") {
		return ""
	}
	return in.Security.SNI
}

// siteAnswers shakes hands with that site through the node: whoever does not
// know its key is passed on, so it is the server that reaches the site. The
// members need the same of it.
func siteAnswers(ctx context.Context, conn net.Conn, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, reachProbeTimeout)
	defer cancel()
	c := tls.Client(conn, &tls.Config{
		ServerName: name, MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519},
		InsecureSkipVerify: true, // Reality works with any certificate
	})
	// Without a proper goodbye sing-box keeps the connection to the site.
	defer c.Close()
	return c.HandshakeContext(ctx) == nil
}

// siteWarnings tells after a save that nobody will get into a Reality node.
// Where the panel cannot talk to the site through the node, because that lets
// only relays in or its port is not open yet, the server at least tries
// whether the site is there.
func (h *Handler) siteWarnings(ctx context.Context, row *model.NodeInbound, sec kernel.Security) []string {
	if row.Enabled != 1 || sec.Type != kernel.SecurityReality {
		return nil
	}
	var p reachProbe
	for try := range 2 {
		if try > 0 {
			time.Sleep(siteRetry) // a small server may still be starting the kernel
		}
		results, err := h.probeInboundReach(ctx, []int64{row.ID})
		if err != nil {
			return nil
		}
		if p = results[row.ID]; p.Error != "无法连接" {
			break
		}
	}
	if p.Error != siteUnusable {
		if p.OK && p.From == "" && borrowedSite(row) != "" {
			return nil
		}
		host, port, _ := net.SplitHostPort(sec.RealityDest)
		n, _ := strconv.Atoi(port)
		data, err := nodeLatencyPing(h, row.NodeID, host, n)
		if err != nil || asBool(data["success"], false) {
			return nil // it is there, or nobody can tell
		}
	}
	site := sec.SNI
	if sec.RealityDest != site+":443" {
		site += "（目标地址 " + sec.RealityDest + "）"
	}
	return []string{"伪装网站 " + site + " 打不开或不支持 TLS 1.3，成员会连不上。请检查有没有写错，或换一个网站"}
}
