package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
)

// Which versions of a kernel there are, and which of them the nodes can do with.

// latestFor returns the version to install when the latest is asked for. A
// server without the kernel looks that up itself. For one that has it, "latest"
// is what was the latest then, so the version of today is needed.
func (h *Handler) latestFor(ctx context.Context, nodeID int64, info kernel.Info) (string, error) {
	k, err := h.repo.GetNodeKernelByType(nodeID, info.Type)
	if err != nil || k == nil || k.InstalledVersion == "" {
		return "latest", err
	}
	releases, err := h.kernelReleaseVersions(ctx, info)
	if err != nil {
		return "", err
	}
	newest := newestVersion(releases)
	if newest == "" {
		return "", errors.New("没有正式发布的版本")
	}
	if slices.Contains(strings.Fields(k.InstalledVersion), newest) {
		return k.Version, nil
	}
	return newest, nil
}

// newestVersion is the highest finished one. The list has the order of
// publication, where a fix for an older series may come first.
func newestVersion(releases []kernelVersionItem) string {
	numbers := func(v string) []int {
		var out []int
		for _, part := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(part)
			out = append(out, n)
		}
		return out
	}
	newest := ""
	for _, r := range releases {
		if !r.Prerelease && slices.Compare(numbers(r.Version), numbers(newest)) > 0 {
			newest = r.Version
		}
	}
	return newest
}

// normalizeKernelVersion accepts "latest" or a dotted version, returning ""
// for anything that could inject into a download URL.
func normalizeKernelVersion(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || strings.EqualFold(v, "latest") {
		return "latest"
	}
	for _, c := range v {
		if !(c >= '0' && c <= '9') && c != '.' && c != '-' && !(c >= 'a' && c <= 'z') {
			return ""
		}
	}
	if len(v) > 40 {
		return ""
	}
	return v
}

type kernelVersionItem struct {
	Version     string `json:"version"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"publishedAt,omitempty"`
}

var kernelVersionCache = struct {
	sync.Mutex
	at    map[string]time.Time
	items map[string][]kernelVersionItem
}{at: map[string]time.Time{}, items: map[string][]kernelVersionItem{}}

// kernelReleaseVersions lists recent releases of a kernel from GitHub,
// cached for 30 minutes. Kernels with a pinned list return that list.
func (h *Handler) kernelReleaseVersions(ctx context.Context, info kernel.Info) ([]kernelVersionItem, error) {
	if len(info.Versions) > 0 {
		out := make([]kernelVersionItem, 0, len(info.Versions))
		for _, v := range info.Versions {
			out = append(out, kernelVersionItem{Version: v})
		}
		return out, nil
	}
	if info.ReleaseRepo == "" {
		return nil, nil
	}
	kernelVersionCache.Lock()
	defer kernelVersionCache.Unlock()
	if at, ok := kernelVersionCache.at[info.Type]; ok && time.Since(at) < 30*time.Minute {
		return kernelVersionCache.items[info.Type], nil
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases?per_page=30", releaseAPIBase, info.ReleaseRepo)
	token := githubToken()
	var releases []githubRelease
	var err error
	if enabled, proxy := h.getGithubProxyConfig(); enabled && !isPanelGithubMirror(proxy) && token == "" {
		releases, err = requestKernelReleases(ctx, proxy+"/"+endpoint, "")
	}
	if releases == nil || err != nil {
		releases, err = requestKernelReleases(ctx, endpoint, token)
	}
	if err != nil {
		if cached := kernelVersionCache.items[info.Type]; len(cached) > 0 {
			return cached, nil
		}
		return nil, fmt.Errorf("获取内核版本失败: %w", err)
	}
	out := make([]kernelVersionItem, 0, len(releases))
	for _, r := range releases {
		if r.Draft {
			continue
		}
		v := normalizeKernelVersion(r.TagName)
		if v == "" || v == "latest" {
			continue
		}
		out = append(out, kernelVersionItem{Version: v, Prerelease: r.Prerelease, PublishedAt: r.PublishedAt})
	}
	kernelVersionCache.at[info.Type] = time.Now()
	kernelVersionCache.items[info.Type] = out
	return out, nil
}

func requestKernelReleases(ctx context.Context, endpoint, token string) ([]githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
	}
	return decodeReleases(io.LimitReader(resp.Body, 16<<20))
}

