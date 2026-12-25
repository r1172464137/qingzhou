package handler

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// Relays, exits and tunnels dial servers by address. They follow when a node
// gets another port or its server another address.
func TestLinesFollowANewPortAndAddress(t *testing.T) {
	f := newFleet(t)
	h, r := f.h, f.r
	front, landing := f.server("front", "198.51.100.1"), f.server("landing", "203.0.113.10")
	xray := seedChainKernel(t, r, landing, kernel.TypeXray)
	f.connect(landing)
	in := seedChainInbound(t, r, xray, "node", kernel.Inbound{Protocol: kernel.ProtocolVLESS, Port: 443, Security: kernel.Security{Type: kernel.SecurityNone}}, 0)
	relay := mustCreateRelayLine(t, r, "forward", 1, "203.0.113.10:443", front, nil, 0)
	tunnel := mustCreateRelayLine(t, r, "tunnel", 2, "127.0.0.1:443", front, nil, landing)
	for _, id := range []int64{relay, tunnel} {
		if err := r.DB().Model(&model.NodeInboundRelay{ID: id}).Updates(map[string]interface{}{"inbound_id": in.ID, "managed": 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	targets := func() string {
		t.Helper()
		var rows []model.Forward
		if err := r.DB().Order("id").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, f := range rows {
			out = append(out, f.RemoteAddr)
		}
		return strings.Join(out, " ")
	}
	var out struct {
		Code int
		Msg  string
	}
	if err := r.DB().Model(&model.NodeInbound{}).Where("id = ?", in.ID).Update("updated_time", 1).Error; err != nil {
		t.Fatal(err)
	}
	post(t, h.inboundUpdate, fmt.Sprintf(`{"id":%d,"nodeId":%d,"kernelType":"xray","name":"node","protocol":"vless","port":8443,"security":{"type":"none"},"transport":{"type":"tcp"},"settings":{}}`, in.ID, landing), &out)
	if out.Code != 0 || targets() != "203.0.113.10:8443 127.0.0.1:8443" {
		t.Fatalf("new port: %+v, relays dial %s", out, targets())
	}

	setEntry := func(name, address string) {
		t.Helper()
		if err := r.DB().Model(&model.Tunnel{}).Where("name = ?", name).Update("entry_address", address).Error; err != nil {
			t.Fatal(err)
		}
	}
	setEntry("forward", "198.51.100.1")
	setEntry("tunnel", "entry.example.org")
	move := func(id int64, name, ip string) {
		t.Helper()
		post(t, h.nodeUpdate, fmt.Sprintf(`{"id":%d,"name":%q,"serverIp":%q,"serverIpV4":%q,"port":"1000-65535"}`, id, name, ip, ip), &out)
		if out.Code != 0 {
			t.Fatal(out)
		}
	}
	move(landing, "landing", "203.0.113.20")
	if got := targets(); got != "203.0.113.20:8443 127.0.0.1:8443" {
		t.Fatalf("new address of the landing server: relays dial %s", got)
	}
	// The entry server is not connected here, and the panel says so.
	if !strings.Contains(out.Msg, "旧地址") || !strings.Contains(out.Msg, "隧道「tunnel」") || strings.Contains(out.Msg, "隧道「forward」") {
		t.Fatal(out.Msg)
	}
	// Addresses that were typed in stay. They are named.
	set := func(row interface{}, values map[string]interface{}) {
		t.Helper()
		if err := r.DB().Model(row).Where("1 = 1").Updates(values).Error; err != nil {
			t.Fatal(err)
		}
	}
	set(&model.NodeInbound{}, map[string]interface{}{"share_address_mode": "custom", "share_host": "203.0.113.20"})
	if err := r.DB().Model(&model.ChainTunnel{}).Where("node_id = ? AND chain_type = 3", landing).Update("connect_ip", "203.0.113.20").Error; err != nil {
		t.Fatal(err)
	}
	move(landing, "landing", "203.0.113.30")
	if !strings.Contains(out.Msg, "节点「node」的分享地址仍是 203.0.113.20") || !strings.Contains(out.Msg, "隧道「tunnel」的连接地址仍是 203.0.113.20") {
		t.Fatal(out.Msg)
	}
	// The address a node is shared by cannot be taken away.
	set(&model.NodeInbound{}, map[string]interface{}{"share_address_mode": "ipv4", "share_host": ""})
	post(t, h.nodeUpdate, fmt.Sprintf(`{"id":%d,"name":"landing","serverIp":"landing.example.org","serverIpV4":"","port":"1000-65535"}`, landing), &out)
	if n, err := r.GetNodeByID(landing); out.Code == 0 || !strings.Contains(out.Msg, "节点「node」") || err != nil || n.ServerIP != "203.0.113.30" {
		t.Fatal(out, n, err)
	}
	move(front, "front", "198.51.100.9")
	if !strings.Contains(out.Msg, "隧道「forward」的入口IP 仍是 198.51.100.1") || strings.Contains(out.Msg, "隧道「tunnel」的入口IP") {
		t.Fatal(out.Msg)
	}
	// Another name is not another address.
	move(front, "front 2", "198.51.100.9")
	if out.Msg != "操作成功" {
		t.Fatal(out.Msg)
	}
}

// Clients are given the entry address entered for a tunnel, by its rules, its
// relay lines and the links made of them.
func TestClientsGetTheEntryAddress(t *testing.T) {
	c := newCompany(t)
	hk, jp := c.server("HK", "192.0.2.30"), c.server("JP", "192.0.2.40")
	c.connect(hk)
	c.connect(jp)
	id := c.tunnel(`{"name":"front","type":1,"inNodeId":[{"nodeId":%d}]}`, hk)
	c.must("relay", c.call(asAdmin(c.h.inboundRelayCreate), `{"inboundId":%d,"tunnelId":%d,"inPort":30080}`, c.direct.ID, id))
	given := func() string {
		t.Helper()
		tunnels, err := c.r.ListTunnels()
		if err != nil {
			t.Fatal(err)
		}
		rules, err := c.r.ListForwards()
		if err != nil {
			t.Fatal(err)
		}
		endpoints, _ := c.h.inboundEndpoints([]model.NodeInbound{*c.direct})
		var links []string
		for _, e := range endpoints {
			if !e.Direct {
				links = append(links, net.JoinHostPort(e.Host, strconv.Itoa(e.Port)))
			}
		}
		if got := strings.Join(links, ","); got != rules[0]["inIp"] {
			t.Errorf("links lead to %s, the rule to %v", got, rules[0]["inIp"])
		}
		return fmt.Sprintf("%v: %v", tunnels[0]["inIp"], rules[0]["inIp"])
	}
	save := func(entries, more string) response.R {
		return c.call(asAdmin(c.h.tunnelUpdate), `{"id":%d,"name":"front","type":1,"inNodeId":[%s]%s}`, id, entries, more)
	}
	onHK := fmt.Sprintf(`{"nodeId":%d}`, hk)
	onBoth := fmt.Sprintf(`{"nodeId":%d},{"nodeId":%d}`, hk, jp)
	for _, tc := range []struct{ entries, more, want string }{
		{onHK, ``, ": 192.0.2.30:30080"},
		{onHK, `,"inIp":" relay.example.com ,"`, "relay.example.com: relay.example.com:30080"},
		{onHK, `,"status":1`, "relay.example.com: relay.example.com:30080"}, // not mentioned, not changed
		{onHK, `,"inIp":"198.51.100.7,2001:db8::7"`, "198.51.100.7,2001:db8::7: 198.51.100.7:30080,[2001:db8::7]:30080"},
		{onBoth, `,"inIp":"relay.example.com"`, "relay.example.com: relay.example.com:30080"},
		{onBoth, `,"inIp":""`, ": 192.0.2.30:30080,192.0.2.40:30080"},
	} {
		c.must(tc.more, save(tc.entries, tc.more))
		if got := given(); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.more, got, tc.want)
		}
	}
	for _, wrong := range []string{"https://relay.example.com", "relay.example.com:443"} {
		if out := save(onHK, `,"inIp":"`+wrong+`"`); out.Code == 0 || !strings.Contains(out.Msg, wrong) {
			t.Errorf("%s: %+v", wrong, out)
		}
	}

	// With one address for each server, each keeps its own port.
	c.must("two addresses", save(onBoth, `,"inIp":"hk.example.com,jp.example.com"`))
	if err := c.r.DB().Model(&model.ForwardPort{}).Where("node_id = ?", jp).Update("port", 30081).Error; err != nil {
		t.Fatal(err)
	}
	if got, want := given(), "hk.example.com,jp.example.com: hk.example.com:30080,jp.example.com:30081"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	c.must("the other way round", save(fmt.Sprintf(`{"nodeId":%d},{"nodeId":%d}`, jp, hk), `,"inIp":"jp.example.com,hk.example.com"`))
	if got, want := given(), "jp.example.com,hk.example.com: hk.example.com:30080,jp.example.com:30081"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	// The address a rule was told to listen on is more precise.
	c.must("listen address", save(onHK, `,"inIp":"relay.example.com"`))
	c.must("listen address", c.call(asAdmin(c.h.forwardUpdate), `{"id":1,"inIp":"192.0.2.31"}`))
	if got, want := given(), "relay.example.com: 192.0.2.31:30080"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
