package nftables

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fakeCommands puts scripts in front of the programs of the same name.
func fakeCommands(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir
}

func TestBuildApplyCommandStopsAfterValidationFailure(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	applyMarker := filepath.Join(dir, "applied")
	nftPath := filepath.Join(dir, "nft")
	fake := `#!/bin/sh
echo "$*" >> "` + logPath + `"
if [ "$1" = "list" ]; then
  exit 0
fi
if [ "$1" = "-c" ]; then
  exit 1
fi
touch "` + applyMarker + `"
`
	if err := os.WriteFile(nftPath, []byte(fake), 0o755); err != nil {
		t.Fatalf("write fake nft: %v", err)
	}

	command := buildApplyCommand(nftPath, "table inet qingzhou { }")
	result := exec.Command("sh", "-c", command)
	if err := result.Run(); err == nil {
		t.Fatal("expected validation failure")
	}
	if _, err := os.Stat(applyMarker); !os.IsNotExist(err) {
		t.Fatalf("apply ran after validation failure, stat err=%v", err)
	}
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read fake nft calls: %v", err)
	}
	if strings.Count(string(calls), "-f ") != 1 {
		t.Fatalf("expected validation only, got calls:\n%s", calls)
	}
}

func TestBuildCapabilityCheckCommandValidatesRenderedRulesWithoutApplying(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	nftPath := filepath.Join(dir, "nft")
	fake := `#!/bin/sh
echo "$*" >> "` + logPath + `"
if [ "$1" = "--version" ] || [ "$1" = "-c" ]; then
  exit 0
fi
exit 1
`
	if err := os.WriteFile(nftPath, []byte(fake), 0o755); err != nil {
		t.Fatalf("write fake nft: %v", err)
	}

	command := buildCapabilityCheckCommand(nftPath, "qingzhou_capability_test")
	result := exec.Command("sh", "-c", command)
	if output, err := result.CombinedOutput(); err != nil {
		t.Fatalf("capability command failed: %v: %s", err, output)
	}
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read fake nft calls: %v", err)
	}
	if strings.Count(string(calls), "-c -f ") != 1 || strings.Contains(string(calls), "\n-f ") {
		t.Fatalf("expected one check-only invocation, got calls:\n%s", calls)
	}
	if !strings.Contains(command, "table inet qingzhou_capability_test") || !strings.Contains(command, "meta l4proto tcp ct original proto-dst") {
		t.Fatalf("capability check does not contain representative rendered rules:\n%s", command)
	}
}

func TestBuildApplyCommandUsesAtomicReplacementBatch(t *testing.T) {
	dir := t.TempDir()
	batchPath := filepath.Join(dir, "batch.nft")
	nftPath := filepath.Join(dir, "nft")
	fake := `#!/bin/sh
if [ "$1" = "list" ]; then
  exit 0
fi
if [ "$1" = "-f" ]; then
  cp "$2" "` + batchPath + `"
fi
exit 0
`
	if err := os.WriteFile(nftPath, []byte(fake), 0o755); err != nil {
		t.Fatalf("write fake nft: %v", err)
	}

	script := "table inet qingzhou {\n  chain forward { }\n}"
	result := exec.Command("sh", "-c", buildApplyCommand(nftPath, script))
	if output, err := result.CombinedOutput(); err != nil {
		t.Fatalf("apply command failed: %v: %s", err, output)
	}
	batch, err := os.ReadFile(batchPath)
	if err != nil {
		t.Fatalf("read applied batch: %v", err)
	}
	want := "delete table inet qingzhou\n" + script + "\n"
	if string(batch) != want {
		t.Fatalf("atomic batch = %q, want %q", batch, want)
	}
}

