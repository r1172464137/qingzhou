package kernel

import (
	"fmt"
	"strings"
	"testing"
)

func clientEndpoints(t *testing.T) []Endpoint {
	t.Helper()
	norm := func(kt string, in Inbound) Inbound {
		if err := Normalize(kt, &in); err != nil {
			t.Fatal(err)
		}
		return in
	}
	reality := norm(TypeXray, Inbound{ID: 1, Protocol: ProtocolVLESS, Port: 443, Settings: Settings{Flow: FlowVision},
		Security: Security{Type: SecurityReality}})
	trojanWS := norm(TypeXray, Inbound{ID: 2, Protocol: ProtocolTrojan, Port: 8443,
		Transport: Transport{Type: TransportWS, Path: "/ws"}, Security: Security{Type: SecurityTLS, SNI: "b.example.com"}})
	hy2 := norm(TypeSingbox, Inbound{ID: 3, Protocol: ProtocolHysteria2, Port: 4443, Transport: Transport{Type: TransportQUIC},
		Security: Security{Type: SecurityTLS}})
	tuic := norm(TypeSingbox, Inbound{ID: 4, Protocol: ProtocolTUIC, Port: 6443, Transport: Transport{Type: TransportQUIC},
		Security: Security{Type: SecurityTLS}})
	return []Endpoint{
		{Name: "美国 落地", Host: "9.9.9.9", Port: 443, Inbound: reality, Direct: true},
		{Name: "香港 中转 1", Host: "8.8.8.8", Port: 8443, Inbound: trojanWS, Direct: true},
		{Name: "香港 中转 2", Host: "8.8.4.4", Port: 4443, Inbound: hy2, Direct: true},
		{Name: "日本, tuic", Host: "7.7.7.7", Port: 6443, Inbound: tuic, Direct: true},
		{Name: "机场 ss", Host: "5.6.7.8", Port: 8388, Direct: true, Proxy: Proxy{"type": "ss", "server": "5.6.7.8",
			"port": 8388, "cipher": "aes-128-gcm", "password": "pw", "udp": true}},
	}
}

func TestLoonList(t *testing.T) {
	eps := clientEndpoints(t)
	body, _, err := Subscription(FormatLoon, eps, chainOpts2)
	if err != nil {
		t.Fatal(err)
	}
	pub := eps[0].Inbound.Security.RealityPublicKey
	sid := eps[0].Inbound.Security.RealityShortIDs[0]
	for _, want := range []string{
		`美国 落地=vless,9.9.9.9,443,"` + eps[0].Inbound.Settings.UUID + `",transport=tcp,over-tls=true,flow=xtls-rprx-vision,sni=` + DefaultRealitySNI + `,public-key="` + pub + `",short-id=` + sid + `,udp=true`,
		`香港 中转 1=trojan,8.8.8.8,8443,"` + eps[1].Inbound.Settings.Password + `",transport=ws,path=/ws,skip-cert-verify=true,tls-name=b.example.com,udp=true`,
		`香港 中转 2=Hysteria2,8.8.4.4,4443,"` + eps[2].Inbound.Settings.Password + `",skip-cert-verify=true,tls-name=www.bing.com,udp=true`,
		`机场 ss=shadowsocks,5.6.7.8,8388,aes-128-gcm,"pw",udp=true`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "tuic") || strings.Contains(body, "dialer") || strings.Count(body, "\n") != 4 {
		t.Fatalf("tuic is not a Loon protocol and Loon has no chain:\n%s", body)
	}
}

