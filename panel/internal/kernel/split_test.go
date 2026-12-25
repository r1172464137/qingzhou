package kernel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func splitInbound() Inbound {
	unlock := Endpoint{Host: "5.6.7.8", Port: 8388, Proxy: Proxy{"type": "ss", "server": "5.6.7.8", "port": 8388,
		"cipher": "aes-128-gcm", "password": "pw"}}
	return Inbound{ID: 1, Protocol: ProtocolTrojan, Port: 443, Settings: Settings{Password: "p"},
		Security: Security{Type: SecurityTLS, SNI: "a.example.com", CertPEM: "c", KeyPEM: "k"}, Users: chainUser,
		Split: []SplitRule{
			{Categories: []string{"netflix", "cn"}, Action: SplitProxy, OutboundID: 9, Via: &unlock},
			{Categories: []string{"ads", "bt"}, Action: SplitBlock},
			{Domains: []string{"example.com"}, IPs: []string{"1.2.3.0/24"}, Action: SplitDirect},
			{Categories: []string{"openai"}, Action: SplitProxy, OutboundID: 10, Via: &Endpoint{}},
		}}
}

func ruleTargets(rules []interface{}, key string) []string {
	var out []string
	for _, r := range rules {
		m := r.(map[string]interface{})
		t, _ := m[key].(string)
		if a, ok := m["action"].(string); ok {
			t = a
		}
		if u, ok := m["user"]; ok && u != nil {
			t += "(u)"
		}
		if u, ok := m["auth_user"]; ok && u != nil {
			t += "(u)"
		}
		out = append(out, t)
	}
	return out
}

func TestMemberRouting(t *testing.T) {
	in := splitInbound()
	in.Users = append(in.Users, User{ID: 8, Password: "other"})
	via := in.Split[0].Via
	in.Split = append(MemberRules(7, []SplitRule{
		{Domains: []string{"example.org"}, Action: SplitBlock},
		{IPs: []string{"192.0.2.0/24"}, Action: SplitDirect},
	}, via), SplitRule{IPs: []string{"203.0.113.0/24"}, Action: SplitBlock})
	for _, kind := range []string{TypeXray, TypeSingbox} {
		for _, unmarked := range []bool{false, true} {
			result, err := RenderWith(kind, []Inbound{in}, RenderOptions{NoUserMarks: unmarked})
			if err != nil {
				t.Fatal(err)
			}
			cfg := renderJSONString(t, result.Files[0].Content)
			section, identity, target, block := "routing", "user", "outboundTag", "block"
			if kind == TypeSingbox {
				section, identity, target, block = "route", "auth_user", "outbound", "reject"
			}
			rules := cfg[section].(obj)["rules"].([]interface{})
			if kind == TypeSingbox {
				if rules[0].(obj)["action"] != "sniff" {
					t.Fatal("missing sniff")
				}
				rules = rules[1:]
			}
			for _, raw := range rules[:3] {
				ids := raw.(obj)[identity].([]interface{})
				if ids[0] != "u7" && ids[0] != "u7@qingzhou" {
					t.Fatal("wrong user", ids)
				}
			}
			direct := "qingzhou-u7"
			if unmarked {
				direct = "direct"
			}
			first := ruleTargets(rules[:3], target)
			if first[0] != block+"(u)" || first[1] != direct+"(u)" {
				t.Fatal(kind, first)
			}
			tag := rules[2].(obj)[target].(string)
			out := outboundByTag(cfg, tag)
			if out == nil || (out["protocol"] != "shadowsocks" && out["type"] != "shadowsocks") {
				t.Fatal("missing exit", out)
			}
			if unmarked && (strings.Contains(result.Files[0].Content, `"mark"`) || strings.Contains(result.Files[0].Content, `"routing_mark"`)) {
				t.Fatal("unexpected socket mark")
			}
			if !strings.Contains(strings.Join(ruleTargets(rules[3:], target), ","), block) {
				t.Fatal("missing inherited rule")
			}
		}
	}
}

