package kernel

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

type SplitIssue struct {
	Earlier  int    `json:"earlier"`
	Later    int    `json:"later"`
	Kind     string `json:"kind"`
	Reason   string `json:"reason"`
	Blocking bool   `json:"blocking"`
}

func includesEvery[T comparable](a, b []T) bool {
	for _, v := range b {
		if !slices.Contains(a, v) {
			return false
		}
	}
	return true
}

func portsCover(a, b string) bool {
	if a == "" || a == "1-65535" {
		return true
	}
	if b == "" {
		return false
	}
	left, _ := portIntervals(a)
	right, _ := portIntervals(b)
	i := 0
	for _, v := range right {
		for i < len(left) && left[i].high < v.low {
			i++
		}
		if i == len(left) || left[i].low > v.low || left[i].high < v.high {
			return false
		}
	}
	return true
}

func cidrsCover(a, b []string) bool {
	if len(b) == 0 {
		return len(a) == 0 || allAddresses(a)
	}
	set := addressSet(a)
	for _, v := range b {
		p := netip.MustParsePrefix(v)
		for !set[p] && p.Bits() > 0 {
			p = netip.PrefixFrom(p.Addr(), p.Bits()-1).Masked()
		}
		if !set[p] {
			return false
		}
	}
	return true
}

func suffixOf(value, suffix string) bool {
	return value == suffix || strings.HasSuffix(value, "."+suffix)
}

func domainCovered(m splitMatch, value string, kind string) bool {
	for _, kw := range m.keywords {
		if strings.Contains(value, kw) {
			return true
		}
	}
	if kind == "keyword" {
		return false
	}
	for _, suffix := range m.domains {
		if suffixOf(value, suffix) {
			return true
		}
	}
	return kind == "full" && slices.Contains(m.full, value)
}

func (a SplitRule) covers(b SplitRule) bool {
	if a.MemberScope == ScopeSelected && (b.MemberScope != ScopeSelected || !includesEvery(a.MemberIDs, b.MemberIDs)) {
		return false
	}
	if a.InboundScope == ScopeSelected && (b.InboundScope != ScopeSelected || !includesEvery(a.InboundIDs, b.InboundIDs)) {
		return false
	}
	if a.Network != "" && a.Network != b.Network {
		return false
	}
	if len(a.Protocols) > 0 && (len(b.Protocols) == 0 || !includesEvery(a.Protocols, b.Protocols)) {
		return false
	}
	if !portsCover(a.Ports, b.Ports) || !portsCover(a.SourcePorts, b.SourcePorts) {
		return false
	}
	if len(a.Sources) > 0 && !cidrsCover(a.Sources, b.Sources) {
		return false
	}
	if a.AllTargets {
		return true
	}
	if b.AllTargets {
		return false
	}
	x, y := a.match(), b.match()
	if !includesEvery(x.geosite, y.geosite) || !includesEvery(x.geoip, y.geoip) || !includesEvery(x.protocols, y.protocols) || !includesEvery(x.regexps, y.regexps) {
		return false
	}
	if len(b.IPs) > 0 && !cidrsCover(a.IPs, b.IPs) {
		return false
	}
	for _, v := range y.domains {
		if !domainCovered(x, v, "domain") {
			return false
		}
	}
	for _, v := range y.full {
		if !domainCovered(x, v, "full") {
			return false
		}
	}
	for _, v := range y.keywords {
		if !domainCovered(x, v, "keyword") {
			return false
		}
	}
	return true
}

func disjoint[T comparable](a, b []T) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	for _, v := range b {
		if slices.Contains(a, v) {
			return false
		}
	}
	return true
}

func distinctPorts(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	x, _ := portIntervals(a)
	y, _ := portIntervals(b)
	for _, l := range x {
		for _, r := range y {
			if l.low <= r.high && r.low <= l.high {
				return false
			}
		}
	}
	return true
}

func prefixOverlap(a, b []string) bool {
	for _, v := range a {
		p := netip.MustParsePrefix(v)
		for _, w := range b {
			if p.Overlaps(netip.MustParsePrefix(w)) {
				return true
			}
		}
	}
	return false
}

