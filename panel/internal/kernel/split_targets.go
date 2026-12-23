package kernel

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// SplitTargetPreview is a draft. Network, scope, BT and destination are
// edited separately and never changed by pasting text.
type SplitTargetPreview struct {
	Targets SplitRule `json:"targets"`
	Lines   []string  `json:"lines"`
	Changes []string  `json:"changes"`
	Errors  []string  `json:"errors"`
	Count   int       `json:"count"`
}

var repeatQuantifier = regexp.MustCompile(`^\{[0-9]+(?:,[0-9]*)?\}`)

func regexpHasSeparator(pattern string) bool {
	inClass, escaped := false, false
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '[' {
			inClass = true
			continue
		}
		if ch == ']' {
			inClass = false
			continue
		}
		if inClass {
			continue
		}
		if ch == '{' {
			if q := repeatQuantifier.FindString(pattern[i:]); q != "" {
				i += len(q) - 1
				continue
			}
		}
		if ch == ',' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || strings.HasPrefix(pattern[i:], "，") {
			return true
		}
	}
	return false
}

func (r SplitRule) TargetLines() []string {
	m := r.match()
	var lines []string
	for _, group := range []struct {
		prefix string
		values []string
	}{
		{"geosite:", m.geosite}, {"geoip:", m.geoip}, {"domain:", m.domains},
		{"full:", m.full}, {"keyword:", m.keywords}, {"regexp:", m.regexps}, {"", m.ips},
	} {
		for _, v := range group.values {
			lines = append(lines, group.prefix+v)
		}
	}
	return lines
}

func parseTargetToken(token string, keyword bool) (string, string, string, error) {
	word := token
	cleaned := false
	if strings.Contains(word, "://") {
		u, err := url.Parse(word)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			return "", "", "", fmt.Errorf("只接受不含登录信息的 HTTP 或 HTTPS 网址")
		}
		word = u.Hostname()
		cleaned = true
	}
	if addr, err := netip.ParseAddr(strings.Trim(word, "[]")); err == nil && addr.Zone() == "" {
		if cleaned {
			return "ip", addr.String(), token + " → " + addr.String(), nil
		}
		return "ip", addr.String(), "", nil
	}
	if p, err := netip.ParsePrefix(word); err == nil {
		if p != p.Masked() {
			return "ip", p.Masked().String(), token + " → " + p.Masked().String(), nil
		}
		return "ip", word, "", nil
	}
	if i := strings.IndexAny(word, "/?#"); i >= 0 {
		if net.ParseIP(word[:i]) != nil && word[i] == '/' {
			return "", "", "", fmt.Errorf("无效的 IP 网段 %q", word)
		}
		word = word[:i]
		cleaned = true
	}
	if host, port, err := net.SplitHostPort(word); err == nil && host != "" && port != "" && port[0] >= '0' && port[0] <= '9' &&
		(strings.Contains(host, ".") || net.ParseIP(host) != nil) {
		if _, err := normalizePorts(port); err != nil {
			return "", "", "", err
		}
		word = host
		cleaned = true
	}
	if net.ParseIP(word) != nil {
		return "ip", word, token + " → " + word, nil
	}
	kind, value, ok := strings.Cut(word, ":")
	if ok {
		kind = strings.ToLower(kind)
		if kind == "regexp" {
			return "", "", "", fmt.Errorf("regexp: 表达式必须从单独一行开始")
		}
		if kind == "ip" || kind == "source" {
			return "", "", "", fmt.Errorf("IP 地址或网段无需前缀")
		}
		return kind, value, "", nil
	}
	if strings.HasPrefix(word, "*.") {
		word = word[2:]
		cleaned = true
	}
	kind = "domain"
	if keyword && !cleaned {
		kind = "keyword"
	}
	if cleaned {
		return kind, word, token + " → " + kind + ":" + word, nil
	}
	return kind, word, "", nil
}

func ParseSplitTargets(text string, keyword bool) SplitTargetPreview {
	p := SplitTargetPreview{Changes: []string{}, Errors: []string{}}
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if raw, ok := strings.CutPrefix(line, "regexp:"); ok {
			if err := p.Targets.addTarget("regexp", raw); err != nil {
				p.Errors = append(p.Errors, fmt.Sprintf("第 %d 行，%v", i+1, err))
			}
			continue
		}
		if strings.Contains(line, "://") && strings.ContainsAny(line, ",，") {
			p.Errors = append(p.Errors, fmt.Sprintf("第 %d 行，网址含逗号，请将网址和其他目标分行并移除路径", i+1))
			continue
		}
		for _, word := range strings.FieldsFunc(line, func(ch rune) bool { return ch == ',' || ch == '，' || unicode.IsSpace(ch) }) {
			kind, value, change, err := parseTargetToken(word, keyword)
			if err == nil {
				err = p.Targets.addTarget(kind, value)
			}
			if err != nil {
				p.Errors = append(p.Errors, fmt.Sprintf("第 %d 行，%v", i+1, err))
				continue
			}
			if change != "" {
				p.Changes = append(p.Changes, fmt.Sprintf("第 %d 行，%s", i+1, change))
			}
		}
	}
	p.Targets.foldPresets()
	p.Lines = p.Targets.TargetLines()
	if p.Lines == nil {
		p.Lines = []string{}
	}
	p.Count = p.Targets.entryCount()
	if p.Count > maxSplitEntries {
		p.Errors = append(p.Errors, fmt.Sprintf("自定义目标超过 %d 个", maxSplitEntries))
	}
	return p
}
