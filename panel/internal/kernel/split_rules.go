package kernel

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	splitDomainPattern = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]*[a-z0-9_])?\.)*[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?$`)
	ipv4Text           = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){3}$`)
	splitKeyword       = regexp.MustCompile(`^[a-z0-9_.-]+$`)
	siteName           = regexp.MustCompile(`^[a-z0-9][a-z0-9._!-]*(@!?[a-z0-9][a-z0-9._-]*)?$`)
	ipName             = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
)

const ScopeSelected = "selected"
const ScopeAll = "all"

func (r SplitRule) Applies(member, entry int64) bool {
	return !r.Disabled && (r.MemberScope != ScopeSelected || slices.Contains(r.MemberIDs, member)) &&
		(r.InboundScope != ScopeSelected || slices.Contains(r.InboundIDs, entry))
}

func normalizeScope(scope *string, ids *[]int64, label string) error {
	if *scope == "" && *ids == nil {
		*scope = ScopeAll
	}
	if *scope == ScopeAll && len(*ids) == 0 {
		return nil
	}
	if *scope != ScopeSelected || len(*ids) == 0 {
		return fmt.Errorf("请明确选择%s范围，指定范围不能为空", label)
	}
	*ids = slices.Clone(*ids)
	slices.Sort(*ids)
	*ids = slices.Compact(*ids)
	if (*ids)[0] < 1 {
		return fmt.Errorf("%s编号无效", label)
	}
	return nil
}

type portInterval struct{ low, high int }

func portIntervals(input string) ([]portInterval, error) {
	var items []portInterval
	for _, word := range strings.FieldsFunc(input, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' || r == '\t' }) {
		low, high, rangePort := strings.Cut(word, "-")
		if !rangePort {
			high = low
		}
		start, e1 := strconv.ParseUint(low, 10, 16)
		end, e2 := strconv.ParseUint(high, 10, 16)
		if e1 != nil || e2 != nil || start < 1 || start > end {
			return nil, fmt.Errorf("端口 %q 无效，请填写 1–65535 或连续范围", word)
		}
		items = append(items, portInterval{int(start), int(end)})
	}
	if len(items) == 0 && strings.TrimSpace(input) != "" {
		return nil, fmt.Errorf("请填写端口")
	}
	slices.SortFunc(items, func(a, b portInterval) int { return a.low - b.low })
	var merged []portInterval
	for _, p := range items {
		n := len(merged)
		if n > 0 && p.low <= merged[n-1].high+1 {
			merged[n-1].high = max(merged[n-1].high, p.high)
			continue
		}
		merged = append(merged, p)
	}
	return merged, nil
}

func normalizePorts(value string) (string, error) {
	items, err := portIntervals(value)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, p := range items {
		word := strconv.Itoa(p.low)
		if p.low != p.high {
			word += "-" + strconv.Itoa(p.high)
		}
		parts = append(parts, word)
	}
	return strings.Join(parts, ","), nil
}

// A parent is covered if both children are covered, including when several
// smaller networks together form the entire address space.
func addressSet(values []string) map[netip.Prefix]bool {
	set := make(map[netip.Prefix]bool)
	for _, value := range values {
		p := netip.MustParsePrefix(value)
		set[p] = true
		for p.Bits() > 0 {
			addr := p.Addr().As16()
			bit := p.Bits() - 1
			if p.Addr().Is4() {
				bit += 96
			}
			addr[bit/8] ^= byte(128 >> (bit % 8))
			sibling := netip.AddrFrom16(addr)
			if p.Addr().Is4() {
				sibling = sibling.Unmap()
			}
			if !set[netip.PrefixFrom(sibling, p.Bits())] {
				break
			}
			p = netip.PrefixFrom(p.Addr(), p.Bits()-1).Masked()
			set[p] = true
		}
	}
	return set
}

func allAddresses(values []string) bool {
	if len(values) < 2 {
		return false
	}
	set := addressSet(values)
	return set[netip.PrefixFrom(netip.IPv4Unspecified(), 0)] && set[netip.PrefixFrom(netip.IPv6Unspecified(), 0)]
}

func addValue(list *[]string, value string) {
	if !slices.Contains(*list, value) {
		*list = append(*list, value)
	}
}

