package kernel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-gost/x/identity"
)

type instance struct {
	req     ApplyRequest
	binDir  string            // main binary directory
	bins    map[string]string // "" = main binary, else extra name -> path
	version string
	binTime time.Time // of the main binary the version was read from
	logs    *logRing
	procs   []*process
	err     string
}

// Manager owns every kernel instance on this agent. Apply/Control are
// serialized by applyMu (downloads can take minutes); mu guards the maps so
// Status stays responsive meanwhile.
type Manager struct {
	baseDir string

	applyMu     sync.Mutex
	mu          sync.Mutex
	restoreOnce sync.Once
	instances   map[string]*instance
	nft         *nftCounters
	// lastNftErr is the last nftables sync failure logged (guarded by mu).
	lastNftErr string
}

var (
	defaultManager     *Manager
	defaultManagerOnce sync.Once
)

// Default uses QINGZHOU_KERNEL_DIR, or
// the kernels directory alongside the running agent.
func Default() *Manager {
	defaultManagerOnce.Do(func() {
		dir := strings.TrimSpace(os.Getenv("QINGZHOU_KERNEL_DIR"))
		if dir == "" {
			dir = filepath.Join(identity.DataDir(), "kernels")
		}
		defaultManager = NewManager(dir)
	})
	return defaultManager
}

func NewManager(baseDir string) *Manager {
	return &Manager{
		baseDir:   baseDir,
		instances: make(map[string]*instance),
		nft:       newNftCounters(baseDir),
	}
}

func (m *Manager) statePath() string { return filepath.Join(m.baseDir, "state.json") }
func (m *Manager) runDir(t string) string {
	return filepath.Join(m.baseDir, t, "run")
}
func (m *Manager) binDir(t, version string) string {
	return filepath.Join(m.baseDir, t, "bin", version)
}

// Restore relaunches the kernels recorded by the last Apply so they come back
// after an agent restart even while the panel is unreachable.
func (m *Manager) Restore() {
	m.restoreOnce.Do(m.restore)
	m.startGeoUpdater()
}

func (m *Manager) restore() {
	b, err := os.ReadFile(m.statePath())
	if err != nil {
		return
	}
	var reqs []ApplyRequest
	if err := json.Unmarshal(b, &reqs); err != nil {
		fmt.Printf("⚠️ 内核状态文件损坏: %v\n", err)
		return
	}
	for _, req := range reqs {
		if _, err := m.apply(req, true); err != nil {
			fmt.Printf("⚠️ 恢复内核 %s 失败: %v\n", req.Type, err)
		}
	}
}

func (m *Manager) persist() {
	m.mu.Lock()
	reqs := make([]ApplyRequest, 0, len(m.instances))
	for _, inst := range m.instances {
		if inst.req.Type != "" {
			reqs = append(reqs, inst.req)
		}
	}
	m.mu.Unlock()
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].Type < reqs[j].Type })
	b, err := json.Marshal(reqs)
	if err != nil {
		return
	}
	if err := os.MkdirAll(m.baseDir, 0o700); err != nil {
		return
	}
	_ = writeFileAtomic(m.statePath(), b, 0o600)
}

func (m *Manager) allPorts() []Port {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ports []Port
	for _, inst := range m.instances {
		ports = append(ports, inst.req.Ports...)
	}
	return ports
}

func (m *Manager) allUserMarks() []int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []int64
	for _, inst := range m.instances {
		ids = append(ids, inst.req.UserMarks...)
	}
	return ids
}

// syncNft installs access rules before any protected process starts. Counter
// failures remain non-fatal for kernels without a whitelist.
func (m *Manager) syncNft() error {
	err := m.nft.sync(m.allPorts(), m.allUserMarks())
	if err == nil {
		m.mu.Lock()
		m.lastNftErr = ""
		m.mu.Unlock()
		return nil
	}
	m.mu.Lock()
	// The same failure repeats on every apply (e.g. no permission in a
	// container); log it once per kernel instead of on every change.
	logIt := err.Error() != m.lastNftErr
	m.lastNftErr = err.Error()
	var guarded []*instance
	for _, inst := range m.instances {
		if logIt {
			inst.logs.add("[青舟] nftables 规则同步失败: " + err.Error())
		}
		if !inst.req.Enabled {
			continue
		}
		for _, port := range inst.req.Ports {
			if port.Allow != nil {
				guarded = append(guarded, inst)
				break
			}
		}
	}
	m.mu.Unlock()
	if len(guarded) == 0 {
		return nil
	}
	err = fmt.Errorf("入站白名单同步失败，已停止受保护内核: %w", err)
	for _, inst := range guarded {
		m.stopProcesses(inst)
		m.setErr(inst, err)
	}
	return err
}

