package socket

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// upgradeHTTP gives up on a connection that answers nothing, not on a slow
// download.
var upgradeHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 30 * time.Second,
}}

// fetchUpgrade puts the program from url beside the running one, as
// binaryPath.new, and keeps a copy of that one as binaryPath.old for going
// back. A file that does not run here is refused: a proxy may answer with a
// page of its own, and a server without an agent can only be repaired by hand.
func fetchUpgrade(url, checksumURL, binaryPath string, progress func(stage string, percent int, message string)) (err error) {
	tmpPath := binaryPath + ".new"
	defer func() {
		if err != nil {
			_ = os.Remove(tmpPath)
		}
	}()

	progress("downloading", 0, "开始下载升级包...")
	fmt.Printf("📦 开始下载升级包: %s\n", url)
	hasher := sha256.New()
	size, err := downloadUpgrade(url, tmpPath, hasher, progress)
	if err != nil {
		return err
	}
	progress("downloading", 100, fmt.Sprintf("下载完成 (%d bytes)", size))

	sum := hex.EncodeToString(hasher.Sum(nil))
	if checksumURL != "" {
		progress("verifying", 0, "校验文件完整性...")
		expected, err := fetchChecksum(checksumURL)
		if err != nil {
			return fmt.Errorf("无法取得校验值: %v", err)
		}
		if expected != "" && !strings.EqualFold(expected, sum) {
			return fmt.Errorf("校验失败: 期望 %s, 实际 %s", expected, sum)
		}
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return fmt.Errorf("设置执行权限失败: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, tmpPath, "-V").CombinedOutput(); err != nil {
		text := []rune(strings.TrimSpace(string(out)))
		return fmt.Errorf("下载的文件不能在这台服务器上运行，没有升级: %v %s", err, string(text[:min(len(text), 200)]))
	}
	progress("verifying", 100, "校验通过")

	running, err := os.ReadFile(binaryPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取当前程序失败: %v", err)
	}
	if now := sha256.Sum256(running); hex.EncodeToString(now[:]) == sum {
		// Going on would replace the backup, the way back, by this version too.
		return errors.New("已经是这个版本，不需要升级")
	}
	progress("installing", 50, "备份旧版本...")
	if err := os.WriteFile(binaryPath+".old", running, 0o755); err != nil {
		return fmt.Errorf("备份当前程序失败: %v", err)
	}
	fmt.Println("📦 旧版本已备份到", binaryPath+".old")
	return nil
}

func downloadUpgrade(url, path string, hasher hash.Hash, progress func(stage string, percent int, message string)) (int64, error) {
	resp, err := upgradeHTTP.Get(url)
	if err != nil {
		return 0, fmt.Errorf("下载升级包失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("下载升级包失败, HTTP状态码: %d", resp.StatusCode)
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return 0, fmt.Errorf("创建临时文件失败: %v", err)
	}
	var done int64
	told := 0
	size, err := io.Copy(io.MultiWriter(out, hasher, writerFunc(func(p []byte) (int, error) {
		done += int64(len(p))
		if resp.ContentLength > 0 {
			if percent := int(done * 100 / resp.ContentLength); percent-told >= 10 {
				told = percent
				progress("downloading", percent, fmt.Sprintf("下载中... %d%%", percent))
			}
		}
		return len(p), nil
	})), resp.Body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, fmt.Errorf("下载升级包失败: %v", err)
	}
	if size == 0 {
		return 0, errors.New("下载的升级包为空")
	}
	return size, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// fetchChecksum returns "" when the release has no checksum file. Its format
// is "<hash>  <filename>" or "<hash>".
func fetchChecksum(url string) (string, error) {
	resp, err := upgradeHTTP.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP 状态码 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(body))
	if len(fields) == 0 {
		return "", errors.New("校验文件是空的")
	}
	return fields[0], nil
}
