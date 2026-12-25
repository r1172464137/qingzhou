package handler

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/security"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"go-backend/internal/ws"
)

// fleet is a panel with fake agents that keep what they were sent last.
type fleet struct {
	t      *testing.T
	h      *Handler
	r      *repo.Repository
	srv    *httptest.Server
	agents map[int64]*fleetAgent
}

type fleetAgent struct {
	f        *fleet
	id       int64
	conn     *websocket.Conn
	mu       sync.Mutex
	log      []string
	applied  map[string]map[string]interface{} // kernel type → payload
	services map[string]map[string]interface{} // forward / tunnel services
	paused   map[string]bool
	removed  []string // services it had to give up
	chains   map[string]map[string]interface{}
	version  string
	refuse   string // a KernelApply that adds or changes something gets this answer
	missing  string // a version that cannot be downloaded
	broken   string // why no kernel runs or starts
	// object tells why the server cannot run a service, "" when it can.
	object func(service map[string]interface{}) string
	// ping answers a TcpPing or UdpPing.
	ping func(kind string) map[string]interface{}
}

func newFleet(t *testing.T) *fleet {
	t.Helper()
	r, err := repo.Open(t.TempDir() + "/fleet.db")
	if err != nil {
		t.Fatal(err)
	}
	siteBehindNodes(t, tls.VersionTLS13)
	h := New(r, "unit-test-secret")
	f := &fleet{t: t, h: h, r: r, agents: map[int64]*fleetAgent{}}
	f.srv = httptest.NewServer(h.WebSocketHandler())
	t.Cleanup(func() {
		for _, a := range f.agents {
			if a.conn != nil {
				_ = a.conn.Close()
			}
		}
		time.Sleep(100 * time.Millisecond)
		f.srv.Close()
		_ = r.Close()
	})
	return f
}

// alerts returns what the owner has been told so far.
func (f *fleet) alerts() func() []notifyMessage {
	f.t.Helper()
	var mu sync.Mutex
	var got []notifyMessage
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		var m notifyMessage
		_ = json.NewDecoder(req.Body).Decode(&m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
	}))
	f.t.Cleanup(hook.Close)
	for k, v := range map[string]string{"notify_enabled": "true", "notify_webhook_url": hook.URL} {
		if err := f.r.UpsertConfig(k, v, time.Now().UnixMilli()); err != nil {
			f.t.Fatal(err)
		}
	}
	return func() []notifyMessage {
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return append([]notifyMessage(nil), got...)
	}
}

func (f *fleet) server(name, ip string) int64 {
	f.t.Helper()
	n := model.Node{Name: name, Secret: "secret-" + name, ServerIP: ip, Port: "30000-40000", Status: 0, TCPListenAddr: "[::]", UDPListenAddr: "[::]"}
	n.ServerIPV4.String, n.ServerIPV4.Valid = ip, true
	if err := f.r.DB().Create(&n).Error; err != nil {
		f.t.Fatal(err)
	}
	f.agents[n.ID] = &fleetAgent{f: f, id: n.ID, applied: map[string]map[string]interface{}{}, services: map[string]map[string]interface{}{},
		paused: map[string]bool{}, chains: map[string]map[string]interface{}{}, version: "Xray 26.7.28 (Xray, Penetrates Everything.) cb0b20e (go1.27.5 linux/amd64)"}
	return n.ID
}

func (f *fleet) connect(id int64) {
	f.t.Helper()
	a := f.agents[id]
	node, _ := f.r.GetNodeByID(id)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(f.srv.URL, "http")+"/?type=1&secret="+node.Secret, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	a.conn = conn
	crypto, _ := security.NewAESCrypto(node.Secret)
	go a.serve(conn, crypto)
	f.waitFor("online", func() bool { n, _ := f.r.GetNodeByID(id); return n.Status == 1 && f.h.wsServer.IsNodeOnline(id) })
	f.settle()
}

func (f *fleet) disconnect(id int64) {
	f.t.Helper()
	_ = f.agents[id].conn.Close()
	f.waitFor("offline", func() bool { n, _ := f.r.GetNodeByID(id); return n.Status == 0 })
}

func (f *fleet) waitFor(what string, ok func() bool) {
	f.t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("timeout waiting for " + what)
}