// ensureBinary installs a binary into dir unless a runnable copy is already
// there. A copy that cannot run here (wrong CPU, missing dynamic loader) is
// removed and installed again, so a bad download does not stick forever.
func (m *Manager) ensureBinary(inst *instance, label string, d *Download, dir string) (string, error) {
	path := filepath.Join(dir, d.BinName)
	if _, err := os.Stat(path); err == nil {
		bad := checkRunnable(path)
		if bad == nil {
			return path, nil
		}
		inst.logs.add(fmt.Sprintf("[青舟] 已安装的 %s 无法在本机运行（%v），重新安装", label, bad))
		if err := os.RemoveAll(dir); err != nil {
			return "", fmt.Errorf("删除无法运行的 %s 失败: %v", label, err)
		}
	}
	inst.logs.add(fmt.Sprintf("[青舟] 安装 %s", label))
	if err := install(d, dir); err != nil {
		return "", fmt.Errorf("安装 %s 失败: %v", label, err)
	}
	if bad := checkRunnable(path); bad != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("安装的 %s 无法在本机运行: %v", label, bad)
	}
	inst.logs.add(fmt.Sprintf("[青舟] %s 安装完成", label))
	return path, nil
}

// Apply installs (if needed), writes the configuration and makes the
// processes match req.Enabled. Unchanged running kernels are left alone.
// Apply takes over a configuration of the panel. What ran before the agent
// started comes first: a configuration that does not work goes back to it, and
// it must not replace a newer one afterwards.
func (m *Manager) Apply(req ApplyRequest) (State, error) {
	m.restoreOnce.Do(m.restore)
	return m.apply(req, false)
}

func (m *Manager) apply(req ApplyRequest, restoring bool) (State, error) {
	if err := req.validate(); err != nil {
		return State{}, err
	}
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	inst := m.instances[req.Type]
	if inst == nil {
		inst = &instance{logs: &logRing{}}
		m.instances[req.Type] = inst
	}
	m.mu.Unlock()

	binDir := m.binDir(req.Type, req.Version)
	bins := map[string]string{}
	mainBin, err := m.ensureBinary(inst, req.Type+" "+req.Version, req.Download, binDir)
	if err != nil {
		m.setErr(inst, err)
		return m.state(req.Type, false), err
	}
	bins[""] = mainBin
	for _, e := range req.Extras {
		dir := filepath.Join(m.baseDir, req.Type, "bin", "extra-"+e.Name+"-"+e.Version)
		path, err := m.ensureBinary(inst, e.Name+" "+e.Version, e.Download, dir)
		if err != nil {
			m.setErr(inst, err)
			return m.state(req.Type, false), err
		}
		bins[e.Name] = path
	}

	runDir := m.runDir(req.Type)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		m.setErr(inst, err)
		return m.state(req.Type, false), err
	}

	m.mu.Lock()
	changed := inst.req.Hash != req.Hash || inst.bins[""] != mainBin || len(inst.bins) != len(bins)
	running := len(inst.procs) > 0
	for _, p := range inst.procs {
		if r, _, _, _, _ := p.snapshot(); !r {
			running = false
		}
	}
	prev := prevApply{req: inst.req, binDir: inst.binDir, bins: inst.bins}
	m.mu.Unlock()
	// serving: people are connected through it right now.
	serving := running && prev.req.Enabled && req.Enabled && changed
	// realm goes on without an entry it cannot open, so its start tells
	// nothing. After a restart of the agent that is just as well: one port
	// must not keep all the others closed.
	if serving || req.Type == "realm" && req.Enabled && changed && !restoring {
		if err := m.portTaken(req, prev.req); err != nil {
			return m.refuse(inst, err)
		}
	}
	prev.files = readFiles(runDir, req.Files)
	fix := adapters[req.Type].fixFile
	for _, f := range req.Files {
		content := f.Content
		if fix != nil {
			content = fix(runDir, f.Name, content)
		}
		if err := writeFileAtomic(filepath.Join(runDir, f.Name), []byte(content), 0o600); err != nil {
			m.setErr(inst, err)
			return m.state(req.Type, false), err
		}
	}

	m.mu.Lock()
	inst.req = req
	inst.binDir = binDir
	inst.bins = bins
	inst.err = ""
	m.mu.Unlock()
	m.readVersion(inst, mainBin)

	if serving {
		done, touched := m.updateRunning(inst, prev)
		if done {
			m.persist()
			return m.state(req.Type, false), nil
		}
		if err := testConfig(mainBin, runDir, adapters[req.Type].testArgs); err != nil {
			// It would not start with this. Without a restart nobody notices.
			if !touched {
				m.restoreConfig(inst, runDir, prev)
				return m.refuse(inst, err)
			}
			return m.goBack(inst, runDir, prev, err.Error())
		}
	}
	if !req.Enabled || changed || !running {
		m.stopProcesses(inst)
	}
	if err := m.syncNft(); err != nil {
		m.persist()
		return m.state(req.Type, false), err
	}
	if req.Enabled && (changed || !running) {
		m.startProcesses(inst)
		m.settle(inst)
	}

	if req.Enabled && !m.state(req.Type, false).Running {
		failed := startFailure(inst.logs)
		if running && prev.req.Enabled {
			// It ran before this change: keep the node serving on the
			// previous config instead of leaving it down.
			return m.goBack(inst, runDir, prev, failed)
		}
		m.persist()
		return m.state(req.Type, false), fmt.Errorf("内核启动失败: %s", failed)
	}

	m.persist()
	return m.state(req.Type, false), nil
}

