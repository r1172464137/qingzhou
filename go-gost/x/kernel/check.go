package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// CheckRequest has no process, port, firewall or activation fields.
type CheckRequest struct {
	Type     string          `json:"type"`
	Version  string          `json:"version"`
	Download *Download       `json:"download"`
	Config   json.RawMessage `json:"config"`
}

func (m *Manager) Check(req CheckRequest) error {
	if req.Type != "xray" && req.Type != "singbox" {
		return fmt.Errorf("此内核不支持分类检查")
	}
	if !safeVersionPattern.MatchString(req.Version) || strings.Contains(req.Version, "..") {
		return fmt.Errorf("内核版本无效")
	}
	if err := req.Download.validate(); err != nil {
		return err
	}
	if req.Type == "xray" && req.Download.BinName != "xray" || req.Type == "singbox" && req.Download.BinName != "sing-box" {
		return fmt.Errorf("检查程序与内核不匹配")
	}
	dir, err := os.MkdirTemp("", "qingzhou-kernel-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	assets, err := filepath.Abs(m.binDir(req.Type, req.Version))
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(assets, req.Download.BinName)); os.IsNotExist(err) {
		// An upgrade/restore can refer to a version not installed yet.
		assets = filepath.Join(dir, "bin")
		if err := installWithContext(ctx, req.Download, assets); err != nil {
			return fmt.Errorf("无法准备临时内核，%w", err)
		}
	}
	config := req.Config
	args := []string{"run", "-test", "-c", "config.json"}
	switch req.Type {
	case "xray":
		if err := checkSiteAttributes(assets, config); err != nil {
			return err
		}
	case "singbox":
		config, err = localRuleSetConfig(ctx, dir, config)
		if err != nil {
			return err
		}
		args = []string{"check", "-c", "config.json"}
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), config, 0600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(assets, req.Download.BinName), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+assets)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("分类检查超时")
	}
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if len(detail) > 1000 {
			detail = detail[len(detail)-1000:]
		}
		return fmt.Errorf("%s 检查失败，%v %s", req.Type, err, detail)
	}
	return nil
}

var checkSetName = regexp.MustCompile(`^(geosite|geoip)-[a-z0-9][a-z0-9.!_@-]*$`)

// Remote sets are fetched lazily by sing-box. Its checker reads a local
// binary set synchronously when it constructs the route.
func localRuleSetConfig(ctx context.Context, dir string, raw json.RawMessage) (json.RawMessage, error) {
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	var route map[string]json.RawMessage
	if err := json.Unmarshal(cfg["route"], &route); err != nil {
		return nil, err
	}
	var remote []struct {
		Tag string `json:"tag"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(route["rule_set"], &remote); err != nil {
		return nil, err
	}
	var local []map[string]string
	for i, set := range remote {
		kind, _, _ := strings.Cut(set.Tag, "-")
		end := "https://raw.githubusercontent.com/SagerNet/sing-" + kind + "/rule-set/" + set.Tag + ".srs"
		u, err := url.Parse(set.URL)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" || !checkSetName.MatchString(set.Tag) || strings.Contains(set.Tag, "..") || set.URL != end && !strings.HasSuffix(set.URL, "/"+end) {
			return nil, fmt.Errorf("规则集 %s 的来源无效", set.Tag)
		}
		name := fmt.Sprintf("rules-%d.srs", i)
		file, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		err = fetch(ctx, set.URL, geoMaxSize, file)
		closeErr := file.Close()
		if err != nil {
			return nil, fmt.Errorf("无法读取 %s，%w", set.Tag, err)
		}
		if closeErr != nil {
			return nil, closeErr
		}
		local = append(local, map[string]string{"type": "local", "tag": set.Tag, "format": "binary", "path": name})
	}
	route["rule_set"], _ = json.Marshal(local)
	cfg["route"], _ = json.Marshal(route)
	return json.Marshal(cfg)
}

// Xray can accept a known site with an empty attribute filter result. Read
// the GeoSiteList entries in the exact asset used by this binary.
func checkSiteAttributes(assets string, config json.RawMessage) error {
	var cfg struct {
		Routing struct {
			Rules []struct {
				Domain []string `json:"domain"`
			} `json:"rules"`
		} `json:"routing"`
	}
	if err := json.Unmarshal(config, &cfg); err != nil {
		return err
	}
	wanted := map[string]map[string]bool{}
	for _, rule := range cfg.Routing.Rules {
		for _, target := range rule.Domain {
			name, site := strings.CutPrefix(target, "geosite:")
			base, attr, ok := strings.Cut(name, "@")
			if !site || !ok {
				continue
			}
			if wanted[base] == nil {
				wanted[base] = map[string]bool{}
			}
			wanted[base][attr] = true
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(assets, "geosite.dat"))
	if err != nil {
		return err
	}
	for entry := range protoValues(data, 1) {
		var name string
		for code := range protoValues(entry, 1) {
			name = strings.ToLower(string(code))
			break
		}
		attrs := wanted[name]
		if len(attrs) == 0 {
			continue
		}
		for domain := range protoValues(entry, 2) {
			for attr := range protoValues(domain, 3) {
				for key := range protoValues(attr, 1) {
					delete(attrs, string(key))
				}
			}
			if len(attrs) == 0 {
				break
			}
		}
	}
	for base, attrs := range wanted {
		for attr := range attrs {
			return fmt.Errorf("此服务器的 geosite:%s@%s 没有匹配条目", base, attr)
		}
	}
	return nil
}

func protoValues(msg []byte, field protowire.Number) func(func([]byte) bool) {
	return func(yield func([]byte) bool) {
		for len(msg) > 0 {
			num, typ, n := protowire.ConsumeTag(msg)
			if n < 0 {
				return
			}
			msg = msg[n:]
			if typ == protowire.BytesType && num == field {
				value, size := protowire.ConsumeBytes(msg)
				if size < 0 || !yield(value) {
					return
				}
				msg = msg[size:]
				continue
			}
			size := protowire.ConsumeFieldValue(num, typ, msg)
			if size < 0 {
				return
			}
			msg = msg[size:]
		}
	}
}