func TestSplitXray(t *testing.T) {
	cfg := renderJSON(t, TypeXray, []Inbound{splitInbound()})
	rules := cfg["routing"].(map[string]interface{})["rules"].([]interface{})
	got := strings.Join(ruleTargets(rules, "outboundTag"), ",")
	want := strings.Join([]string{
		// netflix + cn → unlock node: domains, then China IPs; users first.
		"via-1-t9-u7(u)", "via-1-t9", "via-1-t9-u7(u)", "via-1-t9",
		// ads (domains) and BT (protocol) → block.
		"block(u)", "block", "block(u)", "block",
		// custom domain / IP → direct, users through their counted outbound.
		"qingzhou-u7(u)", "direct", "qingzhou-u7(u)", "direct",
		// target deleted → dropped.
		"block(u)", "block",
		// everything else: the users' direct rule.
		"qingzhou-u7(u)",
	}, ",")
	if got != want {
		t.Fatalf("rules:\n got %s\nwant %s", got, want)
	}
	first := rules[0].(map[string]interface{})
	if d := first["domain"].([]interface{}); len(d) != 2 || d[0] != "geosite:netflix" || d[1] != "geosite:cn" {
		t.Fatalf("netflix + cn domains: %v", first)
	}
	if ip := rules[2].(map[string]interface{})["ip"].([]interface{}); len(ip) != 1 || ip[0] != "geoip:cn" {
		t.Fatalf("cn IPs: %v", rules[2])
	}
	if p := rules[6].(map[string]interface{})["protocol"].([]interface{}); p[0] != "bittorrent" {
		t.Fatalf("bt: %v", rules[6])
	}
	if d := rules[9].(map[string]interface{})["domain"].([]interface{}); d[0] != "domain:example.com" {
		t.Fatalf("custom domain: %v", rules[9])
	}
	if ob := outboundByTag(cfg, "via-1-t9-u7"); ob == nil || ob["protocol"] != "shadowsocks" {
		t.Fatalf("split outbound: %v", ob)
	}
}

