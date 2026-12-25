package kernel

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestInfoNotices(t *testing.T) {
	expire := time.Date(2026, 12, 31, 23, 59, 0, 0, time.Local).UnixMilli()
	got := InfoNotices(expire, 30<<30, 100<<30)
	if strings.Join(got, "|") != "⏳ 到期 2026-12-31|📊 剩余 70.00GB / 100.00GB" {
		t.Fatalf("limited: %q", got)
	}
	got = InfoNotices(0, 1536, 0)
	if strings.Join(got, "|") != "⏳ 长期有效|📊 已用 1.50KB" {
		t.Fatalf("unlimited: %q", got)
	}
	if got := InfoNotices(0, 200, 100); got[1] != "📊 剩余 0B / 100B" {
		t.Fatalf("over the limit: %q", got)
	}
}

// Notices come first in every format, keep their names and stay out of
// the region groups.
func TestSubscriptionNotices(t *testing.T) {
	opts := SubOptions{RegionGroups: true, Notices: InfoNotices(0, 0, 100<<30)}
	eps := namedEndpoints("香港 01")
	for _, format := range []string{FormatClash, FormatStash, FormatSingbox, FormatSurge, FormatShadowrocket, FormatLoon, FormatQX} {
		body, _, err := Subscription(format, eps, opts)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		a, b := strings.Index(body, "⏳ 长期有效"), strings.Index(body, "香港 01")
		if a < 0 || b < 0 || a > b || !strings.Contains(body, "📊 剩余 100.00GB / 100.00GB") {
			t.Fatalf("%s: notices first:\n%s", format, body)
		}
		if strings.Contains(body, "英国") {
			t.Fatalf("%s: a notice formed a region group:\n%s", format, body)
		}
	}
	body, _, _ := Subscription(FormatBase64, nil, SubOptions{Notices: []string{"⚠️ 订阅已过期，请联系管理员"}})
	raw, _ := base64.StdEncoding.DecodeString(body)
	if lines := strings.Split(strings.TrimSpace(string(raw)), "\n"); len(lines) != 1 || !strings.HasPrefix(lines[0], "ss://") || !strings.Contains(lines[0], "@127.0.0.1:1") {
		t.Fatalf("base64 notice: %q", raw)
	}
}

// groupsOf reads the groups of a profile with their members, the default first.
func groupsOf(t *testing.T, format, body string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	add := func(name string, fields []string) {
		out[name] = slices.DeleteFunc(fields, func(f string) bool { return strings.Contains(f, "=") })
	}
	switch format {
	case FormatSingbox:
		var cfg struct {
			Outbounds []struct {
				Tag       string
				Outbounds []string
			}
		}
		if err := json.Unmarshal([]byte(body), &cfg); err != nil {
			t.Fatal(err)
		}
		for _, o := range cfg.Outbounds {
			if o.Outbounds != nil {
				out[o.Tag] = o.Outbounds
			}
		}
	case FormatSurge, FormatLoon:
		for _, line := range iniSection(body, "[Proxy Group]") {
			name, rest, _ := strings.Cut(line, " = ")
			add(name, splitSurgeFields(rest)[1:])
		}
	case FormatQX:
		for _, line := range iniSection(body, "[policy]") {
			_, rest, _ := strings.Cut(line, " = ")
			fields := splitSurgeFields(rest)
			add(fields[0], fields[1:])
		}
	default:
		var cfg struct {
			Groups []struct {
				Name    string
				Proxies []string
			} `yaml:"proxy-groups"`
		}
		if err := yaml.Unmarshal([]byte(body), &cfg); err != nil {
			t.Fatal(err)
		}
		for _, g := range cfg.Groups {
			out[g.Name] = g.Proxies
		}
	}
	return out
}

const noNodes = "⚠️ 暂时没有可用节点，请稍后更新订阅"

// A notice connects nowhere: the node selection lists it after the automatic
// one, and when there is no node, after DIRECT.
func TestNoticesAreNeverTheDefault(t *testing.T) {
	info := InfoNotices(0, 0, 0)
	for _, format := range []string{FormatClash, FormatStash, FormatSingbox, FormatSurge, FormatShadowrocket, FormatLoon, FormatQX} {
		direct := "DIRECT"
		if format == FormatSingbox || format == FormatQX {
			direct = "direct"
		}
		for name, opts := range map[string]SubOptions{
			"plain": {}, "regions": {RegionGroups: true}, "rules": {Rules: true, RuleGroups: allRuleGroupKeys()},
		} {
			if !opts.Rules && (format == FormatShadowrocket || format == FormatLoon || format == FormatQX) {
				continue // a node list
			}
			opts.Notices = info
			nodes := []string{"香港 01", "其他"}
			body, _, err := Subscription(format, namedEndpoints(nodes...), opts)
			if err != nil {
				t.Fatal(err)
			}
			groups := groupsOf(t, format, body)
			auto := []string{"自动选择"}
			if opts.RegionGroups || opts.Rules {
				auto = append(auto, "🇭🇰 香港")
			}
			if !slices.Equal(groups["节点选择"], slices.Concat(auto, info, nodes)) || !slices.Equal(groups["自动选择"], nodes) {
				t.Errorf("%s %s: %v", format, name, groups)
			}

			opts.Notices = []string{noNodes}
			body, _, err = Subscription(format, nil, opts)
			if err != nil {
				t.Fatal(err)
			}
			groups = groupsOf(t, format, body)
			if !slices.Equal(groups["节点选择"], []string{direct, noNodes}) || !slices.Equal(groups["自动选择"], []string{direct}) {
				t.Errorf("%s %s without nodes: %v", format, name, groups)
			}
			// These load rule sets and names through a node.
			if (format == FormatClash || format == FormatStash || format == FormatSingbox) && len(groups) != 2 {
				t.Errorf("%s %s keeps rules without a node: %v", format, name, groups)
			}
		}
	}
}

