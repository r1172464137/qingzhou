package client

import (
	"cmp"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"syscall"
)

// Refusal is the answer of a panel that does not do what it is asked. Msg is
// part of the protocol: the same in every version, to be compared but not
// shown. Error is for the person who has to do something about it.
type Refusal struct {
	Msg    string `json:"-"`
	Reason string `json:"reason"` // which one, where Msg stands for several
}

func (r *Refusal) Error() string {
	said := cmp.Or(r.Reason, r.Msg)
	if text, ok := refusals[strings.ToLower(said)]; ok {
		return text
	}
	var port, from, to int
	if n, _ := fmt.Sscanf(said, "port %d out of allowed range %d-%d", &port, &from, &to); n == 3 {
		return fmt.Sprintf("端口 %d 不在分享允许的范围 %d-%d 内，请换一个端口", port, from, to)
	}
	return "对方面板返回：" + said
}

const (
	unknownToken = "对方面板不认识这个 Token，可能没有复制完整，或者分享已被删除，请向提供方重新要一次"
	redirected   = "这个地址会跳转到别处，请填写跳转之后的地址，多半是 https:// 开头的那个"
)

// refusals says what panels, old and new, answer in English.
var refusals = map[string]string{
	"invalid token":                             unknownToken,
	"invalid authorization format":              unknownToken,
	"unauthorized":                              unknownToken,
	"invalid method":                            redirected,
	"missing authorization header":              redirected,
	"ip not allowed":                            "这个分享只允许指定的 IP 使用，请提供方把本面板的公网 IP 加到「允许的API IP」",
	"unable to determine client ip":             "对方面板看不到本面板的 IP，请提供方检查反向代理的设置，或清空「允许的API IP」",
	"domain not allowed":                        "这个分享只允许指定的面板使用，请提供方把本面板的「面板域名」（系统设置 → 基本）加到「允许的域名」",
	"domain verification required":              "这个分享只允许指定的面板使用，请先在 系统设置 → 基本 填写本面板的「面板域名」",
	"share is disabled":                         "分享已停用，请联系提供方",
	"share expired":                             "分享已过期，请提供方延长有效期",
	"share traffic limit exceeded":              "分享的流量已用完，请提供方重置流量或提高上限",
	"share is unavailable":                      "分享已停用或已过期，请联系提供方",
	"share is inactive, expired, or over quota": "分享已停用、已过期或流量已用完，请联系提供方",
	"node not found":                            "对方面板上已经没有这台服务器，请联系提供方",
	"no available port":                         "分享的端口范围里没有空闲端口了，请提供方扩大范围",
	"port out of range":                         "端口不在分享允许的范围内，请换一个端口",
	"port already in use":                       "端口在对方的服务器上已被占用，请换一个端口",
	"runtime release is pending":                "对方面板还在清理上一次的配置，请稍后再试",
	"node did not return diagnosis data":        "对方的服务器没有返回诊断结果，请稍后再试",
}

// unreachable says why there is no answer at all.
func unreachable(err error) error {
	var timeout net.Error
	var domain *net.DNSError
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("连接对方面板超时，请检查面板地址，以及对方的防火墙是否放行")
	case errors.As(err, &domain):
		return fmt.Errorf("找不到域名 %s，请检查面板地址", domain.Name)
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("对方面板拒绝连接，请检查面板地址和端口，以及对方面板是否在运行")
	case errors.Is(err, http.ErrSchemeMismatch):
		return errors.New("对方面板的这个端口没有启用 HTTPS，请把地址开头改成 http://")
	case errors.As(err, &certificate):
		return fmt.Errorf("对方面板的 HTTPS 证书无效，请提供方检查：%w", certificate.Err)
	default:
		return fmt.Errorf("连不上对方面板，请检查面板地址：%w", err)
	}
}

// notPanel is for answers that do not come from a panel, but from whatever
// else is at the address or stands in front of the panel.
func notPanel(status int) error {
	switch {
	case status >= http.StatusInternalServerError:
		return fmt.Errorf("对方面板暂时打不开（HTTP %d），请稍后再试，或请提供方检查面板是否在运行", status)
	case status == http.StatusUnauthorized, status == http.StatusForbidden, status == http.StatusTooManyRequests:
		return fmt.Errorf("请求被对方面板前面的 CDN 或防火墙拦下（HTTP %d），请提供方放行 /api/v1/federation/ 开头的地址", status)
	default:
		return errors.New("这个地址上没有青舟面板，请填写在浏览器里打开对方面板时用的地址")
	}
}
