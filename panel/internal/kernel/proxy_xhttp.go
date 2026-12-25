package kernel

import (
	"encoding/json"
	"maps"
	"strings"
)

// Keys in grpc-opts for what Mihomo has no option for, named as in Sub-Store.
const (
	grpcModeKey      = "_grpc-type"
	grpcAuthorityKey = "_grpc-authority"
)

// xhttpNames are Mihomo's XHTTP options, those of reuse-settings included, as
// Xray names them.
var xhttpNames = map[string]string{
	"no-grpc-header": "noGRPCHeader", "x-padding-bytes": "xPaddingBytes", "x-padding-obfs-mode": "xPaddingObfsMode",
	"x-padding-key": "xPaddingKey", "x-padding-header": "xPaddingHeader", "x-padding-placement": "xPaddingPlacement",
	"x-padding-method": "xPaddingMethod", "uplink-http-method": "uplinkHTTPMethod", "session-placement": "sessionIDPlacement",
	"session-key": "sessionIDKey", "session-table": "sessionIDTable", "session-length": "sessionIDLength",
	"seq-placement": "seqPlacement", "seq-key": "seqKey", "uplink-data-placement": "uplinkDataPlacement",
	"uplink-data-key": "uplinkDataKey", "uplink-chunk-size": "uplinkChunkSize", "sc-max-each-post-bytes": "scMaxEachPostBytes",
	"sc-min-posts-interval-ms": "scMinPostsIntervalMs", "max-concurrency": "maxConcurrency", "max-connections": "maxConnections", "c-max-reuse-times": "cMaxReuseTimes",
	"h-max-request-times": "hMaxRequestTimes", "h-max-reusable-secs": "hMaxReusableSecs", "h-keep-alive-period": "hKeepAlivePeriod",
}

// parseXHTTPExtra reads the "extra" of a link: Xray's XHTTP settings besides
// path, host and mode, as JSON. A broken one is left out: an error would make
// a source count as incomplete.
func parseXHTTPExtra(text string) Proxy {
	var extra Proxy
	_ = json.Unmarshal([]byte(text), &extra)
	return extra
}

// vmessXHTTPExtra does the same for a VMess link, where 3x-ui writes these
// settings next to the other fields.
func vmessXHTTPExtra(j Proxy) Proxy {
	if extra := j.sub("extra"); len(extra) > 0 {
		return extra
	}
	if extra := parseXHTTPExtra(j.str("extra")); len(extra) > 0 {
		return extra
	}
	extra := Proxy{}
	for _, name := range xhttpNames {
		extra.set(name, j[name])
	}
	for _, name := range []string{"headers", "xmux", "downloadSettings"} {
		extra.set(name, j.sub(name))
	}
	return extra
}

// xhttpExtra is the "extra" for links and exits: what the node came with, or
// Mihomo's options under Xray's names. p must be a copy.
func xhttpExtra(p Proxy) Proxy {
	opts := p.sub("xhttp-opts")
	extra := opts.sub("extra")
	if len(extra) == 0 {
		extra = xrayXHTTP(opts)
		extra.set("xmux", xrayXHTTP(opts.sub("reuse-settings")))
		headers := Proxy{}
		for k := range opts.sub("headers") {
			if !strings.EqualFold(k, "host") { // Xray refuses it here
				headers[k] = opts.sub("headers").str(k)
			}
		}
		extra.set("headers", headers)
		extra.set("downloadSettings", xhttpDownload(p))
	}
	// Xray renamed these two in 2026 and reads only the name it knows.
	for old, name := range map[string]string{"sessionPlacement": "sessionIDPlacement", "sessionKey": "sessionIDKey"} {
		if extra[name] == nil {
			extra.set(name, extra[old])
		} else if extra[old] == nil {
			extra[old] = extra[name]
		}
	}
	return extra
}

// xrayXHTTP gives every value the type Xray wants, as it refuses others;
// Mihomo and YAML are not strict about them.
func xrayXHTTP(opts Proxy) Proxy {
	out := Proxy{}
	for name, xray := range xhttpNames {
		switch name {
		case "no-grpc-header", "x-padding-obfs-mode":
			out.set(xray, opts.flag(name))
		case "h-keep-alive-period":
			out.set(xray, opts.num(name))
		default: // text and ranges
			out.set(xray, opts.str(name))
		}
	}
	switch {
	case out["sessionIDTable"] == "uuid": // Xray does that without a table
		delete(out, "sessionIDTable")
	case out["sessionIDTable"] != nil && out["sessionIDLength"] == nil:
		out["sessionIDLength"] = "16-32" // Mihomo's default; Xray has none
	}
	return out
}

func xhttpExtraJSON(p Proxy) string {
	extra := xhttpExtra(p)
	if len(extra) == 0 {
		return ""
	}
	b, _ := json.Marshal(extra)
	return string(b)
}

// xhttpDownload is Mihomo's download-settings as Xray's downloadSettings. Those
// are complete, while Mihomo takes what is missing from the node itself.
func xhttpDownload(p Proxy) Proxy {
	d := p.sub("xhttp-opts").sub("download-settings")
	if len(d) == 0 {
		return nil
	}
	node := p.clone()
	opts := node.sub("xhttp-opts")
	maps.Copy(node, d) // address and TLS fields have the same names in both places
	maps.Copy(opts, d) // and so have path, host and the options
	delete(opts, "download-settings")
	if !node.flag("tls") || node.sub("reality-opts").str("public-key") == "" {
		delete(node, "reality-opts")
	}
	ob, err := xrayChainOutbound(Endpoint{Host: node.str("server"), Port: node.num("port"), Proxy: node, Direct: true}, "", false)
	if err != nil { // Xray cannot connect there; the node's own address serves downloads too
		return nil
	}
	out := Proxy(ob["streamSettings"].(obj))
	out["address"], out["port"] = node.str("server"), node.num("port")
	return out
}

// dropXHTTPDownload keeps downloads on the node's own address. A relay has only
// one, an exit counts and cuts members by its one connection, and a server must
// not take stream settings, which can name files, from a provider. So of what
// is nested only headers and xmux stay: Xray reads names in any case.
func (p Proxy) dropXHTTPDownload() {
	opts := p.sub("xhttp-opts")
	delete(opts, "download-settings")
	maps.DeleteFunc(opts.sub("extra"), func(k string, v interface{}) bool {
		_, nested := v.(map[string]interface{})
		return nested && k != "headers" && k != "xmux"
	})
}
