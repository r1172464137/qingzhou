package kernel

import "testing"

func TestObjectionIsTheReasonAlone(t *testing.T) {
	const start = "Xray 26.7.28 (Xray, Penetrates Everything.) 5ca6f4b (go1.26.5 linux/arm64)\nA unified platform for anti-censorship.\n2026/12/24 14:36:21.798660 [Warning] common/errors: The feature VMess is deprecated\n"
	for output, want := range map[string]string{
		start + "Failed to start: main: failed to load config files: [/etc/qingzhou-agent/kernels/xray/run/config.json] > infra/conf: failed to build outbound config with tag via-1-t6-u2 > infra/conf: vless without TLS or other encryption is prohibited unless the server address is a private IP or domain\n":     "出口没有加密，Xray 不允许经公网这样连接（vless without TLS or other encryption is prohibited unless the server address is a private IP or domain）",
		start + "Failed to start: main: failed to load config files: [config.json] > infra/conf: failed to build routing configuration > infra/conf: invalid field rule > common/geodata: illegal domain rule: geosite:nonexistent-list > common/geodata: failed to check code NONEXISTENT-LIST from geosite.dat > EOF": "规则数据 geosite.dat 里没有分类 nonexistent-list",
		start + "Failed to start: app/proxyman/inbound: failed to listen TCP on 443 > transport/internet: failed to listen on address: 0.0.0.0:443 > listen tcp 0.0.0.0:443: bind: address already in use":                                                                                                              "listen tcp 0.0.0.0:443: bind: address already in use",
		"\x1b[31mFATAL\x1b[0m[0000] start service: start inbound/vless[in-1]: listen tcp 25.25.99.99:443: bind: cannot assign requested address\n":                                                                                                                                                                      "start service: start inbound/vless[in-1]: listen tcp 25.25.99.99:443: bind: cannot assign requested address",
		"": "",
	} {
		if got := objection(output); got != want {
			t.Errorf("%q", got)
		}
	}
}
