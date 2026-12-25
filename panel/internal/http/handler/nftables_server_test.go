package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go-backend/internal/kernel"
	runtimenft "go-backend/internal/runtime/nftables"
	"go-backend/internal/store/model"
)

// nftServers are servers in nftables mode, by address. Like a kernel they keep
// the table they were given and lose it in a restart.
type nftServers struct {
	mu sync.Mutex
	at map[string]*nftServer
}

type nftServer struct {
	table   string // as nft lists it
	blocked map[int]bool
	applied int
	away    error           // SSH answers with this
	asked   int             // connections
	refuses error           // nft answers with this to new rules
	dead    map[string]bool // targets it cannot connect to
}

// nftFleet is a panel with a server in nftables mode, where a tunnel enters.
func nftFleet(t *testing.T) (f *fleet, servers *nftServers, server, tunnel int64) {
	f = newFleet(t)
	servers = &nftServers{at: map[string]*nftServer{}}
	f.h.nftablesManager = runtimenft.NewManager(servers)
	server = f.nftServer(servers, "NFT", "192.0.2.40")
	return f, servers, server, f.portForward("nft", server)
}

func (f *fleet) nftServer(servers *nftServers, name, ip string) int64 {
	f.t.Helper()
	servers.at[ip] = &nftServer{blocked: map[int]bool{}, dead: map[string]bool{}}
	f.must("server", f.call(asAdmin(f.h.nodeCreate), "%s", nftServerBody(0, name, ip)))
	return f.idByName("node", name)
}

func nftServerBody(id int64, name, ip string) string {
	return fmt.Sprintf(`{"id":%d,"name":%q,"serverIp":%q,"port":"30000-40000","forwardMode":"nftables","sshConfig":{"host":%q,"username":"root","authType":"password","password":"x"}}`, id, name, ip, ip)
}

func (f *fleet) idByName(table, name string) (id int64) {
	f.t.Helper()
	if err := f.r.DB().Table(table).Select("id").Where("name = ?", name).Row().Scan(&id); err != nil {
		f.t.Fatalf("%s %s: %v", table, name, err)
	}
	return id
}

func (f *fleet) portForward(name string, entry int64) int64 {
	f.t.Helper()
	f.must("tunnel "+name, f.call(asAdmin(f.h.tunnelCreate), `{"name":%q,"type":1,"inNodeId":[{"nodeId":%d}]}`, name, entry))
	return f.idByName("tunnel", name)
}

func (f *fleet) addRule(name string, tunnel int64, port int) int64 {
	f.t.Helper()
	f.must("rule "+name, f.call(asAdmin(f.h.forwardCreate), `{"name":%q,"tunnelId":%d,"inPort":%d,"remoteAddr":"203.0.113.7:80"}`, name, tunnel, port))
	return f.idByName("forward", name)
}

func (f *fleet) checkNft() { f.h.runNftablesTrafficCollectJob(time.Now()) }

func (s *nftServers) of(cfg runtimenft.SSHConfig) (*nftServer, error) {
	server := s.at[cfg.Host]
	server.asked++
	return server, server.away
}

func (s *nftServers) ApplyScript(_ context.Context, cfg runtimenft.SSHConfig, script string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	server, err := s.of(cfg)
	if err == nil {
		err = server.refuses
	}
	if err == nil {
		server.applied++
		table, blocks, _ := strings.Cut(script, "flush set inet qingzhou_quota blocked_ports\n")
		server.table = strings.NewReplacer("counter dnat", "counter packets 0 bytes 0 dnat", "counter comment", "counter packets 0 bytes 0 comment").Replace(table)
		clear(server.blocked)
		for _, port := range regexp.MustCompile(`\d+`).FindAllString(blocks, -1) {
			n, _ := strconv.Atoi(port)
			server.blocked[n] = true
		}
	}
	return err
}

func (s *nftServers) Test(_ context.Context, cfg runtimenft.SSHConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.of(cfg)
	return err
}

func (s *nftServers) ListTable(_ context.Context, cfg runtimenft.SSHConfig) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	server, err := s.of(cfg)
	return []byte(server.table), err
}

func (s *nftServers) Addresses(_ context.Context, cfg runtimenft.SSHConfig) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(cfg.Host), netip.MustParseAddr("192.0.2.99")}, nil
}