func targetOverlap(a, b SplitRule) bool {
	if a.AllTargets || b.AllTargets || prefixOverlap(a.IPs, b.IPs) {
		return true
	}
	x, y := a.match(), b.match()
	for _, v := range y.domains {
		if domainCovered(x, v, "domain") {
			return true
		}
	}
	for _, v := range y.full {
		if domainCovered(x, v, "full") {
			return true
		}
	}
	for _, v := range y.keywords {
		if domainCovered(x, v, "keyword") {
			return true
		}
	}
	for _, pair := range [][2][]string{{x.geosite, y.geosite}, {x.geoip, y.geoip}, {x.protocols, y.protocols}, {x.regexps, y.regexps}} {
		if len(pair[0]) > 0 && len(pair[1]) > 0 && !disjoint(pair[0], pair[1]) {
			return true
		}
	}
	return false
}

func matchSignature(rule SplitRule) string {
	rule.Action, rule.OutboundID, rule.Remark = "", 0, ""
	if rule.MemberScope == "" {
		rule.MemberScope = ScopeAll
	}
	if rule.InboundScope == "" {
		rule.InboundScope = ScopeAll
	}
	data, _ := json.Marshal(rule)
	return string(data)
}

// Compare match pairs, not positions. Existing redundant rules can still
// be disabled, reassigned or removed without first rewriting the policy.
func SplitIssues(rules, previous []SplitRule) []SplitIssue {
	legacy := map[[2]string]int{}
	for i, a := range previous {
		if a.Disabled {
			continue
		}
		for _, b := range previous[i+1:] {
			if !b.Disabled && a.covers(b) {
				legacy[[2]string{matchSignature(a), matchSignature(b)}]++
			}
		}
	}
	issues := []SplitIssue{}
	for j, b := range rules {
		if b.Disabled {
			continue
		}
		for i, a := range rules[:j] {
			if a.Disabled || a.Network != "" && b.Network != "" && a.Network != b.Network || disjoint(a.MemberIDs, b.MemberIDs) || disjoint(a.InboundIDs, b.InboundIDs) || disjoint(a.Protocols, b.Protocols) || distinctPorts(a.Ports, b.Ports) || distinctPorts(a.SourcePorts, b.SourcePorts) {
				continue
			}
			if len(a.Sources) > 0 && len(b.Sources) > 0 && !prefixOverlap(a.Sources, b.Sources) {
				continue
			}
			issue := SplitIssue{Earlier: i + 1, Later: j + 1}
			switch {
			case a.covers(b):
				pair := [2]string{matchSignature(a), matchSignature(b)}
				issue.Blocking = legacy[pair] == 0
				if !issue.Blocking {
					legacy[pair]--
				}
				issue.Kind, issue.Reason = "shadow", "前一条覆盖了全部目标和限定条件"
				if b.covers(a) {
					issue.Kind, issue.Reason = "duplicate", "条件相同，请合并或删除重复规则"
				}
			case targetOverlap(a, b) || targetOverlap(b, a):
				issue.Kind, issue.Reason = "partial", "部分条件重叠，先匹配前一条，可编辑或拆分"
			case len(a.match().geosite)+len(a.match().geoip)+len(a.Regexps)+len(b.match().geosite)+len(b.match().geoip)+len(b.Regexps) > 0:
				issue.Kind, issue.Reason = "unknown", "分类或正则的交集取决于实际连接"
			default:
				continue
			}
			issues = append(issues, issue)
		}
	}
	return issues
}

type SplitTrial struct {
	MemberID   int64  `json:"memberId"`
	InboundID  int64  `json:"inboundId"`
	Target     string `json:"target"`
	Network    string `json:"network"`
	Protocol   string `json:"protocol"`
	Port       int    `json:"port"`
	Source     string `json:"source"`
	SourcePort int    `json:"sourcePort"`
}

type SplitHit struct {
	Position int    `json:"position"`
	Reason   string `json:"reason"`
	Possible bool   `json:"possible"`
}

func containsAddress(values []string, addr netip.Addr) bool {
	for _, v := range values {
		if netip.MustParsePrefix(v).Contains(addr) {
			return true
		}
	}
	return false
}

