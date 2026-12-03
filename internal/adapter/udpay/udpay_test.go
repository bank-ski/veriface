package udpay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCryptoRoundtrip(t *testing.T) {
	crypto := NewCrypto("test-encryption-key")
	tenant := uuid.New()
	enc, err := crypto.Encrypt(tenant, "{\"hello\":\"世界\"}")
	if err != nil || enc == "" {
		t.Fatalf("encrypt: %v %q", err, enc)
	}
	plain, err := crypto.Decrypt(tenant, enc)
	if err != nil || plain != `{"hello":"世界"}` {
		t.Fatalf("decrypt: %v %q", err, plain)
	}
	// 不同租户密钥不可互通。
	if _, err := crypto.Decrypt(uuid.New(), enc); err == nil {
		t.Fatal("跨租户解密应失败")
	}
	// 未配置密钥时进程随机（两次加密结果不同）。
	random := NewCrypto("")
	a, _ := random.Encrypt(tenant, "x")
	b, _ := random.Encrypt(tenant, "x")
	if a == b {
		t.Fatal("随机主密钥下两次加密应不同（随机 nonce）")
	}
}

func TestDocumentFieldsHMAC(t *testing.T) {
	got := ComputeDocumentFieldsHMAC("wk", "ik_key", "11111111-1111-1111-1111-111111111111",
		"user-1", "br_rg", []byte("front"), []byte("back"))
	want := ComputeDocumentFieldsHMAC("wk", "ik_key", "11111111-1111-1111-1111-111111111111",
		"user-1", "br_rg", []byte("front"), []byte("back"))
	if got != want || len(got) != 64 {
		t.Fatalf("hmac 不稳定或长度非法: %q", got)
	}
	if ComputeDocumentFieldsHMAC("wk2", "ik_key", "op", "user-1", "br_rg",
		[]byte("front"), nil) == got {
		t.Fatal("参数变化应改变 HMAC")
	}
}

func TestNormalizeDocumentNumber(t *testing.T) {
	cases := map[string]struct {
		want string
		ok   bool
	}{
		"123.456.789-0": {"1234567890", true},
		" ab-12 ":       {"AB12", true},
		" passports 1":  {"PASSPORTS1", true},
		"":              {"", false},
		"---":           {"", false},
		"a b-c/2":       {"", false}, // 斜杠非字母数字
	}
	for input, want := range cases {
		got, ok := NormalizeDocumentNumber(input)
		if ok != want.ok || got != want.want {
			t.Errorf("NormalizeDocumentNumber(%q) = (%q,%v), want (%q,%v)", input, got, ok, want.want, want.ok)
		}
	}
}

func TestValidateUserID(t *testing.T) {
	if got, apiErr := ValidateUserID("  user-1 "); apiErr != nil || got != "user-1" {
		t.Fatalf("合法 ID: %q %v", got, apiErr)
	}
	if _, apiErr := ValidateUserID(""); apiErr == nil {
		t.Fatal("空 ID 应拒绝")
	}
	if _, apiErr := ValidateUserID("a\x01b"); apiErr == nil {
		t.Fatal("控制字符应拒绝")
	}
}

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

func TestValidateLivenessMetadata(t *testing.T) {
	frames := func(phases ...string) []ChallengeMeta {
		out := make([]ChallengeMeta, len(phases))
		for i, phase := range phases {
			out[i] = ChallengeMeta{FrameBase64: "abc", Timestamp: float64(i), Phase: phase}
		}
		return out
	}
	valid := &LivenessMetadata{ChallengeType: "head_turn", ChallengeDirection: "left",
		Frames:         frames("turn_start", "turn1_peak", "turn_return", "turn_start", "turn_peak"),
		StartTimestamp: 1, EndTimestamp: 2}
	if apiErr := ValidateLivenessMetadata(valid); apiErr != nil {
		t.Fatalf("合法元数据被拒: %v", apiErr)
	}
	for name, mutate := range map[string]func(*LivenessMetadata){
		"类型错":   func(m *LivenessMetadata) { m.ChallengeType = "blink" },
		"方向错":   func(m *LivenessMetadata) { m.ChallengeDirection = "up" },
		"帧过少":   func(m *LivenessMetadata) { m.Frames = m.Frames[:4] },
		"帧过多":   func(m *LivenessMetadata) { m.Frames = frames(make([]string, 13)...) },
		"相位非法":  func(m *LivenessMetadata) { m.Frames[0].Phase = "smile" },
		"时间倒置":  func(m *LivenessMetadata) { m.EndTimestamp = 0 },
		"帧内容为空": func(m *LivenessMetadata) { m.Frames[0].FrameBase64 = "" },
	} {
		bad := *valid
		mutate(&bad)
		if apiErr := ValidateLivenessMetadata(&bad); apiErr == nil {
			t.Fatalf("%s 应拒绝", name)
		}
	}
	if apiErr := ValidateLivenessMetadata(nil); apiErr == nil {
		t.Fatal("nil 应拒绝")
	}
}

func TestComputeDocumentFieldsHMACEmptyBack(t *testing.T) {
	front := []byte{0xFF, 0xD8, 0xFF}
	empty := sha256.Sum256(nil)
	expectedMessage := strings.Join([]string{
		"identity-document-fields:v1", "ik_test", "op-1", "u-1", "br_cnh",
		SHA256Hex(front), hex.EncodeToString(empty[:]),
	}, "\x00")
	mac := hmac.New(sha256.New, []byte("webhook-key"))
	_, _ = mac.Write([]byte(expectedMessage))
	want := hex.EncodeToString(mac.Sum(nil))
	if got := ComputeDocumentFieldsHMAC("webhook-key", "ik_test", "op-1", "u-1", "br_cnh", front, nil); got != want {
		t.Fatalf("empty back hmac mismatch: got %s want %s", got, want)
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

func TestIsPrivateOrReserved(t *testing.T) {
	for _, private := range []string{"10.0.0.1", "172.16.0.1", "192.168.0.1", "127.0.0.1",
		"169.254.0.1", "100.64.0.1", "0.0.0.1", "224.0.0.1", "fc00::1", "fe80::1"} {
		if !isPrivateOrReserved(net.ParseIP(private)) {
			t.Errorf("%s 应为私网/保留", private)
		}
	}
	for _, public := range []string{"1.1.1.1", "8.8.8.8", "2606:4700::1111"} {
		if isPrivateOrReserved(net.ParseIP(public)) {
			t.Errorf("%s 应为公网", public)
		}
	}
}

func TestCompareEmbeddings(t *testing.T) {
	a := []float32{1, 0, 0}
	same := []float32{1, 0, 0}
	sim, dist := CompareEmbeddings(a, same)
	if sim != 1 || dist != 0 {
		t.Fatalf("相同向量: %v %v", sim, dist)
	}
	far := []float32{0, 1, 0}
	sim, dist = CompareEmbeddings(a, far)
	if sim != 0 || dist != round4(1.4142135) {
		t.Fatalf("正交向量: %v %v", sim, dist)
	}
	if sim, dist := CompareEmbeddings(a, []float32{1}); sim != 0 || dist < 1e9 {
		t.Fatalf("长度不匹配: %v %v", sim, dist)
	}
}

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