// What the panel writes for Loon it reads as well, with everything in it.
func TestLoonLinesAreRead(t *testing.T) {
	eps := append(clientEndpoints(t), Endpoint{Proxy: Proxy{"type": "vmess", "name": "vm", "server": "a.example.com", "port": 6002,
		"uuid": "52396e06-041a-4cc2-be5c-8525eb457809", "cipher": "auto", "alterId": 0, "tls": true, "servername": "a.b", "udp": true,
		"network": "ws", "ws-opts": map[string]interface{}{"path": "/ws", "headers": map[string]interface{}{"Host": "h.b"}}}},
		Endpoint{Proxy: Proxy{"type": "ss", "name": "ob", "server": "1.2.3.4", "port": 8388, "cipher": "aes-128-gcm", "password": "p=w=", "udp": true,
			"plugin": "obfs", "plugin-opts": map[string]interface{}{"mode": "http", "host": "h.b"}}},
		Endpoint{Proxy: Proxy{"type": "http", "name": "h", "server": "1.2.3.4", "port": 8080, "username": "u", "password": "p,w"}},
		Endpoint{Proxy: Proxy{"type": "socks5", "name": "s", "server": "1.2.3.4", "port": 1080, "username": "u", "password": "pw", "tls": true, "servername": "a.b"}})
	read := 0
	for _, e := range eps {
		p, _ := endpointProxy(e)
		line, ok := loonLine(p)
		if !ok {
			continue
		}
		read++
		got, err := parseSurgeLine(line)
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		if again, _ := loonLine(got); strings.ReplaceAll(again, ",udp=true", "") != strings.ReplaceAll(line, ",udp=true", "") {
			t.Errorf("%s\nbecame\n%s", line, again)
		}
	}
	if read != 8 {
		t.Errorf("%d kinds", read)
	}
}

// Mihomo sends UDP past a node that does not say it takes it, and refuses a
// whole profile for a method it does not know.
func TestImportedLinesForMihomo(t *testing.T) {
	for line, want := range map[string]string{
		`a = trojan, a.example, 443, password=x`:                                             "",
		`a = ss, a.example, 443, encrypt-method=aes-128-gcm, password=x`:                     "",
		`a = trojan, a.example, 443, password=x, udp-relay=false`:                            "no udp",
		`a = http, a.example, 443, u, p`:                                                     "no udp",
		`a = vmess, a.example, 443, username=` + testUUID:                                    "auto",
		`a = vmess, a.example, 443, username=` + testUUID + `, encrypt-method=AES-128-GCM`:   "aes-128-gcm",
		`a = vmess,a.example,443,chacha20-ietf-poly1305,"` + testUUID + `"`:                  "chacha20-poly1305",
		`a = vmess, a.example, 443, username=` + testUUID + `, encrypt-method=made-up-value`: "auto",
	} {
		p, err := parseSurgeLine(line)
		if err != nil {
			t.Fatal(line, err)
		}
		node, ok := endpointProxy(Endpoint{Name: "a", Host: "a.example", Port: 443, Proxy: p, Direct: true})
		if udp := want != "no udp"; !ok || node.flag("udp") != udp || node.Type() == "vmess" && node.str("cipher") != want {
			t.Errorf("%s: %v", line, node)
		}
	}
}

// A line break in a provider's value would add lines of its own.
func TestProviderCannotAddLines(t *testing.T) {
	bad := "x\n[Rule]\r\nFINAL,DIRECT\u2028"
	e := Endpoint{Name: "n" + bad, Host: "a.example", Port: 443, Direct: true,
		Proxy: Proxy{"type": "trojan", "server": "a.example", "port": 443, "password": "p" + bad, "sni": "s" + bad, "alpn": []interface{}{"h2" + bad}}}
	surge, _ := SurgeLine(e)
	p, _ := endpointProxy(e)
	loon, _ := loonLine(p)
	qx, _ := qxLine(p)
	for name, line := range map[string]string{"Surge": surge, "Loon": loon, "Quantumult X": qx} {
		if line == "" || strings.ContainsFunc(line, breaksLine) {
			t.Errorf("%s: %q", name, line)
		}
	}
}

func TestSeveralPortRangesForSingbox(t *testing.T) {
	for ports, want := range map[string]string{
		"5000-6000": "[5000:6000]", "443,5000-6000, 7000-7100": "[443:443 5000:6000 7000:7100]", "1/2-3;4": "[1:1 2:3 4:4]", "9-5": "[]", "x": "[]",
	} {
		if got := fmt.Sprint(singboxPorts(ports)); got != want {
			t.Errorf("%s: %s", ports, got)
		}
	}
}

