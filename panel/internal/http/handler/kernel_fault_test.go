package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

func TestFaultyNode(t *testing.T) {
	rows := []model.NodeInbound{
		{ID: 5, Port: 443, Enabled: 1}, {ID: 6, Port: 8443, Enabled: 1}, {ID: 7, Port: 9443, Enabled: 1}, {ID: 8, Port: 1080},
	}
	for complaint, want := range map[string]int64{
		"端口 9443（TCP）已被这台服务器上的其他程序占用":                                                                                                                        7,
		"节点「a」的端口 443 已被这台服务器上的其他程序占用":                                                                                                                       5,
		"Failed to start: app/proxyman/inbound: failed to listen TCP on 443 > listen tcp [::]:443: bind: address already in use\n[青舟] 进程退出: exit status 255": 5,
		"start inbound/vless[in-5]: listen tcp 25.25.99.99:8443: bind: cannot assign requested address":                                                      6,
		"listen tcp 0.0.0.0:443: bind: address already in use\nlisten udp 0.0.0.0:9443: bind: address already in use":                                        7,
		"start inbound/trojan[in-6]: open /etc/cert.pem: no such file or directory":                                                                          6,
		"[snell-7] 进程退出: exit status 1":                                                                                                                      7,
		"code not found in geosite.dat: NOWHERE":                                                                                                             0,
		"outbound via-1-t6-u2: unknown method":                                                                                                               0,
		"listen tcp 0.0.0.0:1080: bind: address already in use":                                                                                              0, // switched off
		"no node has the port: listen tcp 0.0.0.0:22: address in use":                                                                                        0,
	} {
		var got int64
		if row := faultyNode(complaint, rows); row != nil {
			got = row.ID
		}
		if got != want {
			t.Errorf("%s: node %d, want %d", complaint, got, want)
		}
	}
}

// states lists how each node of the company stands in the panel.
func (c *company) states() map[string]string {
	c.t.Helper()
	var list []struct {
		Name, KernelStatus, KernelProblem string
		ExitProblems                      []exitProblem
	}
	c.data(c.h.inboundList, &list)
	var board struct {
		Inbounds []struct{ Name, KernelStatus string }
	}
	c.data(c.h.dashboard, &board)
	out := map[string]string{}
	for _, n := range list {
		out[n.Name] = n.KernelStatus + " " + n.KernelProblem
		for _, p := range n.ExitProblems {
			out[n.Name] += "; exit " + p.Name + p.Reason
		}
	}
	for _, n := range board.Inbounds {
		if !strings.HasPrefix(out[n.Name], n.KernelStatus+" ") {
			c.t.Errorf("the dashboard shows %s as %s, the list as %s", n.Name, n.KernelStatus, out[n.Name])
		}
	}
	return out
}

func (a *fleetAgent) fails(refuse, broken string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refuse, a.broken = refuse, broken
}

// A change made while the server was away cannot be taken back when the server
// refuses it. Only the node to blame is marked: the others go on.
func TestOneNodeDoesNotMarkTheOthers(t *testing.T) {
	const reason = "节点「direct」的端口 9443（TCP）已被这台服务器上的其他程序占用"
	for name, answer := range map[string]string{
		"found out beforehand":     "新配置无法使用，仍在运行原来的配置: ",
		"found out by a new start": "新配置无法启动，已恢复上一次的配置: ",
	} {
		t.Run(name, func(t *testing.T) {
			c := newCompany(t)
			told := c.alerts()
			c.disconnect(c.us)
			c.must("port", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["port"] = 9443 })))
			c.agents[c.us].fails(answer+"端口 9443（TCP）已被这台服务器上的其他程序占用", "")
			c.connect(c.us)
			c.settle()
			for range 2 {
				c.h.pollNodeKernels(c.us, false)
				c.settle()
			}
			if got := c.states(); got["direct"] != "failed "+reason || got["via SG"] != "running "+reason {
				t.Errorf("%+v", got)
			}
			k, err := c.r.GetNodeKernel(c.usKernel.ID)
			if err != nil || k.LastError != answer+reason {
				t.Errorf("%+v %v", k, err)
			}
			if messages := told(); len(messages) != 1 || !strings.Contains(messages[0].Message, reason) {
				t.Errorf("%+v", messages)
			}

			// What works is checked further, the other one has its own mark.
			dialled, _ := siteBehindNodes(t, 0)
			results, err := c.h.probeInboundReach(context.Background(), []int64{c.direct.ID, c.viaSG.ID})
			if err != nil || !results[c.direct.ID].Skipped || results[c.viaSG.ID].Skipped || dialled.Load() != 1 {
				t.Errorf("%+v %v, dialled %d", results, err, dialled.Load())
			}

			c.agents[c.us].fails("", "")
			c.must("another port", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) { m["port"] = 9444 })))
			if got := c.states(); got["direct"] != "running " || got["via SG"] != "running " {
				t.Errorf("%+v", got)
			}
		})
	}
}

