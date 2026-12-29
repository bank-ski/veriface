package infra

import (
	"context"
	"testing"
)

func TestValidateCallbackHost(t *testing.T) {
	ctx := context.Background()
	if host, apiErr := ValidateCallbackHost(ctx, "http://localhost:9999", ""); apiErr != nil ||
		host.NormalizedOrigin != "http://localhost:9999" {
		t.Fatalf("http localhost 白名单: %v %+v", apiErr, host)
	}
	if host, apiErr := ValidateCallbackHost(ctx, "https://example.com", ""); apiErr != nil ||
		host.NormalizedOrigin != "https://example.com" {
		t.Fatalf("https 公网域名: %v %+v", apiErr, host)
	}
	// IDENTITY_FACE_WEBHOOK_HOST 配置的内网 HTTP 主机：同源放行，其他内网 HTTP 仍拒绝。
	configured := "http://192.168.50.21:1180"
	if host, apiErr := ValidateCallbackHost(ctx, configured, configured); apiErr != nil ||
		host.NormalizedOrigin != configured {
		t.Fatalf("内网 HTTP 配置主机应放行: %v %+v", apiErr, host)
	}
	for _, bad := range []string{
		"https://192.168.1.1", "https://10.0.0.1", "https://127.0.0.1",
		"https://169.254.1.1", "https://100.64.0.1", "https://[fc00::1]",
		"ftp://hooks.example.com", "https://hooks.example.com/path",
		"https://hooks.example.com?q=1", "https://user@hooks.example.com",
		"https://192.168.1.1:8080", "", "http://intranet.example.com",
	} {
		if _, apiErr := ValidateCallbackHost(ctx, bad, ""); apiErr == nil {
			t.Fatalf("%q 应拒绝", bad)
		}
	}
	// 配置主机下的不同内网 HTTP 地址仍拒绝。
	if _, apiErr := ValidateCallbackHost(ctx, "http://192.168.50.22:1180", configured); apiErr == nil {
		t.Fatal("非配置主机的内网 HTTP 应拒绝")
	}
}