func (s *nftServers) Connect(_ context.Context, cfg runtimenft.SSHConfig, host string, port int) (float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	server, err := s.of(cfg)
	if err == nil && server.dead[fmt.Sprintf("%s:%d", host, port)] {
		err = errors.New("服务器连不上目标：Connection refused")
	}
	return 12, err
}

func (s *nftServers) SetBlocked(_ context.Context, cfg runtimenft.SSHConfig, port int, blocked bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	server, err := s.of(cfg)
	if err == nil {
		server.blocked[port] = blocked
	}
	return err
}

func (s *nftServers) Clear(_ context.Context, cfg runtimenft.SSHConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	server, err := s.of(cfg)
	if err == nil {
		server.table = ""
		clear(server.blocked)
	}
	return err
}

func (s *nftServers) change(ip string, change func(*nftServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s.at[ip])
}

func (s *nftServers) setAway(ip string, away bool) {
	s.change(ip, func(server *nftServer) {
		server.away = nil
		if away {
			server.away = errors.New("SSH 连接失败: connection refused")
		}
	})
}

func (s *nftServers) restart(ip string) {
	s.change(ip, func(server *nftServer) {
		server.table = ""
		clear(server.blocked)
	})
}

var forwardedPort = regexp.MustCompile(`(?m)^ *(?:ip daddr (\S+) )?tcp dport (\d+) .* dnat `)

// open lists the ports a server forwards, with the address if it is not all.
func (s *nftServers) open(ip string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ports []string
	for _, rule := range forwardedPort.FindAllStringSubmatch(s.at[ip].table, -1) {
		if port, _ := strconv.Atoi(rule[2]); !s.at[ip].blocked[port] {
			ports = append(ports, strings.TrimPrefix(rule[1]+":"+rule[2], ":"))
		}
	}
	return strings.Join(ports, " ")
}

// carry lets a rule pass on a download.
func (s *nftServers) carry(ip string, rule int64, bytes int) {
	counter := regexp.MustCompile(fmt.Sprintf(`bytes (\d+) comment "qingzhou forward:%d from-target tcp`, rule))
	s.change(ip, func(server *nftServer) {
		server.table = counter.ReplaceAllStringFunc(server.table, func(old string) string {
			n, _ := strconv.Atoi(counter.FindStringSubmatch(old)[1])
			return strings.Replace(old, fmt.Sprintf("bytes %d ", n), fmt.Sprintf("bytes %d ", n+bytes), 1)
		})
	})
}

func TestNftablesRulesComeBackAfterARestart(t *testing.T) {
	f, servers, server, tunnel := nftFleet(t)
	f.addRule("web", tunnel, 30080)
	paused := f.addRule("paused", tunnel, 30081)
	f.must("pause", f.call(asAdmin(f.h.forwardPause), `{"id":%d}`, paused))
	applied := servers.at["192.0.2.40"].applied
	f.checkNft()
	if got := servers.at["192.0.2.40"].applied; got != applied {
		t.Fatalf("set up again without a reason, %d times", got-applied)
	}

	servers.restart("192.0.2.40")
	servers.setAway("192.0.2.40", true)
	f.checkNft()
	servers.setAway("192.0.2.40", false)
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "30080" {
		t.Fatalf("open after the restart: %q", got)
	}

	// Some save the rules for the next start. Later changes are missing then.
	saved := servers.at["192.0.2.40"].table
	f.addRule("later", tunnel, 30082)
	servers.change("192.0.2.40", func(s *nftServer) { s.table = saved })
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "30080 30082" {
		t.Fatalf("open after a start with old rules: %q", got)
	}

	// Cleared on purpose it stays empty.
	f.must("clear", f.call(asAdmin(f.h.nodeNftablesClear), `{"nodeId":%d}`, server))
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "" {
		t.Fatalf("open after clearing: %q", got)
	}
}

