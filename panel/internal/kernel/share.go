package kernel

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Endpoint is one address a client can reach an inbound at: the landing node
// itself, or the entry of a relay forward in front of it.
type Endpoint struct {
	Name    string
	Host    string
	Port    int
	Inbound Inbound
	// Direct marks the landing node's own address; only direct endpoints
	// carry the Hysteria2 port-hopping range (relays forward one port).
	Direct bool
	// Proxy is set for imported nodes; it replaces Inbound when rendering.
	Proxy Proxy
	// Original is the name before ApplySubOptions renamed it.
	Original string
	// ChainRole is ChainRoleLanding / ChainRoleRelay when the subscription
	// chains proxies (set by ApplySubOptions).
	ChainRole string
	// SourceID is the remote source an imported node comes from (0 for
	// none).
	SourceID int64
	// PostQuantumReality: the serving kernel accepts X25519MLKEM768 for
	// REALITY, so Mihomo may offer it. Mihomo requires server support, so
	// it is only set for panel-built inbounds on a new enough Xray.
	PostQuantumReality bool
	// Unlisted keeps a node out of the groups of a profile.
	Unlisted bool
	// Notice marks a placeholder that only shows its name (see
	// sub_notice.go).
	Notice bool
}

// hopRange is the port-hopping range clients may use for this endpoint.
func (e Endpoint) hopRange() (int, int) {
	if !e.Direct || e.Inbound.Protocol != ProtocolHysteria2 {
		return 0, 0
	}
	return e.Inbound.HopRange()
}

const (
	FormatBase64  = "base64"
	FormatClash   = "clash"
	FormatSingbox = "singbox"
	FormatSurge   = "surge"
	// FormatStash is a Clash profile for Stash: its rule sets are YAML,
	// since only Mihomo reads .mrs, and it leaves out Mihomo-only settings.
	FormatStash = "stash"
)

func (e Endpoint) selfSigned() bool {
	return e.Inbound.Security.Type == SecurityTLS && e.Inbound.Security.CertMode == CertModeSelf
}

// selfSignedPin is the SHA-256 share links name the self-signed certificate
// by: Xray clients check it, they can no longer skip the verification.
func (e Endpoint) selfSignedPin() string {
	pin, _ := certSHA256(e.Inbound.Security.CertPEM)
	return pin
}

func hostPort(host string, port int) string {
	return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
}