func TestSplitSingboxWithChain(t *testing.T) {
	in := splitInbound()
	in.Via = &Endpoint{Host: "9.9.9.9", Port: 443, Proxy: Proxy{"type": "trojan", "server": "9.9.9.9", "port": 443, "password": "x"}}
	r, err := RenderWith(TypeSingbox, []Inbound{in}, RenderOptions{RuleSetMirror: "https://gh.example.com", SingboxHTTPClient: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg := renderJSONString(t, r.Files[0].Content)
	route := cfg["route"].(map[string]interface{})
	rules := route["rules"].([]interface{})
	got := strings.Join(ruleTargets(rules, "outbound"), ",")
	want := strings.Join([]string{
		"sniff",
		"via-1-t9-u7(u)", "via-1-t9", // rule sets (netflix + cn)
		"reject(u)", "reject", // ads rule set
		"reject(u)", "reject", // bt
		"qingzhou-u7(u)", "direct", "qingzhou-u7(u)", "direct", // custom domain, IP
		"reject(u)", "reject", // deleted target
		"via-1-u7(u)", "via-1", // the chained default exit
		"qingzhou-u7(u)",
	}, ",")
	if got != want {
		t.Fatalf("rules:\n got %s\nwant %s", got, want)
	}
	sets := route["rule_set"].([]interface{})
	if len(sets) != 5 { // netflix, cn (geosite + geoip), ads, openai
		t.Fatalf("rule sets defined once each: %v", sets)
	}
	first := sets[0].(map[string]interface{})
	if first["tag"] != "geosite-netflix" || first["url"] != "https://gh.example.com/https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-netflix.srs" {
		t.Fatalf("rule set: %v", first)
	}
	if u := sets[2].(map[string]interface{})["url"].(string); !strings.Contains(u, "sing-geoip/rule-set/geoip-cn.srs") {
		t.Fatalf("geoip rule set: %s", u)
	}
	if cfg["experimental"] == nil || first["http_client"] != "rule-set" || cfg["http_clients"] == nil {
		t.Fatal("rule sets need the cache file and an explicit HTTP client")
	}
}

func TestNormalizeSplitRules(t *testing.T) {
	got, err := NormalizeSplitRules([]SplitRule{{Domains: []string{" *.Example.COM. ", ""}, IPs: []string{"1.2.3.4"},
		Categories: []string{"bt", "bt"}, Action: SplitBlock}})
	if err != nil || got[0].Domains[0] != "example.com" || got[0].IPs[0] != "1.2.3.4/32" || len(got[0].Categories) != 1 {
		t.Fatalf("normalize: %+v %v", got, err)
	}
	for _, bad := range [][]SplitRule{
		{{Action: SplitDirect}},
		{{Categories: []string{"nope"}, Action: SplitDirect}},
		{{Domains: []string{"bad domain"}, Action: SplitDirect}},
		{{IPs: []string{"1.2.3"}, Action: SplitDirect}},
		{{Categories: []string{"ads"}, Action: SplitProxy}},
		{{Categories: []string{"ads"}, Action: "nowhere"}},
	} {
		if _, err := NormalizeSplitRules(bad); err == nil {
			t.Fatalf("must reject %+v", bad)
		}
	}
	if _, err := Render(TypeSnell, []Inbound{{ID: 1, Protocol: ProtocolSnell, Port: 1, Split: got}}); err == nil {
		t.Fatal("snell has no 分流")
	}
}

func TestXrayGeoData(t *testing.T) {
	files := XrayGeoData("https://gh.example.com/")
	if len(files) != 2 || files[0].Name != "geosite.dat" ||
		files[0].URL != "https://gh.example.com/https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat" ||
		files[1].ChecksumURL != "https://gh.example.com/https://github.com/v2fly/geoip/releases/latest/download/geoip.dat.sha256sum" {
		t.Fatalf("geo data: %+v", files)
	}
}

func TestSplitTargetDraft(t *testing.T) {
	raw := "geosite:cn, geoip:cn, geosite:google@cn geosite:geolocation-!cn\n" +
		"https://[2001:db8::1]:8443/path\n" +
		`regexp:^img[0-9]{1,3}\.example\.org$` + "\n" +
		"example.com, domain:example.com, full:a.example.com,keyword:video"
	draft := ParseSplitTargets(raw, false)
	if len(draft.Errors) != 0 || len(draft.Changes) != 1 || !strings.Contains(draft.Changes[0], ":8443/path") ||
		strings.Join(draft.Targets.Categories, ",") != "cn" || len(draft.Targets.Domains) != 1 || draft.Count != 7 {
		t.Fatalf("mixed draft: %+v", draft)
	}
	first := strings.Join(draft.Lines, "\n")
	partial := ParseSplitTargets(strings.Replace(first, "geoip:cn\n", "", 1), false)
	if len(partial.Targets.Categories) != 0 || !strings.Contains(strings.Join(partial.Lines, "\n"), "geosite:cn") {
		t.Fatalf("one half of the preset was lost: %+v", partial)
	}
	if bad := ParseSplitTargets("ok.com\n"+`regexp:^a{1,3}\.cn$, b.com`+"\next:file:ads", false); len(bad.Errors) != 2 || !strings.Contains(bad.Errors[0], "第 2 行") {
		t.Fatalf("unsafe split: %+v", bad)
	}
	if keywords := ParseSplitTargets("a.net full:b.net", true); strings.Join(keywords.Targets.Keywords, ",") != "a.net" || len(keywords.Targets.FullDomains) != 1 {
		t.Fatal(keywords)
	}
}

// The kernel drops the connections through an exit whose name changes, so a
// member's exits keep theirs whoever else comes or goes.
func TestMemberExitNamesDoNotDependOnOthers(t *testing.T) {
	exit := &Endpoint{Host: "203.0.113.9", Port: 443, Inbound: Inbound{ID: 9, Protocol: ProtocolShadowsocks, Settings: Settings{Method: "aes-128-gcm", Password: "x"}}}
	render := func(ids ...int64) string {
		in := Inbound{ID: 1, Protocol: ProtocolVLESS, Port: 443, Transport: Transport{Type: TransportTCP}, Security: Security{Type: SecurityNone}, Settings: Settings{UUID: "11111111-1111-4111-8111-111111111111"}}
		for _, id := range ids {
			in.Users = append(in.Users, User{ID: id, UUID: fmt.Sprintf("11111111-1111-4111-8111-%012d", id)})
			in.Split = append(in.Split, MemberRules(id, []SplitRule{{Domains: []string{"a.org"}, Action: SplitBlock}, {Domains: []string{"b.org"}, Action: SplitProxy, OutboundID: 9, Via: exit}}, nil)...)
		}
		out, err := Render(TypeXray, []Inbound{in})
		if err != nil {
			t.Fatal(err)
		}
		return out.Files[0].Content
	}
	for _, cfg := range []string{render(3, 5, 7), render(7)} {
		if !strings.Contains(cfg, `"via-1-t9-u7"`) {
			t.Fatal(cfg)
		}
	}
}

func TestSplitLimitsAndTrial(t *testing.T) {
	for _, bad := range []SplitRule{
		{AllTargets: true, Ports: "1-99,100-65535"},
		{AllTargets: true, MemberScope: ScopeSelected, MemberIDs: []int64{2}},
		{AllTargets: true, Sources: []string{"0.0.0.0/1", "128.0.0.0/1", "::/0"}},
		{Domains: []string{"a.org"}, InboundScope: ScopeSelected},
		{Domains: []string{"a.org"}, MemberScope: ScopeSelected},
		{Categories: []string{"bt"}, Protocols: []string{"http"}},
		{AllTargets: true, Network: "tcp", Protocols: []string{"quic"}},
	} {
		bad.Action = SplitBlock
		if _, err := NormalizeSplitRules([]SplitRule{bad}); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	rules, err := NormalizeSplitRules([]SplitRule{
		{AllTargets: true, Network: "udp", Ports: "443", Action: SplitBlock},
		{Categories: []string{"google"}, Action: SplitBlock},
		{FullDomains: []string{"a.example.org"}, Action: SplitDirect, Network: "tcp", Ports: "443,8000-8090",
			MemberScope: ScopeSelected, MemberIDs: []int64{2}, InboundScope: ScopeSelected, InboundIDs: []int64{5}},
		{Domains: []string{"example.org"}, Action: SplitBlock, Disabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Everything that comes in through an entry may have a way out of its own.
	entry := SplitRule{AllTargets: true, InboundScope: ScopeSelected, InboundIDs: []int64{5}, Action: SplitProxy, OutboundID: 9}
	perEntry, err := NormalizeSplitRules([]SplitRule{{Domains: []string{"a.org"}, Action: SplitBlock}, entry})
	if err != nil {
		t.Fatal(err)
	}
	for inbound, want := range map[int64]int{5: 2, 6: 0} {
		hits, err := TrySplit(perEntry, SplitTrial{MemberID: 2, InboundID: inbound, Target: "b.org", Network: "tcp", Port: 443})
		if err != nil || len(hits) != 1 || hits[0].Position != want {
			t.Fatalf("entry %d: %+v %v", inbound, hits, err)
		}
	}
	trial := SplitTrial{MemberID: 2, InboundID: 5, Target: "a.example.org", Network: "tcp", Port: 8080}
	hits, err := TrySplit(rules, trial)
	if err != nil || len(hits) != 2 || !hits[0].Possible || hits[0].Position != 2 || hits[1].Position != 3 || hits[1].Possible {
		t.Fatal(hits, err)
	}
	rules[1].Disabled = true
	trial.InboundID = 6
	hits, err = TrySplit(rules, trial)
	if err != nil || len(hits) != 1 || hits[0].Position != 0 {
		t.Fatal(hits, err)
	}
	trial.Network, trial.Port = "udp", 443
	hits, err = TrySplit(rules, trial)
	if err != nil || len(hits) != 1 || hits[0].Position != 1 || hits[0].Possible {
		t.Fatal(hits, err)
	}
}

func TestSplitShadowUsesAllConditions(t *testing.T) {
	rules, err := NormalizeSplitRules([]SplitRule{
		{IPs: []string{"10.0.0.0/9", "10.128.0.0/9"}, Ports: "443,8000-8090", MemberScope: ScopeSelected, MemberIDs: []int64{3}, Action: SplitDirect},
		{IPs: []string{"10.0.0.0/8"}, Ports: "8080", MemberScope: ScopeSelected, MemberIDs: []int64{3}, Action: SplitBlock},
	})
	if err != nil {
		t.Fatal(err)
	}
	if issues := SplitIssues(rules, nil); len(issues) != 1 || !issues[0].Blocking {
		t.Fatal(issues)
	}
	if issues := SplitIssues(rules, rules); len(issues) != 1 || issues[0].Blocking {
		t.Fatal(issues)
	}
	rules[1].MemberIDs = nil
	rules[1].MemberScope = ScopeAll
	if issues := SplitIssues(rules, nil); len(issues) != 1 || issues[0].Blocking {
		t.Fatal(issues)
	}
}

func TestSharedMemberExitKeepsInboundIPPolicy(t *testing.T) {
	for _, kind := range []string{TypeXray, TypeSingbox} {
		exit := &Endpoint{Inbound: Inbound{ID: 9}, Host: "exit.example.org", Port: 443, Proxy: Proxy{"type": "trojan", "server": "exit.example.org", "port": 443, "password": "out"}}
		var ins []Inbound
		for i, policy := range []string{OutboundPreferIPv4, OutboundPreferIPv6, OutboundPreferIPv4} {
			in := splitInbound()
			in.ID, in.Port, in.OutboundIPStrategy = int64(i+1), 443+i, policy
			in.Split = MemberRules(7, []SplitRule{{AllTargets: true, Network: "tcp", Ports: "443,8000-8090", SourcePorts: "2345,9100-9300", Action: SplitProxy, OutboundID: 9, Via: exit}}, exit)
			ins = append(ins, in)
		}
		cfg := renderJSON(t, kind, ins)
		assertPreferredDialer(t, kind, outboundByTag(cfg, "via-1-t9-u7"), OutboundPreferIPv4, true)
		assertPreferredDialer(t, kind, outboundByTag(cfg, "via-2-t9-u7"), OutboundPreferIPv6, true)
		if raw, _ := json.Marshal(cfg["outbounds"]); strings.Contains(string(raw), `"tag":"via-3-`) || strings.Contains(string(raw), `"tag":"via-1-s`) {
			t.Fatal("duplicate exit", kind)
		}
	}
}
