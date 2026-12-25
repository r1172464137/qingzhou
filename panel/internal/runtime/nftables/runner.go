package nftables

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type Runner interface {
	ApplyScript(ctx context.Context, cfg SSHConfig, script string) error
	Clear(ctx context.Context, cfg SSHConfig) error
	Test(ctx context.Context, cfg SSHConfig) error
	ListTable(ctx context.Context, cfg SSHConfig) ([]byte, error)
	Addresses(ctx context.Context, cfg SSHConfig) ([]netip.Addr, error)
	Connect(ctx context.Context, cfg SSHConfig, host string, port int) (float64, error)
}

type SSHRunner struct {
	Timeout time.Duration
}

// sshDialTimeout is enough for a few lost packets. Longer, and the page would
// give up before it learns that the server cannot be reached.
const sshDialTimeout = 8 * time.Second

func NewSSHRunner() *SSHRunner {
	return &SSHRunner{Timeout: 15 * time.Second}
}

func (r *SSHRunner) Test(ctx context.Context, cfg SSHConfig) error {
	nft := nftBinary(cfg)
	tableName := fmt.Sprintf("qingzhou_capability_%d", time.Now().UnixNano())
	return r.run(ctx, cfg, buildCapabilityCheckCommand(nft, tableName))
}

func buildCapabilityCheckCommand(nft, tableName string) string {
	script := RenderTable(NodePlan{
		Rules: []Rule{{
			ForwardID:  1,
			InPort:     12345,
			TargetHost: "192.0.2.1",
			TargetPort: 443,
			Protocols:  []string{"tcp", "udp"},
		}},
	})
	script = strings.Replace(script, "table inet qingzhou {", "table inet "+tableName+" {", 1)
	return "set -eu\n" +
		"if ! " + nft + " --version >/dev/null; then\n" +
		"  echo '服务器上不能运行 nft：请安装 nftables，并用 root 登录或选择 sudo 提权' >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"tmp=$(mktemp /tmp/qingzhou-nft-capability-XXXXXX)\n" +
		"trap 'rm -f \"$tmp\"' EXIT\n" +
		"cat > \"$tmp\" <<'EOF'\n" + script + "\nEOF\n" +
		"if ! " + nft + " -c -f \"$tmp\"; then\n" +
		"  echo 'nftables 无法验证青舟生成的规则' >&2\n" +
		"  exit 1\n" +
		"fi"
}

func (r *SSHRunner) ApplyScript(ctx context.Context, cfg SSHConfig, script string) error {
	command := buildApplyCommand(nftBinary(cfg), script)
	return r.run(ctx, cfg, command)
}

func buildApplyCommand(nft, script string) string {
	return ensureQuotaTable(nft) + "table=qingzhou\n" +
		"tmp=$(mktemp /tmp/qingzhou-nft-XXXXXX)\n" +
		"batch=$(mktemp /tmp/qingzhou-nft-batch-XXXXXX) || { rm -f \"$tmp\"; exit 1; }\n" +
		"cleanup() {\n" +
		"  rm -f \"$tmp\" \"$batch\"\n" +
		"}\n" +
		"trap cleanup EXIT\n" +
		"cat > \"$tmp\" <<'EOF'\n" + script + "\nEOF\n" +
		"if " + nft + " list table inet \"$table\" >/dev/null 2>&1; then\n" +
		"  { printf '%s\\n' \"delete table inet $table\"; cat \"$tmp\"; } > \"$batch\"\n" +
		"else\n" +
		"  cp \"$tmp\" \"$batch\"\n" +
		"fi\n" +
		"if ! " + nft + " -c -f \"$batch\"; then\n" +
		"  echo 'nftables rule validation failed; active rules were preserved' >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		nft + " -f \"$batch\""
}

// Clear leaves nothing of the panel on the server.
func (r *SSHRunner) Clear(ctx context.Context, cfg SSHConfig) error {
	return r.run(ctx, cfg, buildClearCommand(nftBinary(cfg)))
}

