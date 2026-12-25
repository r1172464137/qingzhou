package kernel

import (
	"reflect"
	"testing"
)

// Each of these makes Xray refuse the configuration of the whole server, or
// never finish reading it.
func TestExitLeavesOutWhatXrayRefuses(t *testing.T) {
	for _, extra := range []string{
		`{"sessionIDTable":"Base62","sessionIDLength":"16-2000000000"}`,
		`{"sessionIDTable":"Base62","sessionIDLength":"3-20"}`,
		`{"sessionIDTable":"äöü","sessionIDLength":"16-32"}`,
		`{"headers":{"Host":"a.example","bad name":"x","X-Nested":""}}`,
		`{"xPaddingBytes":"0-100"}`, `{"xPaddingBytes":"-1"}`, `{"xPaddingBytes":true}`, `{"xPaddingBytes":[1]}`, `{"scMaxEachPostBytes":"many"}`,
		`{"xPaddingPlacement":"body"}`, `{"xPaddingMethod":"zeros"}`, `{"sessionIDPlacement":"body"}`, `{"seqPlacement":"x"}`,
		`{"uplinkDataPlacement":"cookie"}`, `{"uplinkHTTPMethod":"GET"}`, `{"seqKey":"a b"}`,
		`{"serverMaxHeaderBytes":-1}`, `{"downloadSettings":[]}`, `{"extra":{"mode":"x"}}`, `{"xmux":"16"}`, `{"noGRPCHeader":"maybe"}`,
	} {
		if got := exitXHTTP(parseXHTTPExtra(extra), "auto"); len(got) != 0 {
			t.Errorf("%s: %v", extra, got)
		}
	}
	got := exitXHTTP(parseXHTTPExtra(`{"XPADDINGBYTES":" 100 - 200 ","nogrpcheader":"true","uplinkHTTPMethod":"get","uplinkDataPlacement":"header","seqPlacement":"query",
		"seqKey":"s_1","sessionIDTable":"hex","sessionIDLength":32,"headers":{"User-Agent":"a\r\nb: c","X-N":5},"xmux":{"maxConcurrency":"16-32","maxConnections":4,"hKeepAlivePeriod":-1}}`), "packet-up")
	want := Proxy{
		"xPaddingBytes": "100-200", "noGRPCHeader": true, "uplinkHTTPMethod": "GET", "uplinkDataPlacement": "header", "seqPlacement": "query",
		"seqKey": "s_1", "sessionIDTable": "hex", "sessionIDLength": "32", "headers": Proxy{"User-Agent": "ab: c", "X-N": "5"},
		"xmux": Proxy{"maxConcurrency": "16-32", "hKeepAlivePeriod": -1},
	}
	if !reflect.DeepEqual(asJSON(t, got), asJSON(t, want)) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	p := Proxy{"type": "vless", "server": "a.example", "port": 443, "uuid": testUUID, "network": "xhttp", "xhttp-opts": map[string]interface{}{"mode": "foo"}}
	ob, err := xrayChainOutbound(Endpoint{Host: "a.example", Port: 443, Proxy: p, Direct: true}, "via", false)
	if err != nil || ob["streamSettings"].(obj)["xhttpSettings"].(obj)["mode"] != defaultXHTTPMode {
		t.Errorf("%v %v", ob, err)
	}
}