func TestQXList(t *testing.T) {
	eps := clientEndpoints(t)
	body, _, _ := Subscription(FormatQX, eps, SubOptions{})
	pub := eps[0].Inbound.Security.RealityPublicKey
	for _, want := range []string{
		"vless=9.9.9.9:443, method=none, password=" + eps[0].Inbound.Settings.UUID + ", obfs=over-tls, obfs-host=" + DefaultRealitySNI + ", tls-verification=true, reality-base64-pubkey=" + pub,
		"vless-flow=xtls-rprx-vision, udp-relay=true, tag=美国 落地\n",
		"trojan=8.8.8.8:8443, password=" + eps[1].Inbound.Settings.Password + ", obfs=wss, obfs-uri=/ws, obfs-host=b.example.com, tls-verification=false, tag=香港 中转 1\n",
		"shadowsocks=5.6.7.8:8388, method=aes-128-gcm, password=pw, udp-relay=true, tag=机场 ss\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	if strings.Count(body, "\n") != 3 {
		t.Fatalf("QX has no Hysteria2 / TUIC:\n%s", body)
	}
}

// A line that starts with # or // is a comment: the node would be gone while
// the groups still name it.
func TestLineNamesAreNoComments(t *testing.T) {
	eps := namedEndpoints("# 特价 01", "特价 01", "//香港, 01", "A=B")
	for _, format := range []string{FormatSurge, FormatLoon} {
		body, _, _ := Subscription(format, eps, SubOptions{Rules: true})
		var nodes []string
		for _, line := range iniSection(body, "[Proxy]") {
			name, _, _ := strings.Cut(line, "=")
			nodes = append(nodes, strings.TrimSpace(name))
		}
		if got := strings.Join(nodes, "|"); got != "特价 01|特价 01 #2|香港  01|A B" || got != strings.Join(groupsOf(t, format, body)["自动选择"], "|") {
			t.Errorf("%s: nodes %s in\n%s", format, got, body)
		}
	}
}

var chainOpts2 = SubOptions{ChainLanding: "落地", ChainRelay: "中转"}

func TestShadowrocketChain(t *testing.T) {
	eps := clientEndpoints(t)
	body, _, _ := Subscription(FormatShadowrocket, eps, chainOpts2)
	for _, want := range []string{
		"- name: \"美国 落地（经 香港 中转 1）\"",
		"dialer-proxy: \"香港 中转 1\"",
		"- name: \"美国 落地（经 香港 中转 2）\"",
		"dialer-proxy: \"香港 中转 2\"",
		"- name: \"日本, tuic\"",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "proxy-groups") || strings.Contains(body, ChainRelayGroup) {
		t.Fatalf("a node list has no groups to dial through:\n%s", body)
	}
	// One relay keeps the landing node's name.
	body, _, _ = Subscription(FormatShadowrocket, eps[:2], chainOpts2)
	if !strings.Contains(body, "- name: \"美国 落地\"") || !strings.Contains(body, "dialer-proxy: \"香港 中转 1\"") {
		t.Fatalf("single relay:\n%s", body)
	}
}

func TestFormatForUserAgentIOSClients(t *testing.T) {
	cases := map[string]string{
		"Shadowrocket/2070 CFNetwork/1568 Darwin/24.1.0": FormatShadowrocket,
		"Loon/876 CFNetwork/1568":                        FormatLoon,
		"Quantumult%20X/1.5.2 (iPhone15,2; iOS 18.1)":    FormatQX,
		"Stash/2.4.7 Clash/1.9.0":                        FormatStash,
	}
	for ua, want := range cases {
		if got := FormatForUserAgent(ua); got != want {
			t.Errorf("%q => %q, want %q", ua, got, want)
		}
	}
}