// ShareURI renders the de-facto standard share link (v2rayN / Shadowrocket /
// NekoBox style) for an endpoint.
func ShareURI(e Endpoint) (string, bool) {
	if e.Proxy != nil {
		return proxyURI(e)
	}
	if p, ok := clientProxy(e); ok {
		e.Proxy = p
		return proxyURI(e)
	}
	in := e.Inbound
	switch in.Protocol {
	case ProtocolVLESS, ProtocolTrojan:
		q := url.Values{}
		q.Set("type", in.Transport.Type)
		q.Set("security", in.Security.Type)
		if in.Protocol == ProtocolVLESS {
			q.Set("encryption", firstNonEmptyString(in.Settings.Encryption, "none"))
			if in.Settings.Flow != "" {
				q.Set("flow", in.Settings.Flow)
			}
		}
		addTransportQuery(q, in.Transport)
		addSecurityQuery(q, e)
		user := in.Settings.UUID
		if in.Protocol == ProtocolTrojan {
			user = url.PathEscape(in.Settings.Password)
		}
		return fmt.Sprintf("%s://%s@%s?%s#%s", in.Protocol, user, hostPort(e.Host, e.Port),
			q.Encode(), url.PathEscape(e.Name)), true
	case ProtocolVMess:
		v := map[string]interface{}{
			"v": "2", "ps": e.Name, "add": strings.Trim(e.Host, "[]"), "port": strconv.Itoa(e.Port),
			"id": in.Settings.UUID, "aid": "0", "scy": "auto", "net": in.Transport.Type,
			"type": "none", "host": in.Transport.Host, "path": in.Transport.Path, "tls": "",
		}
		if in.Transport.Type == TransportGRPC {
			v["path"] = in.Transport.ServiceName
			v["type"] = "gun"
		}
		if in.Security.Type == SecurityTLS {
			v["tls"] = "tls"
			v["sni"] = in.Security.SNI
			v["fp"] = in.Security.Fingerprint
			if len(in.Security.ALPN) > 0 {
				v["alpn"] = strings.Join(in.Security.ALPN, ",")
			}
			if e.selfSigned() {
				v["allowInsecure"], v["pcs"] = "1", e.selfSignedPin()
			}
		}
		b, _ := json.Marshal(v)
		return "vmess://" + base64.StdEncoding.EncodeToString(b), true
	case ProtocolShadowsocks:
		userinfo := base64.RawURLEncoding.EncodeToString([]byte(in.Settings.Method + ":" + in.Settings.Password))
		if SS2022KeyLen(in.Settings.Method) > 0 {
			// SIP022: 2022 ciphers use percent-encoded plain userinfo.
			userinfo = url.QueryEscape(in.Settings.Method) + ":" + url.QueryEscape(in.Settings.Password)
		}
		query := ""
		if in.Security.Type == SecurityShadowTLS {
			// SIP002 plugin parameter, as understood by Shadowrocket / NekoBox.
			query = "?plugin=" + url.QueryEscape(fmt.Sprintf("shadow-tls;host=%s;password=%s;version=3",
				in.Security.SNI, in.Security.ShadowTLSPassword))
		}
		return fmt.Sprintf("ss://%s@%s%s#%s", userinfo, hostPort(e.Host, e.Port), query, url.PathEscape(e.Name)), true
	case ProtocolHysteria2:
		q := url.Values{}
		q.Set("sni", in.Security.SNI)
		if e.selfSigned() {
			q.Set("insecure", "1")
			q.Set("pinSHA256", e.selfSignedPin())
		}
		if lo, hi := e.hopRange(); lo > 0 {
			q.Set("mport", fmt.Sprintf("%d-%d", lo, hi)) // v2rayN / NekoBox convention
		}
		return fmt.Sprintf("hysteria2://%s@%s/?%s#%s", url.PathEscape(in.Settings.Password), hostPort(e.Host, e.Port),
			q.Encode(), url.PathEscape(e.Name)), true
	case ProtocolTUIC:
		q := url.Values{}
		q.Set("congestion_control", "bbr")
		q.Set("alpn", "h3")
		q.Set("sni", in.Security.SNI)
		q.Set("udp_relay_mode", "native")
		if e.selfSigned() {
			q.Set("allow_insecure", "1")
		}
		return fmt.Sprintf("tuic://%s:%s@%s?%s#%s", in.Settings.UUID, url.PathEscape(in.Settings.Password),
			hostPort(e.Host, e.Port), q.Encode(), url.PathEscape(e.Name)), true
	case ProtocolNaive:
		// naive+https://user:pass@host:port (NekoBox / v2rayN); sni only when
		// connecting by address (e.g. through a relay).
		q := ""
		if strings.Trim(e.Host, "[]") != in.Security.SNI {
			q = "?sni=" + url.QueryEscape(in.Security.SNI)
		}
		return fmt.Sprintf("naive+https://%s:%s@%s%s#%s", url.PathEscape(in.Settings.Username), url.PathEscape(in.Settings.Password),
			hostPort(e.Host, e.Port), q, url.PathEscape(e.Name)), true
	case ProtocolAnyTLS:
		q := url.Values{}
		q.Set("sni", in.Security.SNI)
		if e.selfSigned() {
			q.Set("insecure", "1")
			q.Set("allowInsecure", "1")
		}
		return fmt.Sprintf("anytls://%s@%s/?%s#%s", url.PathEscape(in.Settings.Password), hostPort(e.Host, e.Port),
			q.Encode(), url.PathEscape(e.Name)), true
	}
	// Snell has no standard share link; it is only exported to Surge.
	return "", false
}

// WireGuardConf renders the standard client config (wg-quick format) the
// official WireGuard apps import or scan as a QR code.
func WireGuardConf(e Endpoint) (string, bool) {
	in := e.Inbound
	if e.Proxy != nil || in.Protocol != ProtocolWireGuard {
		return "", false
	}
	s := in.Settings
	return fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s/32\nDNS = 1.1.1.1, 8.8.8.8\nMTU = %d\n\n"+
		"[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0, ::/0\nEndpoint = %s\nPersistentKeepalive = 25\n",
		s.PeerPrivateKey, s.PeerAddress, s.MTU, s.PublicKey, hostPort(e.Host, e.Port)), true
}

// clientProxy describes the protocols whose client side the imported-node
// producers already cover as a Mihomo proxy, so every subscription format
// renders them the same way.
func clientProxy(e Endpoint) (Proxy, bool) {
	s := e.Inbound.Settings
	p := Proxy{"name": e.Name, "server": strings.Trim(e.Host, "[]"), "port": e.Port}
	switch e.Inbound.Protocol {
	case ProtocolSOCKS:
		p["type"], p["username"], p["password"], p["udp"] = "socks5", s.Username, s.Password, true
	case ProtocolHTTP:
		p["type"], p["username"], p["password"] = "http", s.Username, s.Password
	case ProtocolWireGuard:
		p["type"] = "wireguard"
		p["ip"] = s.PeerAddress
		p["private-key"] = s.PeerPrivateKey
		p["public-key"] = s.PublicKey
		p["allowed-ips"] = []interface{}{"0.0.0.0/0", "::/0"}
		p["mtu"] = s.MTU
		p["udp"] = true
	default:
		return nil, false
	}
	return p, true
}

func addTransportQuery(q url.Values, t Transport) {
	switch t.Type {
	case TransportWS:
		q.Set("path", t.Path)
		if t.Host != "" {
			q.Set("host", t.Host)
		}
	case TransportXHTTP:
		q.Set("path", t.Path)
		q.Set("mode", t.Mode)
		if t.Host != "" {
			q.Set("host", t.Host)
		}
	case TransportGRPC:
		q.Set("serviceName", t.ServiceName)
		q.Set("mode", "gun")
	}
}

