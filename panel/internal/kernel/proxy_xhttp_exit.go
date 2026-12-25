package kernel

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A node of a provider can be the exit of a server. Its XHTTP settings then
// become part of that server's configuration, where one value Xray refuses, or
// takes for ever to check, stops every other node. So only settings and values
// Xray is known to accept go there (SplitHTTPConfig.Build of 26.7.28); the rest
// is left out. Links keep all of it.

var xhttpModes = []string{"auto", "packet-up", "stream-up", "stream-one"}

// xhttpToken is what header, cookie and query names are made of.
var xhttpToken = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// xhttpRanges are settings like "100-1000", with the smallest and largest
// number that make sense.
var xhttpRanges = map[string][2]int{
	"xPaddingBytes": {1, 16 << 10}, "uplinkChunkSize": {0, 1 << 20}, "scMaxEachPostBytes": {1, 16 << 20},
	"scMinPostsIntervalMs": {0, 60_000},
}

var xmuxRanges = map[string][2]int{
	"maxConcurrency": {0, 1 << 20}, "maxConnections": {0, 1 << 10}, "cMaxReuseTimes": {0, 1 << 20},
	"hMaxRequestTimes": {0, 1 << 20}, "hMaxReusableSecs": {0, 1 << 20},
}

var xhttpPlaces = []string{"path", "cookie", "header", "query"}

var xhttpChoices = map[string][]string{
	"xPaddingPlacement": {"cookie", "header", "query", "queryInHeader"}, "xPaddingMethod": {"repeat-x", "tokenish"},
	"sessionPlacement": xhttpPlaces, "sessionIDPlacement": xhttpPlaces, "seqPlacement": xhttpPlaces,
}

// sessionTables are the character sets Xray knows by name, with their sizes.
var sessionTables = map[string]int{
	"ALPHABET": 26, "Alphabet": 52, "BASE36": 36, "Base62": 62, "HEX": 16, "alphabet": 26, "base36": 36, "hex": 16, "number": 10,
}

// exitXHTTP returns what of a node's extra may go into a server's
// configuration.
func exitXHTTP(extra Proxy, mode string) Proxy {
	in, out := foldKeys(extra), Proxy{}
	for _, name := range []string{"xPaddingObfsMode", "noGRPCHeader"} {
		out.set(name, in.flag(strings.ToLower(name)))
	}
	for name, limits := range xhttpRanges {
		out.set(name, checkedRange(in.str(strings.ToLower(name)), limits))
	}
	for name, choices := range xhttpChoices {
		if v := in.str(strings.ToLower(name)); slices.Contains(choices, v) {
			out[name] = v
		}
	}
	for _, name := range []string{"xPaddingKey", "xPaddingHeader", "sessionKey", "sessionIDKey", "seqKey", "uplinkDataKey"} {
		if v := in.str(strings.ToLower(name)); xhttpToken.MatchString(v) {
			out[name] = v
		}
	}
	single := mode == "packet-up" // only this mode sends every piece in a request of its own
	if v := in.str("uplinkdataplacement"); v == "auto" || v == "body" || single && (v == "cookie" || v == "header") {
		out["uplinkDataPlacement"] = v
	}
	if v := strings.ToUpper(in.str("uplinkhttpmethod")); v == "POST" || v == "PUT" || v == "PATCH" || single && v == "GET" {
		out["uplinkHTTPMethod"] = v
	}
	if table, length := in.str("sessionidtable"), checkedRange(in.str("sessionidlength"), [2]int{1, 64}); sessionTables[table] > 0 && enoughSessions(sessionTables[table], length) {
		out["sessionIDTable"], out["sessionIDLength"] = table, length
	}
	out.set("headers", exitHeaders(in.sub("headers")))
	xmux, mux := foldKeys(in.sub("xmux")), Proxy{}
	for name, limits := range xmuxRanges {
		mux.set(name, checkedRange(xmux.str(strings.ToLower(name)), limits))
	}
	if mux["maxConcurrency"] != nil && mux["maxConnections"] != nil {
		delete(mux, "maxConnections") // Xray takes one of them
	}
	if v := xmux.num("hkeepaliveperiod"); v >= -1 && v <= 3600 {
		mux.set("hKeepAlivePeriod", v)
	}
	out.set("xmux", mux)
	return out
}

// foldKeys makes names comparable: Xray reads them in any case.
func foldKeys(p Proxy) Proxy {
	out := make(Proxy, len(p))
	for k, v := range p {
		out[strings.ToLower(k)] = v
	}
	return out
}

func exitHeaders(headers Proxy) Proxy {
	out := Proxy{}
	for k := range headers {
		if xhttpToken.MatchString(k) && !strings.EqualFold(k, "host") {
			out.set(k, headers.str(k))
		}
	}
	return out
}

// checkedRange returns a number or range within the limits as Xray reads it,
// "" for anything else and for 0, which means not set.
func checkedRange(v string, limits [2]int) string {
	left, right, isRange := strings.Cut(v, "-")
	from, err := strconv.Atoi(strings.TrimSpace(left))
	to := from
	if err == nil && isRange {
		to, err = strconv.Atoi(strings.TrimSpace(right))
	}
	if err != nil || from < limits[0] || to < from || to > limits[1] || to == 0 {
		return ""
	}
	if from == to {
		return strconv.Itoa(from)
	}
	return strconv.Itoa(from) + "-" + strconv.Itoa(to)
}

// enoughSessions reports whether the shortest ids already make as many
// different ones as Xray demands.
func enoughSessions(characters int, length string) bool {
	from, _, _ := strings.Cut(length, "-")
	n, _ := strconv.Atoi(from)
	ids := 1
	for range n {
		if ids *= characters; ids >= 2<<30 {
			return true
		}
	}
	return false
}
