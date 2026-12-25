package kernel

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const testXHTTPExtra = `{"headers":{"User-Agent":"Mozilla/5.0 (X11; Linux) a+b"},"xPaddingBytes":"100-1000","scMaxEachPostBytes":1000000,` +
	`"noGRPCHeader":true,"xmux":{"maxConcurrency":"16-32","hKeepAlivePeriod":30},"futureOption":"kept",` +
	`"downloadSettings":{"address":"dl.example.com","port":8443,"network":"xhttp","security":"tls",` +
	`"tlsSettings":{"serverName":"dl.example.com","masterKeyLog":"/etc/passwd"},"xhttpSettings":{"path":"/x"}}}`

func linkExtra(t *testing.T, e Endpoint) (map[string]interface{}, string) {
	t.Helper()
	uri, ok := proxyURI(e)
	u, err := url.Parse(uri)
	if !ok || err != nil {
		t.Fatalf("no link: %q %v", uri, err)
	}
	var extra map[string]interface{}
	if err := json.Unmarshal([]byte(u.Query().Get("extra")), &extra); err != nil {
		t.Fatalf("%s: %v", uri, err)
	}
	return extra, uri
}

func asJSON(t *testing.T, v interface{}) map[string]interface{} {
	t.Helper()
	b, ok := v.(string)
	if !ok {
		raw, _ := json.Marshal(v)
		b = string(raw)
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(b), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestXHTTPExtra(t *testing.T) {
	n := mustImportOne(t, "vless://"+testUUID+"@x.example.com:443?security=tls&type=xhttp&path=%2Fx&extra="+url.QueryEscape(testXHTTPExtra)+"#x")
	stored := normalized(n.Proxy)
	want := asJSON(t, testXHTTPExtra)
	direct := Endpoint{Host: n.Host, Port: n.Port, Proxy: n.Proxy, Direct: true}
	got, uri := linkExtra(t, direct)
	if !reflect.DeepEqual(got, want) || strings.Contains(uri, "+") {
		t.Errorf("direct link: %s", uri)
	}

	delete(want, "downloadSettings")
	relay := Endpoint{Host: "198.51.100.7", Port: 30001, Proxy: n.Proxy}
	if got, uri = linkExtra(t, relay); !reflect.DeepEqual(got, want) {
		t.Errorf("a relay has one address: %s", uri)
	}

	// An exit takes only what Xray is known to accept, and never the provider's
	// stream settings, however they are spelled.
	delete(want, "futureOption")
	want["scMaxEachPostBytes"] = "1000000"
	for _, name := range []string{"downloadSettings", "DownloadSettings"} {
		p := n.Proxy.clone()
		extra := p.sub("xhttp-opts").sub("extra")
		extra[name] = extra["downloadSettings"]
		if name != "downloadSettings" {
			delete(extra, "downloadSettings")
		}
		for _, e := range []Endpoint{direct, relay} {
			e.Proxy = p
			ob, err := xrayChainOutbound(e, "via", false)
			if err != nil {
				t.Fatal(err)
			}
			if got := asJSON(t, ob["streamSettings"].(obj)["xhttpSettings"])["extra"]; !reflect.DeepEqual(got, interface{}(want)) {
				t.Errorf("exit with %s, direct=%v: %v", name, e.Direct, got)
			}
		}
	}
	if !reflect.DeepEqual(normalized(n.Proxy), stored) {
		t.Error("rendering must not modify the stored proxy")
	}

	broken := mustImportOne(t, "vless://"+testUUID+"@x.example.com:443?type=xhttp&path=%2Fx&extra=%7Bbroken#x")
	if opts := broken.Proxy.sub("xhttp-opts"); opts["extra"] != nil || opts.str("path") != "/x" {
		t.Errorf("broken extra: %v", opts)
	}
}

func TestMihomoXHTTPOptions(t *testing.T) {
	nodes, errs := ParseImport(`
proxies:
  - name: X
    type: vless
    server: x.example.com
    port: 443
    uuid: ` + testUUID + `
    tls: true
    servername: x.example.com
    network: xhttp
    xhttp-opts:
      path: /x
      mode: packet-up
      headers: {Host: cdn.example.com, X-Count: 5}
      no-grpc-header: true
      x-padding-bytes: 100-1000
      x-padding-obfs-mode: true
      x-padding-key: pk
      x-padding-header: ph
      x-padding-placement: header
      x-padding-method: tokenish
      uplink-http-method: PUT
      session-placement: cookie
      session-key: sk
      session-table: Base62
      seq-placement: query
      seq-key: qk
      uplink-data-placement: header
      uplink-data-key: dk
      uplink-chunk-size: 3000
      sc-max-each-post-bytes: 1000000
      sc-min-posts-interval-ms: "30"
      reuse-settings: {max-concurrency: 16-32, max-connections: 0, c-max-reuse-times: 8, h-max-request-times: 600-900, h-max-reusable-secs: 1800-3000, h-keep-alive-period: "30"}
`)
	if len(nodes) != 1 || len(errs) > 0 {
		t.Fatalf("%v %v", nodes, errs)
	}
	want := asJSON(t, `{"headers":{"X-Count":"5"},"noGRPCHeader":true,"xPaddingBytes":"100-1000","xPaddingObfsMode":true,
		"xPaddingKey":"pk","xPaddingHeader":"ph","xPaddingPlacement":"header","xPaddingMethod":"tokenish","uplinkHTTPMethod":"PUT",
		"sessionIDPlacement":"cookie","sessionPlacement":"cookie","sessionIDKey":"sk","sessionKey":"sk","sessionIDTable":"Base62","sessionIDLength":"16-32",
		"seqPlacement":"query","seqKey":"qk","uplinkDataPlacement":"header","uplinkDataKey":"dk","uplinkChunkSize":"3000",
		"scMaxEachPostBytes":"1000000","scMinPostsIntervalMs":"30",
		"xmux":{"maxConcurrency":"16-32","maxConnections":"0","cMaxReuseTimes":"8","hMaxRequestTimes":"600-900","hMaxReusableSecs":"1800-3000","hKeepAlivePeriod":30}}`)
	// The database gives numbers back as float64.
	for _, p := range []Proxy{nodes[0].Proxy, normalized(nodes[0].Proxy)} {
		got, uri := linkExtra(t, Endpoint{Host: "x.example.com", Port: 443, Proxy: p, Direct: true})
		if !reflect.DeepEqual(got, want) || !strings.Contains(uri, "host=cdn.example.com") {
			t.Errorf("%s\ngot  %v\nwant %v", uri, got, want)
		}
	}
}

func TestMihomoXHTTPDownload(t *testing.T) {
	node := func(download map[string]interface{}) Proxy {
		return Proxy{"type": "vless", "server": "1.2.3.4", "port": 443, "uuid": testUUID, "tls": true, "servername": "www.example.com",
			"reality-opts": map[string]interface{}{"public-key": "PUB"}, "network": "xhttp",
			"xhttp-opts": map[string]interface{}{"path": "/x", "x-padding-bytes": "1-9", "download-settings": download}}
	}
	for want, download := range map[string]map[string]interface{}{
		`{"address":"dl.example.com","network":"xhttp","port":8443,"security":"tls","tlsSettings":{"serverName":"dl.example.com"},` +
			`"xhttpSettings":{"extra":{"xPaddingBytes":"1-9"},"mode":"auto","path":"/x"}}`: {"server": "dl.example.com", "port": 8443,
			"servername": "dl.example.com", "reality-opts": map[string]interface{}{"public-key": ""}},
		`{"address":"1.2.3.4","network":"xhttp","port":80,"xhttpSettings":{"extra":{"xPaddingBytes":"1-9"},"mode":"auto","path":"/down"}}`: {
			"port": 80, "tls": false, "path": "/down"},
	} {
		p := node(download)
		extra, _ := linkExtra(t, Endpoint{Host: "1.2.3.4", Port: 443, Proxy: p, Direct: true})
		if got, _ := json.Marshal(extra["downloadSettings"]); string(got) != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
		if relayed, uri := linkExtra(t, Endpoint{Host: "198.51.100.7", Port: 30001, Proxy: p}); relayed["downloadSettings"] != nil {
			t.Errorf("a relay has one address: %s", uri)
		}
		if p.sub("xhttp-opts")["download-settings"] == nil {
			t.Error("rendering must not modify the stored proxy")
		}
	}
}

func TestVMessXHTTP(t *testing.T) {
	link := func(more string) Proxy {
		return mustImportOne(t, "vmess://"+base64.StdEncoding.EncodeToString([]byte(`{"add":"1.2.3.4","port":443,"id":"`+testUUID+
			`","net":"xhttp","host":"h.example.com","path":"/x","tls":"tls",`+more+`}`))).Proxy
	}
	// 3x-ui writes the settings beside the other fields.
	p := link(`"type":"stream-up","mode":"stream-up","xPaddingBytes":"100-1000","xmux":{"maxConnections":2}`)
	uri, _ := proxyURI(Endpoint{Host: "1.2.3.4", Port: 443, Proxy: p, Direct: true})
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, "vmess://"))
	v := asJSON(t, string(raw))
	if v["net"] != "xhttp" || v["type"] != "stream-up" || v["host"] != "h.example.com" || v["path"] != "/x" ||
		v["extra"] != `{"xPaddingBytes":"100-1000","xmux":{"maxConnections":2}}` {
		t.Errorf("link: %s", raw)
	}
	if opts := link(`"type":"none"`).sub("xhttp-opts"); opts["mode"] != nil {
		t.Errorf("none is no mode: %v", opts)
	}
}