func addSecurityQuery(q url.Values, e Endpoint) {
	sec := e.Inbound.Security
	switch sec.Type {
	case SecurityReality:
		q.Set("sni", sec.SNI)
		q.Set("fp", sec.Fingerprint)
		q.Set("pbk", sec.RealityPublicKey)
		if len(sec.RealityShortIDs) > 0 {
			q.Set("sid", sec.RealityShortIDs[0])
		}
	case SecurityTLS:
		q.Set("sni", sec.SNI)
		q.Set("fp", sec.Fingerprint)
		if len(sec.ALPN) > 0 {
			q.Set("alpn", strings.Join(sec.ALPN, ","))
		}
		if e.selfSigned() {
			q.Set("allowInsecure", "1")
			q.Set("pcs", e.selfSignedPin())
		}
	}
}

// ClashProxy renders a Mihomo (Clash Meta) proxy entry. XHTTP is skipped
// because Mihomo support for it is not stable across client versions.
func ClashProxy(e Endpoint) (yamlNode, bool) {
	if e.Proxy != nil {
		return proxyClash(e)
	}
	if p, ok := clientProxy(e); ok {
		e.Proxy = p
		return proxyClash(e)
	}
	in := e.Inbound
	if in.Transport.Type == TransportXHTTP || in.Protocol == ProtocolSnell || in.Protocol == ProtocolNaive {
		// Mihomo only speaks Snell v1-v3 and has no NaïveProxy client.
		return nil, false
	}
	switch in.Protocol {
	case ProtocolHysteria2, ProtocolTUIC, ProtocolAnyTLS:
		return clashQUICFamily(e), true
	}
	p := yamlNode{
		{"name", e.Name},
		{"type", map[string]string{ProtocolShadowsocks: "ss"}[in.Protocol]},
		{"server", strings.Trim(e.Host, "[]")},
		{"port", e.Port},
		{"udp", true},
	}
	if p[1].Value == "" {
		p[1].Value = in.Protocol
	}
	switch in.Protocol {
	case ProtocolVLESS:
		p = append(p, yamlField{"uuid", in.Settings.UUID})
		if in.Settings.Flow != "" {
			p = append(p, yamlField{"flow", in.Settings.Flow})
		}
		if in.Settings.Encryption != "" {
			p = append(p, yamlField{"encryption", in.Settings.Encryption})
		}
	case ProtocolVMess:
		p = append(p, yamlField{"uuid", in.Settings.UUID}, yamlField{"alterId", 0}, yamlField{"cipher", "auto"})
	case ProtocolTrojan:
		p = append(p, yamlField{"password", in.Settings.Password})
	case ProtocolShadowsocks:
		p = append(p, yamlField{"cipher", in.Settings.Method}, yamlField{"password", in.Settings.Password})
		if in.Security.Type == SecurityShadowTLS {
			p[4].Value = false // UDP is not carried through ShadowTLS
			p = append(p,
				yamlField{"client-fingerprint", in.Security.Fingerprint},
				yamlField{"plugin", "shadow-tls"},
				yamlField{"plugin-opts", yamlNode{
					{"host", in.Security.SNI},
					{"password", in.Security.ShadowTLSPassword},
					{"version", 3},
				}})
		}
		return p, true
	default:
		return nil, false
	}

	p = append(p, yamlField{"network", in.Transport.Type})
	switch in.Transport.Type {
	case TransportWS:
		ws := yamlNode{{"path", in.Transport.Path}}
		if in.Transport.Host != "" {
			ws = append(ws, yamlField{"headers", yamlNode{{"Host", in.Transport.Host}}})
		}
		p = append(p, yamlField{"ws-opts", ws})
	case TransportGRPC:
		p = append(p, yamlField{"grpc-opts", yamlNode{{"grpc-service-name", in.Transport.ServiceName}}})
	}

	sec := in.Security
	if sec.Type != SecurityNone {
		if in.Protocol != ProtocolTrojan {
			p = append(p, yamlField{"tls", true})
		}
		sniKey := "servername"
		if in.Protocol == ProtocolTrojan {
			sniKey = "sni"
		}
		p = append(p, yamlField{sniKey, sec.SNI}, yamlField{"client-fingerprint", sec.Fingerprint})
		if len(sec.ALPN) > 0 {
			p = append(p, yamlField{"alpn", sec.ALPN})
		}
		if sec.Type == SecurityReality {
			ro := yamlNode{{"public-key", sec.RealityPublicKey}}
			if len(sec.RealityShortIDs) > 0 {
				ro = append(ro, yamlField{"short-id", sec.RealityShortIDs[0]})
			}
			if in.Protocol == ProtocolVLESS && e.PostQuantumReality {
				ro = append(ro, yamlField{"support-x25519mlkem768", true})
			}
			p = append(p, yamlField{"reality-opts", ro})
		}
		if e.selfSigned() {
			p = append(p, yamlField{"skip-cert-verify", true})
		}
	}
	return p, true
}

