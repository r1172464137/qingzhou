package kernel

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func renderJSON(t *testing.T, kernelType string, inbounds []Inbound) map[string]interface{} {
	t.Helper()
	r, err := Render(kernelType, inbounds)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(r.Files[0].Content), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func outboundByTag(cfg map[string]interface{}, tag string) map[string]interface{} {
	for _, o := range cfg["outbounds"].([]interface{}) {
		if m := o.(map[string]interface{}); m["tag"] == tag {
			return m
		}
	}
	return nil
}

func ruleOutbounds(rules []interface{}, key string) []string {
	var out []string
	for _, r := range rules {
		m := r.(map[string]interface{})
		if v, ok := m[key].(string); ok {
			out = append(out, v)
		} else if a, ok := m["action"].(string); ok {
			out = append(out, a)
		}
	}
	return out
}

var chainUser = []User{{ID: 7, UUID: "11111111-1111-4111-8111-111111111111", Password: "userpw"}}

func TestChainSingboxImportedProxy(t *testing.T) {
	via := Endpoint{Host: "1.2.3.4", Port: 443, Direct: true, Proxy: Proxy{
		"type": "trojan", "server": "1.2.3.4", "port": 443, "password": "tpw", "sni": "t.example.com"}}
	in := Inbound{ID: 1, Protocol: ProtocolVLESS, Port: 443, Settings: Settings{UUID: "00000000-0000-4000-8000-000000000000"},
		Security: Security{Type: SecurityNone}, Users: chainUser, Via: &via}
	plain := Inbound{ID: 2, Protocol: ProtocolTrojan, Port: 444, Settings: Settings{Password: "p"},
		Security: Security{Type: SecurityTLS, SNI: "a.example.com", CertPEM: "c", KeyPEM: "k"}, Users: chainUser}
	cfg := renderJSON(t, TypeSingbox, []Inbound{in, plain})

	ob := outboundByTag(cfg, "via-1")
	if ob == nil || ob["type"] != "trojan" || ob["server"] != "1.2.3.4" || ob["password"] != "tpw" || ob["routing_mark"] != nil {
		t.Fatalf("chain outbound: %v", ob)
	}
	if ob := outboundByTag(cfg, "via-1-u7"); ob == nil || ob["routing_mark"] != float64(UserMark(7)) {
		t.Fatalf("user chain outbound must carry the user's mark: %v", ob)
	}
	route := cfg["route"].(map[string]interface{})
	got := strings.Join(ruleOutbounds(route["rules"].([]interface{}), "outbound"), ",")
	if got != "via-1-u7,via-1,qingzhou-u7" || route["final"] != "direct" {
		t.Fatalf("rule order: %s", got)
	}
}

func TestChainXraySelfBuiltTargets(t *testing.T) {
	cert, key, err := SelfSignedCert("b.example.com")
	if err != nil {
		t.Fatal(err)
	}
	trojan := Inbound{ID: 9, Protocol: ProtocolTrojan, Port: 8443, Settings: Settings{Password: "tpw"},
		Transport: Transport{Type: TransportWS, Path: "/ws"},
		Security:  Security{Type: SecurityTLS, SNI: "b.example.com", CertMode: CertModeSelf, CertPEM: cert, KeyPEM: key, Fingerprint: "chrome"}}
	reality := Inbound{ID: 10, Protocol: ProtocolVLESS, Port: 443,
		Settings:  Settings{UUID: "22222222-2222-4222-8222-222222222222", Flow: FlowVision},
		Transport: Transport{Type: TransportTCP},
		Security: Security{Type: SecurityReality, SNI: "www.example.com", RealityPublicKey: "pub",
			RealityShortIDs: []string{"ab"}, Fingerprint: "chrome"}}

	a := Inbound{ID: 1, Protocol: ProtocolVLESS, Port: 1000, Settings: Settings{UUID: "00000000-0000-4000-8000-000000000000"},
		Security: Security{Type: SecurityNone}, Users: chainUser,
		Via: &Endpoint{Host: "5.6.7.8", Port: 8443, Direct: true, Inbound: trojan}}
	b := Inbound{ID: 2, Protocol: ProtocolShadowsocks, Port: 1001,
		Settings: Settings{Method: "aes-128-gcm", Password: "x"},
		Via:      &Endpoint{Host: "9.9.9.9", Port: 443, Direct: true, Inbound: reality}}
	cfg := renderJSON(t, TypeXray, []Inbound{a, b})

	ob := outboundByTag(cfg, "via-1")
	stream := ob["streamSettings"].(map[string]interface{})
	tls := stream["tlsSettings"].(map[string]interface{})
	pin, _ := certSHA256(cert)
	if ob["protocol"] != "trojan" || stream["network"] != "ws" || tls["pinnedPeerCertSha256"] != pin || tls["allowInsecure"] != nil {
		t.Fatalf("self-signed target must be pinned: %v", ob)
	}
	userOb := outboundByTag(cfg, "via-1-u7")
	if mark := userOb["streamSettings"].(map[string]interface{})["sockopt"].(map[string]interface{})["mark"]; mark != float64(UserMark(7)) {
		t.Fatalf("user chain outbound mark: %v", userOb)
	}
	r := outboundByTag(cfg, "via-2")
	user := r["settings"].(map[string]interface{})
	rs := r["streamSettings"].(map[string]interface{})["realitySettings"].(map[string]interface{})
	if user["flow"] != FlowVision || user["encryption"] != "none" || rs["publicKey"] != "pub" || rs["shortId"] != "ab" {
		t.Fatalf("reality target: %v", r)
	}
	rules := cfg["routing"].(map[string]interface{})["rules"].([]interface{})
	if got := strings.Join(ruleOutbounds(rules, "outboundTag"), ","); got != "via-1-u7,via-1,via-2,qingzhou-u7" {
		t.Fatalf("rule order: %s", got)
	}
}

func TestXrayTargetSettings(t *testing.T) {
	for _, tc := range []struct {
		target       chainTarget
		flat, nested string
	}{
		{chainTarget{Protocol: "vless", UUID: "id", Flow: FlowVision},
			`{"address":"h","encryption":"none","flow":"xtls-rprx-vision","id":"id","port":1}`,
			`{"vnext":[{"address":"h","port":1,"users":[{"encryption":"none","flow":"xtls-rprx-vision","id":"id"}]}]}`},
		{chainTarget{Protocol: "vmess", UUID: "id", Cipher: "auto"},
			`{"address":"h","id":"id","port":1,"security":"auto"}`,
			`{"vnext":[{"address":"h","port":1,"users":[{"id":"id","security":"auto"}]}]}`},
		{chainTarget{Protocol: "trojan", Password: "p"},
			`{"address":"h","password":"p","port":1}`,
			`{"servers":[{"address":"h","password":"p","port":1}]}`},
		{chainTarget{Protocol: "shadowsocks", Cipher: "aes-128-gcm", Password: "p"},
			`{"address":"h","method":"aes-128-gcm","password":"p","port":1}`,
			`{"servers":[{"address":"h","method":"aes-128-gcm","password":"p","port":1}]}`},
		{chainTarget{Protocol: "socks", Username: "u", Password: "p"},
			`{"address":"h","pass":"p","port":1,"user":"u"}`,
			`{"servers":[{"address":"h","port":1,"users":[{"pass":"p","user":"u"}]}]}`},
		{chainTarget{Protocol: "http"},
			`{"address":"h","port":1}`,
			`{"servers":[{"address":"h","port":1}]}`},
	} {
		tc.target.Host, tc.target.Port = "h", 1
		for nested, want := range map[bool]string{false: tc.flat, true: tc.nested} {
			got, err := json.Marshal(xrayTargetSettings(tc.target, nested))
			if err != nil || string(got) != want {
				t.Errorf("%s nested=%v: got %s (%v), want %s", tc.target.Protocol, nested, got, err, want)
			}
		}
	}
}

func TestXrayGRPCExit(t *testing.T) {
	vmess := func(field string) Proxy {
		b, _ := json.Marshal(map[string]string{"add": "1.2.3.4", "port": "443", "id": testUUID, "net": "grpc", "type": "multi", "path": "svc", field: "g.example.com", "tls": "tls"})
		return mustImportOne(t, "vmess://"+base64.StdEncoding.EncodeToString(b)).Proxy
	}
	vless := func(query string) Proxy {
		return mustImportOne(t, "vless://"+testUUID+"@1.2.3.4:443?security=tls&type=grpc&serviceName=svc"+query).Proxy
	}
	full, plain := `{"authority":"g.example.com","multiMode":true,"serviceName":"svc"}`, `{"serviceName":"svc"}`
	for name, tc := range map[string]struct {
		e    Endpoint
		want string
	}{
		"vless":             {Endpoint{Proxy: vless("&mode=multi&authority=g.example.com")}, full},
		"vmess of v2rayN":   {Endpoint{Proxy: vmess("host")}, full},
		"vmess of 3x-ui":    {Endpoint{Proxy: vmess("authority")}, full},
		"plain":             {Endpoint{Proxy: vless("&mode=gun&host=other.example.com")}, plain},
		"own with old host": {Endpoint{Inbound: Inbound{Protocol: ProtocolVLESS, Settings: Settings{UUID: testUUID}, Transport: Transport{Type: TransportGRPC, ServiceName: "svc", Host: "left.example.com"}}}, plain},
	} {
		tc.e.Host, tc.e.Port, tc.e.Direct = "1.2.3.4", 443, true
		ob, err := xrayChainOutbound(tc.e, "via", false)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, _ := json.Marshal(ob["streamSettings"].(obj)["grpcSettings"]); string(got) != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// Both a chained outbound and a 分流 exit follow the kernel's version.
func TestXrayOutboundFormFollowsKernel(t *testing.T) {
	via := func(id int64) *Endpoint {
		return &Endpoint{Host: "5.6.7.8", Port: 443, Direct: true, Inbound: Inbound{ID: id, Protocol: ProtocolShadowsocks, Port: 443,
			Settings: Settings{Method: "aes-128-gcm", Password: "x"}, Security: Security{Type: SecurityNone}}}
	}
	base := Inbound{ID: 1, Protocol: ProtocolShadowsocks, Port: 1000, Settings: Settings{Method: "aes-128-gcm", Password: "x"},
		Security: Security{Type: SecurityNone}}
	chained, split := base, base
	chained.Via = via(9)
	split.ID, split.Port = 2, 1001
	split.Split = []SplitRule{{Action: SplitProxy, OutboundID: 10, Domains: []string{"example.com"}, Via: via(10)}}
	for nested, field := range map[bool]string{false: "address", true: "servers"} {
		out, err := RenderWith(TypeXray, []Inbound{chained, split}, RenderOptions{XrayNestedOutbounds: nested})
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Outbounds []struct {
				Protocol string
				Settings map[string]interface{}
			}
		}
		if err := json.Unmarshal([]byte(out.Files[0].Content), &cfg); err != nil {
			t.Fatal(err)
		}
		dials := 0
		for _, ob := range cfg.Outbounds {
			if ob.Protocol != "shadowsocks" {
				continue
			}
			dials++
			if ob.Settings[field] == nil {
				t.Errorf("nested=%v: %v", nested, ob.Settings)
			}
		}
		if dials != 2 {
			t.Errorf("nested=%v: %d outbounds dial the target, want 2", nested, dials)
		}
	}
}

func TestChainBlockedWhenTargetGone(t *testing.T) {
	in := Inbound{ID: 3, Protocol: ProtocolShadowsocks, Port: 1000, Settings: Settings{Method: "aes-128-gcm", Password: "x"},
		Security: Security{Type: SecurityShadowTLS, SNI: "www.example.com", ShadowTLSPassword: "stlspassword"},
		Via:      &Endpoint{}}
	cfg := renderJSON(t, TypeSingbox, []Inbound{in})
	rule := cfg["route"].(map[string]interface{})["rules"].([]interface{})[0].(map[string]interface{})
	if rule["action"] != "reject" || len(rule["inbound"].([]interface{})) != 2 {
		t.Fatalf("sing-box must reject both the ShadowTLS front and its backend: %v", rule)
	}

	in.Security = Security{Type: SecurityNone}
	cfg = renderJSON(t, TypeXray, []Inbound{in})
	rule = cfg["routing"].(map[string]interface{})["rules"].([]interface{})[0].(map[string]interface{})
	if rule["outboundTag"] != "block" {
		t.Fatalf("xray must block: %v", rule)
	}
}

func TestCheckChainRejections(t *testing.T) {
	hy2 := Endpoint{Host: "1.1.1.1", Port: 443, Inbound: Inbound{Protocol: ProtocolHysteria2, Settings: Settings{Password: "p"},
		Security: Security{Type: SecurityTLS, SNI: "h.example.com"}}}
	if err := CheckChain(TypeXray, hy2); err == nil {
		t.Fatal("xray cannot dial hysteria2")
	}
	if err := CheckChain(TypeSingbox, hy2); err != nil {
		t.Fatalf("sing-box dials hysteria2: %v", err)
	}
	snell := Endpoint{Host: "1.1.1.1", Port: 443, Inbound: Inbound{Protocol: ProtocolSnell, Settings: Settings{Password: "p"}}}
	if err := CheckChain(TypeSingbox, snell); err == nil {
		t.Fatal("sing-box cannot dial snell")
	}
	if err := CheckChain(TypeSnell, hy2); err == nil {
		t.Fatal("snell kernel has no outbounds")
	}
	insecure := Endpoint{Host: "1.1.1.1", Port: 443, Proxy: Proxy{"type": "trojan", "server": "1.1.1.1", "port": 443,
		"password": "p", "skip-cert-verify": true}}
	if err := CheckChain(TypeXray, insecure); err == nil {
		t.Fatal("xray cannot skip certificate verification")
	}
	insecure.Proxy["fingerprint"] = strings.Repeat("ab", 32)
	if err := CheckChain(TypeXray, insecure); err != nil {
		t.Fatalf("a pinned certificate works: %v", err)
	}
	if _, err := Render(TypeSnell, []Inbound{{ID: 1, Protocol: ProtocolSnell, Port: 1, Via: &hy2}}); err == nil {
		t.Fatal("snell render must refuse a chained inbound")
	}
}

func renderJSONString(t *testing.T, content string) map[string]interface{} {
	t.Helper()
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(content), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Xray refuses its whole configuration over one exit like that, so it must
// not get that far.
func TestXrayExitsNeedEncryptionOverTheInternet(t *testing.T) {
	plain := Inbound{Protocol: ProtocolVLESS, Port: 443, Settings: Settings{UUID: "9f0b3c58-6d0e-4e6b-9a0c-5d8a4a3b7c11"}}
	reality := plain
	reality.Security = Security{Type: SecurityReality, SNI: "example.org", RealityPublicKey: "k"}
	encrypted := plain
	encrypted.Settings.Encryption = "mlkem768x25519plus.native.0rtt.k"
	for name, tc := range map[string]struct {
		host string
		in   Inbound
		opts RenderOptions
		ok   bool
	}{
		"public address": {host: "8.8.8.8", in: plain},
		"public IPv6":    {host: "2606:4700::1", in: plain},
		"domain":         {host: "exit.example.org", in: plain},
		"private":        {host: "10.220.0.2", in: plain, ok: true},
		"mesh":           {host: "100.64.3.4", in: plain, ok: true},
		"private IPv6":   {host: "fd00::1", in: plain, ok: true},
		"local name":     {host: "exit.lan", in: plain, ok: true},
		"reality":        {host: "8.8.8.8", in: reality, ok: true},
		"encryption":     {host: "8.8.8.8", in: encrypted, ok: true},
		"older Xray":     {host: "8.8.8.8", in: plain, opts: RenderOptions{XrayPlainExits: true}, ok: true},
		"shadowsocks":    {host: "8.8.8.8", in: Inbound{Protocol: ProtocolShadowsocks, Port: 8388, Settings: Settings{Method: "aes-128-gcm", Password: "p"}}, ok: true},
	} {
		if err := CheckChainWith(TypeXray, Endpoint{Host: tc.host, Port: tc.in.Port, Inbound: tc.in}, tc.opts); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