// A rule from before the server was in nftables mode cannot be carried by it.
// The others must not stay away because of that.
func TestOneImpossibleRuleDoesNotKeepTheOthersAway(t *testing.T) {
	f, servers, _, tunnel := nftFleet(t)
	web, several := f.addRule("web", tunnel, 30080), f.addRule("several", tunnel, 30081)
	if err := f.r.DB().Model(&model.Forward{}).Where("id = ?", several).Update("remote_addr", "203.0.113.7:80,203.0.113.8:80").Error; err != nil {
		t.Fatal(err)
	}
	servers.restart("192.0.2.40")
	servers.change("192.0.2.40", func(s *nftServer) { s.refuses = errors.New("syntax error") })
	f.checkNft()
	if got := diagnosed(t, f.h.forwardDiagnose, `{"forwardId":%d}`, web); !strings.Contains(got, "syntax error") {
		t.Fatalf("diagnosis of a rule the server refuses: %s", got)
	}
	servers.change("192.0.2.40", func(s *nftServer) { s.refuses = nil })
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "30080" {
		t.Fatalf("open: %q", got)
	}
	if got := diagnosed(t, f.h.forwardDiagnose, `{"forwardId":%d}`, several); !strings.Contains(got, "仅支持单目标") {
		t.Fatalf("diagnosis: %s", got)
	}
}

func TestNftablesServerShowsWhetherItCanBeManaged(t *testing.T) {
	f, servers, server, _ := nftFleet(t)
	want := func(when string, id int64, status int, reason string) {
		t.Helper()
		node, err := f.r.GetNodeByID(id)
		if err != nil || node.Status != status || !strings.Contains(node.NftError, reason) || (reason == "") != (node.NftError == "") {
			t.Fatalf("%s: status %d, %q, %v", when, node.Status, node.NftError, err)
		}
	}
	want("new", server, 1, "")
	servers.setAway("192.0.2.40", true)
	f.checkNft()
	want("away", server, 0, "connection refused")
	servers.setAway("192.0.2.40", false)
	f.checkNft()
	want("back", server, 1, "")

	servers.setAway("192.0.2.40", true)
	if out := f.call(asAdmin(f.h.nodeUpdate), "%s", nftServerBody(server, "NFT", "192.0.2.40")); out.Code != 0 || !strings.Contains(out.Msg, "已保存") || !strings.Contains(out.Msg, "connection refused") {
		t.Fatalf("saved while away: %+v", out)
	}
	want("saved while away", server, 0, "connection refused")
	servers.at["192.0.2.41"] = &nftServer{away: errors.New("SSH 登录失败")}
	if out := f.call(asAdmin(f.h.nodeCreate), "%s", nftServerBody(0, "wrong", "192.0.2.41")); out.Code != 0 || !strings.Contains(out.Msg, "SSH 登录失败") {
		t.Fatalf("created with a wrong password: %+v", out)
	}
	want("wrong password", f.idByName("node", "wrong"), 0, "SSH 登录失败")

	for name, serve := range map[string]http.HandlerFunc{"test": f.h.nodeNftablesTest, "send again": f.h.nodeNftablesReconcile} {
		servers.setAway("192.0.2.40", true)
		if out := f.call(asAdmin(serve), `{"nodeId":%d}`, server); out.Code == 0 {
			t.Fatalf("%s: works although away", name)
		}
		want(name, server, 0, "connection refused")
		servers.setAway("192.0.2.40", false)
		f.must(name, f.call(asAdmin(serve), `{"nodeId":%d}`, server))
		want(name, server, 1, "")
	}

	// A restored server has no access data.
	if err := f.r.DeleteNodeSSHConfig(server); err != nil {
		t.Fatal(err)
	}
	f.checkNft()
	want("restored", server, 0, "SSH 配置")
}

