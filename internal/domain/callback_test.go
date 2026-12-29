package domain

import (
	"net"
	"testing"
)

func TestValidateSameOrigin(t *testing.T) {
	frontend := "https://pay.example.com"
	if got, apiErr := ValidateSameOrigin("https://pay.example.com", frontend); apiErr != nil || got != "https://pay.example.com" {
		t.Fatalf("同源: %q %v", got, apiErr)
	}
	for _, bad := range []string{"", "https://other.example.com", "http://pay.example.com",
		"https://pay.example.com:8443", "notaurl"} {
		if _, apiErr := ValidateSameOrigin(bad, frontend); apiErr == nil {
			t.Fatalf("%q 应拒绝", bad)
		}
	}
}

func TestRewriteLoopbackCallbackHost(t *testing.T) {
	cases := []struct {
		raw         string
		inContainer bool
		want        string
	}{
		{"http://127.0.0.1:11180", true, "http://host.docker.internal:11180"},
		{"http://localhost:8082", true, "http://host.docker.internal:8082"},
		{"http://[::1]:9000", true, "http://host.docker.internal:9000"},
		{"http://127.0.0.1", true, "http://host.docker.internal"},
		{"https://127.0.0.1:443", true, "https://127.0.0.1:443"},
		{"http://192.168.1.10:11180", true, "http://192.168.1.10:11180"},
		{"http://127.0.0.1:11180", false, "http://127.0.0.1:11180"},
	}
	for _, tc := range cases {
		if got := RewriteLoopbackCallbackHost(tc.raw, tc.inContainer); got != tc.want {
			t.Fatalf("%q inContainer=%v: got %q want %q", tc.raw, tc.inContainer, got, tc.want)
		}
	}
}

func TestIsPrivateOrReserved(t *testing.T) {
	for _, private := range []string{"10.0.0.1", "172.16.0.1", "192.168.0.1", "127.0.0.1",
		"169.254.0.1", "100.64.0.1", "0.0.0.1", "224.0.0.1", "fc00::1", "fe80::1"} {
		if !IsPrivateOrReserved(net.ParseIP(private)) {
			t.Errorf("%s 应为私网/保留", private)
		}
	}
	for _, public := range []string{"1.1.1.1", "8.8.8.8", "2606:4700::1111"} {
		if IsPrivateOrReserved(net.ParseIP(public)) {
			t.Errorf("%s 应为公网", public)
		}
	}
}