// singboxOutbounds is SingboxOutbounds; snell includes built Snell inbounds
// for sing-box 1.14+.
func singboxOutbounds(e Endpoint, snell bool) ([]map[string]interface{}, bool) {
	if e.Proxy != nil {
		return proxySingbox(e)
	}
	if p, ok := clientProxy(e); ok {
		e.Proxy = p
		return proxySingbox(e)
	}
	in := e.Inbound
	if in.Protocol == ProtocolSnell && !snell {
		return nil, false
	}
	o, ok := singboxOutbound(e)
	if !ok {
		return nil, false
	}
	if (in.Protocol == ProtocolShadowsocks || in.Protocol == ProtocolSnell) && in.Security.Type == SecurityShadowTLS {
		stlsTag := e.Name + " (shadowtls)"
		o["detour"] = stlsTag
		return []map[string]interface{}{o, {
			"type":        "shadowtls",
			"tag":         stlsTag,
			"server":      strings.Trim(e.Host, "[]"),
			"server_port": e.Port,
			"version":     3,
			"password":    in.Security.ShadowTLSPassword,
			"tls": map[string]interface{}{
				"enabled":     true,
				"server_name": in.Security.SNI,
				"utls":        map[string]interface{}{"enabled": true, "fingerprint": in.Security.Fingerprint},
			},
		}}, true
	}
	return []map[string]interface{}{o}, true
}

// singboxVMessCipher stands in for "auto": over TLS sing-box reads that as
// "zero", no encryption of its own, and Xray drops such connections.
const singboxVMessCipher = "aes-128-gcm"

func singboxOutbound(e Endpoint) (map[string]interface{}, bool) {
	in := e.Inbound
	if in.Transport.Type == TransportXHTTP {
		return nil, false
	}
	o := map[string]interface{}{
		"tag":         e.Name,
		"server":      strings.Trim(e.Host, "[]"),
		"server_port": e.Port,
	}
	switch in.Protocol {
	case ProtocolVLESS:
		if in.Settings.Encryption != "" {
			return nil, false // sing-box has no VLESS Encryption
		}
		o["type"] = "vless"
		o["uuid"] = in.Settings.UUID
		if in.Settings.Flow != "" {
			o["flow"] = in.Settings.Flow
		}
	case ProtocolVMess:
		o["type"] = "vmess"
		o["uuid"] = in.Settings.UUID
		o["security"] = singboxVMessCipher
	case ProtocolTrojan:
		o["type"] = "trojan"
		o["password"] = in.Settings.Password
	case ProtocolSnell:
		// The v4 client speaks to v4 and v5 servers (sing-box has no v5
		// client: without QUIC proxy mode v5 is v4).
		o["type"] = "snell"
		o["version"] = 4
		if in.Settings.SnellVersion == 6 {
			o["version"] = 6
			if in.Settings.SnellMode != "" {
				o["mode"] = in.Settings.SnellMode
			}
		}
		o["psk"] = in.Settings.Password
		if in.Security.Type == SecurityShadowTLS {
			delete(o, "server")
			delete(o, "server_port")
		}
		return o, true
	case ProtocolShadowsocks:
		o["type"] = "shadowsocks"
		o["method"] = in.Settings.Method
		o["password"] = in.Settings.Password
		if in.Security.Type == SecurityShadowTLS {
			// The shadowtls outbound dials the server; this one has no address.
			delete(o, "server")
			delete(o, "server_port")
		}
		return o, true
	case ProtocolHysteria2:
		o["type"] = "hysteria2"
		o["password"] = in.Settings.Password
		if lo, hi := e.hopRange(); lo > 0 {
			// server_ports replaces server_port; every port in it reaches the inbound.
			delete(o, "server_port")
			o["server_ports"] = []string{fmt.Sprintf("%d:%d", lo, hi)}
			o["hop_interval"] = "30s"
		}
	case ProtocolTUIC:
		o["type"] = "tuic"
		o["uuid"] = in.Settings.UUID
		o["password"] = in.Settings.Password
		o["congestion_control"] = "bbr"
		o["udp_relay_mode"] = "native"
	case ProtocolAnyTLS:
		o["type"] = "anytls"
		o["password"] = in.Settings.Password
	case ProtocolNaive:
		// sing-box 1.13+ (builds with the cronet-based naive outbound).
		o["type"] = "naive"
		o["username"] = in.Settings.Username
		o["password"] = in.Settings.Password
	default:
		return nil, false
	}

	switch in.Transport.Type {
	case TransportWS:
		t := map[string]interface{}{"type": "ws", "path": in.Transport.Path}
		if in.Transport.Host != "" {
			t["headers"] = map[string]interface{}{"Host": in.Transport.Host}
		}
		o["transport"] = t
	case TransportGRPC:
		o["transport"] = map[string]interface{}{"type": "grpc", "service_name": in.Transport.ServiceName}
	}

	sec := in.Security
	if sec.Type != SecurityNone {
		tls := map[string]interface{}{
			"enabled":     true,
			"server_name": sec.SNI,
		}
		// uTLS only applies to TCP; sing-box rejects it on QUIC outbounds,
		// and naive uses Chromium's own TLS stack.
		if in.Network() != "udp" && in.Protocol != ProtocolNaive && sec.Fingerprint != "" {
			tls["utls"] = map[string]interface{}{"enabled": true, "fingerprint": sec.Fingerprint}
		}
		if len(sec.ALPN) > 0 {
			tls["alpn"] = sec.ALPN
		}
		if sec.Type == SecurityReality {
			r := map[string]interface{}{"enabled": true, "public_key": sec.RealityPublicKey}
			if len(sec.RealityShortIDs) > 0 {
				r["short_id"] = sec.RealityShortIDs[0]
			}
			tls["reality"] = r
		}
		if e.selfSigned() {
			tls["insecure"] = true
		}
		o["tls"] = tls
	}
	return o, true
}