// readVersion asks the binary for its version, once for each binary: a small
// server takes a while to start a big program.
func (m *Manager) readVersion(inst *instance, bin string) {
	var built time.Time
	if info, err := os.Stat(bin); err == nil {
		built = info.ModTime()
	}
	m.mu.Lock()
	known := inst.version != "" && inst.binTime.Equal(built)
	kernelType := inst.req.Type
	m.mu.Unlock()
	if known {
		return
	}
	v := detectVersion(bin, adapters[kernelType].versionArgs)
	m.mu.Lock()
	inst.version, inst.binTime = v, built
	m.mu.Unlock()
}

// tryListen opens a port for a moment. It is a variable for the tests.
var tryListen = func(network, address string) error {
	if network == "udp" {
		c, err := net.ListenPacket(network, address)
		if err == nil {
			_ = c.Close()
		}
		return err
	}
	l, err := net.Listen(network, address)
	if err == nil {
		_ = l.Close()
	}
	return err
}

// portTaken tells whether another program has a port that the new
// configuration needs and no kernel has yet. Finding out by a failed start
// would cut off everybody on the server twice.
func (m *Manager) portTaken(req, prev ApplyRequest) error {
	ours := map[int]bool{}
	for _, p := range append(m.allPorts(), prev.Ports...) {
		ours[p.Port] = true
	}
	for _, p := range req.Ports {
		listen, ok := listenAddress(req.Files, p.Port)
		if ours[p.Port] || !ok {
			continue
		}
		for _, network := range strings.Split(p.Network, ",") {
			network = strings.TrimSpace(network)
			if err := tryListen(network, net.JoinHostPort(listen, strconv.Itoa(p.Port))); errors.Is(err, syscall.EADDRINUSE) {
				return fmt.Errorf("端口 %d（%s）已被这台服务器上的其他程序占用", p.Port, strings.ToUpper(network))
			}
		}
	}
	return nil
}

var realmListen = regexp.MustCompile(`(?m)^listen = "(.*):(\d+)"$`)

// listenAddress finds the address an entry listens on.
func listenAddress(files []File, port int) (string, bool) {
	for _, f := range files {
		for _, m := range realmListen.FindAllStringSubmatch(f.Content, -1) {
			if m[2] == strconv.Itoa(port) {
				return strings.Trim(m[1], "[]"), true
			}
		}
		var cfg struct {
			Inbounds []struct {
				Listen     string          `json:"listen"`
				Port       json.RawMessage `json:"port"`
				ListenPort json.RawMessage `json:"listen_port"`
			} `json:"inbounds"`
		}
		if json.Unmarshal([]byte(f.Content), &cfg) != nil {
			continue
		}
		for _, in := range cfg.Inbounds {
			if want := strconv.Itoa(port); string(in.Port) == want || string(in.ListenPort) == want {
				return in.Listen, true
			}
		}
	}
	return "", false
}