// settle waits until no command arrived for a while.
func (f *fleet) settle() {
	last, quiet := -1, 0
	for i := 0; i < 200 && quiet < 8; i++ {
		n := 0
		for _, a := range f.agents {
			a.mu.Lock()
			n += len(a.log)
			a.mu.Unlock()
		}
		if n == last {
			quiet++
		} else {
			quiet = 0
		}
		last = n
		time.Sleep(15 * time.Millisecond)
	}
}

func (a *fleetAgent) serve(conn *websocket.Conn, crypto *security.AESCrypto) {
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var env struct {
			Encrypted bool   `json:"encrypted"`
			Data      string `json:"data"`
		}
		_ = json.Unmarshal(payload, &env)
		if env.Encrypted {
			if payload, err = crypto.Decrypt(env.Data); err != nil {
				return
			}
		}
		var cmd cleanupAgentCommand
		if json.Unmarshal(payload, &cmd) != nil {
			return
		}
		res := a.handle(cmd)
		_ = conn.WriteJSON(map[string]interface{}{"type": cmd.Type, "requestId": cmd.RequestID, "success": res.Success, "message": res.Message, "data": res.Data})
	}
}

func (a *fleetAgent) handle(cmd cleanupAgentCommand) *ws.CommandResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.log = append(a.log, cmd.Type)
	ok := &ws.CommandResult{Success: true}
	state := func(typ string) map[string]interface{} {
		p := a.applied[typ]
		return map[string]interface{}{"type": typ, "running": p["enabled"] == true && a.broken == "", "enabled": p["enabled"], "version": a.version, "configHash": p["hash"], "error": a.broken}
	}
	switch cmd.Type {
	case "KernelApply":
		var p map[string]interface{}
		_ = json.Unmarshal(cmd.Data, &p)
		typ := p["type"].(string)
		if a.missing != "" && p["version"] == a.missing {
			return &ws.CommandResult{Message: "安装 " + typ + " " + a.missing + " 失败: 下载失败: HTTP 404", Data: state(typ)}
		}
		if a.refuse != "" && a.applied[typ] != nil && a.applied[typ]["hash"] != p["hash"] {
			return &ws.CommandResult{Message: a.refuse, Data: state(typ)}
		}
		a.applied[typ] = p
		ok.Data = state(typ)
		if a.broken != "" {
			ok.Success, ok.Message = false, "内核启动失败: "+a.broken
		}
	case "KernelStatus":
		list := []interface{}{}
		for typ := range a.applied {
			list = append(list, state(typ))
		}
		ok.Data = map[string]interface{}{"kernels": list, "counters": []interface{}{}, "epoch": "e1", "nftAvailable": true}
	case "KernelCheck":
		ok.Data = map[string]interface{}{"checked": true}
	case "KernelControl":
		var p map[string]interface{}
		_ = json.Unmarshal(cmd.Data, &p)
		if p["action"] == "remove" {
			delete(a.applied, p["type"].(string))
		}
	case "AddService", "UpdateService":
		var list []map[string]interface{}
		_ = json.Unmarshal(cmd.Data, &list)
		for _, s := range list {
			name := s["name"].(string)
			if _, known := a.services[name]; known && cmd.Type == "AddService" {
				return &ws.CommandResult{Message: "service " + name + " already exists"}
			}
			if a.object == nil {
				continue
			}
			if reason := a.object(s); reason != "" {
				return &ws.CommandResult{Message: "create service " + name + " failed: " + reason}
			}
		}
		for _, s := range list {
			a.services[s["name"].(string)] = s
			delete(a.paused, s["name"].(string))
		}
	case "DeleteService", "PauseService", "ResumeService":
		var p struct{ Services []string }
		_ = json.Unmarshal(cmd.Data, &p)
		found := false
		for _, n := range p.Services {
			if _, known := a.services[n]; !known {
				continue
			}
			found = true
			switch cmd.Type {
			case "DeleteService":
				delete(a.services, n)
				a.removed = append(a.removed, n)
			case "PauseService":
				a.paused[n] = true
			case "ResumeService":
				delete(a.paused, n)
			}
		}
		if !found {
			return &ws.CommandResult{Message: "service not found"}
		}
	case "AddChains":
		var p map[string]interface{}
		_ = json.Unmarshal(cmd.Data, &p)
		if _, known := a.chains[p["name"].(string)]; known {
			return &ws.CommandResult{Message: "chain already exists"}
		}
		a.chains[p["name"].(string)] = p
	case "UpdateChains":
		var p struct {
			Chain string
			Data  map[string]interface{}
		}
		_ = json.Unmarshal(cmd.Data, &p)
		a.chains[p.Chain] = p.Data
	case "TcpPing", "UdpPing":
		if a.ping != nil {
			ok.Data = a.ping(cmd.Type)
		}
	case "DeleteChains":
		var p struct{ Chain string }
		_ = json.Unmarshal(cmd.Data, &p)
		delete(a.chains, p.Chain)
	}
	return ok
}

