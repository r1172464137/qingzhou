package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/repo"
)

func (h *Handler) authPeer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			response.WriteJSON(w, response.Err(401, "Missing Authorization header"))
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			response.WriteJSON(w, response.Err(401, "Invalid Authorization format"))
			return
		}

		token := parts[1]
		share, err := h.repo.GetPeerShareByToken(token)
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		if share == nil {
			response.WriteJSON(w, response.Err(401, "Invalid token"))
			return
		}

		if strings.TrimSpace(share.AllowedIPs) != "" {
			clientIP := resolvePeerClientIP(r)
			if clientIP == nil {
				response.WriteJSON(w, response.Err(403, "Unable to determine client IP"))
				return
			}
			if !isPeerIPAllowed(clientIP, share.AllowedIPs) {
				response.WriteJSON(w, response.Err(403, "IP not allowed"))
				return
			}
		}

		if share.AllowedDomains != "" {
			clientDomain := r.Header.Get("X-Panel-Domain")
			if clientDomain == "" {
				response.WriteJSON(w, response.Err(403, "Domain verification required"))
				return
			}
			allowed := false
			domains := strings.Split(share.AllowedDomains, ",")
			for _, d := range domains {
				if strings.TrimSpace(d) == clientDomain {
					allowed = true
					break
				}
			}
			if !allowed {
				response.WriteJSON(w, response.Err(403, "Domain not allowed"))
				return
			}
		}

		if problem := peerShareProblem(share, time.Now()); problem != "" && !isFederationCleanupRequest(r) {
			refusal := response.Err(403, "Share is inactive, expired, or over quota")
			refusal.Data = map[string]string{"reason": problem}
			response.WriteJSON(w, refusal)
			return
		}

		next(w, r)
	}
}

// Revoked allocation privileges must not revoke cleanup privileges. Inspect
// only supported destructive commands, preserving the body for the handler.
func isFederationCleanupRequest(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/api/v1/federation/runtime/release-role":
		return true
	case "/api/v1/federation/runtime/command":
		if r.Body == nil {
			return false
		}
		var copied bytes.Buffer
		original := r.Body
		var request federationRuntimeCommandRequest
		err := json.NewDecoder(io.TeeReader(io.LimitReader(original, 1<<20), &copied)).Decode(&request)
		r.Body = struct {
			io.Reader
			io.Closer
		}{Reader: io.MultiReader(&copied, original), Closer: original}
		if err != nil || !isFederationRuntimeCommandAllowed(request.CommandType) {
			return false
		}
		_, action := federationResourceCommandKind(request.CommandType)
		return action == "delete"
	default:
		return false
	}
}

func (h *Handler) federationConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("Invalid method"))
		return
	}

	token := extractBearerToken(r)
	share, err := h.repo.GetPeerShareByToken(token)
	if err != nil || share == nil {
		response.WriteJSON(w, response.Err(401, "Unauthorized"))
		return
	}

	nodeInfo, err := h.repo.GetNodeBasicInfo(share.NodeID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, "Node not found"))
		return
	}

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"shareId":        share.ID,
		"shareName":      share.Name,
		"nodeId":         share.NodeID,
		"nodeName":       nodeInfo.Name,
		"serverIp":       nodeInfo.ServerIP,
		"status":         nodeInfo.Status,
		"maxBandwidth":   share.MaxBandwidth,
		"currentFlow":    share.CurrentFlow,
		"expiryTime":     share.ExpiryTime,
		"portRangeStart": share.PortRangeStart,
		"portRangeEnd":   share.PortRangeEnd,
		"stoppedTime":    share.StoppedTime,
		"services":       h.shareTotals(share.ID),
	}))
}

func extractBearerToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	parts := strings.Split(authHeader, " ")
	if len(parts) == 2 && parts[0] == "Bearer" {
		return parts[1]
	}
	return ""
}

func isPeerShareFlowExceeded(share *repo.PeerShare) bool {
	if share == nil {
		return false
	}
	if share.MaxBandwidth <= 0 {
		return false
	}
	return share.CurrentFlow >= share.MaxBandwidth
}

func normalizePeerShareAllowedIPs(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}

	parts := strings.Split(raw, ",")
	normalized := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))

	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}

		invalid := fmt.Errorf("「%s」不是 IP 或网段。多个用英文逗号分隔，例如 203.0.113.10, 198.51.100.0/24", item)
		if strings.Contains(item, "/") {
			_, network, err := net.ParseCIDR(item)
			if err != nil {
				return "", invalid
			}
			item = network.String()
		} else {
			ip := parseIPLiteral(item)
			if ip == nil {
				return "", invalid
			}
			item = ip.String()
		}

		if _, exists := seen[item]; exists {
			continue
		}
		seen[item] = struct{}{}
		normalized = append(normalized, item)
	}

	return strings.Join(normalized, ","), nil
}

