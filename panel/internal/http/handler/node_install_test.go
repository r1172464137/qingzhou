package handler

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAgentInstallPanelAddress(t *testing.T) {
	h := newOfflineNodeHandler(t)
	var calls atomic.Int32
	fakeGitHub(t, &atomic.Bool{}, &calls)
	for _, addr := range []string{"https://", "https:///path", "ftp://example.com", "wss://[2001:db8::1]:8443"} {
		if err := h.repo.UpsertConfig("ip", addr, 1); err != nil {
			t.Fatal(err)
		}
		rec := postJSONToHandler(t, h.nodeInstall, map[string]int{"id": 1})
		var result struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(addr, "wss:") {
			if result.Code != 0 || !strings.Contains(result.Data, " -a '"+addr+"' ") {
				t.Fatalf("address missing or unquoted: %s", addr)
			}
			continue
		}
		if result.Code == 0 || !strings.Contains(result.Msg, "面板后端地址") || calls.Load() != 0 {
			t.Fatalf("invalid address %q should fail before querying GitHub", addr)
		}
	}
}

// Execute the generated command with an isolated Docker stub: exercise shell
// quoting, named mounts and the order of replacement operations.
func TestDockerInstallCommand(t *testing.T) {
	old := githubRepo
	githubRepo = "r1172464137/qingzhou"
	defer func() { githubRepo = old }()
	for _, tc := range []struct {
		name, existing, mount, pullFailure, wantName, wantMount, wantImage string
		fail                                                               bool
	}{
		{name: "fresh", wantName: "qingzhou-agent", wantMount: "/etc/qingzhou-agent:/etc/qingzhou-agent", wantImage: "qingzhou-agent"},
		{name: "foreign", existing: "other-agent", wantName: "qingzhou-agent", wantMount: "/etc/qingzhou-agent:/etc/qingzhou-agent", wantImage: "qingzhou-agent"},
		{name: "repeat", existing: "qingzhou-agent", mount: "agent-volume", wantName: "qingzhou-agent", wantMount: "agent-volume:/etc/qingzhou-agent", wantImage: "qingzhou-agent"},
		{name: "missing-mount", existing: "qingzhou-agent", fail: true},
		{name: "multiple-mounts", existing: "qingzhou-agent", mount: "one\ntwo", fail: true},
		{name: "pull-failure", existing: "qingzhou-agent", mount: "keep-me", pullFailure: "all", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "calls.jsonl")
			fake := `#!/usr/bin/env python3
import json,os,sys
args=sys.argv[1:]
with open(os.environ["QINGZHOU_TEST_LOG"],"a") as f:f.write(json.dumps(args)+"\n")
existing=set(os.environ["QINGZHOU_TEST_EXISTING"].split(","))
if args[0]=="inspect":
 if args[2]=="{{.Name}}":
  if args[-1] not in existing:sys.exit(1)
  print("/"+args[-1])
 else:print(os.environ["QINGZHOU_TEST_MOUNT"])
elif args[0]=="pull":
 failure=os.environ["QINGZHOU_TEST_PULL_FAILURE"]
 if failure=="all":sys.exit(1)
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("QINGZHOU_TEST_LOG", log)
			t.Setenv("QINGZHOU_TEST_EXISTING", tc.existing)
			t.Setenv("QINGZHOU_TEST_MOUNT", tc.mount)
			t.Setenv("QINGZHOU_TEST_PULL_FAILURE", tc.pullFailure)
			secret := "secret with '$() and spaces"
			out, err := exec.Command("sh", "-c", dockerInstallCommand("3.4.0", "panel.example.com:6365", secret, false)).CombinedOutput()
			if (err != nil) != tc.fail {
				t.Fatalf("error=%v output=%s", err, out)
			}
			raw, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			var run []string
			pulled := false
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				var args []string
				if err := json.Unmarshal([]byte(line), &args); err != nil {
					t.Fatal(err)
				}
				if args[0] == "pull" {
					pulled = true
				}
				if args[0] == "rm" && args[len(args)-1] != "qingzhou-agent" {
					t.Fatalf("removed another panel's container: %v", args)
				}
				if args[0] == "rm" || args[0] == "run" {
					if tc.fail {
						t.Fatalf("mutated Docker after failed preflight: %v", args)
					}
					if !pulled {
						t.Fatal("changed container before pulling the image")
					}
				}
				if args[0] == "run" {
					run = args
				}
			}
			if tc.fail {
				return
			}
			for _, want := range []string{tc.wantName, tc.wantMount, "QINGZHOU_AGENT_SECRET=" + secret, "ghcr.io/r1172464137/" + tc.wantImage + ":3.4.0"} {
				if !slices.Contains(run, want) {
					t.Fatalf("missing argument %q in %q", want, run)
				}
			}
		})
	}
}

func TestDockerInstallCommandPrivileged(t *testing.T) {
	plain := dockerInstallCommand("3.4.0", "panel.example.com:6365", "s3cret", false)
	if strings.Contains(plain, "--privileged") {
		t.Errorf("unexpected --privileged in %s", plain)
	}

	privileged := dockerInstallCommand("3.4.0", "panel.example.com:6365", "s3cret", true)
	want := strings.Replace(plain, "--cap-add NET_ADMIN", "--cap-add NET_ADMIN --privileged", 1)
	if privileged != want {
		t.Fatalf("privileged command changed unexpected arguments:\n got: %s\nwant: %s", privileged, want)
	}
}

func TestDockerComposeInstallCommand(t *testing.T) {
	old := githubRepo
	githubRepo = "r1172464137/qingzhou"
	defer func() { githubRepo = old }()

	cmd := dockerComposeInstallCommand("3.4.0", "panel.example.com:6365", "s3cret", false)
	for _, want := range []string{
		"mkdir -p /opt/docker/qingzhou-agent",
		"(umask 077 && cat > /opt/docker/qingzhou-agent/docker-compose.yaml) <<'EOF'",
		"/opt/docker/qingzhou-agent/docker-compose.yaml",
		"image: ghcr.io/r1172464137/qingzhou-agent:3.4.0",
		"container_name: qingzhou-agent",
		"restart: unless-stopped",
		"network_mode: host",
		"      - NET_ADMIN",
		"      - /etc/qingzhou-agent:/etc/qingzhou-agent",
		`QINGZHOU_AGENT_DATA_DIR: "/etc/qingzhou-agent"`,
		`QINGZHOU_AGENT_ADDR: "panel.example.com:6365"`,
		`QINGZHOU_AGENT_SECRET: "s3cret"`,
		"chmod 600 /opt/docker/qingzhou-agent/docker-compose.yaml",
		"if docker container inspect qingzhou-agent >/dev/null 2>&1; then",
		"docker rm -f qingzhou-agent >/dev/null",
		"docker compose -f /opt/docker/qingzhou-agent/docker-compose.yaml up -d",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("missing %q in %s", want, cmd)
		}
	}
	if strings.Contains(cmd, "privileged: true") {
		t.Errorf("unexpected privileged mode in %s", cmd)
	}
	for _, unwanted := range []string{
		"/opt/docker/docker-compose.yaml",
	} {
		if strings.Contains(cmd, unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, cmd)
		}
	}

	privileged := dockerComposeInstallCommand("3.4.0", "panel.example.com:6365", "s3cret", true)
	if !strings.Contains(privileged, "    privileged: true") {
		t.Errorf("missing privileged mode in %s", privileged)
	}
}

// The heredoc must be a Compose file that delivers the panel address and
// secret unchanged, even with characters Compose or YAML treat specially.
func TestDockerComposeInstallFileParses(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("docker compose is not installed")
	}
	const secret = `a$b${HOME}"c'\\d`
	const addr = "panel.example.com:6365"
	cmd := dockerComposeInstallCommand("3.4.0", addr, secret, true)
	start := strings.Index(cmd, "<<'EOF'\n")
	end := strings.Index(cmd, "\nEOF\n")
	if start < 0 || end < start {
		t.Fatalf("no compose heredoc in %s", cmd)
	}
	path := filepath.Join(t.TempDir(), "docker-compose.yaml")
	if err := os.WriteFile(path, []byte(cmd[start+len("<<'EOF'\n"):end+1]), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("docker", "compose", "-f", path, "config", "--format", "json").CombinedOutput()
	if err != nil {
		t.Fatalf("docker compose config: %v\n%s", err, out)
	}
	var cfg struct {
		Services map[string]struct {
			Privileged  bool              `json:"privileged"`
			Environment map[string]string `json:"environment"`
		} `json:"services"`
	}
	if err := json.Unmarshal(out, &cfg); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	svc := cfg.Services["qingzhou-agent"]
	if !svc.Privileged {
		t.Error("privileged switch lost")
	}
	for key, want := range map[string]string{
		"QINGZHOU_AGENT_SECRET": secret,
		"QINGZHOU_AGENT_ADDR":   addr,
	} {
		// `config` escapes "$" again so its output reads back the same; an
		// unescaped "$" would have been interpolated away instead.
		if got := strings.ReplaceAll(svc.Environment[key], "$$", "$"); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}