// The batch changes the set of blocked ports, which a restart has removed.
func TestBuildApplyCommandCreatesTheTableOfBlockedPorts(t *testing.T) {
	dir := fakeCommands(t, map[string]string{"nft": `case "$1 $2" in "list table") exit 1;; "-f -") cat > "$OUT/quota";; -f*) cat "$OUT/quota" "$2" > "$OUT/batch";; esac`})
	t.Setenv("OUT", dir)
	if out, err := exec.Command("sh", "-c", buildApplyCommand("nft", "rules")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if applied, err := os.ReadFile(filepath.Join(dir, "batch")); err != nil || string(applied) != quotaTable+"\nrules\n" {
		t.Fatalf("%v: %s", err, applied)
	}
}

// Clearing removes both tables, and only those of this panel.
func TestClearCommandLeavesNothing(t *testing.T) {
	for name, tc := range map[string]struct{ nft, want string }{
		"with rules":      {nft: `[ "$1" != delete ] || echo "$*"`, want: "delete table inet qingzhou\ndelete table inet qingzhou_quota\n"},
		"after a restart": {nft: `[ "$1 $2" != "list table" ] || exit 1; [ "$1" != delete ] || echo "$*"`},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCommands(t, map[string]string{"nft": tc.nft})
			if out, err := exec.Command("sh", "-c", buildClearCommand("nft")).Output(); err != nil || string(out) != tc.want {
				t.Fatalf("%q, %v", out, err)
			}
		})
	}
	fakeCommands(t, map[string]string{"nft": `[ "$1" != delete ] || { echo busy >&2; exit 1; }`})
	if err := exec.Command("sh", "-c", buildClearCommand("nft")).Run(); err == nil {
		t.Fatal("a failure was not noticed")
	}
}

// After a restart there is no table: that is not an error, unlike a server
// where nft cannot be used.
func TestListCommandTellsAMissingTableFromAnError(t *testing.T) {
	for name, tc := range map[string]struct {
		nft, want string
		fails     bool
	}{
		"there":       {nft: `if [ "$2" = table ]; then echo "table inet qingzhou {}"; fi`, want: "table inet qingzhou {}\n"},
		"missing":     {nft: `if [ "$2" = table ]; then echo "Error: No such file or directory" >&2; exit 1; fi`},
		"not allowed": {nft: `echo "Operation not permitted (you must be root)" >&2; exit 1`, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCommands(t, map[string]string{"nft": tc.nft})
			out, err := exec.Command("sh", "-c", buildListCommand("nft")).Output()
			if (err != nil) != tc.fails || string(out) != tc.want {
				t.Fatalf("%q, %v", out, err)
			}
		})
	}
}

func TestCapabilityCheckSaysThatNftCannotBeUsed(t *testing.T) {
	fakeCommands(t, map[string]string{"sudo": `echo "sudo: a password is required" >&2; exit 1`})
	out, err := exec.Command("sh", "-c", buildCapabilityCheckCommand("sudo -n nft", "x")).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "a password is required") || !strings.Contains(string(out), "请安装 nftables") {
		t.Fatalf("%v: %s", err, out)
	}
}

// With "sudo su" the whole command runs as root, whatever quotes it has.
func TestSudoSuRunsTheCommandAsRoot(t *testing.T) {
	dir := fakeCommands(t, map[string]string{
		"sudo": `[ "$1 $2" = "-n su" ] || exit 1; shift; export WHO=root; exec "$@"`,
		"su":   `[ "$1 $3" = "-s -c" ] && exec "$2" -c "$4"`,
		"nft":  `echo "$WHO $1" >> "$LOG"; [ "$1" != -f ] || cp "$2" "$LOG.batch"`,
	})
	log := filepath.Join(dir, "log")
	t.Setenv("LOG", log)
	cfg := SSHConfig{SudoMode: "sudo_su"}
	script := "table inet qingzhou {\n  chain forward { }\n} # it's $HOME"
	if out, err := exec.Command("sh", "-c", asRoot(cfg, buildApplyCommand(nftBinary(cfg), script))).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	calls, _ := os.ReadFile(log)
	for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
		if !strings.HasPrefix(call, "root ") {
			t.Errorf("not as root: %q", call)
		}
	}
	if batch, err := os.ReadFile(log + ".batch"); err != nil || !strings.Contains(string(batch), script) {
		t.Fatalf("applied %q, %v", batch, err)
	}
	if command := asRoot(SSHConfig{SudoMode: "sudo"}, "true"); command != "true" {
		t.Fatalf("sudo is part of the command already: %q", command)
	}
}