// SurgeLine renders a Surge [Proxy] line. Surge has no VLESS, Reality,
// gRPC or XHTTP support, so those endpoints are skipped.
func SurgeLine(e Endpoint) (string, bool) {
	if e.Proxy != nil {
		return proxySurge(e)
	}
	if p, ok := clientProxy(e); ok {
		e.Proxy = p
		return proxySurge(e)
	}
	in := e.Inbound
	if in.Security.Type == SecurityReality || in.Transport.Type == TransportGRPC || in.Transport.Type == TransportXHTTP {
		return "", false
	}
	name := lineName(e.Name)
	host := strings.Trim(e.Host, "[]")
	parts := []string{}
	shadowTLS := func() []string {
		if in.Security.Type != SecurityShadowTLS {
			return nil
		}
		return []string{"shadow-tls-password=" + in.Security.ShadowTLSPassword,
			"shadow-tls-sni=" + in.Security.SNI, "shadow-tls-version=3"}
	}
	tlsTail := func() []string {
		t := []string{"sni=" + in.Security.SNI}
		if e.selfSigned() {
			t = append(t, "skip-cert-verify=true")
		}
		return t
	}
	switch in.Protocol {
	case ProtocolShadowsocks:
		parts = append(parts, "ss", host, strconv.Itoa(e.Port),
			"encrypt-method="+in.Settings.Method, "password="+in.Settings.Password)
		if in.Security.Type == SecurityShadowTLS {
			parts = append(parts, shadowTLS()...)
		} else {
			parts = append(parts, "udp-relay=true")
		}
		return name + " = " + strings.Join(parts, ", "), true
	case ProtocolSnell:
		parts = append(parts, "snell", host, strconv.Itoa(e.Port), "psk="+in.Settings.Password,
			fmt.Sprintf("version=%d", in.Settings.SnellVersion), "reuse=true", "tfo=true")
		if in.Settings.SnellMode != "" {
			parts = append(parts, "mode="+in.Settings.SnellMode)
		}
		parts = append(parts, shadowTLS()...)
		return name + " = " + strings.Join(parts, ", "), true
	case ProtocolHysteria2:
		parts = append(parts, "hysteria2", host, strconv.Itoa(e.Port), "password="+in.Settings.Password)
		if lo, hi := e.hopRange(); lo > 0 {
			parts = append(parts, fmt.Sprintf("port-hopping=\"%d-%d\"", lo, hi), "port-hopping-interval=30")
		}
		return name + " = " + strings.Join(append(parts, tlsTail()...), ", "), true
	case ProtocolTUIC:
		parts = append(parts, "tuic-v5", host, strconv.Itoa(e.Port), "password="+in.Settings.Password,
			"uuid="+in.Settings.UUID, "alpn=h3")
		return name + " = " + strings.Join(append(parts, tlsTail()...), ", "), true
	case ProtocolAnyTLS:
		parts = append(parts, "anytls", host, strconv.Itoa(e.Port), "password="+in.Settings.Password)
		return name + " = " + strings.Join(append(parts, tlsTail()...), ", "), true
	case ProtocolVMess:
		parts = append(parts, "vmess", host, strconv.Itoa(e.Port), "username="+in.Settings.UUID, "vmess-aead=true")
	case ProtocolTrojan:
		parts = append(parts, "trojan", host, strconv.Itoa(e.Port), "password="+in.Settings.Password)
	default:
		return "", false
	}
	if in.Transport.Type == TransportWS {
		parts = append(parts, "ws=true", "ws-path="+in.Transport.Path)
		if in.Transport.Host != "" {
			parts = append(parts, "ws-headers=Host:"+in.Transport.Host)
		}
	}
	if in.Security.Type == SecurityTLS {
		if in.Protocol == ProtocolVMess {
			parts = append(parts, "tls=true")
		}
		parts = append(parts, "sni="+in.Security.SNI)
		if e.selfSigned() {
			parts = append(parts, "skip-cert-verify=true")
		}
	}
	return name + " = " + strings.Join(parts, ", "), true
}

var singboxUAVersion = regexp.MustCompile(`sing-box[ /]v?(\d+)\.(\d+)`)

