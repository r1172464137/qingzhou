package middleware

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBrokenHandlerIsLogged(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	rec := httptest.NewRecorder()
	Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		var m map[string]int
		m["x"] = 1
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/s/secret-token", nil))
	if !strings.Contains(rec.Body.String(), "面板内部错误") || strings.Contains(rec.Body.String(), "nil map") {
		t.Errorf("answer: %s", rec.Body)
	}
	logged := out.String()
	if !strings.Contains(logged, "nil map") || !strings.Contains(logged, "recover_test.go") || strings.Contains(logged, "secret-token") {
		t.Errorf("log: %s", logged)
	}
}