func TestRuleLeavesItsNftablesServer(t *testing.T) {
	for name, move := range map[string]func(f *fleet, rule, from, to, agent int64){
		"edit": func(f *fleet, rule, from, to, agent int64) {
			f.must("edit", f.call(asAdmin(f.h.forwardUpdate), `{"id":%d,"tunnelId":%d}`, rule, to))
		},
		"batch": func(f *fleet, rule, from, to, agent int64) {
			f.must("batch", f.call(asAdmin(f.h.forwardBatchChangeTunnel), `{"forwardIds":[%d],"targetTunnelId":%d}`, rule, to))
		},
		"tunnel deleted": func(f *fleet, rule, from, to, agent int64) {
			f.must("delete", f.call(asAdmin(f.h.tunnelDeleteWithForwards), `{"id":%d,"action":"replace","targetTunnelId":%d}`, from, to))
		},
		"entry changed": func(f *fleet, rule, from, to, agent int64) {
			f.must("update", f.call(asAdmin(f.h.tunnelUpdate), `{"id":%d,"name":"nft","type":1,"inNodeId":[{"nodeId":%d}]}`, from, agent))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, servers, _, from := nftFleet(t)
			agent := f.server("HK", "192.0.2.30")
			f.connect(agent)
			to := f.portForward("agent", agent)
			f.addRule("other", from, 30079)
			rule := f.addRule("web", from, 30080)
			applied := servers.at["192.0.2.40"].applied
			move(f, rule, from, to, agent)
			if got := servers.open("192.0.2.40"); strings.Contains(got, "30080") {
				t.Errorf("still open on the old server: %q", got)
			}
			if name == "entry changed" && servers.at["192.0.2.40"].applied != applied+1 {
				t.Errorf("the old server was changed %d times", servers.at["192.0.2.40"].applied-applied)
			}
			if got := f.agents[agent].holds(); !strings.Contains(got, fmt.Sprintf("%d_1_0_tcp", rule)) {
				t.Errorf("not on the new server: %q", got)
			}
		})
	}
}

// The old server may be out of reach while a rule moves. It loses the rule when
// it is back.
func TestRuleLeavesItsNftablesServerLater(t *testing.T) {
	f, servers, _, from := nftFleet(t)
	other := f.nftServer(servers, "NFT 2", "192.0.2.41")
	to := f.portForward("nft 2", other)
	rule := f.addRule("web", from, 30080)
	servers.setAway("192.0.2.40", true)
	out := f.must("edit", f.call(asAdmin(f.h.forwardUpdate), `{"id":%d,"tunnelId":%d}`, rule, to))
	if !strings.Contains(fmt.Sprint(out.Data), "connection refused") {
		t.Fatalf("no warning: %+v", out)
	}
	servers.setAway("192.0.2.40", false)
	f.checkNft()
	if a, b := servers.open("192.0.2.40"), servers.open("192.0.2.41"); a != "" || b != "30080" {
		t.Fatalf("open on the old server: %q, on the new one: %q", a, b)
	}
	servers.carry("192.0.2.41", rule, 1000)
	f.checkNft()
	if got := f.downloaded(rule); got != 1000 {
		t.Fatalf("counted on the new server: %d", got)
	}
}

func (f *fleet) downloaded(rule int64) int64 {
	f.t.Helper()
	return mustHandlerCount(f.t, f.h, `SELECT out_flow FROM forward WHERE id = ?`, rule)
}

func TestNftablesTrafficIsCountedInFull(t *testing.T) {
	f, servers, _, tunnel := nftFleet(t)
	rule := f.addRule("web", tunnel, 30080)
	want := func(when string, bytes int64) {
		t.Helper()
		if got := f.downloaded(rule); got != bytes {
			t.Fatalf("%s: %d bytes counted, want %d", when, got, bytes)
		}
	}
	servers.carry("192.0.2.40", rule, 1000)
	f.checkNft()
	want("before the first reading", 1000)

	servers.carry("192.0.2.40", rule, 500)
	f.addRule("more", tunnel, 30081)
	want("just before a change", 1500)
	servers.carry("192.0.2.40", rule, 20)
	f.checkNft()
	f.checkNft()
	want("after a change", 1520)

	// A server that refuses a change keeps its rules and counters.
	for name, set := range map[string]func(s *nftServer, err error){
		"refused": func(s *nftServer, err error) { s.refuses = err },
		"away":    func(s *nftServer, err error) { s.away = err },
	} {
		before := f.downloaded(rule)
		servers.change("192.0.2.40", func(s *nftServer) { set(s, errors.New(name)) })
		if out := f.call(asAdmin(f.h.forwardCreate), `{"name":"no","tunnelId":%d,"inPort":30082,"remoteAddr":"203.0.113.7:80"}`, tunnel); out.Code == 0 {
			t.Fatalf("%s: a rule was created", name)
		}
		if got := diagnosed(t, f.h.forwardDiagnose, `{"forwardId":%d}`, rule); name == "refused" && !strings.Contains(got, `"success":true`) {
			t.Fatalf("the refusal is held against the other rules: %s", got)
		}
		f.checkNft()
		servers.carry("192.0.2.40", rule, 3)
		servers.change("192.0.2.40", func(s *nftServer) { set(s, nil) })
		f.checkNft()
		want(name, before+3)
	}
}