// The same for a template's groups that take every node. Notices stay in the
// automatic ones, which may be the only place to see them.
func TestTemplateNoticesAreNeverTheDefault(t *testing.T) {
	recipe := TemplateBuilder{Version: 1, Preset: "custom", Final: builderMain, Groups: []TemplateBuilderGroup{
		{Name: "手动", Type: "select"}, {Name: "自动", Type: "url-test"}, {Name: "香港", Type: "url-test", Filter: "港"}}}
	for _, slot := range TemplateSlots {
		tpl, err := BuildSubscriptionTemplate(TemplateKindOf(slot), recipe)
		if err != nil {
			t.Fatal(err)
		}
		direct := "DIRECT"
		if slot == TemplateSingbox {
			direct = "direct"
		}
		render := func(eps []Endpoint, notices ...string) (string, map[string][]string) {
			t.Helper()
			body, _, err := Subscription(slot, eps, SubOptions{Templates: map[string]string{slot: tpl}, Notices: notices})
			if err != nil {
				t.Fatal(err)
			}
			return body, groupsOf(t, slot, body)
		}
		body, groups := render(namedEndpoints("香港 01", "其他"), "⏳ 长期有效")
		if slot == TemplateSurge {
			// Surge fills the groups itself, in the order of the proxies.
			if proxies := iniSection(body, "[Proxy]"); !strings.HasPrefix(proxies[len(proxies)-1], "⏳ 长期有效") {
				t.Errorf("surge: %v", proxies)
			}
		} else if want := []string{"香港 01", "其他", "⏳ 长期有效"}; !slices.Equal(groups["手动"], want) || !slices.Equal(groups["自动"], want) {
			t.Errorf("%s: %v", slot, groups)
		}

		_, groups = render(nil, noNodes)
		if want := []string{"手动", "自动", "香港", direct, noNodes}; !slices.Equal(groups["节点选择"], want) ||
			!slices.Equal(groups["手动"], want[3:]) || !slices.Equal(groups["自动"], want[3:]) || !slices.Equal(groups["香港"], want[3:4]) {
			t.Errorf("%s without nodes: %v", slot, groups)
		}
	}

	// A filter that keeps no node may still match a notice.
	tpl := "proxy-groups:\n  - {name: 其他, type: select, include-all: true, filter: \"^(?!.*港).*$\"}\nrules: [\"MATCH,其他\"]\n"
	opts := SubOptions{Templates: map[string]string{TemplateClash: tpl}, Notices: []string{"⏳ 长期有效"}}
	body, _, err := Subscription(FormatClash, namedEndpoints("香港 01"), opts)
	if err != nil || !slices.Equal(groupsOf(t, FormatClash, body)["其他"], []string{"DIRECT", "⏳ 长期有效"}) {
		t.Fatalf("%v\n%s", err, body)
	}
	// Groups with nodes of the template's own stay as they are.
	opts.Templates[TemplateClash] = "proxy-providers:\n  own: {type: http, url: \"https://example.com/sub\"}\n" + tpl
	opts.Templates[TemplateSurge] = "[Proxy]\n公司 = https, proxy.example.com, 443\n[Proxy Group]\n全部 = select, include-all-proxies=1\n"
	for format, want := range map[string]string{FormatClash: "include-all: true", FormatSurge: "全部 = select, include-all-proxies=1\n"} {
		if body, _, err := Subscription(format, nil, opts); err != nil || !strings.Contains(body, want) {
			t.Errorf("%s: %v\n%s", format, err, body)
		}
	}
}

// An app that cannot use any of the nodes gets a node that says so instead of
// an empty profile.
func TestSubscriptionExplainsUnusableNodes(t *testing.T) {
	reality := Endpoint{Name: "美国", Host: "203.0.113.1", Port: 443, Inbound: Inbound{ID: 1, Protocol: ProtocolVLESS, Port: 443,
		Transport: Transport{Type: TransportTCP}, Settings: Settings{UUID: "11111111-1111-4111-8111-111111111111", Flow: "xtls-rprx-vision"},
		Security: Security{Type: SecurityReality, SNI: "a.example", Fingerprint: "chrome", RealityPublicKey: "k", RealityShortIDs: []string{"ab"}}}}
	const surge = "⚠️ Surge 不支持这些节点，请换其他客户端"
	for _, format := range []string{FormatClash, FormatStash, FormatSingbox, FormatSurge, FormatShadowrocket, FormatLoon, FormatQX, FormatBase64} {
		body, _, err := Subscription(format, []Endpoint{reality}, SubOptions{})
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if format == FormatBase64 {
			raw, _ := base64.StdEncoding.DecodeString(body)
			body = string(raw)
		}
		if strings.Contains(body, "不支持这些节点") != (format == FormatSurge) {
			t.Errorf("%s:\n%s", format, body)
		}
	}
	both, _, err := Subscription(FormatSurge, append(namedEndpoints("香港 01"), reality), SubOptions{Notices: []string{"⏳ 长期有效"}})
	if err != nil || strings.Contains(both, "不支持") {
		t.Fatal(both, err)
	}
	none, _, err := Subscription(FormatSurge, nil, SubOptions{})
	if err != nil || strings.Contains(none, "不支持") {
		t.Fatal(none, err)
	}
	if body, _, _ := Subscription(FormatSurge, []Endpoint{reality}, SubOptions{}); !strings.Contains(body, surge+" = ss, 127.0.0.1, 1") {
		t.Fatal(body)
	}
}