// testConfig lets the binary judge its configuration. Only a clear no counts:
// whatever else goes wrong shows at the start.
func testConfig(bin, runDir string, args []string) error {
	if len(args) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, expandArgs(args, runDir, filepath.Dir(bin))...)
	cmd.Dir = runDir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if ctx.Err() != nil || !errors.As(err, &exit) {
		return nil
	}
	return errors.New(objection(string(out)))
}

// refuse reports a configuration that was not taken; the kernel goes on with
// the one it has.
func (m *Manager) refuse(inst *instance, cause error) (State, error) {
	err := fmt.Errorf("新配置无法使用，仍在运行原来的配置: %w", cause)
	m.setErr(inst, err)
	m.persist()
	return m.state(inst.req.Type, false), err
}

// goBack restarts the kernel with the configuration it had.
func (m *Manager) goBack(inst *instance, runDir string, prev prevApply, cause string) (State, error) {
	failure := fmt.Errorf("内核启动失败: %s", cause)
	if err := m.rollback(inst, runDir, prev); err != nil {
		failure = fmt.Errorf("恢复上一次配置失败: %w", err)
		m.setErr(inst, failure)
	} else if m.state(prev.req.Type, false).Running {
		failure = fmt.Errorf("新配置无法启动，已恢复上一次的配置: %s", cause)
		m.setErr(inst, failure)
	}
	m.persist()
	return m.state(prev.req.Type, false), failure
}

// socketAnswers is a variable for the tests.
var socketAnswers = func(path string) bool {
	c, err := net.DialTimeout("unix", path, time.Second)
	if err == nil {
		_ = c.Close()
	}
	return err == nil
}

// settle waits until a kernel that was just started has opened its entries or
// has given up. On a small server that takes longer than any short pause; a
// kernel that ends after the pause would pass for a running one, and the
// configuration that worked before would be gone.
func (m *Manager) settle(inst *instance) {
	m.mu.Lock()
	procs, ready, runDir := inst.procs, adapters[inst.req.Type].ready, m.runDir(inst.req.Type)
	m.mu.Unlock()
	socket := ""
	if ready != nil {
		socket = ready(runDir)
	}
	ended := func() bool {
		return slices.ContainsFunc(procs, func(p *process) bool {
			_, _, restarts, _, _ := p.snapshot()
			return restarts > 0
		})
	}
	for began := time.Now(); !ended(); time.Sleep(50 * time.Millisecond) {
		if waited := time.Since(began); socket == "" && waited >= startupProbeIn || waited >= startupLimit {
			return
		}
		if socket != "" && socketAnswers(socket) {
			// The entries open in no particular order: one may still fail.
			for settled := time.Now(); !ended() && time.Since(settled) < startupSettle; {
				time.Sleep(50 * time.Millisecond)
			}
			return
		}
	}
}

// updateRunning passes a new configuration to the running process when the
// kernel can take it without a restart. If it is not done, a restart has to
// follow; touched says that the process is somewhere in between until then.
func (m *Manager) updateRunning(inst *instance, prev prevApply) (done, touched bool) {
	m.mu.Lock()
	req, bins, procs := inst.req, inst.bins, inst.procs
	m.mu.Unlock()
	update := adapters[req.Type].update
	if update == nil || !prev.req.Enabled || len(procs) != 1 || len(req.Files) != 1 || len(prev.req.Files) != 1 ||
		req.Files[0].Name != prev.req.Files[0].Name || !maps.Equal(bins, prev.bins) || !slices.Equal(req.Args, prev.req.Args) {
		return false, false
	}
	// An allowlist and the entry it protects change together, while the kernel
	// is stopped: neither may be open to everybody in between.
	if (hasAllowlist(req.Ports) || hasAllowlist(prev.req.Ports)) && !reflect.DeepEqual(req.Ports, prev.req.Ports) {
		return false, false
	}
	before := prev.files[req.Files[0].Name]
	after, err := os.ReadFile(filepath.Join(m.runDir(req.Type), req.Files[0].Name))
	if before == nil || err != nil {
		return false, false
	}
	result, err := update(bins[""], m.runDir(req.Type), before, after, prev.req.UserMarks, func() error {
		touched = true
		return m.syncNft()
	})
	if err != nil {
		if !errors.Is(err, errXrayRestart) {
			inst.logs.add("[青舟] 改为重启内核使配置生效：" + err.Error())
		}
		return false, touched
	}
	inst.logs.add("[青舟] " + result)
	return true, touched
}

