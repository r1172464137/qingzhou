package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

// sharedFleet is a server of one panel that another one uses. set changes the
// share.
func sharedFleet(t *testing.T) (provider, user *fleet, owned, shared int64, set func(values map[string]interface{})) {
	provider, user = newFleet(t), newFleet(t)
	owned = provider.server("owned", "198.51.100.20")
	provider.connect(owned)
	mux := http.NewServeMux()
	provider.h.Register(mux)
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)
	share := model.PeerShare{Name: "share", NodeID: owned, Token: "share-token", PortRangeStart: 20000, PortRangeEnd: 20000, IsActive: 1}
	if err := provider.r.CreatePeerShare(&share); err != nil {
		t.Fatal(err)
	}
	// The panel imports no server from a loopback address.
	if err := user.r.CreateRemoteNode("owned（远程）", "secret", "198.51.100.20", "20000-20000", 0, 1, 0, api.URL, "share-token", "{}"); err != nil {
		t.Fatal(err)
	}
	remotes, err := user.r.ListRemoteNodes()
	if err != nil || len(remotes) != 1 {
		t.Fatal(remotes, err)
	}
	return provider, user, owned, remotes[0].ID, func(values map[string]interface{}) {
		t.Helper()
		if err := provider.r.DB().Model(&model.PeerShare{}).Where("id = ?", share.ID).Updates(values).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// An expired share must stop carrying traffic, and one that may be used again
// must do so without anybody setting up its tunnels by hand.
func TestShareStopsAndComesBack(t *testing.T) {
	provider, user, owned, shared, set := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	user.must("tunnel", user.call(asAdmin(user.h.tunnelCreate), `{"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, local, shared))
	exit := provider.agents[owned]
	if exit.holds() == "" {
		t.Fatal("the exit was not set up")
	}

	set(map[string]interface{}{"expiry_time": time.Now().Add(-time.Minute).UnixMilli()})
	provider.h.stopUnusableShares(time.Now())
	if got := exit.holds(); got != "" {
		t.Fatalf("still forwards after the end: %s", got)
	}
	user.h.followSharedServers()
	if online, _ := user.h.sharedOnline.Load(shared); online == true {
		t.Fatal("the user's panel shows it as usable")
	}

	set(map[string]interface{}{"expiry_time": 0, "port_range_end": 20010})
	user.h.followSharedServers()
	if got := exit.holds(); !strings.Contains(got, "fed_svc") {
		t.Fatalf("not set up again: %q", got)
	}
	node, err := user.r.GetNodeByID(shared)
	if err != nil || node.Port != "20000-20010" {
		t.Fatal(node, err)
	}
	since := exit.mark()
	user.h.followSharedServers()
	if got := exit.told(since); got != "" {
		t.Fatalf("set up again without a reason: %s", got)
	}
}

// The other panel asks every 30 seconds. What was stopped and reset in between
// must come back too, also when somebody has looked at the list of shares.
func TestShareResetBetweenTwoLooksComesBack(t *testing.T) {
	provider, user, owned, shared, set := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	user.must("tunnel", user.call(asAdmin(user.h.tunnelCreate), `{"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, local, shared))
	user.h.followSharedServers()
	exit := provider.agents[owned]
	for range 2 {
		set(map[string]interface{}{"max_bandwidth": 1000, "current_flow": 1000})
		provider.h.enforcePeerShareFlowLimit(1)
		if got := exit.holds(); got != "" {
			t.Fatalf("still forwards with its traffic used up: %s", got)
		}
		set(map[string]interface{}{"current_flow": 0})
		user.must("list", user.call(asAdmin(user.h.federationRemoteUsageList), `{}`))
		user.h.followSharedServers()
		if got := exit.holds(); !strings.Contains(got, "fed_svc") {
			t.Fatalf("not set up again: %q", got)
		}
		since := exit.mark()
		user.h.followSharedServers()
		if got := exit.told(since); got != "" {
			t.Fatalf("set up again without a reason: %s", got)
		}
	}
}

func TestShareFormSaysWhatIsWrong(t *testing.T) {
	f := newFleet(t)
	server := f.server("owned", "198.51.100.20")
	for wrong, want := range map[string]string{
		`"name":""`:               "请填写名称",
		`"nodeId":999`:            "服务器不存在",
		`"maxBandwidth":-1`:       "流量上限不能是负数",
		`"portRangeStart":30000`:  "起始端口不能大于结束端口",
		`"portRangeStart":0`:      "端口要在 1-65535 之间",
		`"allowedIps":"1.2.3.4，"`: "「1.2.3.4，」不是 IP 或网段",
	} {
		out := f.call(asAdmin(f.h.federationShareCreate), `{"name":"share","nodeId":%d,"portRangeStart":20000,"portRangeEnd":20010,%s}`, server, wrong)
		if out.Code == 0 || !strings.Contains(out.Msg, want) {
			t.Errorf("%s: %d %s", wrong, out.Code, out.Msg)
		}
	}
}

// Whoever uses a shared server has to know which of the reasons it is, and what
// to do. The answer itself stays what older panels compare.
func TestUnusableShareSaysWhy(t *testing.T) {
	_, user, _, _, set := sharedFleet(t)
	for _, c := range []struct {
		share map[string]interface{}
		want  string
	}{
		{map[string]interface{}{"expiry_time": time.Now().Add(-time.Minute).UnixMilli()}, "分享已过期"},
		{map[string]interface{}{"expiry_time": 0, "max_bandwidth": 10, "current_flow": 10}, "流量已用完"},
		{map[string]interface{}{"max_bandwidth": 0, "is_active": 0}, "分享已停用，"},
		{map[string]interface{}{"is_active": 1, "allowed_ips": "203.0.113.9"}, "把本面板的公网 IP 加到"},
		{map[string]interface{}{"allowed_ips": "", "allowed_domains": "a.example.com"}, "填写本面板的「面板域名」"},
		{map[string]interface{}{"allowed_domains": "", "token": "another"}, "不认识这个 Token"},
	} {
		set(c.share)
		raw, _ := json.Marshal(user.must("usage", user.call(asAdmin(user.h.federationRemoteUsageList), `{}`)).Data)
		var servers []remoteUsageNodeItem
		if err := json.Unmarshal(raw, &servers); err != nil || len(servers) != 1 {
			t.Fatal(string(raw), err)
		}
		if got := servers[0].SyncError; !strings.Contains(got, c.want) {
			t.Errorf("%v: %q", c.share, got)
		}
	}
}

func TestNoFreePortIsSaid(t *testing.T) {
	f, hk, _, tunnel := tunnelFleet(t)
	if err := f.r.DB().Model(&model.Node{}).Where("id = ?", hk).Update("port", "30080").Error; err != nil {
		t.Fatal(err)
	}
	if out := f.call(asAdmin(f.h.forwardCreate), `{"name":"more","tunnelId":%d,"remoteAddr":"203.0.113.7:81"}`, tunnel); out.Code == 0 || !strings.Contains(out.Msg, "没有空闲端口") {
		t.Fatal(out)
	}
}

// backup takes the servers of a panel through a file, as a person does.
func (f *fleet) backup() string {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.h.backupExport(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"types":["nodes"]}`)))
	return `{"types":["nodes"],` + strings.TrimPrefix(rec.Body.String(), "{")
}

func (f *fleet) restore(file string) {
	f.t.Helper()
	f.must("restore", f.call(f.h.backupImport, "%s", file))
	f.settle()
}

func TestDeletedShareComesBackFromBackup(t *testing.T) {
	provider, user, owned, shared, _ := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	user.must("tunnel", user.call(asAdmin(user.h.tunnelCreate), `{"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, local, shared))
	file, exit := provider.backup(), provider.agents[owned]
	provider.must("delete", provider.call(asAdmin(provider.h.federationShareDelete), `{"id":1}`))
	if got := exit.holds(); got != "" {
		t.Fatalf("still forwards: %s", got)
	}
	provider.restore(file)
	share, err := provider.r.GetPeerShareByToken("share-token")
	if err != nil || share == nil || share.ID != 1 {
		t.Fatal(share, err)
	}
	user.h.followSharedServers()
	if got := exit.holds(); !strings.Contains(got, "fed_svc") {
		t.Fatalf("not set up again: %q", got)
	}
}

// The server still runs its old services when it comes to a new panel. The
// lines have to take over their ports.
func TestRestoredShareTakesOverItsLines(t *testing.T) {
	old, user, owned, shared, _ := sharedFleet(t)
	local := user.server("local", "192.0.2.30")
	user.connect(local)
	tunnel := func() {
		t.Helper()
		user.must("tunnel", user.call(asAdmin(user.h.tunnelCreate), `{"name":"t","type":2,"inNodeId":[{"nodeId":%d}],"outNodeId":[{"nodeId":%d,"protocol":"tls"}]}`, local, shared))
	}
	tunnel() // number 1, not in use any more
	user.must("delete", user.call(asAdmin(user.h.tunnelDelete), `{"id":1}`))
	tunnel()
	file, exit := old.backup(), old.agents[owned]
	old.disconnect(owned)

	next := newFleet(t)
	next.restore(file)
	exit.f, next.agents[owned] = next, exit
	exit.object = func(service map[string]interface{}) string {
		for name, other := range exit.services {
			if name != service["name"] && other["addr"] == service["addr"] {
				return "listen tcp " + service["addr"].(string) + ": bind: address already in use"
			}
		}
		return ""
	}
	next.connect(owned)
	mux := http.NewServeMux()
	next.h.Register(mux)
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)
	if err := user.r.MoveRemoteNode(shared, api.URL); err != nil {
		t.Fatal(err)
	}

	user.h.followSharedServers()
	line, err := next.r.GetPeerShareRuntimeByID(2)
	if err != nil || line == nil || line.Status != 1 || line.Applied != 1 {
		t.Fatalf("%+v %v", line, err)
	}
	if len(exit.services) != 1 || exit.services["fed_svc_2"] == nil {
		t.Fatalf("%v", exit.services)
	}
	bindings, err := user.r.ListActiveBindingsForNode(shared)
	if err != nil || len(bindings) != 1 || bindings[0].RemoteBindingID != line.BindingID {
		t.Fatal(bindings, err)
	}

	since := exit.mark()
	next.restore(file)
	user.h.followSharedServers()
	if got := exit.told(since); got != "" {
		t.Fatalf("restoring once more interrupted the lines: %s", got)
	}
}