func (trial SplitTrial) targetMatch(rule SplitRule, ip netip.Addr) (string, bool) {
	if rule.AllTargets {
		return "全部目标", true
	}
	m := rule.match()
	if slices.Contains(m.protocols, trial.Protocol) {
		return "识别为 BT 下载", true
	}
	if ip.IsValid() && containsAddress(rule.IPs, ip) {
		return "目标 IP 在指定网段内", true
	}
	if !ip.IsValid() {
		if domainCovered(m, trial.Target, "full") {
			return "域名符合条件", true
		}
		for _, pattern := range rule.Regexps {
			if regexp.MustCompile(pattern).MatchString(trial.Target) {
				return "域名符合正则", true
			}
		}
	}
	if len(m.protocols) > 0 && trial.Protocol == "" {
		return "未填写识别协议，可能是 BT 下载", false
	}
	if len(m.geosite)+len(m.geoip) > 0 {
		return "需按入口实际分类文件判断", false
	}
	if !ip.IsValid() && len(m.ips) > 0 {
		return "没有目标 IP，试算不查询 DNS", false
	}
	if ip.IsValid() && len(m.domains)+len(m.full)+len(m.keywords)+len(m.regexps) > 0 {
		return "取决于入口能否识别域名", false
	}
	return "", false
}

func TrySplit(rules []SplitRule, t SplitTrial) ([]SplitHit, error) {
	t.Target = strings.TrimSpace(t.Target)
	ip, ipErr := netip.ParseAddr(t.Target)
	if ipErr != nil {
		t.Target = strings.ToLower(strings.TrimSuffix(t.Target, "."))
		if ipv4Text.MatchString(t.Target) || !splitDomainPattern.MatchString(t.Target) {
			return nil, fmt.Errorf("请输入域名或 IP")
		}
	}
	src, err := netip.ParseAddr(t.Source)
	if t.Source != "" && err != nil {
		return nil, fmt.Errorf("请填写入口可见的来源 IP")
	}
	if t.MemberID <= 0 || t.InboundID <= 0 || t.Network != "tcp" && t.Network != "udp" {
		return nil, fmt.Errorf("请选择成员、入口和网络")
	}
	if t.Port < 0 || t.Port > 65535 || t.SourcePort < 0 || t.SourcePort > 65535 {
		return nil, fmt.Errorf("请填写 1–65535 范围内的端口")
	}
	if t.Protocol != "" && !slices.Contains([]string{"http", "tls", "quic", "bittorrent"}, t.Protocol) {
		return nil, fmt.Errorf("识别协议无效")
	}
	if t.Network == "udp" && (t.Protocol == "http" || t.Protocol == "tls") || t.Network == "tcp" && t.Protocol == "quic" {
		return nil, fmt.Errorf("网络与识别协议不匹配")
	}
	var hits []SplitHit
rulesLoop:
	for i, r := range rules {
		if !r.Applies(t.MemberID, t.InboundID) || r.Network != "" && t.Network != r.Network {
			continue
		}
		var unknown []string
		for _, p := range []struct {
			ports string
			value int
			label string
		}{{r.Ports, t.Port, "目标端口"}, {r.SourcePorts, t.SourcePort, "来源端口"}} {
			if p.ports == "" || p.ports == "1-65535" {
				continue
			}
			if p.value == 0 {
				unknown = append(unknown, "缺少"+p.label)
				continue
			}
			if !portsCover(p.ports, fmt.Sprint(p.value)) {
				continue rulesLoop
			}
		}
		if len(r.Protocols) > 0 {
			if t.Protocol != "" && !slices.Contains(r.Protocols, t.Protocol) {
				continue
			}
			if t.Protocol == "" {
				unknown = append(unknown, "缺少识别协议")
			}
		}
		if len(r.Sources) > 0 {
			if src.IsValid() && !containsAddress(r.Sources, src) {
				continue
			}
			if !src.IsValid() {
				unknown = append(unknown, "缺少入口可见的来源 IP")
			}
		}
		reason, certain := t.targetMatch(r, ip)
		if reason == "" {
			continue
		}
		if !certain {
			unknown = append(unknown, reason)
		}
		if len(unknown) > 0 {
			hits = append(hits, SplitHit{i + 1, strings.Join(unknown, "，"), true})
			continue
		}
		return append(hits, SplitHit{i + 1, reason + "，其余限定均满足", false}), nil
	}
	return append(hits, SplitHit{0, "其余流量按策略默认去向处理", false}), nil
}