func buildClearCommand(nft string) string {
	return "set -eu\n" + nft + " list tables >/dev/null\n" +
		"for table in qingzhou qingzhou_quota; do\n" +
		"  if " + nft + " list table inet \"$table\" >/dev/null 2>&1; then " + nft + " delete table inet \"$table\"; fi\n" +
		"done"
}

// ListTable returns the table as nft prints it, nothing when the server has
// none, as after a restart. Some builds of nft lack JSON or crash printing it.
func (r *SSHRunner) ListTable(ctx context.Context, cfg SSHConfig) ([]byte, error) {
	return r.runOutput(ctx, cfg, buildListCommand(nftBinary(cfg)))
}

func buildListCommand(nft string) string {
	return "set -eu\n" + nft + " list tables >/dev/null\n" + nft + " list table inet qingzhou 2>/dev/null || true"
}

// Addresses returns the addresses on the server's network cards.
func (r *SSHRunner) Addresses(ctx context.Context, cfg SSHConfig) ([]netip.Addr, error) {
	out, err := r.runOutput(ctx, cfg, "ip -o addr show")
	if err != nil {
		return nil, err
	}
	return parseAddresses(string(out)), nil
}

func parseAddresses(listing string) []netip.Addr {
	var addresses []netip.Addr
	for _, line := range strings.Split(listing, "\n") {
		// "2: eth0    inet 192.0.2.5/24 brd ...", without a length towards a peer
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		text, _, _ := strings.Cut(fields[3], "/")
		if address, err := netip.ParseAddr(text); err == nil {
			addresses = append(addresses, address)
		}
	}
	return addresses
}

// Connect opens a connection from the server to a target, as its rules do, and
// returns how many milliseconds that took.
func (r *SSHRunner) Connect(ctx context.Context, cfg SSHConfig, host string, port int) (float64, error) {
	out, err := r.runOutput(ctx, cfg, buildConnectCommand(host, port))
	if err != nil {
		return 0, err
	}
	return parseConnect(string(out))
}

// buildConnectCommand prints the seconds, or a complaint and "failed".
func buildConnectCommand(host string, port int) string {
	target := fmt.Sprintf("%s %d", sshQuote(host), port)
	return "export LC_ALL=C\n" +
		"if command -v bash >/dev/null; then\n" +
		"  timeout 5 bash -c 'TIMEFORMAT=%3R; time exec 3<>\"/dev/tcp/$0/$1\"' " + target + " 2>&1\n" +
		"elif command -v nc >/dev/null; then\n" +
		"  timeout 5 nc -z " + target + " 2>&1\n" +
		"else\n" +
		"  echo '服务器上没有 bash 和 nc，不能测试目标' >&2\n" +
		"  exit 1\n" +
		"fi || echo failed"
}

func parseConnect(out string) (float64, error) {
	out = strings.TrimSpace(out)
	if complaint, failed := strings.CutSuffix(out, "failed"); failed {
		line, _, _ := strings.Cut(complaint, "\n")
		if line == "" {
			return 0, errors.New("服务器连不上目标：超时")
		}
		parts := strings.Split(line, ": ")
		return 0, errors.New("服务器连不上目标：" + parts[len(parts)-1])
	}
	seconds, _ := strconv.ParseFloat(out, 64) // nc does not tell
	return seconds * 1000, nil
}

func (r *SSHRunner) run(ctx context.Context, cfg SSHConfig, command string) error {
	_, err := r.runOutput(ctx, cfg, command)
	return err
}