func TestFirstBytesOfARealmRuleAreCounted(t *testing.T) {
	f := newFleet(t)
	server := f.server("HK", "192.0.2.30")
	f.connect(server)
	f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), `{"name":"realm","type":1,"engine":"realm","inNodeId":[{"nodeId":%d}]}`, server))
	counted := func(rule, bytes int64) agentKernelCounter {
		return agentKernelCounter{InboundID: kernel.RealmCounterID(rule), Proto: "tcp", Dir: "out", Bytes: bytes}
	}
	// Counters from before the server belonged to this panel do not count.
	f.h.applyRealmCounters(server, "e1", []agentKernelCounter{counted(1, 900)}, time.Now())
	old, rule := f.addRule("old number", f.idByName("tunnel", "realm"), 30080), f.addRule("new", f.idByName("tunnel", "realm"), 30081)
	f.h.applyRealmCounters(server, "e1", []agentKernelCounter{counted(old, 950), counted(rule, 1000)}, time.Now())
	if a, b := f.downloaded(old), f.downloaded(rule); old != 1 || a != 50 || b != 1000 {
		t.Fatalf("rule %d: %d bytes, the new one: %d", old, a, b)
	}
}

func TestNftablesListenAddress(t *testing.T) {
	f, servers, _, tunnel := nftFleet(t)
	create := `{"name":%q,"tunnelId":%d,"inPort":%d,"remoteAddr":"203.0.113.7:80","inIp":%q}`
	f.must("second address", f.call(asAdmin(f.h.forwardCreate), create, "second address", tunnel, 30080, "192.0.2.99"))
	// The public address of a cloud server is not on the server.
	if out := f.call(asAdmin(f.h.forwardCreate), create, "public", tunnel, 30081, "198.51.100.77"); out.Code == 0 || !strings.Contains(out.Msg, "198.51.100.77") {
		t.Fatalf("created: %+v", out)
	}
	rule := f.addRule("web", tunnel, 30082)
	if out := f.call(asAdmin(f.h.forwardUpdate), `{"id":%d,"tunnelId":%d,"inIp":"198.51.100.77"}`, rule, tunnel); out.Code == 0 {
		t.Fatalf("edited: %+v", out)
	}
	if got := servers.open("192.0.2.40"); got != "192.0.2.99:30080 30082" {
		t.Fatalf("open: %q", got)
	}
	// One from before was open on all addresses and stays so.
	if err := f.r.DB().Model(&model.ForwardPort{}).Where("forward_id = ?", rule).Update("in_ip", "198.51.100.77").Error; err != nil {
		t.Fatal(err)
	}
	servers.restart("192.0.2.40")
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "192.0.2.99:30080 30082" {
		t.Fatalf("open after a restart: %q", got)
	}
}

func TestNftablesServerRefusesProxyProtocol(t *testing.T) {
	f, servers, _, tunnel := nftFleet(t)
	for _, field := range []string{"proxyProtocolSend", "proxyProtocolReceive"} {
		out := f.call(asAdmin(f.h.forwardCreate), `{"name":"pp","tunnelId":%d,"inPort":30080,"remoteAddr":"203.0.113.7:80",%q:2}`, tunnel, field)
		if out.Code == 0 || !strings.Contains(out.Msg, "Proxy Protocol") {
			t.Fatalf("%s: %+v", field, out)
		}
	}
	node := &model.NodeInbound{Name: "n", Port: 443, Listen: "::", AcceptProxyProtocol: 1}
	if _, err := f.h.relayTarget(node, &tunnelRecord{ID: tunnel, Type: 1}); err == nil || !strings.Contains(err.Error(), "PROXY protocol") {
		t.Fatalf("relay line: %v", err)
	}
	// A rule that had it from before goes on, without the header as until now.
	rule := f.addRule("web", tunnel, 30080)
	if err := f.r.DB().Model(&model.Forward{}).Where("id = ?", rule).Update("proxy_protocol_send", 2).Error; err != nil {
		t.Fatal(err)
	}
	servers.restart("192.0.2.40")
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "30080" {
		t.Fatalf("open: %q", got)
	}
}