// SingboxClient114 reports whether a client UA names sing-box 1.14 or later,
// e.g. "SFA (sing-box 1.14.3; language zh_CN)".
func SingboxClient114(ua string) bool {
	m := singboxUAVersion.FindStringSubmatch(strings.ToLower(ua))
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major > 1 || (major == 1 && minor >= 14)
}

// FormatForUserAgent picks a subscription format from the client's UA.
func FormatForUserAgent(ua string) string {
	ua = strings.ToLower(ua)
	switch {
	case strings.Contains(ua, "shadowrocket"):
		return FormatShadowrocket
	case strings.Contains(ua, "loon"):
		return FormatLoon
	case strings.Contains(ua, "quantumult"):
		return FormatQX
	case strings.Contains(ua, "sing-box") || strings.Contains(ua, "singbox") || strings.Contains(ua, "sfa") || strings.Contains(ua, "sfi") || strings.Contains(ua, "sfm"):
		return FormatSingbox
	case strings.Contains(ua, "stash"):
		return FormatStash
	case strings.Contains(ua, "clash") || strings.Contains(ua, "mihomo") || strings.Contains(ua, "meta"):
		return FormatClash
	case strings.Contains(ua, "surge"):
		return FormatSurge
	}
	return FormatBase64
}

// Subscription renders every supported endpoint in the requested format and
// returns the body with its content type.
func Subscription(format string, endpoints []Endpoint, opts SubOptions) (string, string, error) {
	// Stash reads Mihomo templates: without one of its own it takes the
	// Mihomo template, unless that uses .mrs rule sets Stash cannot read.
	if format == FormatStash && strings.TrimSpace(opts.Templates[TemplateStash]) == "" {
		if tpl := opts.Templates[TemplateClash]; strings.TrimSpace(tpl) != "" && !clashTemplateUsesMRS(tpl) {
			opts.Templates = mergeTemplates(opts.Templates, TemplateStash, tpl)
		}
	}
	nodes := ApplySubOptions(endpoints, opts)
	if write := nodeNames[format]; write != nil {
		for i := range nodes {
			nodes[i].Name = write(nodes[i].Name)
		}
	}
	usable := len(nodes) > 0
	if text := unusableNotice(format, nodes, opts); text != "" {
		usable = false
		opts.Notices = append(slices.Clone(opts.Notices), text)
	}
	notices := noticeEndpoints(opts.Notices)
	if slot := templateFor(format); slot != "" && strings.TrimSpace(opts.Templates[slot]) != "" {
		tpl, kind := opts.Templates[slot], TemplateKindOf(slot)
		// Notices last: a group that takes every node must not start with one.
		endpoints = uniqueNamesExcept(append(nodes, notices...), templateGroupNames(kind, tpl))
		body, err := templateProfile(slot, tpl, endpoints, opts)
		if err != nil {
			return "", "", fmt.Errorf("订阅模板出错：%v", err)
		}
		contentType := map[string]string{TemplateClash: "text/yaml; charset=utf-8",
			TemplateSingbox: "application/json; charset=utf-8", TemplateSurge: "text/plain; charset=utf-8"}[kind]
		return body, contentType, nil
	}
	if !usable && (format == FormatClash || format == FormatStash || format == FormatSingbox) {
		// Their rules need a node: it loads the rule sets, without which
		// sing-box does not start, and resolves the names.
		opts.Rules = false
	}
	endpoints = uniqueNames(append(notices, nodes...), opts.Rules)
	switch format {
	case FormatBase64:
		lines := make([]string, 0, len(endpoints))
		for _, e := range endpoints {
			if uri, ok := ShareURI(e); ok {
				lines = append(lines, uri)
			}
		}
		return base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n"))), "text/plain; charset=utf-8", nil
	case FormatClash:
		return clashProfile(endpoints, opts, false), "text/yaml; charset=utf-8", nil
	case FormatStash:
		return clashProfile(endpoints, opts, true), "text/yaml; charset=utf-8", nil
	case FormatShadowrocket:
		if opts.Rules {
			return shadowrocketConfig(endpoints, opts), "text/yaml; charset=utf-8", nil
		}
		return shadowrocketProfile(endpoints), "text/yaml; charset=utf-8", nil
	case FormatLoon:
		if opts.Rules {
			return loonConfig(endpoints, opts), "text/plain; charset=utf-8", nil
		}
		return loonList(endpoints), "text/plain; charset=utf-8", nil
	case FormatQX:
		if opts.Rules {
			return qxConfig(endpoints, opts), "text/plain; charset=utf-8", nil
		}
		return qxList(endpoints), "text/plain; charset=utf-8", nil
	case FormatSingbox:
		body, err := singboxProfile(endpoints, opts)
		return body, "application/json; charset=utf-8", err
	case FormatSurge:
		return surgeProfile(endpoints, opts), "text/plain; charset=utf-8", nil
	}
	return "", "", fmt.Errorf("不支持的订阅格式 %s", format)
}

// nodeNames are the formats that cannot hold every node name, with how they
// write one. That comes before names are made unique: two may only differ in
// what gets lost.
var nodeNames = map[string]func(string) string{FormatSurge: lineName, FormatLoon: lineName, FormatQX: qxName}