func (r *SSHRunner) runOutput(ctx context.Context, cfg SSHConfig, command string) ([]byte, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	clientConfig, err := buildSSHClientConfig(cfg)
	if err != nil {
		return nil, err
	}

	addr := net.JoinHostPort(strings.TrimSpace(cfg.Host), fmt.Sprintf("%d", normalizedSSHPort(cfg.Port)))
	dialer := net.Dialer{Timeout: sshDialTimeout}
	conn, err := dialer.DialContext(runCtx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer conn.Close()
	// The handshake has no timeout of its own.
	if deadline, ok := runCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, clientConfig)
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, errors.New("SSH 登录失败，请检查用户名、密码或私钥，以及服务器是否允许这种登录方式")
		}
		return nil, fmt.Errorf("SSH 握手失败: %w", err)
	}
	client := ssh.NewClient(sshConn, chans, reqs)
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("SSH 会话创建失败: %w", err)
	}
	defer session.Close()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	done := make(chan error, 1)
	go func() {
		done <- session.Run(asRoot(cfg, command))
	}()

	select {
	case <-runCtx.Done():
		_ = session.Close()
		return nil, fmt.Errorf("SSH 命令超时: %w", runCtx.Err())
	case err := <-done:
		if err != nil {
			message := strings.TrimSpace(stderr.String())
			if message != "" {
				return nil, fmt.Errorf("远程执行失败: %s: %w", message, err)
			}
			return nil, fmt.Errorf("远程执行失败: %w", err)
		}
		return stdout.Bytes(), nil
	}
}

func buildSSHClientConfig(cfg SSHConfig) (*ssh.ClientConfig, error) {
	if strings.TrimSpace(cfg.Host) == "" {
		return nil, fmt.Errorf("SSH 主机不能为空")
	}
	if strings.TrimSpace(cfg.Username) == "" {
		return nil, fmt.Errorf("SSH 用户名不能为空")
	}

	auth, err := authMethods(cfg)
	if err != nil {
		return nil, err
	}
	if len(auth) == 0 {
		return nil, fmt.Errorf("SSH 认证方式不能为空")
	}

	return &ssh.ClientConfig{
		User:            strings.TrimSpace(cfg.Username),
		Auth:            auth,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         15 * time.Second,
	}, nil
}

func authMethods(cfg SSHConfig) ([]ssh.AuthMethod, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.AuthType)) {
	case "":
		if strings.TrimSpace(cfg.PrivateKey) == "" {
			return nil, fmt.Errorf("SSH 私钥不能为空")
		}
		signer, err := parsePrivateKey(cfg.PrivateKey, cfg.Passphrase)
		if err != nil {
			return nil, err
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	case "password":
		if cfg.Password == "" {
			return nil, fmt.Errorf("SSH 密码不能为空")
		}
		return []ssh.AuthMethod{ssh.Password(cfg.Password)}, nil
	case "private_key":
		if strings.TrimSpace(cfg.PrivateKey) == "" {
			return nil, fmt.Errorf("SSH 私钥不能为空")
		}
		signer, err := parsePrivateKey(cfg.PrivateKey, cfg.Passphrase)
		if err != nil {
			return nil, err
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	default:
		return nil, fmt.Errorf("不支持的 SSH 认证方式: %s", cfg.AuthType)
	}
}

func parsePrivateKey(privateKey, passphrase string) (ssh.Signer, error) {
	if passphrase != "" {
		signer, err := ssh.ParsePrivateKeyWithPassphrase([]byte(privateKey), []byte(passphrase))
		if err != nil {
			return nil, fmt.Errorf("SSH 私钥解析失败: %w", err)
		}
		return signer, nil
	}
	signer, err := ssh.ParsePrivateKey([]byte(privateKey))
	if err != nil {
		return nil, fmt.Errorf("SSH 私钥解析失败: %w", err)
	}
	return signer, nil
}

// asRoot runs a command as root where the user may use sudo for su only.
func asRoot(cfg SSHConfig, command string) string {
	if strings.EqualFold(strings.TrimSpace(cfg.SudoMode), "sudo_su") {
		return "sudo -n su -s /bin/sh -c " + sshQuote(command)
	}
	return command
}

func nftBinary(cfg SSHConfig) string {
	if strings.EqualFold(strings.TrimSpace(cfg.SudoMode), "sudo") {
		return "sudo -n nft"
	}
	return "nft"
}

func sshQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func normalizedSSHPort(port int) int {
	if port <= 0 {
		return 22
	}
	return port
}