// decodeReleases reads GitHub's release list one release at a time. Releases
// with many assets (sing-box ships dozens per release) can exceed the size
// limit; the releases read before the cut are kept, newest first.
func decodeReleases(r io.Reader) ([]githubRelease, error) {
	dec := json.NewDecoder(r)
	if tok, err := dec.Token(); err != nil {
		return nil, err
	} else if tok != json.Delim('[') {
		return nil, fmt.Errorf("不是版本列表")
	}
	var out []githubRelease
	for dec.More() {
		var rel githubRelease
		if err := dec.Decode(&rel); err != nil {
			if len(out) > 0 {
				return out, nil
			}
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}

func (h *Handler) kernelVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		KernelType string `json:"kernelType"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	info, ok := kernel.Lookup(req.KernelType)
	if !ok || !info.Implemented {
		response.WriteJSON(w, response.ErrDefault("未知内核"))
		return
	}
	items, err := h.kernelReleaseVersions(r.Context(), info)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(items))
}

// versionBelow reports whether a concrete "x.y[.z]" version is older than
// major.minor (or major.minor.patch); "latest" and unparsable versions are not.
func versionBelow(version string, major, minor int, patch ...int) bool {
	parts := strings.SplitN(strings.TrimPrefix(version, "v"), ".", 3)
	if len(parts) < 2 {
		return false
	}
	ma, err1 := strconv.Atoi(parts[0])
	mi, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	if ma != major {
		return ma < major
	}
	if mi != minor {
		return mi < minor
	}
	if len(patch) == 0 {
		return false
	}
	if len(parts) < 3 {
		return patch[0] > 0
	}
	pa, err := strconv.Atoi(parts[2])
	return err == nil && pa < patch[0]
}

// snellMajor returns the protocol major version a Snell binary serves.
func snellMajor(version string) int {
	switch {
	case strings.HasPrefix(version, "4."):
		return 4
	case strings.HasPrefix(version, "6."):
		return 6
	}
	return 5
}

// snellServes reports whether a snell-server version accepts clients of a
// protocol version: 5.x also serves v4, while 6.x serves v6 only.
func snellServes(version string, client int) error {
	major := snellMajor(version)
	switch {
	case major == 6 && client != 6:
		return fmt.Errorf("Snell %s 只接受 v6 客户端：请把入站改成 v6，或安装 Snell 5.0.1", version)
	case client > major:
		return fmt.Errorf("服务器安装的是 Snell %s，不支持 v%d 客户端", version, client)
	}
	return nil
}

// checkKernelVersionFits refuses to install a kernel version that cannot
// serve an existing inbound: a Snell binary older than the protocol version
// the inbound advertises, or a sing-box before 1.14 under inbounds that need
// it (built-in Snell, ACME certificates).
func (h *Handler) checkKernelVersionFits(kernelID int64, kernelType, version string) error {
	rows, err := h.repo.ListNodeInboundsByKernel(kernelID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := validateOutboundIPVersion(kernelType, version, row.OutboundIPStrategy); err != nil {
			return fmt.Errorf("入站 %s：%v", row.Name, err)
		}
		in, err := inboundFromModel(row)
		if err != nil {
			continue
		}
		switch kernelType {
		case kernel.TypeSnell:
			if err := snellServes(version, in.Settings.SnellVersion); err != nil {
				return fmt.Errorf("入站 %s 使用 Snell v%d，不能安装 %s", row.Name, in.Settings.SnellVersion, version)
			}
		case kernel.TypeSingbox:
			if !versionBelow(version, 1, 14) {
				continue
			}
			if in.Protocol == kernel.ProtocolSnell {
				return fmt.Errorf("入站 %s 使用 sing-box 内置 Snell，需要 1.14 及以上", row.Name)
			}
			if in.Security.CertMode == kernel.CertModeACME {
				return fmt.Errorf("入站 %s 自动申请证书，需要 sing-box 1.14 及以上", row.Name)
			}
			for _, id := range outboundTargets(row) {
				if t, err := h.repo.GetNodeInbound(id); err == nil && t != nil && t.Protocol == kernel.ProtocolSnell {
					return fmt.Errorf("入站 %s 经 Snell 节点 %s 出站，需要 sing-box 1.14 及以上", row.Name, t.Name)
				}
			}
		}
	}
	return nil
}