func TestSubscriptionsWithImportedTransports(t *testing.T) {
	grpc := mustImportOne(t, "vless://"+testUUID+"@1.2.3.4:443?security=tls&type=grpc&serviceName=svc&mode=multi&authority=g.example.com#G")
	xhttp := mustImportOne(t, "vless://"+testUUID+"@1.2.3.4:444?security=tls&type=xhttp&path=%2Fx&extra="+url.QueryEscape(testXHTTPExtra)+"#XH")
	eps := []Endpoint{{Name: "G", Host: "1.2.3.4", Port: 443, Proxy: grpc.Proxy, Direct: true}, {Name: "XH", Host: "1.2.3.4", Port: 444, Proxy: xhttp.Proxy, Direct: true}}
	for _, format := range []string{FormatClash, FormatStash, FormatShadowrocket} {
		body, _, err := Subscription(format, eps, SubOptions{})
		if err != nil || strings.Contains(body, "_grpc-") || !strings.Contains(body, "grpc-service-name") || strings.Contains(body, "xhttp") {
			t.Errorf("%s: %v\n%s", format, err, body)
		}
	}
	body, _, err := Subscription(FormatBase64, eps, SubOptions{})
	links, _ := base64.StdEncoding.DecodeString(body)
	if err != nil || !strings.Contains(string(links), "extra=") || !strings.Contains(string(links), "authority=g.example.com") {
		t.Errorf("base64: %v %s", err, links)
	}
}
