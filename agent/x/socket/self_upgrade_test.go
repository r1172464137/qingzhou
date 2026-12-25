package socket

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFetchUpgrade(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as program")
	}
	const current, next, newer = "#!/bin/sh\necho agent 1\n", "#!/bin/sh\necho agent 2\n", "#!/bin/sh\necho agent 3\n"
	files := map[string]string{"/next": next, "/newer": newer, "/page": "<html>Not Found</html>", "/broken": "#!/bin/sh\nexit 3\n", "/empty": "", "/wrong.sha256": strings.Repeat("ab", 32) + "  agent\n"}
	sum := sha256.Sum256([]byte(next))
	files["/next.sha256"] = hex.EncodeToString(sum[:]) + "  agent\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/busy.sha256" {
			w.WriteHeader(http.StatusBadGateway)
		} else if body, ok := files[r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
		} else {
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(path, []byte(current), 0o755); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		raw, _ := os.ReadFile(name)
		return string(raw)
	}
	fetch := func(file, checksum string) string {
		if checksum != "" {
			checksum = srv.URL + checksum
		}
		if err := fetchUpgrade(srv.URL+file, checksum, path, func(string, int, string) {}); err != nil {
			return err.Error()
		}
		return ""
	}

	for _, c := range [][3]string{
		{"/page", "", "不能在这台服务器上运行"}, {"/broken", "/page.sha256", "不能在这台服务器上运行"}, {"/missing", "", "404"},
		{"/empty", "", "为空"}, {"/next", "/wrong.sha256", "校验失败"}, {"/next", "/busy.sha256", "无法取得校验值"},
	} {
		if got := fetch(c[0], c[1]); !strings.Contains(got, c[2]) {
			t.Errorf("%s %s: %q", c[0], c[1], got)
		}
		if read(path) != current || read(path+".new") != "" || read(path+".old") != "" {
			t.Fatalf("%s left something behind", c[0])
		}
	}

	if got := fetch("/next", "/next.sha256"); got != "" || read(path+".new") != next || read(path+".old") != current {
		t.Fatal(got)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	// The same version once more must not cost the way back.
	if got := fetch("/next", "/next.sha256"); !strings.Contains(got, "已经是这个版本") || read(path+".old") != current || read(path+".new") != "" {
		t.Fatal(got)
	}
	if got := fetch("/newer", "/none.sha256"); got != "" || read(path+".old") != next {
		t.Fatal(got)
	}
}

// The script runs beside the agent, so nobody is left to repair what it does.
func TestUpgradeGoesBackWhenTheNewVersionDies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs a shell script")
	}
	for name, c := range map[string]struct{ next, want string }{
		"it stays up":     {"good 2", "good 2"},
		"it dies":         {"bad", "good 1"},
		"it is not there": {"", "good 1"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(file, body string) {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			// A service that runs as long as its program is a good one.
			write("systemctl", `#!/bin/sh
case $1 in
start) echo on > "$DIR/state";;
stop) echo off > "$DIR/state";;
status) grep -q on "$DIR/state" && grep -q good "$DIR/agent";;
esac
`)
			write("sleep", "#!/bin/sh\n")
			write("agent", "good 1")
			write("agent.old", "good 1")
			if c.next != "" {
				write("agent.new", c.next)
			}
			cmd := exec.Command("sh", "-c", buildAgentRestartScript(filepath.Join(dir, "agent.new"), filepath.Join(dir, "agent")))
			cmd.Env = append(os.Environ(), "DIR="+dir, "PATH="+dir+":"+os.Getenv("PATH"))
			out, _ := cmd.CombinedOutput()
			program, _ := os.ReadFile(filepath.Join(dir, "agent"))
			state, _ := os.ReadFile(filepath.Join(dir, "state"))
			if string(program) != c.want || string(state) != "on\n" {
				t.Fatalf("%s, %s%s", program, state, out)
			}
		})
	}
}
