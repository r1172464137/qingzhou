package kernel

import (
	"regexp"
	"strings"
)

var (
	terminalColor = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	logLevel      = regexp.MustCompile(`^(?:FATAL|ERROR|PANIC)\[\d+\]\s*`)
	goPackage     = regexp.MustCompile(`^[a-z]+(?:/[a-z0-9_]+)+: `)
	missingList   = regexp.MustCompile(`failed to (?:check|load) code (\S+) from (\S+)`)
)

// objection picks out of a kernel's output what it objects to. That comes last,
// behind the steps that led there: "failed to load config files: […] >
// infra/conf: failed to build outbound config with tag … > infra/conf: vless
// without TLS or other encryption is prohibited".
func objection(output string) string {
	lines := strings.Split(strings.TrimSpace(terminalColor.ReplaceAllString(output, "")), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if m := missingList.FindStringSubmatch(last); m != nil {
		return "规则数据 " + m[2] + " 里没有分类 " + strings.ToLower(m[1])
	}
	steps := strings.Split(last, " > ")
	reason := goPackage.ReplaceAllString(logLevel.ReplaceAllString(steps[len(steps)-1], ""), "")
	if strings.Contains(reason, "without TLS") && strings.Contains(reason, "prohibited") {
		return "出口没有加密，Xray 不允许经公网这样连接（" + reason + "）"
	}
	if r := []rune(reason); len(r) > 300 {
		reason = string(r[:300]) + "…"
	}
	return reason
}

// startFailure tells from the log why a kernel did not start: by its own last
// words, or by the end of the log when it broke down without any.
func startFailure(logs *logRing) string {
	tail := logs.tail(1)
	if len(tail) == 1 && (strings.Contains(tail[0], "Failed to start") || strings.Contains(tail[0], "FATAL[")) {
		return objection(tail[0])
	}
	return lastLines(logs, 3)
}
