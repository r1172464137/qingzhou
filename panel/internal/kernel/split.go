package kernel

import (
	"fmt"
	"strconv"
	"strings"
)

// 分流 (split routing): rules that send part of an inbound's traffic
// somewhere other than its default exit (direct, or its chained outbound).
// Rules are tried in order; the first match wins.

const (
	SplitDirect = "direct"
	SplitBlock  = "block"
	SplitProxy  = "proxy"

	maxSplitRules   = 50
	maxSplitEntries = 1000
)

// SplitRule is one 分流 rule as stored on an inbound.
type SplitRule struct {
	// Categories are SplitCategories keys (geosite lists, China IPs, BT).
	Categories []string `json:"categories,omitempty"`
	// Domains match the domain and its subdomains.
	Domains      []string `json:"domains,omitempty"`
	FullDomains  []string `json:"fullDomains,omitempty"`
	Keywords     []string `json:"keywords,omitempty"`
	Regexps      []string `json:"regexps,omitempty"`
	Geosite      []string `json:"geosite,omitempty"`
	GeoIP        []string `json:"geoip,omitempty"`
	AllTargets   bool     `json:"allTargets,omitempty"`
	MemberScope  string   `json:"memberScope,omitempty"`
	MemberIDs    []int64  `json:"memberIds,omitempty"`
	InboundScope string   `json:"inboundScope,omitempty"`
	InboundIDs   []int64  `json:"inboundIds,omitempty"`
	Network      string   `json:"network,omitempty"`
	Ports        string   `json:"ports,omitempty"`
	Protocols    []string `json:"protocols,omitempty"`
	Sources      []string `json:"sources,omitempty"`
	SourcePorts  string   `json:"sourcePorts,omitempty"`
	Remark       string   `json:"remark,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
	// IPs are CIDRs (bare IPs become /32 or /128).
	IPs    []string `json:"ips,omitempty"`
	Action string   `json:"action"`
	// OutboundID is the inbound traffic goes through for SplitProxy.
	OutboundID int64 `json:"outboundId,omitempty"`
	// Via is the resolved OutboundID, filled when building a config; a Via
	// without a host (deleted target) drops the traffic.
	Via *Endpoint `json:"-"`
	// Set only while rendering. The subscription ID is the kernel identity.
	subscriptionID int64
	fallback       bool
}

// SplitCategory is a preset set of destinations.
type SplitCategory struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Group   string   `json:"group"`
	Geosite []string `json:"geosite,omitempty"`
	GeoIP   []string `json:"geoip,omitempty"`
	// Protocols are sniffed protocols (bittorrent).
	Protocols []string `json:"-"`
}

// SplitCategories lists the presets; the names exist both in the
// geosite.dat / geoip.dat shipped with Xray and in sing-box's rule sets.
var SplitCategories = []SplitCategory{
	{Key: "netflix", Label: "Netflix", Group: "流媒体", Geosite: []string{"netflix"}},
	{Key: "disney", Label: "Disney+", Group: "流媒体", Geosite: []string{"disney"}},
	{Key: "youtube", Label: "YouTube", Group: "流媒体", Geosite: []string{"youtube"}},
	{Key: "hbo", Label: "HBO", Group: "流媒体", Geosite: []string{"hbo"}},
	{Key: "primevideo", Label: "Prime Video", Group: "流媒体", Geosite: []string{"primevideo"}},
	{Key: "spotify", Label: "Spotify", Group: "流媒体", Geosite: []string{"spotify"}},
	{Key: "tiktok", Label: "TikTok", Group: "流媒体", Geosite: []string{"tiktok"}},
	{Key: "openai", Label: "ChatGPT", Group: "AI", Geosite: []string{"openai"}},
	{Key: "anthropic", Label: "Claude", Group: "AI", Geosite: []string{"anthropic"}},
	{Key: "gemini", Label: "Gemini", Group: "AI", Geosite: []string{"google-gemini"}},
	{Key: "google", Label: "Google", Group: "常用", Geosite: []string{"google"}},
	{Key: "telegram", Label: "Telegram", Group: "常用", Geosite: []string{"telegram"}},
	{Key: "ads", Label: "广告", Group: "其他", Geosite: []string{"category-ads-all"}},
	{Key: "bt", Label: "BT 下载", Group: "其他", Protocols: []string{"bittorrent"}},
	{Key: "cn", Label: "回国流量", Group: "其他", Geosite: []string{"cn"}, GeoIP: []string{"cn"}},
}

func splitCategory(key string) (SplitCategory, bool) {
	for _, c := range SplitCategories {
		if c.Key == key {
			return c, true
		}
	}
	return SplitCategory{}, false
}

// routed reports whether the inbound needs routing rules of its own.
func (in Inbound) routed() bool { return in.Via != nil || len(in.Split) > 0 }

// splitMatch is one rule's destinations, resolved for a kernel.
type splitMatch struct {
	geosite, geoip, domains, full, keywords, regexps, ips, protocols []string
}

func (r SplitRule) match() splitMatch {
	m := splitMatch{domains: r.Domains, full: r.FullDomains, keywords: r.Keywords, regexps: r.Regexps, ips: r.IPs, geosite: append([]string(nil), r.Geosite...), geoip: append([]string(nil), r.GeoIP...)}
	for _, key := range r.Categories {
		c, _ := splitCategory(key)
		m.geosite = append(m.geosite, c.Geosite...)
		m.geoip = append(m.geoip, c.GeoIP...)
		m.protocols = append(m.protocols, c.Protocols...)
	}
	return m
}

// target is where a split rule sends traffic, as the action the kernel
// rules use.
func (r SplitRule) target() string {
	if r.Action == SplitProxy && (r.Via == nil || r.Via.Host == "") {
		return SplitBlock // target gone: drop rather than leak
	}
	return r.Action
}

// ruleExitTag names the exit of a rule after where it leads, and after the
// member it is for (0: everybody else). The rule's place in the list moves
// whenever a member before it comes or goes, and a new name makes the kernel
// drop the connections through the exit. A rule without a target has only its
// place.
func ruleExitTag(in Inbound, i int, target, userID int64) string {
	tag := fmt.Sprintf("%s-t%d", chainTag(in), target)
	if target == 0 {
		tag = fmt.Sprintf("%s-s%d", chainTag(in), i+1)
	}
	if userID != 0 {
		tag += fmt.Sprintf("-u%d", userID)
	}
	return tag
}

// ---- Xray ----

// xray splits a rule into Xray rule fragments: Xray ANDs the fields
// of one rule, so domains, IPs and protocols each get their own.
func (m splitMatch) xray() []obj {
	var out []obj
	var domains []string
	for _, g := range m.geosite {
		domains = append(domains, "geosite:"+g)
	}
	for _, d := range m.domains {
		domains = append(domains, "domain:"+d)
	}
	for _, value := range m.full {
		domains = append(domains, "full:"+value)
	}
	for _, value := range m.keywords {
		domains = append(domains, "keyword:"+value)
	}
	for _, value := range m.regexps {
		domains = append(domains, "regexp:"+value)
	}
	if len(domains) > 0 {
		out = append(out, obj{"domain": domains})
	}
	var ips []string
	for _, g := range m.geoip {
		ips = append(ips, "geoip:"+g)
	}
	ips = append(ips, m.ips...)
	if len(ips) > 0 {
		out = append(out, obj{"ip": ips})
	}
	if len(m.protocols) > 0 {
		out = append(out, obj{"protocol": m.protocols})
	}
	return out
}

// MemberRules end in a user-specific default before the inbound's own rules.
func MemberRules(subscriptionID int64, rules []SplitRule, via *Endpoint) []SplitRule {
	scoped := make([]SplitRule, len(rules)+1)
	copy(scoped, rules)
	action := SplitDirect
	if via != nil {
		action = SplitProxy
	}
	scoped[len(rules)] = SplitRule{Action: action, Via: via, fallback: true}
	if via != nil {
		scoped[len(rules)].OutboundID = via.Inbound.ID
	}
	for i := range scoped {
		scoped[i].subscriptionID = subscriptionID
	}
	return scoped
}

type splitExit struct {
	userID int64
	tag    string
	mark   int64
}

// Matching a member does not depend on permission to set socket marks.
func (in Inbound) splitExits(i int, r SplitRule, counted []int64) []splitExit {
	ids := counted
	if r.subscriptionID != 0 {
		ids = []int64{r.subscriptionID}
	}
	exits := make([]splitExit, 0, len(ids)+1)
	for _, id := range ids {
		exit := splitExit{userID: id, tag: "direct"}
		if !in.noUserMarks {
			exit.mark = UserMark(id)
			if exit.mark != 0 {
				exit.tag = userOutboundTag(id)
			}
		}
		if r.target() == SplitProxy {
			exit.tag = ruleExitTag(in, i, r.OutboundID, id)
		}
		exits = append(exits, exit)
	}
	if r.subscriptionID == 0 {
		tag := "direct"
		if r.target() == SplitProxy {
			tag = ruleExitTag(in, i, r.OutboundID, 0)
		}
		exits = append(exits, splitExit{tag: tag})
	}
	return exits
}

type splitRouteKey struct {
	target, subscription int64
	strategy             string
}
type splitRouteTags map[splitRouteKey]string

func (registry splitRouteTags) reuse(target int64, strategy string, exit *splitExit) bool {
	if target == 0 {
		return false
	}
	key := splitRouteKey{target, exit.userID, strategy}
	if previous, ok := registry[key]; ok {
		exit.tag = previous
		return true
	}
	registry[key] = exit.tag
	return false
}

func (r SplitRule) constrain(rule, match obj, sing bool) {
	if r.Network != "" {
		rule["network"] = r.Network
	}
	// A BT target is already more specific than the allowed protocol list.
	if len(r.Protocols) > 0 && match["protocol"] == nil {
		rule["protocol"] = r.Protocols
	}
	if !sing {
		if len(r.Sources) > 0 {
			rule["source"] = r.Sources
		}
		if r.Ports != "" {
			rule["port"] = r.Ports
		}
		if r.SourcePorts != "" {
			rule["sourcePort"] = r.SourcePorts
		}
		return
	}
	if len(r.Sources) > 0 {
		rule["source_ip_cidr"] = r.Sources
	}
	singPorts(rule, "port", r.Ports)
	singPorts(rule, "source_port", r.SourcePorts)
}

func singPorts(rule obj, field, ports string) {
	if ports == "" {
		return
	}
	var singles []int
	var ranges []string
	for _, v := range strings.Split(ports, ",") {
		if strings.Contains(v, "-") {
			ranges = append(ranges, strings.Replace(v, "-", ":", 1))
			continue
		}
		n, _ := strconv.Atoi(v)
		singles = append(singles, n)
	}
	if len(singles) > 0 {
		rule[field] = singles
	}
	if len(ranges) > 0 {
		rule[field+"_range"] = ranges
	}
}

func xraySplitRoutes(in Inbound, registry splitRouteTags, nested bool) ([]interface{}, []interface{}, error) {
	var outbounds, rules []interface{}
	tags := []string{in.Tag()}
	users := in.countedUsers()
	for i, r := range in.Split {
		if r.Disabled {
			continue
		}
		exits := in.splitExits(i, r, users)
		if r.target() == SplitProxy {
			for j := range exits {
				exit := &exits[j]
				if registry.reuse(r.OutboundID, in.OutboundIPStrategy, exit) {
					continue
				}
				ob, err := xrayChainOutbound(*r.Via, exit.tag, nested)
				if err != nil {
					return nil, nil, fmt.Errorf("入站 %d 第 %d 条分流: %v", in.ID, i+1, err)
				}
				if exit.mark != 0 {
					ob["streamSettings"].(obj)["sockopt"] = obj{"mark": exit.mark}
				}
				outbounds = append(outbounds, ob)
			}
		}
		matches := r.match().xray()
		if r.fallback || r.AllTargets {
			matches = []obj{{}}
		}
		for _, m := range matches {
			for _, exit := range exits {
				rule := obj{"type": "field", "inboundTag": tags, "outboundTag": exit.tag}
				if exit.userID != 0 {
					rule["user"] = xrayUserMatch(exit.userID)
				}
				if r.target() == SplitBlock {
					rule["outboundTag"] = "block"
				}
				r.constrain(rule, m, false)
				deepMerge(rule, m)
				rules = append(rules, rule)
			}
		}
	}
	return outbounds, rules, nil
}

// ---- sing-box ----

// RuleSetURL is where sing-box downloads a rule set; mirror (the panel's
// GitHub proxy, "" for none) is prefixed like kernel downloads.
func RuleSetURL(tag, mirror string) string {
	repo := "sing-geosite"
	if strings.HasPrefix(tag, "geoip-") {
		repo = "sing-geoip"
	}
	u := "https://raw.githubusercontent.com/SagerNet/" + repo + "/rule-set/" + tag + ".srs"
	if mirror != "" {
		return strings.TrimSuffix(mirror, "/") + "/" + u
	}
	return u
}

// singbox splits a rule into sing-box rule fragments. sing-box ORs the
// destination fields within a rule, but rule sets are kept separate to stay
// clear of how they merge with inline fields.
func (m splitMatch) singbox() []obj {
	var out []obj
	var sets []string
	for _, g := range m.geosite {
		sets = append(sets, "geosite-"+g)
	}
	for _, g := range m.geoip {
		sets = append(sets, "geoip-"+g)
	}
	if len(sets) > 0 {
		out = append(out, obj{"rule_set": sets})
	}
	if len(m.domains) > 0 {
		out = append(out, obj{"domain_suffix": m.domains})
	}
	if len(m.full) > 0 {
		out = append(out, obj{"domain": m.full})
	}
	if len(m.keywords) > 0 {
		out = append(out, obj{"domain_keyword": m.keywords})
	}
	if len(m.regexps) > 0 {
		out = append(out, obj{"domain_regex": m.regexps})
	}
	if len(m.ips) > 0 {
		out = append(out, obj{"ip_cidr": m.ips})
	}
	if len(m.protocols) > 0 {
		out = append(out, obj{"protocol": m.protocols})
	}
	return out
}

// singboxSplitRoutes is xraySplitRoutes for sing-box; it also returns the
// rule-set tags the rules use.
func singboxSplitRoutes(in Inbound, snell bool, registry splitRouteTags) ([]interface{}, []interface{}, []string, error) {
	var outbounds, rules []interface{}
	var sets []string
	tags := singboxInboundTags(in)
	users := in.countedUsers()
	for i, r := range in.Split {
		if r.Disabled {
			continue
		}
		exits := in.splitExits(i, r, users)
		if r.target() == SplitProxy {
			for j := range exits {
				exit := &exits[j]
				if registry.reuse(r.OutboundID, in.OutboundIPStrategy, exit) {
					continue
				}
				obs, err := singboxChainOutbounds(*r.Via, exit.tag, exit.mark, snell)
				if err != nil {
					return nil, nil, nil, fmt.Errorf("入站 %d 第 %d 条分流: %v", in.ID, i+1, err)
				}
				outbounds = append(outbounds, obs...)
			}
		}
		matches := r.match().singbox()
		if r.fallback || r.AllTargets {
			matches = []obj{{}}
		}
		for _, m := range matches {
			if s, ok := m["rule_set"].([]string); ok {
				sets = append(sets, s...)
			}
			for _, exit := range exits {
				rule := obj{"inbound": tags}
				if exit.userID != 0 {
					rule["auth_user"] = []string{User{ID: exit.userID}.Name()}
				}
				switch r.target() {
				case SplitBlock:
					rule["action"] = "reject"
				default:
					rule["outbound"] = exit.tag
				}
				r.constrain(rule, m, true)
				deepMerge(rule, m)
				rules = append(rules, rule)
			}
		}
	}
	return outbounds, rules, sets, nil
}

// splitRequiresSniff reports whether any rule matches by domain or
// protocol, which needs the connection sniffed first.
func (in Inbound) splitRequiresSniff() bool {
	for _, r := range in.Split {
		m := r.match()
		if !r.Disabled && len(m.geosite)+len(m.domains)+len(m.full)+len(m.keywords)+len(m.regexps)+len(m.protocols)+len(r.Protocols) > 0 {
			return true
		}
	}
	return false
}

// GeoFile is a data file the agent keeps current next to a kernel binary.
type GeoFile struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	ChecksumURL string `json:"checksumUrl"`
}

// XrayGeoData are the geosite / geoip files Xray's 分流 reads, from the
// v2fly releases Xray bundles; the agent refreshes them daily so the
// categories stay current between kernel upgrades. mirror is the panel's
// GitHub proxy ("" for none).
func XrayGeoData(mirror string) []GeoFile {
	file := func(name, repo, asset string) GeoFile {
		u := "https://github.com/v2fly/" + repo + "/releases/latest/download/" + asset
		if mirror != "" {
			u = strings.TrimSuffix(mirror, "/") + "/" + u
		}
		return GeoFile{Name: name, URL: u, ChecksumURL: u + ".sha256sum"}
	}
	return []GeoFile{
		file("geosite.dat", "domain-list-community", "dlc.dat"),
		file("geoip.dat", "geoip", "geoip.dat"),
	}
}