func surgeProfile(endpoints []Endpoint, opts SubOptions) string {
	var rendered []Endpoint
	var proxies []string
	for _, e := range endpoints {
		if line, ok := SurgeLine(e); ok {
			rendered = append(rendered, e)
			proxies = append(proxies, line)
		}
	}
	_, _, chain := chainGroups(rendered)
	lines := []string{"[Proxy]"}
	for i, line := range proxies {
		if chain && rendered[i].ChainRole == ChainRoleLanding {
			line += ", underlying-proxy=" + ChainRelayGroup
		}
		lines = append(lines, line)
	}
	lines = append(lines, "", "[Proxy Group]")
	for _, g := range clientGroups(rendered, opts) {
		members := strings.Join(g.members, ", ")
		if g.auto {
			lines = append(lines, g.name+" = url-test, "+members+", url="+testURL+", interval=300")
		} else {
			lines = append(lines, g.name+" = select, "+members)
		}
	}
	rules := []string{"GEOIP,LAN,DIRECT", "FINAL,节点选择"}
	if opts.Rules {
		rules = surgeRules(opts)
	}
	lines = append(append(append(lines, "", "[Rule]"), rules...), "")
	return strings.Join(lines, "\n")
}

// yamlGroups writes groups for the clients that read Mihomo's format.
func yamlGroups(groups []clientGroup, url string, interval int) []interface{} {
	out := make([]interface{}, len(groups))
	for i, g := range groups {
		node := yamlNode{{"name", g.name}, {"type", "select"}}
		if g.auto {
			node = yamlNode{{"name", g.name}, {"type", "url-test"}, {"url", url}, {"interval", interval}}
		}
		out[i] = append(node, yamlField{"proxies", g.members})
	}
	return out
}

// stash writes rule sets as YAML and leaves out the Mihomo-only DNS and
// sniffer settings.
func clashProfile(endpoints []Endpoint, opts SubOptions, stash bool) string {
	var rendered []Endpoint
	var nodes []yamlNode
	for _, e := range endpoints {
		if p, ok := ClashProxy(e); ok {
			rendered = append(rendered, e)
			nodes = append(nodes, p)
		}
	}
	_, _, chain := chainGroups(rendered)
	proxies := []interface{}{}
	for i, p := range nodes {
		if chain && rendered[i].ChainRole == ChainRoleLanding {
			p = append(p, yamlField{"dialer-proxy", ChainRelayGroup})
		}
		proxies = append(proxies, p)
	}
	rules := []interface{}{"GEOIP,LAN,DIRECT,no-resolve", "MATCH,节点选择"}
	var providers yamlNode
	if opts.Rules {
		providers, rules = clashRules(opts, stash)
	}
	profile := yamlNode{
		{"mixed-port", 7890},
		{"allow-lan", false},
		{"mode", "rule"},
		{"log-level", "warning"},
	}
	if opts.Rules && !stash {
		profile = append(profile, clashRuleSettings()...)
	}
	profile = append(profile,
		yamlField{"proxies", proxies},
		yamlField{"proxy-groups", yamlGroups(clientGroups(rendered, opts), "https://www.gstatic.com/generate_204", 300)})
	if opts.Rules {
		profile = append(profile, yamlField{"rule-providers", providers})
	}
	profile = append(profile, yamlField{"rules", rules})
	return marshalYAML(profile)
}

func singboxProfile(endpoints []Endpoint, opts SubOptions) (string, error) {
	var rendered []Endpoint
	var obsList [][]map[string]interface{}
	for _, e := range endpoints {
		if obs, ok := singboxOutbounds(e, opts.Singbox114); ok {
			rendered = append(rendered, e)
			obsList = append(obsList, obs)
		}
	}
	var outbounds, wgEndpoints []interface{}
	for _, g := range clientGroups(rendered, opts) {
		if g.members[0] == "REJECT" {
			continue // sing-box rejects ads in the route instead
		}
		members := make([]string, len(g.members))
		for i, m := range g.members {
			members[i] = ruleTarget(m, "direct")
		}
		o := map[string]interface{}{"type": "selector", "tag": g.name, "outbounds": members}
		if g.auto {
			o["type"], o["url"], o["interval"] = "urltest", "https://www.gstatic.com/generate_204", "5m"
		}
		outbounds = append(outbounds, o)
	}
	_, _, chain := chainGroups(rendered)
	for i, e := range rendered {
		for _, o := range obsList[i] {
			// The outbound that opens the connection dials through the relay
			// group; a ShadowTLS pair's inner one already detours.
			if _, detour := o["detour"]; chain && e.ChainRole == ChainRoleLanding && !detour {
				o["detour"] = ChainRelayGroup
			}
			if o["type"] == "wireguard" {
				// WireGuard is an endpoint in sing-box 1.11+; groups still
				// reference it by tag.
				wgEndpoints = append(wgEndpoints, o)
				continue
			}
			outbounds = append(outbounds, o)
		}
	}
	outbounds = append(outbounds, map[string]interface{}{"type": "direct", "tag": "direct"})
	var cfg map[string]interface{}
	if opts.Rules {
		rules, sets, dns := singboxRules(opts)
		cfg = singboxClient(outbounds, rules, sets, dns, ruleFinalGroup)
	} else {
		private := map[string]interface{}{"ip_is_private": true, "outbound": "direct"}
		cfg = singboxClient(outbounds, []interface{}{private}, nil, nil, "节点选择")
	}
	if len(wgEndpoints) > 0 {
		cfg["endpoints"] = wgEndpoints
	}
	return marshalSingbox(cfg, opts.Singbox114)
}

