package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRateLimiter(t *testing.T) {
	limiter := newRateLimiter(3)
	for i := 0; i < 3; i++ {
		if !limiter.allow("1.2.3.4") {
			t.Fatal("前 3 次应放行")
		}
	}
	if limiter.allow("1.2.3.4") {
		t.Fatal("第 4 次应限流")
	}
	if !limiter.allow("5.6.7.8") {
		t.Fatal("其他 IP 不受影响")
	}
}

func TestCORSAllowRequestIDHeader(t *testing.T) {
	s := &Server{Config: Config{CorsAllowOrigins: []string{"http://127.0.0.1:8081"}}}
	handler := s.withCors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/api/v2/identities/sessions", nil)
	req.Header.Set("Origin", "http://127.0.0.1:8081")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "content-type, x-api-key, x-request-id")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("预检状态码 = %d，期望 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:8081" {
		t.Fatalf("Access-Control-Allow-Origin = %q，期望白名单来源", got)
	}
	allow := strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers"))
	for _, header := range []string{"content-type", "x-api-key", "x-request-id", "x-face-embed-token", "accept-language"} {
		if !strings.Contains(allow, header) {
			t.Fatalf("Access-Control-Allow-Headers = %q，缺少 %s", allow, header)
		}
	}

	disallowed := httptest.NewRequest(http.MethodOptions, "/api/v2/identities/sessions", nil)
	disallowed.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, disallowed)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("非白名单来源不应返回 Access-Control-Allow-Origin，实际 %q", got)
	}
}
