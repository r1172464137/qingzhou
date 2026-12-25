package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Whatever is at the address of another panel, a person reads what it answers:
// in Chinese, with what to do, and never a whole page.
func TestRefusalsAreReadable(t *testing.T) {
	refused := `{"code":403,"msg":"Share is inactive, expired, or over quota"`
	for _, c := range []struct {
		status       int
		answer, want string
	}{
		{200, `{"code":401,"msg":"Invalid token"}`, "不认识这个 Token"},
		{200, `{"code":-1,"msg":"Invalid method"}`, "会跳转到别处"},
		{200, refused + `}`, "已停用、已过期或流量已用完"},
		{200, refused + `,"data":{"reason":"Share expired"}}`, "分享已过期，请"},
		{200, `{"code":403,"msg":"port 30000 out of allowed range 20000-20010"}`, "端口 30000 不在分享允许的范围 20000-20010 内"},
		{200, `{"code":-1,"msg":"服务器不在线"}`, "对方面板返回：服务器不在线"},
		{200, "<!doctype html><title>shop</title>", "没有青舟面板"},
		{404, "<html>not found</html>", "没有青舟面板"},
		{403, "<html>blocked</html>", "防火墙"},
		{502, "<html>bad gateway</html>", "HTTP 502"},
	} {
		if got := connect(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.answer))
		})); !strings.Contains(got, c.want) || strings.Contains(got, "<") {
			t.Errorf("%d %s: %q", c.status, c.answer, got)
		}
	}
	if got := connect(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(time.Second) })); !strings.Contains(got, "超时") {
		t.Errorf("no answer in time: %q", got)
	}
	if got := connect(t, nil); !strings.Contains(got, "拒绝连接") {
		t.Errorf("nothing there: %q", got)
	}
}

func connect(t *testing.T, answer http.Handler) string {
	t.Helper()
	server := httptest.NewServer(answer)
	if answer == nil {
		server.Close()
	} else {
		defer server.Close()
	}
	_, err := NewFederationClientWithTimeout(500*time.Millisecond).Connect(server.URL, "token", "")
	if err == nil {
		t.Fatal("accepted")
	}
	return err.Error()
}