func (r *SplitRule) addTarget(kind, raw string) error {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch kind {
	case "domain", "full":
		value = strings.Trim(value, ".")
		if kind == "domain" {
			value = strings.TrimPrefix(value, "*.")
		}
		if len(value) > 253 || ipv4Text.MatchString(value) || !splitDomainPattern.MatchString(value) {
			return fmt.Errorf("域名 %q 格式错误", raw)
		}
		if kind == "full" {
			addValue(&r.FullDomains, value)
			return nil
		}
		addValue(&r.Domains, value)
	case "keyword":
		if !splitKeyword.MatchString(value) {
			return fmt.Errorf("关键词 %q 只能包含字母、数字、点、下划线和短横线", raw)
		}
		addValue(&r.Keywords, value)
	case "regexp":
		if raw == "" || regexpHasSeparator(raw) {
			return fmt.Errorf("正则须独占一行，字面逗号或空格请用 \\x2c 或 \\x20")
		}
		if _, err := regexp.Compile(raw); err != nil {
			return fmt.Errorf("正则无效，%v", err)
		}
		addValue(&r.Regexps, raw)
	case "geosite", "geoip":
		if len(value) > 150 || strings.Contains(value, "..") || !siteName.MatchString(value) || kind == "geoip" && !ipName.MatchString(value) {
			return fmt.Errorf("分类 %q 格式错误", raw)
		}
		if kind == "geoip" {
			addValue(&r.GeoIP, value)
			return nil
		}
		addValue(&r.Geosite, value)
	case "ip", "source":
		cidr, err := NormalizeAllowEntry(value)
		if err != nil {
			return fmt.Errorf("%q 不是合法的 IP 或网段", raw)
		}
		if kind == "source" {
			addValue(&r.Sources, cidr)
			return nil
		}
		addValue(&r.IPs, cidr)
	default:
		return fmt.Errorf("不支持 %q 前缀", kind)
	}
	return nil
}

func (r *SplitRule) foldPresets() {
	for _, c := range SplitCategories {
		if c.Key == "bt" {
			continue
		}
		if len(c.Geosite) > 0 && !slices.Contains(r.Geosite, c.Geosite[0]) {
			continue
		}
		if len(c.GeoIP) > 0 && !slices.Contains(r.GeoIP, c.GeoIP[0]) {
			continue
		}
		addValue(&r.Categories, c.Key)
		r.Geosite = slices.DeleteFunc(r.Geosite, func(v string) bool { return slices.Contains(c.Geosite, v) })
		r.GeoIP = slices.DeleteFunc(r.GeoIP, func(v string) bool { return slices.Contains(c.GeoIP, v) })
	}
}

func (r SplitRule) entryCount() int {
	return len(r.Domains) + len(r.FullDomains) + len(r.Keywords) + len(r.Regexps) + len(r.IPs) + len(r.Geosite) + len(r.GeoIP) + len(r.Sources)
}

