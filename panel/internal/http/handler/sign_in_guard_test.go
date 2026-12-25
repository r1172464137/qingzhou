package handler

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGuessingAPasswordIsStoppedAndLogged(t *testing.T) {
	router, _ := setupConfigAccessTestRouter(t)
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	signIn := func(address, name, password string) string {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/login", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":%q}`, name, password)))
		req.RemoteAddr = "127.0.0.1:4000"
		req.Header.Set("X-Forwarded-For", address)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	const stranger, owner = "203.0.113.66", "198.51.100.5"
	for _, name := range []string{"admin_user", "nobody"} {
		for i := range triesPerAccount {
			if out := signIn(stranger, name, "wrong"); !strings.Contains(out, "账号或密码错误") {
				t.Fatalf("%s, try %d: %s", name, i, out)
			}
		}
	}
	// A name that does not exist looks the same.
	for _, name := range []string{"admin_user", "nobody"} {
		if out := signIn(stranger, name, "admin_user"); !strings.Contains(out, "次数过多") {
			t.Errorf("%s is checked on: %s", name, out)
		}
	}
	if out := signIn(owner, "admin_user", "admin_user"); !strings.Contains(out, `"code":0`) {
		t.Errorf("the owner is locked out: %s", out)
	}
	for _, trace := range []string{`"admin_user", address ` + stranger + ": 账号或密码错误", "次数过多"} {
		if !strings.Contains(logs.String(), trace) {
			t.Errorf("not in the log: %s", trace)
		}
	}
}

// Addresses somebody in the office makes up neither give them more tries nor
// lock a colleague out.
func TestMadeUpAddressesDoNotHelp(t *testing.T) {
	const guesser, colleague = "192.168.1.20", "192.168.1.21"
	for name, viaNginx := range map[string]bool{"direct": false, "through nginx": true} {
		t.Run(name, func(t *testing.T) {
			machineWith(t, "192.168.1.10/24")
			router, _ := setupConfigAccessTestRouter(t)
			signIn := func(from, madeUp, password string) string {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/user/login", strings.NewReader(fmt.Sprintf(`{"username":"admin_user","password":%q}`, password)))
				req.RemoteAddr = from + ":4000"
				if viaNginx {
					req.RemoteAddr, madeUp = "127.0.0.1:4000", madeUp+", "+from
				}
				req.Header.Set("X-Forwarded-For", madeUp)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				return rec.Body.String()
			}
			for i := range triesPerAccount {
				madeUp := colleague
				if i%2 == 0 {
					madeUp = fmt.Sprintf("198.51.100.%d", i)
				}
				if out := signIn(guesser, madeUp, "wrong"); !strings.Contains(out, "账号或密码错误") {
					t.Fatalf("try %d: %s", i, out)
				}
			}
			if out := signIn(guesser, "198.51.100.200", "wrong"); !strings.Contains(out, "次数过多") {
				t.Errorf("goes on under another address: %s", out)
			}
			if out := signIn(colleague, "198.51.100.5", "admin_user"); !strings.Contains(out, `"code":0`) {
				t.Errorf("the colleague is locked out: %s", out)
			}
		})
	}
}

func TestPasswordTriesAreCounted(t *testing.T) {
	var tries passwordTries
	for i := range triesPerAddress {
		if tries.start(fmt.Sprint("name", i), "a") > 0 {
			t.Fatalf("try %d refused", i)
		}
	}
	if wait := tries.start("another", "a"); wait <= 0 || wait > passwordTryWindow {
		t.Errorf("one address goes on through the names, wait %v", wait)
	}
	// The right password takes back what was counted before it.
	tries.passed("name0", "a")
	if tries.start("another", "a") > 0 {
		t.Error("refused after the right password")
	}
	tries.since = time.Now().Add(-passwordTryWindow)
	if tries.start("name1", "a") > 0 || len(tries.failed) != 2 {
		t.Errorf("still counting after the time: %v", tries.failed)
	}
}

func TestStrangersPushOutTheirOwnSignIns(t *testing.T) {
	h := &Handler{githubPending: make(map[string]githubState)}
	owner, _ := h.putGithubState(githubState{kind: "login", address: "owner"})
	var last string
	for range maxUnfinishedSignIns {
		last, _ = h.putGithubState(githubState{kind: "login", address: "stranger"})
	}
	if len(h.githubPending) != 1+maxUnfinishedSignInsPerAddress {
		t.Errorf("%d sign-ins are kept", len(h.githubPending))
	}
	for _, id := range []string{owner, last} {
		if _, ok := h.takeGithubState(id, "login", 0); !ok {
			t.Error("a sign-in under way was dropped")
		}
	}
	for i := range maxUnfinishedSignIns + 5 {
		h.putGithubState(githubState{kind: "login", address: fmt.Sprint(i)})
	}
	if len(h.githubPending) != maxUnfinishedSignIns {
		t.Errorf("%d sign-ins from many addresses are kept", len(h.githubPending))
	}
}

// machineWith gives the panel's machine these addresses for a test.
func machineWith(t *testing.T, addresses ...string) {
	t.Helper()
	before := ownAddresses
	t.Cleanup(func() { ownAddresses = before })
	ownAddresses = func() (out []net.Addr, err error) {
		for _, address := range addresses {
			ip, network, err := net.ParseCIDR(address)
			if err != nil {
				return nil, err
			}
			out = append(out, &net.IPNet{IP: ip, Mask: network.Mask})
		}
		return out, nil
	}
}

func TestClientAddressBehindProxies(t *testing.T) {
	forwarded := func(lines ...string) http.Header { return http.Header{"X-Forwarded-For": lines} }
	cloudflare := func(chain, client string) http.Header {
		return http.Header{"X-Forwarded-For": {chain}, "Cf-Connecting-Ip": {client}}
	}
	onHost := []string{"127.0.0.1/8", "192.168.1.10/24", "172.17.0.1/16"}
	inContainer := []string{"127.0.0.1/8", "172.20.0.2/16"}
	for _, tt := range []struct {
		name, peer string
		own        []string
		named      string
		headers    http.Header
		want       string
	}{
		{"direct", "203.0.113.66:4000", onHost, "", cloudflare("198.51.100.5", "198.51.100.5"), "203.0.113.66"},
		{"nginx adds to what the client sent", "127.0.0.1:4000", onHost, "", forwarded("198.51.100.5, 203.0.113.66"), "203.0.113.66"},
		{"in a line of its own", "127.0.0.1:4000", onHost, "", forwarded("198.51.100.5", "203.0.113.66"), "203.0.113.66"},
		{"only X-Real-IP", "127.0.0.1:4000", onHost, "", http.Header{"X-Real-Ip": {"203.0.113.66"}}, "203.0.113.66"},
		{"a tunnel on this machine", "127.0.0.1:4000", onHost, "", forwarded("198.51.100.5, 203.0.113.66, 127.0.0.1"), "203.0.113.66"},
		{"a tunnel that uses the office address", "127.0.0.1:4000", onHost, "", forwarded("203.0.113.66, 192.168.1.10"), "203.0.113.66"},
		{"Cloudflare", "127.0.0.1:4000", onHost, "", cloudflare("198.51.100.5, 203.0.113.66, 162.158.1.1", "203.0.113.66"), "203.0.113.66"},
		{"past Cloudflare", "127.0.0.1:4000", onHost, "", cloudflare("162.158.1.1, 203.0.113.66", "198.51.100.5"), "203.0.113.66"},

		{"a colleague", "192.168.1.20:4000", onHost, "", forwarded("198.51.100.5"), "192.168.1.20"},
		{"a colleague with X-Real-IP", "192.168.1.20:4000", onHost, "", http.Header{"X-Real-Ip": {"198.51.100.5"}}, "192.168.1.20"},
		{"a colleague as Cloudflare", "192.168.1.20:4000", onHost, "", cloudflare("162.158.1.1", "198.51.100.5"), "192.168.1.20"},
		{"a colleague through nginx", "127.0.0.1:4000", onHost, "", forwarded("198.51.100.5, 192.168.1.20"), "192.168.1.20"},
		{"a colleague makes up a private address", "127.0.0.1:4000", onHost, "", forwarded("10.0.0.1, 192.168.1.20"), "192.168.1.20"},

		{"a proxy nobody named", "192.168.1.2:4000", onHost, "", forwarded("203.0.113.66"), "192.168.1.2"},
		{"a proxy with a name", "192.168.1.2:4000", onHost, "192.168.1.2, 172.17.0.0/16", forwarded("203.0.113.66"), "203.0.113.66"},
		{"a proxy in a container", "172.17.0.5:4000", onHost, "192.168.1.2, 172.17.0.0/16", forwarded("203.0.113.66"), "203.0.113.66"},

		{"two proxies", "172.20.0.3:4000", inContainer, "", forwarded("198.51.100.5, 203.0.113.66, 172.20.0.1"), "203.0.113.66"},
		{"office network", "172.20.0.3:4000", inContainer, "", forwarded("198.51.100.5, 192.168.1.20, 172.20.0.1"), "192.168.1.20"},
		{"a colleague calls the container", "192.168.1.20:4000", inContainer, "", forwarded("198.51.100.5"), "192.168.1.20"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			machineWith(t, tt.own...)
			t.Setenv("QINGZHOU_TRUSTED_PROXIES", tt.named)
			t.Setenv("QINGZHOU_CONTAINER", map[bool]string{true: "1"}[&tt.own[0] == &inContainer[0]])
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.RemoteAddr, req.Header = tt.peer, tt.headers
			if got := resolvePeerClientIP(req).String(); got != tt.want {
				t.Errorf("%s, want %s", got, tt.want)
			}
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "[2001:db8:1:2:3:4:5:6]:4000"
	if got := signInAddress(req); got != "2001:db8:1:2::" {
		t.Errorf("one IPv6 client counts as %s", got)
	}
}

func TestCaptchaTokenIsUsedOnce(t *testing.T) {
	h := &Handler{}
	h.markCaptchaToken("solved")
	if !h.consumeCaptchaToken("solved") || h.consumeCaptchaToken("solved") {
		t.Fatal("a captcha is good for one sign-in")
	}
}
