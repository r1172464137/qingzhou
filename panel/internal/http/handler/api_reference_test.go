package handler

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"
)

// People and their AI tools copy the requests of the API reference. The panel
// has to take them, one after the other as they stand there.
func TestAPIReferenceRequestsWork(t *testing.T) {
	step := regexp.MustCompile("(?ms)^#+ POST (\\S+)$|^\\*\\*Request:\\*\\*\n```json\n(.*?)^```$")
	for _, file := range []string{"tunnels.md", "forwards.md"} {
		t.Run(file, func(t *testing.T) {
			text, err := os.ReadFile("../../../../skills/qingzhou-api/references/" + file)
			if err != nil {
				t.Fatal(err)
			}
			f := newFleet(t)
			mux := http.NewServeMux()
			f.h.Register(mux)
			for i := 1; i <= 4; i++ {
				f.connect(f.server(fmt.Sprintf("server-%d", i), fmt.Sprintf("198.51.100.%d", i)))
			}
			for i := 1; i <= 5; i++ {
				f.must("tunnel", f.call(asAdmin(f.h.tunnelCreate), `{"name":"tunnel %d","type":1,"inNodeId":[{"nodeId":%d}]}`, i, i%4+1))
				f.must("rule", f.call(asAdmin(f.h.forwardCreate), `{"name":"rule %d","tunnelId":%d,"inPort":%d,"remoteAddr":"203.0.113.7:80"}`, i, i, 30000+i))
			}
			var path string
			for _, found := range step.FindAllStringSubmatch(string(text), -1) {
				if found[1] != "" {
					path = found[1]
					continue
				}
				out := f.call(func(w http.ResponseWriter, r *http.Request) {
					r.URL.Path = path
					mux.ServeHTTP(w, withClaims(r, 1))
				}, "%s", found[2])
				if result, ok := out.Data.(map[string]interface{}); out.Code != 0 || ok && asInt(result["failCount"], 0) != 0 {
					t.Errorf("%s %s%d %s %v", path, found[2], out.Code, out.Msg, out.Data)
				}
			}
			if path == "" {
				t.Fatal("no requests found")
			}
		})
	}
}