func TestConnectCommandTellsWhetherTheTargetAnswers(t *testing.T) {
	fakeCommands(t, map[string]string{"timeout": `shift; exec "$@"`})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	connect := func() error {
		out, err := exec.Command("sh", "-c", buildConnectCommand("127.0.0.1", port)).Output()
		if err != nil {
			t.Fatal(err)
		}
		_, err = parseConnect(string(out))
		return err
	}
	if err := connect(); err != nil {
		t.Fatalf("open port: %v", err)
	}
	_ = listener.Close()
	if err := connect(); err == nil || err.Error() != "服务器连不上目标：Connection refused" {
		t.Fatalf("closed port: %v", err)
	}
	if ms, err := parseConnect("0.012\n"); err != nil || ms != 12 {
		t.Fatalf("%v ms, %v", ms, err)
	}
	if _, err := parseConnect("failed\n"); err == nil || err.Error() != "服务器连不上目标：超时" {
		t.Fatalf("no answer: %v", err)
	}
}

// sshServer runs the commands of whoever knows the password.
func sshServer(t *testing.T, password string) SSHConfig {
	t.Helper()
	key, err := ssh.ParsePrivateKey([]byte(mustGeneratePrivateKey(t)))
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, given []byte) (*ssh.Permissions, error) {
		if string(given) != password {
			return nil, errors.New("denied")
		}
		return nil, nil
	}}
	config.AddHostKey(key)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	serve := func(conn net.Conn) {
		_, channels, requests, err := ssh.NewServerConn(conn, config)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		for channel := range channels {
			session, requests, err := channel.Accept()
			if err != nil {
				return
			}
			for request := range requests {
				var command struct{ Text string }
				_ = ssh.Unmarshal(request.Payload, &command)
				_ = request.Reply(true, nil)
				out, _ := exec.Command("sh", "-c", command.Text).Output()
				_, _ = session.Write(out)
				_, _ = session.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				_ = session.Close()
			}
		}
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	return SSHConfig{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, Username: "root", AuthType: "password", Password: password}
}

func TestRunnerSaysThatThePasswordIsWrong(t *testing.T) {
	cfg := sshServer(t, "right")
	runner := NewSSHRunner()
	if out, err := runner.runOutput(context.Background(), cfg, "echo hello"); err != nil || string(out) != "hello\n" {
		t.Fatalf("%q, %v", out, err)
	}
	cfg.Password = "wrong"
	if _, err := runner.runOutput(context.Background(), cfg, "echo hello"); err == nil || !strings.Contains(err.Error(), "登录失败") {
		t.Fatalf("wrong password: %v", err)
	}
}

// A server that takes the connection and then says nothing must not hold up
// the checks of the others for ever.
func TestRunnerGivesUpOnASilentServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	cfg := SSHConfig{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, Username: "root", AuthType: "password", Password: "x"}
	done := make(chan error, 1)
	go func() { done <- (&SSHRunner{Timeout: 200 * time.Millisecond}).Test(context.Background(), cfg) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the silent server passed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
}

func TestParseAddresses(t *testing.T) {
	got := parseAddresses(`1: lo    inet 127.0.0.1/8 scope host lo\       valid_lft forever preferred_lft forever
2: eth0    inet 192.0.2.5/24 brd 192.0.2.255 scope global eth0\       valid_lft forever preferred_lft forever
2: eth0    inet6 2001:db8::5/64 scope global \       valid_lft forever preferred_lft forever
3: ppp0    inet 10.0.0.1 peer 10.0.0.2/32 scope global ppp0\       valid_lft forever preferred_lft forever
`)
	want := []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("192.0.2.5"), netip.MustParseAddr("2001:db8::5"), netip.MustParseAddr("10.0.0.1")}
	if !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestAuthMethodsDefaultToPrivateKey(t *testing.T) {
	privateKey := mustGeneratePrivateKey(t)
	methods, err := authMethods(SSHConfig{PrivateKey: privateKey})
	if err != nil {
		t.Fatalf("authMethods: %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("expected 1 auth method, got %d", len(methods))
	}
}

func TestAuthMethodsDefaultPrivateKeyRequiresKey(t *testing.T) {
	_, err := authMethods(SSHConfig{})
	if err == nil || !strings.Contains(err.Error(), "SSH 私钥不能为空") {
		t.Fatalf("expected private key required error, got %v", err)
	}
}

func mustGeneratePrivateKey(t *testing.T) string {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	block := &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}
	return string(pem.EncodeToMemory(block))
}