func TestNftablesServerIsNoExit(t *testing.T) {
	f, _, server, _ := nftFleet(t)
	hk, us := f.server("HK", "192.0.2.30"), f.server("US", "198.51.100.10")
	f.connect(hk)
	f.connect(us)
	for name, nodes := range map[string]string{
		"exit":           fmt.Sprintf(`"type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d}]`, hk, server),
		"hop":            fmt.Sprintf(`"type":2,"inNodeId":[{"nodeId":%d}],"chainNodes":[[{"nodeId":%d}]],"outNodeId":[{"nodeId":%d}]`, hk, server, us),
		"tunnel's entry": fmt.Sprintf(`"type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d}]`, server, us),
		"second entry":   fmt.Sprintf(`"type":1,"inNodeId":[{"nodeId":%d},{"nodeId":%d}]`, hk, server),
	} {
		if out := f.call(asAdmin(f.h.tunnelCreate), `{"name":%q,%s}`, name, nodes); out.Code == 0 || !strings.Contains(out.Msg, "NFT 是 nftables 模式") {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

// diagnosed returns the answer of a diagnosis, all at once or as a stream.
func diagnosed(t *testing.T, serve http.HandlerFunc, format string, id int64) string {
	t.Helper()
	rec := httptest.NewRecorder()
	serve(rec, withClaims(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(format, id))), 1))
	return rec.Body.String()
}

func TestDiagnosisTestsFromTheNftablesServer(t *testing.T) {
	f, servers, _, tunnel := nftFleet(t)
	rule := f.addRule("web", tunnel, 30080)
	for name, serve := range map[string]http.HandlerFunc{"rule": f.h.forwardDiagnose, "rule, stream": f.h.forwardDiagnoseStream, "tunnel": f.h.tunnelDiagnose, "tunnel, stream": f.h.tunnelDiagnoseStream} {
		format, id := `{"forwardId":%d}`, rule
		if strings.HasPrefix(name, "tunnel") {
			format, id = `{"tunnelId":%d}`, tunnel
		}
		if got := diagnosed(t, serve, format, id); !strings.Contains(got, `"averageTime":12`) || !strings.Contains(got, `"success":true`) {
			t.Errorf("%s: %s", name, got)
		}
		servers.change("192.0.2.40", func(s *nftServer) { s.dead["203.0.113.7:80"], s.dead["www.bing.com:443"] = true, true })
		if got := diagnosed(t, serve, format, id); !strings.Contains(got, "Connection refused") || strings.Contains(got, `"success":true`) {
			t.Errorf("%s, closed: %s", name, got)
		}
		servers.change("192.0.2.40", func(s *nftServer) { clear(s.dead) })
	}
	servers.setAway("192.0.2.40", true)
	if got := diagnosed(t, f.h.forwardDiagnose, `{"forwardId":%d}`, rule); !strings.Contains(got, "SSH 连接失败") {
		t.Errorf("away: %s", got)
	}
}

func TestRuleStaysUntilTheNftablesServerHasRemovedIt(t *testing.T) {
	for name, remove := range map[string]func(h *Handler) (http.HandlerFunc, string){
		"one":     func(h *Handler) (http.HandlerFunc, string) { return h.forwardDelete, `{"id":%d}` },
		"several": func(h *Handler) (http.HandlerFunc, string) { return h.forwardBatchDelete, `{"ids":[%d]}` },
	} {
		t.Run(name, func(t *testing.T) {
			f, servers, _, tunnel := nftFleet(t)
			rule := f.addRule("web", tunnel, 30080)
			serve, body := remove(f.h)
			servers.setAway("192.0.2.40", true)
			if out := f.call(asAdmin(serve), body, rule); !strings.Contains(fmt.Sprint(out), "connection refused") {
				t.Fatalf("away: %+v", out)
			}
			if _, err := f.h.getForwardRecord(rule); err != nil {
				t.Fatalf("gone from the panel, the server still has it: %v", err)
			}
			servers.setAway("192.0.2.40", false)
			f.must("delete", f.call(asAdmin(serve), body, rule))
			if _, err := f.h.getForwardRecord(rule); !errors.Is(err, errForwardNotFound) || servers.open("192.0.2.40") != "" {
				t.Fatalf("panel: %v, server: %q", err, servers.open("192.0.2.40"))
			}
		})
	}
}

// What is deleted by force, or with its tunnel, goes when the server is back.
func TestNftablesServerLosesDeletedRulesLater(t *testing.T) {
	for name, remove := range map[string]func(f *fleet, rule, tunnel int64){
		"by force": func(f *fleet, rule, tunnel int64) {
			f.must("delete", f.call(asAdmin(f.h.forwardForceDelete), `{"id":%d}`, rule))
		},
		"with its tunnel": func(f *fleet, rule, tunnel int64) {
			f.must("delete", f.call(asAdmin(f.h.tunnelDelete), `{"id":%d}`, tunnel))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, servers, _, tunnel := nftFleet(t)
			rule := f.addRule("web", tunnel, 30080)
			servers.setAway("192.0.2.40", true)
			remove(f, rule, tunnel)
			if _, err := f.h.getForwardRecord(rule); !errors.Is(err, errForwardNotFound) {
				t.Fatalf("still in the panel: %v", err)
			}
			servers.setAway("192.0.2.40", false)
			f.checkNft()
			if got := servers.open("192.0.2.40"); got != "" {
				t.Fatalf("still open: %q", got)
			}
		})
	}
}