func (a *fleetAgent) config(kind string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.applied[kind]
	if p == nil {
		return ""
	}
	files := p["files"].([]interface{})
	return files[0].(map[string]interface{})["content"].(string)
}

func (a *fleetAgent) count(kind string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, c := range a.log {
		if c == kind {
			n++
		}
	}
	return n
}

func (f *fleet) call(serve func(w http.ResponseWriter, r *http.Request), format string, args ...interface{}) response.R {
	f.t.Helper()
	body := fmt.Sprintf(format, args...)
	rec := httptest.NewRecorder()
	serve(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	var out response.R
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		f.t.Fatalf("%s: %v", rec.Body, err)
	}
	return out
}

func (f *fleet) must(what string, out response.R) response.R {
	f.t.Helper()
	if out.Code != 0 {
		f.t.Fatalf("%s: %d %s", what, out.Code, out.Msg)
	}
	return out
}

func idOf(out response.R) int64 { return int64(out.Data.(map[string]interface{})["id"].(float64)) }

func ports(v interface{}) string {
	raw, _ := json.Marshal(v)
	var list []map[string]interface{}
	_ = json.Unmarshal(raw, &list)
	sort.Slice(list, func(i, j int) bool { return list[i]["inboundId"].(float64) < list[j]["inboundId"].(float64) })
	out, _ := json.Marshal(list)
	return string(out)
}

// stale compares what every kernel should run now with what its agent got.
func (f *fleet) stale(step string) []string {
	f.t.Helper()
	f.settle()
	var out []string
	kernels, err := f.r.ListNodeKernels(0)
	if err != nil {
		f.t.Fatal(err)
	}
	for i := range kernels {
		k := &kernels[i]
		node, _ := f.r.GetNodeByID(k.NodeID)
		if node.Status != 1 {
			continue
		}
		payload, hash, err := f.h.buildKernelApplyPayload(k)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: %s cannot be rendered: %v", step, node.Name, err))
			continue
		}
		a := f.agents[k.NodeID]
		a.mu.Lock()
		got := a.applied[k.KernelType]
		a.mu.Unlock()
		if got == nil {
			out = append(out, fmt.Sprintf("%s: %s never got a configuration", step, node.Name))
			continue
		}
		if got["hash"] != hash {
			out = append(out, fmt.Sprintf("%s: %s runs an old configuration", step, node.Name))
		}
		if a, b := ports(got["ports"]), ports(payload["ports"]); a != b {
			out = append(out, fmt.Sprintf("%s: %s has old ports or whitelists\n  has  %s\n  want %s", step, node.Name, a, b))
		}
	}
	return out
}

func (f *fleet) expectFresh(step string) {
	f.t.Helper()
	for _, s := range f.stale(step) {
		f.t.Error(s)
	}
}

