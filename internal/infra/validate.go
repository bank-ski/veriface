package infra

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"

	"veriface/internal/app"
	"veriface/internal/domain"
)

// CallbackHostValidator 实现 app.CallbackHostValidator 端口。
type CallbackHostValidator struct{}

// Validate 校验回调主机格式与解析地址。
func (CallbackHostValidator) Validate(ctx context.Context, rawCallbackHost, allowedHTTPOrigin string) (*app.ValidatedCallbackHost, *domain.APIError) {
	return ValidateCallbackHost(ctx, rawCallbackHost, allowedHTTPOrigin)
}

// ValidateCallbackHost 复刻 C# CallbackHostValidator：仅协议+域名+端口（无路径/查询/
// fragment/凭据）；http 仅限本机主机或 IDENTITY_FACE_WEBHOOK_HOST 配置的内网主机；
// DNS 解析后 https 拒绝私网/保留地址（SSRF 守卫）。
// allowedHTTPOrigin 对应 idswyft 的 IDENTITY_FACE_WEBHOOK_HOST：允许其 HTTP 私网回调，
// 且要求解析地址为私网 IPv4/回环。
func ValidateCallbackHost(ctx context.Context, rawCallbackHost, allowedHTTPOrigin string) (*app.ValidatedCallbackHost, *domain.APIError) {
	invalid := domain.NewError("IDENTITY_CALLBACK_HOST_INVALID")
	if strings.TrimSpace(rawCallbackHost) == "" || len(rawCallbackHost) > 256 {
		return nil, invalid
	}
	parsed, err := url.Parse(strings.TrimSpace(rawCallbackHost))
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return nil, invalid
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return nil, invalid
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "http" {
		return nil, invalid
	}
	host := parsed.Hostname()
	localHTTPHost := domain.AllowedLocalHTTPHost(host)
	configuredHTTPHost := scheme == "http" && domain.SameOrigin(parsed, allowedHTTPOrigin)
	if scheme == "http" && !localHTTPHost && !configuredHTTPHost {
		return nil, invalid
	}

	var addresses []net.IP
	if literal := net.ParseIP(host); literal != nil {
		addresses = []net.IP{literal}
	} else {
		ipAddrs, lookupErr := net.DefaultResolver.LookupIPAddr(ctx, host)
		if lookupErr != nil || len(ipAddrs) == 0 {
			return nil, invalid
		}
		for _, addr := range ipAddrs {
			addresses = append(addresses, addr.IP)
		}
	}

	var selected net.IP
	for _, ip := range addresses {
		switch {
		case scheme == "https" && domain.IsPrivateOrReserved(ip):
			return nil, invalid
		case configuredHTTPHost && !localHTTPHost && !domain.IsPrivateIPv4(ip) && !ip.IsLoopback():
			return nil, invalid
		}
		if selected == nil {
			selected = ip
		}
	}

	normalized := fmt.Sprintf("%s://%s", scheme, parsed.Host)
	base, err := url.Parse(normalized)
	if err != nil {
		return nil, invalid
	}
	return &app.ValidatedCallbackHost{NormalizedOrigin: normalized, BaseURL: base, PinnedIP: selected}, nil
}