func TestDeletedNftablesServerLosesItsRules(t *testing.T) {
	f, servers, server, tunnel := nftFleet(t)
	f.addRule("web", tunnel, 30080)
	remove := `{"id":%d,"uninstall":true}`
	kept := func(why string) {
		t.Helper()
		out := f.call(asAdmin(f.h.nodeDelete), remove, server)
		if out.Code == 0 || !strings.Contains(out.Msg, why) {
			t.Fatalf("%s: %+v", why, out)
		}
		if _, err := f.r.GetNodeSSHConfig(server); err != nil {
			t.Fatalf("%s: the access data are gone: %v", why, err)
		}
	}
	kept("还在使用这台服务器")
	if got := servers.open("192.0.2.40"); got != "30080" {
		t.Fatalf("open after a deletion that was refused: %q", got)
	}

	// Rules that could not be removed with their tunnel are still there.
	servers.setAway("192.0.2.40", true)
	f.must("tunnel", f.call(asAdmin(f.h.tunnelDelete), `{"id":%d}`, tunnel))
	kept("connection refused")
	servers.setAway("192.0.2.40", false)
	out := f.must("delete", f.call(asAdmin(f.h.nodeDelete), remove, server))
	if got := servers.open("192.0.2.40"); got != "" || strings.Contains(fmt.Sprint(out.Data), "pending") {
		t.Fatalf("open on the deleted server: %q, %+v", got, out)
	}
	assertNodeGone(t, f.r, server)
	if _, err := f.r.GetNodeSSHConfig(server); err == nil {
		t.Fatal("the password of a deleted server is still there")
	}
}

func TestServerThatLeavesNftablesModeLosesItsRules(t *testing.T) {
	f, servers, server, tunnel := nftFleet(t)
	f.addRule("web", tunnel, 30080)
	f.must("rename", f.call(asAdmin(f.h.nodeUpdate), `{"id":%d,"name":"renamed","serverIp":"192.0.2.40","port":"30000-40000"}`, server))
	if nft, err := f.h.nodeUsesNftables(server); !nft || err != nil || servers.open("192.0.2.40") != "30080" {
		t.Fatalf("a new name changed the mode: %v, open %q", err, servers.open("192.0.2.40"))
	}
	f.must("mode", f.call(asAdmin(f.h.nodeUpdate), `{"id":%d,"name":"renamed","serverIp":"192.0.2.40","port":"30000-40000","forwardMode":"agent"}`, server))
	if node, err := f.r.GetNodeByID(server); err != nil || node.Status != 0 || servers.open("192.0.2.40") != "" {
		t.Fatalf("status %d without an agent, %v, open %q", node.Status, err, servers.open("192.0.2.40"))
	}
	f.must("back", f.call(asAdmin(f.h.nodeUpdate), "%s", nftServerBody(server, "renamed", "192.0.2.40")))
	f.checkNft()
	if got := servers.open("192.0.2.40"); got != "30080" {
		t.Fatalf("open after it came back to this mode: %q", got)
	}
}