// singboxClient is a client profile around its outbounds and route rules; the
// rule sets and DNS settings that go with them are nil when there are none.
// The TUN takes the traffic of the whole device: phones have no other way in.
func singboxClient(outbounds, rules, sets []interface{}, dns map[string]interface{}, final string) map[string]interface{} {
	route := map[string]interface{}{
		"auto_detect_interface": true,
		"final":                 final,
		"rules": append([]interface{}{
			map[string]interface{}{"action": "sniff"},
			map[string]interface{}{"protocol": "dns", "action": "hijack-dns"},
		}, rules...),
	}
	cfg := map[string]interface{}{
		"log": map[string]interface{}{"level": "warn"},
		"inbounds": []interface{}{
			map[string]interface{}{"type": "tun", "tag": "tun-in", "address": []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"auto_route": true, "strict_route": true},
			map[string]interface{}{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2080},
		},
		"outbounds": outbounds,
		"route":     route,
	}
	if dns != nil {
		cfg["dns"], route["rule_set"], route["default_domain_resolver"] = dns, sets, "dns-local"
	}
	return cfg
}

// marshalSingbox writes a client profile. The panel's rule sets are downloaded
// through 节点选择 by download_detour, which sing-box 1.16 removes; 1.14 and
// later get the http_client that replaces it.
func marshalSingbox(cfg map[string]interface{}, v114 bool) (string, error) {
	route, _ := cfg["route"].(map[string]interface{})
	for _, s := range asSlice(route["rule_set"]) {
		if set, _ := s.(map[string]interface{}); v114 && set["download_detour"] == "节点选择" {
			delete(set, "download_detour")
			set["http_client"] = map[string]interface{}{"detour": "节点选择"}
		}
	}
	return marshalConfig(cfg)
}

// uniqueNames suffixes duplicate endpoint names; Clash proxy names and
// sing-box tags must be unique or the whole profile is rejected. With
// rules, the rule groups' names are taken too.
func uniqueNames(endpoints []Endpoint, rules bool) []Endpoint {
	taken := []string{"节点选择", "自动选择"}
	if rules {
		taken = append(taken, ruleGroupNames()...)
	}
	for _, r := range regions {
		taken = append(taken, r.name)
	}
	return uniqueNamesExcept(endpoints, taken)
}

// uniqueNamesExcept suffixes duplicate names and names in taken (group
// names of the profile).
func uniqueNamesExcept(endpoints []Endpoint, taken []string) []Endpoint {
	out := make([]Endpoint, len(endpoints))
	seen := map[string]bool{"direct": true, "DIRECT": true, "REJECT": true,
		ChainLandingGroup: true, ChainRelayGroup: true}
	for _, n := range taken {
		seen[n] = true
	}
	for i, e := range endpoints {
		base := strings.TrimSpace(e.Name)
		if base == "" {
			base = fmt.Sprintf("node-%d", i+1)
		}
		name := base
		for n := 2; seen[name]; n++ {
			name = fmt.Sprintf("%s #%d", base, n)
		}
		seen[name] = true
		e.Name = name
		out[i] = e
	}
	return out
}

func clashQUICFamily(e Endpoint) yamlNode {
	in := e.Inbound
	p := yamlNode{
		{"name", e.Name},
		{"type", in.Protocol},
		{"server", strings.Trim(e.Host, "[]")},
		{"port", e.Port},
		{"udp", true},
	}
	switch in.Protocol {
	case ProtocolHysteria2:
		p = append(p, yamlField{"password", in.Settings.Password}, yamlField{"alpn", []string{"h3"}})
		if lo, hi := e.hopRange(); lo > 0 {
			p = append(p, yamlField{"ports", fmt.Sprintf("%d-%d", lo, hi)}, yamlField{"hop-interval", 30})
		}
	case ProtocolTUIC:
		p = append(p,
			yamlField{"uuid", in.Settings.UUID},
			yamlField{"password", in.Settings.Password},
			yamlField{"alpn", []string{"h3"}},
			yamlField{"congestion-controller", "bbr"},
			yamlField{"udp-relay-mode", "native"})
	case ProtocolAnyTLS:
		p = append(p, yamlField{"password", in.Settings.Password}, yamlField{"client-fingerprint", in.Security.Fingerprint})
	}
	p = append(p, yamlField{"sni", in.Security.SNI})
	if e.selfSigned() {
		p = append(p, yamlField{"skip-cert-verify", true})
	}
	return p
}