func normalizeRule(raw SplitRule) (SplitRule, error) {
	r := SplitRule{Action: raw.Action, Disabled: raw.Disabled, AllTargets: raw.AllTargets, Remark: strings.TrimSpace(raw.Remark), Network: raw.Network,
		MemberScope: raw.MemberScope, MemberIDs: raw.MemberIDs, InboundScope: raw.InboundScope, InboundIDs: raw.InboundIDs}
	if utf8.RuneCountInString(r.Remark) > 160 {
		return r, fmt.Errorf("备注最多 160 个字")
	}
	if err := normalizeScope(&r.MemberScope, &r.MemberIDs, "成员"); err != nil {
		return r, err
	}
	if err := normalizeScope(&r.InboundScope, &r.InboundIDs, "入口"); err != nil {
		return r, err
	}
	for _, key := range raw.Categories {
		key = strings.TrimSpace(key)
		c, ok := splitCategory(key)
		if !ok {
			return r, fmt.Errorf("未知分类 %s", key)
		}
		if key == "bt" {
			addValue(&r.Categories, key)
		}
		for _, v := range c.Geosite {
			addValue(&r.Geosite, v)
		}
		for _, v := range c.GeoIP {
			addValue(&r.GeoIP, v)
		}
	}
	for _, field := range []struct {
		kind   string
		values []string
	}{
		{"domain", raw.Domains}, {"full", raw.FullDomains}, {"keyword", raw.Keywords}, {"regexp", raw.Regexps},
		{"geosite", raw.Geosite}, {"geoip", raw.GeoIP}, {"ip", raw.IPs}, {"source", raw.Sources},
	} {
		for _, v := range field.values {
			if strings.TrimSpace(v) == "" && (field.kind == "domain" || field.kind == "ip") {
				continue
			}
			kind := field.kind
			if prefix, rest, ok := strings.Cut(v, ":"); ok && kind == "domain" {
				kind, v = strings.ToLower(prefix), rest
				if kind == "source" {
					return r, fmt.Errorf("请在来源条件中填写来源地址")
				}
			}
			if err := r.addTarget(kind, v); err != nil {
				return r, err
			}
		}
	}
	r.foldPresets()
	if r.Network != "" && r.Network != "tcp" && r.Network != "udp" {
		return r, fmt.Errorf("网络请选择 TCP 或 UDP")
	}
	for _, p := range raw.Protocols {
		switch p {
		case "http", "tls":
			if r.Network == "udp" {
				return r, fmt.Errorf("UDP 不能搭配 HTTP 或 TLS 识别")
			}
		case "quic":
			if r.Network == "tcp" {
				return r, fmt.Errorf("TCP 不能搭配 QUIC 识别")
			}
		case "bittorrent":
		default:
			return r, fmt.Errorf("无法识别协议 %q", p)
		}
		addValue(&r.Protocols, p)
	}
	if slices.Contains(r.Categories, "bt") && len(r.Protocols) > 0 && !slices.Contains(r.Protocols, "bittorrent") {
		return r, fmt.Errorf("BT 下载与所选的识别协议冲突")
	}
	var err error
	r.Ports, err = normalizePorts(raw.Ports)
	if err != nil {
		return r, err
	}
	r.SourcePorts, err = normalizePorts(raw.SourcePorts)
	if err != nil {
		return r, err
	}
	targetCount := len(r.Categories) + r.entryCount() - len(r.Sources)
	if !r.AllTargets && targetCount == 0 {
		return r, fmt.Errorf("请选择目标，或明确开启全部目标")
	}
	if r.AllTargets && targetCount > 0 {
		return r, fmt.Errorf("全部目标不能与具体目标同时使用")
	}
	switch r.Action {
	case SplitDirect, SplitBlock:
	case SplitProxy:
		if raw.OutboundID <= 0 {
			return r, fmt.Errorf("请选择出站节点")
		}
		r.OutboundID = raw.OutboundID
	default:
		return r, fmt.Errorf("未知去向 %q", r.Action)
	}
	return r, nil
}

// A pre-existing pair of catch-all IP ranges is still editable and can
// be disabled. Only explicit, genuinely limited all-target rules can be added.
// Selected entries are such a limit: they give an entry a way out of its own,
// next to the policy's default for the others.
func NormalizeSplitRules(rules []SplitRule, previous ...SplitRule) ([]SplitRule, error) {
	if len(rules) > maxSplitRules {
		return nil, fmt.Errorf("分流规则最多 %d 条", maxSplitRules)
	}
	out := make([]SplitRule, 0, len(rules))
	entries := 0
	for i, raw := range rules {
		rule, err := normalizeRule(raw)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条分流，%w", i+1, err)
		}
		if (rule.AllTargets && rule.InboundScope != ScopeSelected || allAddresses(rule.IPs)) && rule.Network == "" && len(rule.Protocols) == 0 &&
			(rule.Ports == "" || rule.Ports == "1-65535") && (rule.SourcePorts == "" || rule.SourcePorts == "1-65535") &&
			(len(rule.Sources) == 0 || allAddresses(rule.Sources)) {
			same := slices.IndexFunc(previous, func(old SplitRule) bool {
				if rule.AllTargets || old.Disabled && !rule.Disabled {
					return false
				}
				old.Disabled = rule.Disabled
				return matchSignature(old) == matchSignature(rule)
			})
			if same < 0 {
				return nil, fmt.Errorf("第 %d 条分流，全部目标须指定入口，或实际限制网络、端口、识别协议或来源，其他流量请设置默认去向", i+1)
			}
			previous = slices.Delete(slices.Clone(previous), same, same+1)
		}
		entries += rule.entryCount()
		if entries > maxSplitEntries {
			return nil, fmt.Errorf("自定义匹配项最多 %d 个，当前 %d 个", maxSplitEntries, entries)
		}
		out = append(out, rule)
	}
	return out, nil
}