func (f *fleet) nodeBody(row *model.NodeInbound, change func(m map[string]interface{})) string {
	f.t.Helper()
	fresh, _ := f.r.GetNodeInbound(row.ID)
	in, err := inboundFromModel(*fresh)
	if err != nil {
		f.t.Fatal(err)
	}
	m := map[string]interface{}{
		"id": fresh.ID, "nodeId": fresh.NodeID, "kernelType": "xray", "name": fresh.Name, "protocol": fresh.Protocol, "listen": fresh.Listen, "port": fresh.Port,
		"settings": in.Settings, "transport": in.Transport, "security": in.Security, "extra": fresh.Extra, "shareAddressMode": inboundShareMode(fresh), "shareHost": fresh.ShareHost,
		"relayOnly": fresh.RelayOnly == 1, "acceptProxyProtocol": fresh.AcceptProxyProtocol == 1, "relayWhitelist": fresh.RelayWhitelist == 1, "whitelistExtra": fresh.WhitelistExtra,
		"outboundId": fresh.OutboundID, "splitRules": rowSplitRules(*fresh), "enabled": fresh.Enabled == 1, "outboundIpStrategy": fresh.OutboundIPStrategy, "remark": fresh.Remark,
	}
	if change != nil {
		change(m)
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

func (f *fleet) serverBody(id int64, change func(m map[string]interface{})) string {
	n, _ := f.r.GetNodeByID(id)
	m := map[string]interface{}{"id": id, "name": n.Name, "serverIp": n.ServerIP, "serverIpV4": n.ServerIPV4.String, "serverIpV6": n.ServerIPV6.String, "extraIPs": n.ExtraIPs.String, "port": n.Port}
	change(m)
	raw, _ := json.Marshal(m)
	return string(raw)
}

var realityEntry = kernel.Inbound{Protocol: kernel.ProtocolVLESS, Port: 443, Security: kernel.Security{Type: kernel.SecurityReality}}

func withClaims(r *http.Request, admin int64) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), middleware.ClaimsContextKey, auth.Claims{Sub: fmt.Sprint(admin), RoleID: 0}))
}

// company is a panel like many: two nodes on US, of which one, and some rules
// of a policy, leave through an exit on SG that admits only its users.
type company struct {
	*fleet
	us, sg              int64
	usKernel, sgKernel  *model.NodeKernel
	direct, viaSG, exit *model.NodeInbound
	group, sub, member  int64
}

func newCompany(t *testing.T) *company {
	f := newFleet(t)
	c := &company{fleet: f, us: f.server("US", "198.51.100.10"), sg: f.server("SG", "203.0.113.20")}
	c.usKernel, c.sgKernel = seedChainKernel(t, f.r, c.us, kernel.TypeXray), seedChainKernel(t, f.r, c.sg, kernel.TypeXray)
	c.exit = seedChainInbound(t, f.r, c.sgKernel, "exit", kernel.Inbound{Protocol: kernel.ProtocolShadowsocks, Port: 18443}, 0)
	if err := f.r.DB().Model(c.exit).Update("relay_whitelist", 1).Error; err != nil {
		t.Fatal(err)
	}
	c.direct = seedChainInbound(t, f.r, c.usKernel, "direct", realityEntry, 0)
	second := realityEntry
	second.Port = 8443
	c.viaSG = seedChainInbound(t, f.r, c.usKernel, "via SG", second, c.exit.ID)
	f.connect(c.us)
	f.connect(c.sg)
	c.group = idOf(f.must("group", f.call(f.h.nodeGroupSave, `{"name":"all","inboundIds":[%d,%d]}`, c.direct.ID, c.viaSG.ID)))
	c.sub = idOf(f.must("subscription", f.call(f.h.subscriptionSave, `{"name":"phone","groupIds":[%d]}`, c.group)))
	c.member = idOf(f.must("member", f.call(f.h.memberCreate, `{"username":"alice","password":"Passw0rd-1","subscriptionIds":[%d]}`, c.sub)))
	f.must("policy", f.call(f.h.routePolicySave, `{"name":"AI over SG","memberIds":[%d],"outboundId":0,"splitRules":[{"categories":["openai"],"action":"proxy","outboundId":%d}]}`, c.member, c.exit.ID))
	f.expectFresh("start")
	return c
}

// dials lists the ports US connects to on SG.
func (c *company) dials() string {
	var cfg struct {
		Outbounds []struct {
			Settings struct {
				Address string `json:"address"`
				Port    int    `json:"port"`
			} `json:"settings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(c.agents[c.us].config("xray")), &cfg); err != nil {
		c.t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, o := range cfg.Outbounds {
		if o.Settings.Address == "203.0.113.20" {
			seen[o.Settings.Port] = true
		}
	}
	return fmt.Sprint(seen)
}