// resolvePeerClientIP returns the address a request comes from, as far as the
// proxies in front of the panel can vouch for it.
func resolvePeerClientIP(r *http.Request) net.IP {
	if r == nil {
		return nil
	}

	trusted := trustedProxies()
	ip := parseIPLiteral(r.RemoteAddr)
	if trusted(ip) {
		if forwarded := parseForwardedFor(r.Header.Values("X-Forwarded-For"), trusted); forwarded != nil {
			ip = forwarded
		} else if real := parseIPLiteral(r.Header.Get("X-Real-IP")); real != nil {
			ip = real
		}
	}
	if isCloudflareIP(ip) {
		// Cloudflare replaces this header when a client sends it.
		if client := parseIPLiteral(r.Header.Get("CF-Connecting-IP")); client != nil {
			return client
		}
	}
	return ip
}

// parseForwardedFor returns who sent the request to the outermost proxy. Each
// proxy adds the address it was called from at the end, so only the proxies'
// own addresses may be skipped there: what comes before the first other one
// is what the client made up.
func parseForwardedFor(headers []string, trusted func(net.IP) bool) net.IP {
	var ip net.IP
	parts := strings.Split(strings.Join(headers, ","), ",")
	for _, part := range slices.Backward(parts) {
		if next := parseIPLiteral(part); next != nil {
			ip = next
			if !trusted(ip) {
				break
			}
		}
	}
	return ip
}

// cloudflareNetworks are the addresses Cloudflare calls a server from
// (https://www.cloudflare.com/ips/).
var cloudflareNetworks = func() (networks []*net.IPNet) {
	for _, cidr := range []string{
		"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18",
		"108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17",
		"162.158.0.0/15", "104.16.0.0/13", "104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
		"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32",
		"2a06:98c0::/29", "2c0f:f248::/32",
	} {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err)
		}
		networks = append(networks, network)
	}
	return networks
}()

func isCloudflareIP(ip net.IP) bool {
	return ip != nil && slices.ContainsFunc(cloudflareNetworks, func(n *net.IPNet) bool { return n.Contains(ip) })
}

func parseIPLiteral(raw string) net.IP {
	value := strings.Trim(strings.TrimSpace(raw), "\"")
	if value == "" {
		return nil
	}

	if ip := net.ParseIP(value); ip != nil {
		return normalizeIPAddress(ip)
	}

	host, _, err := net.SplitHostPort(value)
	if err != nil {
		return nil
	}

	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		return nil
	}
	return normalizeIPAddress(net.ParseIP(host))
}

func normalizeIPAddress(ip net.IP) net.IP {
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return ip.To16()
}

// ownAddresses are those of this machine; tests replace them.
var ownAddresses = net.InterfaceAddrs

// trustedProxies tells whose X-Forwarded-For counts: a proxy on this machine
// and those QINGZHOU_TRUSTED_PROXIES names. That an address is private says
// nothing, everybody in an office has one. Our images set QINGZHOU_CONTAINER:
// there the container's own networks count too, since the container of the
// pages and a proxy on the host call from them.
func trustedProxies() func(net.IP) bool {
	own, _ := ownAddresses()
	named := os.Getenv("QINGZHOU_TRUSTED_PROXIES")
	container := os.Getenv("QINGZHOU_CONTAINER") == "1"
	return func(ip net.IP) bool {
		return ip != nil && (ip.IsLoopback() || isPeerIPAllowed(ip, named) ||
			slices.ContainsFunc(own, func(addr net.Addr) bool {
				network, ok := addr.(*net.IPNet)
				return ok && (network.IP.Equal(ip) || container && network.Contains(ip))
			}))
	}
}

func isPeerIPAllowed(clientIP net.IP, whitelist string) bool {
	if clientIP == nil {
		return false
	}

	for _, part := range strings.Split(whitelist, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}

		if strings.Contains(entry, "/") {
			_, network, err := net.ParseCIDR(entry)
			if err != nil {
				continue
			}
			if network.Contains(clientIP) {
				return true
			}
			continue
		}

		allowedIP := parseIPLiteral(entry)
		if allowedIP != nil && allowedIP.Equal(clientIP) {
			return true
		}
	}

	return false
}
