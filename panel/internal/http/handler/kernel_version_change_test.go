package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A version that cannot be installed must not stay in the panel: the server
// would try it again before every later change, and get none of them.
func TestFailedVersionChangeIsTakenBack(t *testing.T) {
	c := newCompany(t)
	agent := c.agents[c.us]
	agent.mu.Lock()
	agent.missing = "9.9.9"
	agent.mu.Unlock()
	out := c.call(c.h.kernelInstall, `{"nodeId":%d,"kernelType":"xray","version":"9.9.9"}`, c.us)
	if out.Code == 0 || !strings.Contains(out.Msg, "没有更换版本") || !strings.Contains(out.Msg, "HTTP 404") {
		t.Fatalf("%+v", out)
	}
	k, err := c.r.GetNodeKernel(c.usKernel.ID)
	if err != nil || k.Version != c.usKernel.Version || k.InstalledVersion != agent.version || k.Status != kernelStatusRunning {
		t.Fatalf("%+v %v", k, err)
	}
	if out := c.call(c.h.inboundToggle, `{"id":%d,"enabled":false}`, c.direct.ID); out.Code != 0 || out.Msg != "操作成功" {
		t.Fatalf("%+v", out)
	}
	c.expectFresh("a node switched off afterwards")
}

// For a server that is away nobody can tell whether a version can be installed.
func TestVersionOfAnOfflineServerStays(t *testing.T) {
	c := newCompany(t)
	c.disconnect(c.us)
	if out := c.call(c.h.kernelInstall, `{"nodeId":%d,"kernelType":"xray","version":"9.9.9"}`, c.us); out.Code == 0 || !strings.Contains(out.Msg, "等它重新连上") {
		t.Fatalf("%+v", out)
	}
	if k, err := c.r.GetNodeKernel(c.usKernel.ID); err != nil || k.Version != c.usKernel.Version {
		t.Fatalf("%+v %v", k, err)
	}
}

// Changes that wait behind something the server cannot install are not told to
// anybody by the page: the owner hears of it once.
func TestChangesHeldUpByAnInstallAreReportedOnce(t *testing.T) {
	c := newCompany(t)
	told := c.alerts()
	agent := c.agents[c.us]
	agent.mu.Lock()
	agent.missing = "9.9.9"
	agent.mu.Unlock()
	if err := c.r.UpdateNodeKernelFields(c.usKernel.ID, map[string]interface{}{"version": "9.9.9"}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		_ = c.h.applyKernelWith(c.usKernel.ID, kernelApplyOptions{retryRoute: true})
	}
	if messages := told(); len(messages) != 1 || messages[0].Title != "服务器没有接受配置" || !strings.Contains(messages[0].Message, "HTTP 404") {
		t.Fatalf("%+v", messages)
	}
}

// "latest" is what was the latest at the time, so asking for it again brings
// the version of today, and nothing at all when that is what runs.
func TestLatestVersionUpdatesAnInstalledKernel(t *testing.T) {
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v26.9.30"},{"tag_name":"v27.1.1","prerelease":true},{"tag_name":"v26.12.22"},{"tag_name":"v26.7.28"}]`))
	}))
	defer releases.Close()
	original := releaseAPIBase
	releaseAPIBase = releases.URL
	forget := func() {
		kernelVersionCache.Lock()
		clear(kernelVersionCache.at)
		clear(kernelVersionCache.items)
		kernelVersionCache.Unlock()
	}
	forget()
	defer func() { releaseAPIBase = original; forget() }()

	c := newCompany(t)
	agent := c.agents[c.us]
	version := func() string {
		t.Helper()
		c.must("install", c.call(c.h.kernelInstall, `{"nodeId":%d,"kernelType":"xray","version":"latest"}`, c.us))
		agent.mu.Lock()
		defer agent.mu.Unlock()
		return agent.applied["xray"]["version"].(string)
	}
	if got := version(); got != "26.12.22" {
		t.Fatal(got)
	}
	agent.mu.Lock()
	agent.version = "Xray 26.12.22 (Xray, Penetrates Everything.) 1234567 (go1.27.5 linux/amd64)"
	agent.mu.Unlock()
	c.h.pollNodeKernels(c.us, false)
	if got := version(); got != "26.12.22" {
		t.Fatal(got)
	}
	releases.Close()
	forget()
	if out := c.call(c.h.kernelInstall, `{"nodeId":%d,"kernelType":"xray","version":"latest"}`, c.us); out.Code == 0 || !strings.Contains(out.Msg, "具体的版本号") {
		t.Fatalf("%+v", out)
	}
}

func TestStoppedWhileOffline(t *testing.T) {
	c := newCompany(t)
	c.disconnect(c.us)
	out := c.call(c.h.kernelControl, `{"id":%d,"action":"stop"}`, c.usKernel.ID)
	if out.Code != 0 || !strings.Contains(out.Msg, "已保存") || !strings.Contains(out.Msg, "不在线") {
		t.Fatalf("%+v", out)
	}
	c.connect(c.us)
	c.waitFor("the stop", func() bool {
		a := c.agents[c.us]
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.applied["xray"]["enabled"] == false
	})
}

func TestNodeCreatedSwitchedOff(t *testing.T) {
	c := newCompany(t)
	id := idOf(c.must("create", c.call(c.h.inboundCreate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) {
		m["port"], m["name"], m["enabled"] = 9443, "later", false
		delete(m, "id")
	}))))
	row, err := c.r.GetNodeInbound(id)
	if err != nil || row.Enabled != 0 {
		t.Fatalf("%+v %v", row, err)
	}
	if strings.Contains(c.agents[c.us].config("xray"), "9443") {
		t.Fatal("it is served")
	}
}

// While a kernel does not start, waiting changes are sent every minute and its
// state is read every minute. The owner hears of it once, and again when it
// breaks down another time.
func TestKernelThatDoesNotStartIsReportedOnce(t *testing.T) {
	c := newCompany(t)
	told := c.alerts()
	agent := c.agents[c.us]
	broken := func(reason string) {
		agent.mu.Lock()
		agent.broken = reason
		agent.mu.Unlock()
	}
	minutes := func() {
		t.Helper()
		for range 3 {
			_ = c.h.applyKernelWith(c.usKernel.ID, kernelApplyOptions{retryRoute: true})
			c.h.pollNodeKernels(c.us, false)
			c.settle()
		}
	}
	broken("signal: illegal instruction")
	c.call(c.h.inboundToggle, `{"id":%d,"enabled":false}`, c.direct.ID)
	minutes()
	if messages := told(); len(messages) != 1 || messages[0].Event != notifyEventKernelError || !strings.Contains(messages[0].Message, "illegal instruction") {
		t.Fatalf("%+v", messages)
	}
	broken("")
	minutes()
	broken("once more")
	minutes()
	if messages := told(); len(messages) != 2 || !strings.Contains(messages[1].Message, "once more") {
		t.Fatalf("%+v", messages)
	}
}
