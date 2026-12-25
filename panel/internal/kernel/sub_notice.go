package kernel

import (
	"fmt"
	"slices"
	"time"
)

// Notices are placeholder nodes whose names tell the user something the
// client would not show otherwise: the plan's expiry and traffic, or why a
// subscription no longer works. They point at 127.0.0.1:1, so selecting
// one connects nowhere and no group may start with one.

// noticeEndpoints turns notice texts into placeholder Shadowsocks nodes.
// They are built directly: importing refuses a loopback address.
func noticeEndpoints(names []string) []Endpoint {
	out := make([]Endpoint, 0, len(names))
	for _, name := range names {
		p := Proxy{"name": name, "type": "ss", "server": "127.0.0.1", "port": 1, "cipher": "aes-128-gcm", "password": "notice"}
		out = append(out, Endpoint{Name: name, Original: name, Host: "127.0.0.1", Port: 1, Proxy: p, Direct: true, Notice: true})
	}
	return out
}

// unusableNotice explains an app that none of the nodes work in. Its profile
// would be empty otherwise and look like a broken subscription.
func unusableNotice(format string, endpoints []Endpoint, opts SubOptions) string {
	app, usable := "", func(Endpoint) bool { return true }
	switch format {
	case FormatSurge:
		app, usable = "Surge", func(e Endpoint) bool { _, ok := SurgeLine(e); return ok }
	case FormatLoon:
		app, usable = "Loon", func(e Endpoint) bool { return usableAs(e, loonLine) }
	case FormatQX:
		app, usable = "Quantumult X", func(e Endpoint) bool { return usableAs(e, qxLine) }
	case FormatShadowrocket:
		app, usable = "Shadowrocket", func(e Endpoint) bool {
			p, ok := ClashProxy(e)
			return ok && !shadowrocketSkips(Proxy(yamlToMap(p)))
		}
	case FormatClash, FormatStash:
		app, usable = "Clash", func(e Endpoint) bool { _, ok := ClashProxy(e); return ok }
		if format == FormatStash {
			app = "Stash"
		}
	case FormatSingbox:
		app, usable = "sing-box", func(e Endpoint) bool { _, ok := singboxOutbounds(e, opts.Singbox114); return ok }
	}
	if len(endpoints) == 0 || slices.ContainsFunc(endpoints, usable) {
		return ""
	}
	return "⚠️ " + app + " 不支持这些节点，请换其他客户端"
}

func usableAs(e Endpoint, line func(Proxy) (string, bool)) bool {
	p, ok := endpointProxy(e)
	if !ok {
		return false
	}
	_, ok = line(p)
	return ok
}

// InfoNotices are a subscription's info nodes: expiry (unix ms, 0 = none)
// and traffic (bytes; total 0 = unlimited, which shows what was used).
func InfoNotices(expireMs, used, total int64) []string {
	expire := "⏳ 长期有效"
	if expireMs > 0 {
		expire = "⏳ 到期 " + time.UnixMilli(expireMs).Format("2006-01-02")
	}
	traffic := "📊 已用 " + noticeBytes(used)
	if total > 0 {
		left := total - used
		if left < 0 {
			left = 0
		}
		traffic = "📊 剩余 " + noticeBytes(left) + " / " + noticeBytes(total)
	}
	return []string{expire, traffic}
}

// noticeBytes formats a size without a space before the unit: a bare "GB"
// word would put the node in the UK region group (see RegionOf).
func noticeBytes(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	v, i := float64(n), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%dB", n)
	}
	return fmt.Sprintf("%.2f%s", v, units[i])
}