func hasAllowlist(ports []Port) bool {
	return slices.ContainsFunc(ports, func(p Port) bool { return p.Allow != nil })
}

// prevApply is what an instance ran before an apply, to go back to when the
// new config does not start.
type prevApply struct {
	req    ApplyRequest
	binDir string
	bins   map[string]string
	files  map[string][]byte
}

func (m *Manager) rollback(inst *instance, runDir string, prev prevApply) error {
	m.stopProcesses(inst)
	m.restoreConfig(inst, runDir, prev)
	if err := m.syncNft(); err != nil {
		return err
	}
	m.startProcesses(inst)
	m.settle(inst)
	return nil
}

func (m *Manager) restoreConfig(inst *instance, runDir string, prev prevApply) {
	for name, content := range prev.files {
		path := filepath.Join(runDir, name)
		if content == nil {
			_ = os.Remove(path)
		} else {
			_ = writeFileAtomic(path, content, 0o600)
		}
	}
	m.mu.Lock()
	inst.req = prev.req
	inst.binDir = prev.binDir
	inst.bins = prev.bins
	m.mu.Unlock()
	m.readVersion(inst, prev.bins[""])
}

// readFiles returns the current contents of the files an apply is about to
// overwrite; nil marks a file that does not exist yet.
func readFiles(dir string, files []File) map[string][]byte {
	out := make(map[string][]byte, len(files))
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil {
			b = nil
		}
		out[f.Name] = b
	}
	return out
}

func expandArgs(args []string, runDir, binDir string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		a = strings.ReplaceAll(a, "{RUN_DIR}", runDir)
		out[i] = strings.ReplaceAll(a, "{BIN_DIR}", binDir)
	}
	return out
}

func lastLines(r *logRing, n int) string {
	lines := r.tail(n)
	if len(lines) == 0 {
		return "无输出"
	}
	return strings.Join(lines, " | ")
}

func (m *Manager) setErr(inst *instance, err error) {
	m.mu.Lock()
	inst.err = err.Error()
	m.mu.Unlock()
	inst.logs.add("[青舟] " + err.Error())
}

// startProcesses launches every process of the instance's current request.
func (m *Manager) startProcesses(inst *instance) {
	m.mu.Lock()
	specs := inst.req.processSpecs()
	runDir := m.runDir(inst.req.Type)
	bins := inst.bins
	m.mu.Unlock()

	procs := make([]*process, 0, len(specs))
	for _, spec := range specs {
		bin := bins[spec.Bin]
		prefix := ""
		if len(specs) > 1 {
			prefix = "[" + spec.Name + "] "
		}
		p := newProcess(bin, expandArgs(spec.Args, runDir, filepath.Dir(bin)), runDir, inst.logs)
		p.socket = adapters[inst.req.Type].socket
		p.prefix = prefix
		procs = append(procs, p)
	}
	m.mu.Lock()
	inst.procs = procs
	m.mu.Unlock()
	for _, p := range procs {
		p.start()
	}
}

func (m *Manager) stopProcesses(inst *instance) {
	m.mu.Lock()
	procs := inst.procs
	inst.procs = nil
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range procs {
		wg.Add(1)
		go func(p *process) {
			defer wg.Done()
			p.stop()
		}(p)
	}
	wg.Wait()
}