// The exit of others is only out of order if it is the one to blame.
func TestRefusedServerKeepsItsExits(t *testing.T) {
	c := newCompany(t)
	other := seedChainInbound(t, c.r, c.sgKernel, "other", realityEntry, 0)
	for port, want := range map[int]string{other.Port: "running ", c.exit.Port: "running ; exit exit没有启动"} {
		if err := c.r.UpdateNodeKernelFields(c.sgKernel.ID, map[string]interface{}{
			"status": kernelStatusPending, "last_error": fmt.Sprintf("新配置无法使用，仍在运行原来的配置: 端口 %d（TCP）已被这台服务器上的其他程序占用", port),
		}); err != nil {
			t.Fatal(err)
		}
		if got := c.states()["via SG"]; got != want {
			t.Errorf("port %d is taken: %q", port, got)
		}
	}
}

// Without an older configuration to go back to, one node stops all of a
// kernel, except for Snell, which has a process for each.
func TestKernelDownNamesTheNode(t *testing.T) {
	c := newCompany(t)
	c.agents[c.us].fails("", "Failed to start: listen tcp 0.0.0.0:443: bind: address already in use\n[青舟] 进程退出: exit status 255")
	const reason = "节点「direct」的端口 443 已被这台服务器上的其他程序占用"
	out := c.call(c.h.inboundToggle, `{"id":%d,"enabled":false}`, c.viaSG.ID)
	if !strings.Contains(out.Msg, reason) {
		t.Errorf("%+v", out)
	}
	c.must("on", c.call(c.h.inboundToggle, `{"id":%d,"enabled":true}`, c.viaSG.ID))
	for _, when := range []string{"applied", "asked"} {
		if got := c.states(); got["direct"] != "failed "+reason || got["via SG"] != "error "+reason {
			t.Errorf("%s: %+v", when, got)
		}
		c.h.pollNodeKernels(c.us, false)
		c.settle()
	}

	nodes := map[int64]*model.Node{1: {ID: 1, Status: 1}}
	kernels := []model.NodeKernel{{ID: 1, NodeID: 1, KernelType: kernel.TypeSnell, Status: kernelStatusError, LastError: "[snell-7] 进程退出: exit status 1"}}
	rows := []model.NodeInbound{{ID: 7, KernelID: 1, Enabled: 1}, {ID: 8, KernelID: 1, Enabled: 1}}
	if got := nodeStates(kernels, rows, nodes); got[7].status != kernelStatusFailed || got[8] != (nodeState{status: kernelStatusRunning}) {
		t.Errorf("%+v", got)
	}
	nodes[1].Status = 0
	if got := nodeStates(kernels, rows, nodes); got[7] != got[8] || got[7] != (nodeState{status: kernelStatusOffline}) {
		t.Errorf("server away: %+v", got)
	}
}

// data reads what a page gets.
func (f *fleet) data(serve http.HandlerFunc, out interface{}) {
	f.t.Helper()
	raw, _ := json.Marshal(f.must("read", f.call(serve, `{}`)).Data)
	if err := json.Unmarshal(raw, out); err != nil {
		f.t.Fatal(err)
	}
}
