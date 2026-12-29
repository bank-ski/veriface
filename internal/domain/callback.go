package domain

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// allowedHTTPHosts 复刻 C# _AllowedHttpHosts：http 协议仅允许本机/容器内主机。
var allowedHTTPHosts = map[string]bool{
	"localhost": true, "127.0.0.1": true, "::1": true, "host.docker.internal": true,
}

// RewriteLoopbackCallbackHost 在容器运行时把回环回调主机替换为 host.docker.internal：
// 仅处理 http + localhost/127.0.0.1/::1，保留端口；裸机运行不改写。
func RewriteLoopbackCallbackHost(rawCallbackHost string, inContainer bool) string {
	rawCallbackHost = strings.TrimSpace(rawCallbackHost)
	if rawCallbackHost == "" || !inContainer {
		return rawCallbackHost
	}
	parsed, err := url.Parse(rawCallbackHost)
	if err != nil || !strings.EqualFold(parsed.Scheme, "http") {
		return rawCallbackHost
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return rawCallbackHost
	}
	if port := parsed.Port(); port != "" {
		parsed.Host = net.JoinHostPort("host.docker.internal", port)
	} else {
		parsed.Host = "host.docker.internal"
	}
	return parsed.String()
}

// ValidateSameOrigin 复刻 C# UdpayValidation.ValidateSameOrigin：parent_origin 的
// scheme/host/port 必须与配置的 FRONTEND_URL 一致，返回归一化 origin。
func ValidateSameOrigin(parentOrigin, frontendURL string) (string, *APIError) {
	invalid := NewError("IDENTITY_INVALID")
	if strings.TrimSpace(parentOrigin) == "" || len(parentOrigin) > 256 {
		return "", invalid
	}
	origin, err := url.Parse(strings.TrimSpace(parentOrigin))
	if err != nil || !origin.IsAbs() || origin.Host == "" {
		return "", invalid
	}
	frontend, ferr := url.Parse(strings.TrimSpace(frontendURL))
	if ferr != nil || !frontend.IsAbs() || frontend.Host == "" {
		return "", invalid
	}
	if !strings.EqualFold(origin.Scheme, frontend.Scheme) ||
		!strings.EqualFold(origin.Hostname(), frontend.Hostname()) ||
		OriginPort(origin) != OriginPort(frontend) {
		return "", invalid
	}
	return fmt.Sprintf("%s://%s", strings.ToLower(origin.Scheme), strings.ToLower(origin.Host)), nil
}

// SameOrigin 判断候选地址是否与配置的内网回调主机同源（协议+主机+端口）。
func SameOrigin(candidate *url.URL, allowedOrigin string) bool {
	allowedOrigin = strings.TrimSpace(allowedOrigin)
	if allowedOrigin == "" {
		return false
	}
	allowed, err := url.Parse(allowedOrigin)
	if err != nil || !allowed.IsAbs() || allowed.Host == "" {
		return false
	}
	if allowed.User != nil || allowed.RawQuery != "" || allowed.Fragment != "" ||
		(allowed.Path != "" && allowed.Path != "/") {
		return false
	}
	return strings.EqualFold(candidate.Scheme, allowed.Scheme) &&
		strings.EqualFold(candidate.Hostname(), allowed.Hostname()) &&
		OriginPort(candidate) == OriginPort(allowed)
}

// OriginPort 提取显式端口（无端口时按 scheme 默认端口比较）。
func OriginPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// IsPrivateIPv4 仅匹配 RFC1918 私网（10/8、172.16/12、192.168/16）。
func IsPrivateIPv4(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 10 ||
		(v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) ||
		(v4[0] == 192 && v4[1] == 168)
}

// IsPrivateOrReserved 复刻 C# IsPrivateOrReserved（IPv4 私网/CGNAT/保留 + IPv6 ULA/链路本地等）。
func IsPrivateOrReserved(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 10 || v4[0] == 0 || v4[0] == 127 ||
			(v4[0] == 169 && v4[1] == 254) ||
			(v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) ||
			(v4[0] == 192 && v4[1] == 168) ||
			(v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) ||
			v4[0] >= 224
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return true
	}
	// fc00::/7 ULA（Go 标准库无直接判定）。
	ula := ip.To16()
	return len(ula) == 16 && (ula[0]&0xFE) == 0xFC
}

// AllowedLocalHTTPHost 判断 http 回调主机是否在本机/容器内白名单内。
func AllowedLocalHTTPHost(host string) bool {
	return allowedHTTPHosts[strings.ToLower(host)]
}
