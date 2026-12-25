package handler

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"go-backend/internal/kernel"
)

// siteBehindNodes answers whoever dials a node from the panel the way a
// Reality node does: with the public site behind it. A version of 0 stands for
// a site that the server does not reach. It counts the connections, and the
// ones on which the panel said something.
func siteBehindNodes(t *testing.T, version uint16) (dialled, spoken *atomic.Int32) {
	t.Helper()
	cert, key, err := kernel.SelfSignedCert("another.example")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	old, oldRetry := reachDial, siteRetry
	t.Cleanup(func() { reachDial, siteRetry = old, oldRetry })
	siteRetry = 0
	dialled, spoken = &atomic.Int32{}, &atomic.Int32{}
	reachDial = func(context.Context, string) (net.Conn, error) {
		dialled.Add(1)
		panel, node := net.Pipe()
		go func() {
			defer node.Close()
			first := make([]byte, 1)
			if _, err := io.ReadFull(node, first); err != nil {
				return
			}
			spoken.Add(1)
			if version == 0 {
				return
			}
			site := tls.Server(&replayed{node, first}, &tls.Config{Certificates: []tls.Certificate{pair}, MaxVersion: version})
			_, _ = io.Copy(io.Discard, site)
		}()
		return panel, nil
	}
	return dialled, spoken
}

// replayed gives back what was read from a connection already.
type replayed struct {
	net.Conn
	first []byte
}

func (r *replayed) Read(b []byte) (int, error) {
	if len(r.first) > 0 {
		n := copy(b, r.first)
		r.first = r.first[n:]
		return n, nil
	}
	return r.Conn.Read(b)
}

// A Reality node with a wrong site listens like any other, but nobody gets in.
// Whoever saves it is told, and the list shows it.
func TestUnusableRealitySiteIsReported(t *testing.T) {
	c := newCompany(t)
	told := c.alerts()
	pings := stubLatencyPing(t, func(int64, string) (map[string]interface{}, error) {
		return map[string]interface{}{"success": true}, nil
	})
	save := func(name string, change func(m map[string]interface{})) string {
		t.Helper()
		return c.must(name, c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) {
			m["security"] = map[string]interface{}{"type": "reality", "sni": "www.example.com"}
			if change != nil {
				change(m)
			}
		}))).Msg
	}
	probed := func() string {
		p, _ := c.h.reachProbes.get(c.direct.ID)
		return fmt.Sprint(p.OK, p.Skipped, " ", p.Error)
	}

	if msg := save("a good site", nil); strings.Contains(msg, "伪装网站") || probed() != "true false " {
		t.Fatalf("%s, %s", msg, probed())
	}
	const warning = "已保存，但伪装网站 www.example.com 打不开或不支持 TLS 1.3，"
	for name, version := range map[string]uint16{"no TLS 1.3": tls.VersionTLS12, "no such site": 0} {
		siteBehindNodes(t, version)
		if msg := save(name, nil); !strings.HasPrefix(msg, warning) || probed() != "false false 伪装网站不可用" {
			t.Errorf("%s: %s, %s", name, msg, probed())
		}
	}
	if msg := save("another target", func(m map[string]interface{}) {
		m["security"].(map[string]interface{})["realityDest"] = "127.0.0.1:8443"
	}); !strings.Contains(msg, "www.example.com（目标地址 127.0.0.1:8443）") {
		t.Error(msg)
	}
	if len(*pings) != 0 {
		t.Errorf("the server was asked: %v", *pings)
	}

	// It is an outage like any other for whoever is not looking.
	for range notifyInboundDownStreak {
		if _, err := c.h.probeInboundReach(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}
	siteBehindNodes(t, tls.VersionTLS13)
	if _, err := c.h.probeInboundReach(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range told() {
		if strings.Contains(m.Message, "节点：direct") {
			got = append(got, m.Title+" "+fmt.Sprint(strings.Contains(m.Message, siteUnusable)))
		}
	}
	if fmt.Sprint(got) != "[节点连不上 true 节点已恢复 false]" {
		t.Error(got)
	}

	_, spoken := siteBehindNodes(t, 0)
	c.must("no Reality", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, func(m map[string]interface{}) {
		m["security"] = map[string]interface{}{"type": "none"}
	})))
	if probed() != "true false " || spoken.Load() != 0 || len(*pings) != 0 {
		t.Errorf("%s, spoken %d, pings %v", probed(), spoken.Load(), *pings)
	}
}

// Where the panel gets no way through the node, the server tries whether the
// site is there. Only a clear no counts.
func TestServerLooksForTheRealitySite(t *testing.T) {
	c := newCompany(t)
	var answer map[string]interface{}
	var failure error
	pings := stubLatencyPing(t, func(int64, string) (map[string]interface{}, error) { return answer, failure })
	save := func(change func(m map[string]interface{})) bool {
		t.Helper()
		*pings = nil
		return strings.Contains(c.must("save", c.call(c.h.inboundUpdate, "%s", c.nodeBody(c.direct, change))).Msg, "伪装网站")
	}
	set := func(key string) func(m map[string]interface{}) {
		return func(m map[string]interface{}) { m[key] = true }
	}
	for name, change := range map[string]func(m map[string]interface{}){
		"only relays get in":   set("relayWhitelist"),
		"needs a PROXY header": set("acceptProxyProtocol"),
		"the same, by hand": func(m map[string]interface{}) {
			m["extra"] = `{"streamSettings":{"sockopt":{"acceptProxyProtocol":true}}}`
		},
		"port not open to all": func(m map[string]interface{}) { reachDial = refuseDial },
		"listens to itself":    func(m map[string]interface{}) { m["listen"] = "127.0.0.1" },
	} {
		t.Run(name, func(t *testing.T) {
			_, spoken := siteBehindNodes(t, 0)
			for _, try := range []struct {
				answer map[string]interface{}
				err    error
				warns  bool
			}{
				{map[string]interface{}{"success": false}, nil, true},
				{map[string]interface{}{"success": true}, nil, false},
				{nil, errors.New("未知命令类型"), false},
			} {
				answer, failure = try.answer, try.err
				if warned := save(func(m map[string]interface{}) {
					m["relayWhitelist"], m["acceptProxyProtocol"], m["listen"], m["extra"] = false, false, "0.0.0.0", ""
					change(m)
				}); warned != try.warns || fmt.Sprint(*pings) != "["+kernel.DefaultRealitySNI+"]" {
					t.Errorf("%+v: warned %v, asked for %v", try, warned, *pings)
				}
			}
			if spoken.Load() != 0 {
				t.Error("the panel said something to the node")
			}
		})
	}

	dialled, _ := siteBehindNodes(t, 0)
	c.disconnect(c.us)
	if save(nil) || dialled.Load() != 0 || len(*pings) != 0 {
		t.Errorf("server away: dialled %d, pings %v", dialled.Load(), *pings)
	}
}

func refuseDial(context.Context, string) (net.Conn, error) { return nil, errors.New("refused") }