// Control handles start / stop / restart / remove for an applied kernel.
func (m *Manager) Control(kernelType, action string) (State, error) {
	m.restoreOnce.Do(m.restore) // else it would not know the kernel yet
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	inst := m.instances[kernelType]
	m.mu.Unlock()

	if action == "remove" {
		if inst != nil {
			m.stopProcesses(inst)
			m.mu.Lock()
			delete(m.instances, kernelType)
			m.mu.Unlock()
		}
		if _, ok := adapters[kernelType]; ok {
			_ = os.RemoveAll(filepath.Join(m.baseDir, kernelType))
		}
		m.persist()
		if err := m.syncNft(); err != nil {
			return State{Type: kernelType}, err
		}
		return State{Type: kernelType}, nil
	}
	if inst == nil {
		return State{Type: kernelType}, fmt.Errorf("内核 %s 未部署", kernelType)
	}

	switch action {
	case "stop":
		m.stopProcesses(inst)
		m.mu.Lock()
		inst.req.Enabled = false
		m.mu.Unlock()
	case "start", "restart":
		m.stopProcesses(inst)
		m.mu.Lock()
		inst.req.Enabled = true
		inst.err = ""
		m.mu.Unlock()
		if err := m.syncNft(); err != nil {
			m.persist()
			return m.state(kernelType, false), err
		}
		m.startProcesses(inst)
		m.settle(inst)
	default:
		return State{}, fmt.Errorf("未知操作: %s", action)
	}
	m.persist()
	return m.state(kernelType, false), nil
}

func (m *Manager) state(kernelType string, withLogs bool) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	inst := m.instances[kernelType]
	st := State{Type: kernelType}
	if inst == nil {
		return st
	}
	st.Enabled = inst.req.Enabled
	st.ConfigHash = inst.req.Hash
	st.Version = inst.version
	st.Error = inst.err
	if len(inst.procs) > 0 {
		st.Running = true
		for i, p := range inst.procs {
			running, pid, restarts, lastErr, startedAt := p.snapshot()
			if i == 0 {
				st.Pid, st.StartedAt = pid, startedAt
			}
			st.Restarts += restarts
			if !running {
				st.Running = false
				if st.Error == "" && lastErr != "" {
					st.Error = p.prefix + lastErr + ": " + lastLines(inst.logs, 3)
				}
			}
		}
	}
	if withLogs {
		st.Logs = inst.logs.tail(logRingSize)
	}
	return st
}

// Status reports every kernel plus the nft traffic counters. logsFor selects
// one kernel whose recent output is included.
func (m *Manager) Status(logsFor string) Status {
	m.mu.Lock()
	types := make([]string, 0, len(m.instances))
	for t := range m.instances {
		types = append(types, t)
	}
	m.mu.Unlock()
	sort.Strings(types)

	out := Status{Kernels: make([]State, 0, len(types))}
	for _, t := range types {
		out.Kernels = append(out.Kernels, m.state(t, t == logsFor))
	}
	if len(m.allPorts()) == 0 {
		if err := nftAvailable(); err != nil {
			out.NftError = nftUnavailableText(err)
		} else {
			// What was used right before the last entry went is still to report.
			out.NftAvailable = true
			out.Counters, out.Users, out.Epoch = m.nft.retired()
		}
		return out
	}
	counters, users, epoch, err := m.nft.read()
	if err != nil && m.nft.tableGone() && m.applyMu.TryLock() {
		// Something has cleared the firewall rules, like a restart of the
		// nftables service. Without the table nothing is counted, and entries
		// with an allowlist are open to everybody. A failure here must not
		// stop those, as in syncNft: it may be this look at it that failed.
		err = m.nft.sync(m.allPorts(), m.allUserMarks())
		m.applyMu.Unlock()
		if err == nil {
			counters, users, epoch, err = m.nft.read()
		}
	}
	if err != nil {
		out.NftError = err.Error()
		return out
	}
	out.NftAvailable = true
	out.Counters = counters
	out.Users = users
	out.Epoch = epoch
	return out
}

// Shutdown stops every kernel process; the persisted state is kept so the
// next agent start restores them.
// Uninstall stops every kernel and removes the agent's nftables tables, whose
// counters, whitelists and port hopping would otherwise outlive the agent.
func (m *Manager) Uninstall() error {
	m.Shutdown()
	return m.nft.removeTables()
}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	insts := make([]*instance, 0, len(m.instances))
	for _, inst := range m.instances {
		insts = append(insts, inst)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, inst := range insts {
		wg.Add(1)
		go func(inst *instance) {
			defer wg.Done()
			m.stopProcesses(inst)
		}(inst)
	}
	wg.Wait()
}

func detectVersion(bin string, args []string) string {
	if len(args) == 0 {
		return ""
	}
	cmd := exec.Command(bin, args...)
	done := make(chan struct{})
	var out []byte
	go func() {
		out, _ = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if len(line) > 100 {
		line = line[:100]
	}
	return line
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
