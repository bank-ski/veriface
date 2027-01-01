// UDPay 适配层集成测试：UDPAY_TEST_URL（PG DSN，独立库）时启用。
// 引擎与 UDPay 回调均为 httptest 桩；覆盖建档/幂等/HMAC/会话/活体抓拍/双向回调/
// 状态机/删除全链（对应 C# FaceService.Adapter.Udpay.Tests 的 15 条本机用例口径）。
package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"veriface/internal/api"
	"veriface/internal/app"
	"veriface/internal/domain"
	"veriface/internal/infra"
)

type integration struct {
	server  *api.Server
	db      *gorm.DB
	ts      *httptest.Server
	engine  *engineStub
	webhook *webhookStub
	cfg     infra.Config
}

// engineStub 是进程内 Engine 假实现：适配器只允许使用项目内 CoreEngine，
// 集成测试不再通过 HTTP 兼容引擎桩验证外部契约。
type engineStub struct {
	// documentEmbedding 是证件人像嵌入；liveEmbedding 是抓拍嵌入（可切换匹配/不匹配）。
	documentEmbedding []float32
	liveEmbedding     []float32
	livenessScore     float64
	livenessPassed    bool
	actionFailed      bool
	expired           bool
	noFace            bool
	// previewErrorCode / previewExpired 是预识别桩的打回结论：正面人像门禁失败码与证件已过期。
	previewErrorCode   string
	previewExpired     bool
	fullName           string
	docNumber          string
	birthDate          string
	documentPortrait   []byte
	lastIssuingCountry string
	extractCalls       atomic.Int32
	// lastDocumentFront / lastDocumentBack 是最近一次建档识别收到的图，lastPreviewFront 是最近一次预识别收到的正面。
	lastDocumentFront []byte
	lastDocumentBack  []byte
	lastPreviewFront  []byte

	lastCaptureFrames          int
	lastCaptureActions         []string
	lastCaptureFramesPerAction int
	lastCapturePassRatio       float64
}

func (e *engineStub) ExtractDocument(_ context.Context, documentType, issuingCountry string,
	front []byte, _ string, back []byte, _ string) (*domain.DocumentExtractionOutcome, error) {
	e.extractCalls.Add(1)
	e.lastDocumentFront, e.lastDocumentBack = front, back
	e.lastIssuingCountry = issuingCountry
	out := &domain.DocumentExtractionOutcome{FullName: e.fullName, DocumentNumber: e.docNumber, BirthDate: e.birthDate, IsExpired: e.expired}
	if e.noFace {
		out.ErrorCode = "IDENTITY_DOCUMENT_NO_FACE"
		if documentType == "passport" {
			out.ErrorCode = "IDENTITY_PASSPORT_INVALID"
		}
		return out, nil
	}
	out.Success = true
	out.FaceEmbedding = e.documentEmbedding
	out.Portrait = e.documentPortrait
	if len(out.Portrait) == 0 {
		out.Portrait = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	}
	return out, nil
}

func (e *engineStub) ExtractPortraitOnly(_ context.Context, documentType string, _ []byte) (*domain.DocumentExtractionOutcome, error) {
	if e.noFace {
		out := &domain.DocumentExtractionOutcome{ErrorCode: "IDENTITY_DOCUMENT_NO_FACE"}
		if documentType == "passport" {
			out.ErrorCode = "IDENTITY_PASSPORT_INVALID"
		}
		return out, nil
	}
	out := &domain.DocumentExtractionOutcome{Success: true, FaceEmbedding: e.documentEmbedding, Portrait: e.documentPortrait}
	if len(out.Portrait) == 0 {
		out.Portrait = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}
	}
	return out, nil
}

func (e *engineStub) ExtractPreview(_ context.Context, _, _ string,
	front []byte, _ string, _ []byte, _ string) (*domain.DocumentPreviewOutcome, error) {
	e.lastPreviewFront = front
	return &domain.DocumentPreviewOutcome{FullName: e.fullName, IsExpired: e.previewExpired, ErrorCode: e.previewErrorCode}, nil
}

// ExtractFaceEmbedding 返回证件嵌入，模拟直连档案解密参考照后的实时抽取。
func (e *engineStub) ExtractFaceEmbedding(_ context.Context, _ []byte) ([]float32, error) {
	return e.documentEmbedding, nil
}

// ExtractFacePortrait 同时返回证件嵌入与证件人像，模拟旧档案首次比对时的提取结果。
func (e *engineStub) ExtractFacePortrait(_ context.Context, _ []byte) ([]float32, []byte, error) {
	return e.documentEmbedding, e.documentPortrait, nil
}

func (e *engineStub) AnalyzeLiveCapture(_ context.Context, frames [][]byte,
	actions []string, framesPerAction int, actionPassRatio float64) (*domain.LiveCaptureOutcome, error) {
	e.lastCaptureFrames = len(frames)
	e.lastCaptureActions = append([]string(nil), actions...)
	e.lastCaptureFramesPerAction = framesPerAction
	e.lastCapturePassRatio = actionPassRatio
	if len(e.liveEmbedding) == 0 {
		return &domain.LiveCaptureOutcome{Success: false, ErrorCode: "FACE_DEMO_NO_FACE", ActionPassed: true}, nil
	}
	actionPassed := !e.actionFailed
	return &domain.LiveCaptureOutcome{Success: true, LivenessPassed: e.livenessPassed && actionPassed,
		LivenessScore: e.livenessScore, ActionPassed: actionPassed,
		ActionReason: func() string {
			if actionPassed {
				return ""
			}
			return "mismatch:turn_left"
		}(), FaceEmbedding: e.liveEmbedding}, nil
}

// webhookStub 复刻 UDPay face-kyc 回调端点。
type webhookStub struct {
	server         *httptest.Server
	approved       []map[string]any
	failed         []map[string]any
	approveCode    int
	reviewAfter    bool
	failApproveAck bool
	lastAPIKey     string
}

func (w *webhookStub) start() {
	w.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.lastAPIKey = r.Header.Get("X-API-Key")
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		switch {
		case strings.HasSuffix(r.URL.Path, "/approved"):
			w.approved = append(w.approved, payload)
			if w.approveCode != 0 && w.approveCode != 200 {
				rw.WriteHeader(w.approveCode)
				return
			}
			if w.failApproveAck {
				_ = json.NewEncoder(rw).Encode(map[string]any{"code": 500})
				return
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"code": 200, "data": map[string]any{
				"review_after_enrollment": w.reviewAfter}})
		case strings.HasSuffix(r.URL.Path, "/failed"):
			w.failed = append(w.failed, payload)
			_ = json.NewEncoder(rw).Encode(map[string]any{"code": 200})
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
}

func newIntegration(t *testing.T) *integration {
	t.Helper()
	dsn := os.Getenv("UDPAY_TEST_URL")
	if dsn == "" {
		t.Skip("UDPAY_TEST_URL 未设置")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.Exec(`DROP TABLE IF EXISTS public.identity_operations, public.embed_sessions,
		public.identity_history, public.callback_events, public.identity_verifications CASCADE`).Error; err != nil {
		t.Fatalf("drop adapter tables: %v", err)
	}
	if err := db.AutoMigrate(infra.AllModels()...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, index := range infra.PartialIndexes {
		if err := db.Exec(index).Error; err != nil {
			t.Fatalf("partial index: %v", err)
		}
	}
	// 直连 idswyft 档案：测试库建同构表（部署环境该表由 idswyft 迁移创建）。
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS public.identity_profiles (
		id uuid PRIMARY KEY,
		developer_id uuid NOT NULL,
		external_user_id text NOT NULL CHECK (length(external_user_id) BETWEEN 1 AND 256),
		passport_digest text,
		passport_ciphertext text,
		passport_fields_ciphertext text,
		face_portrait_base64 text,
		face_embedding text,
		certified_face_ciphertext text,
		authenticated_at timestamptz,
		created_at timestamptz NOT NULL DEFAULT now(),
		document_type text DEFAULT 'passport',
		document_back_ciphertext text,
		certified_snapshots_ciphertext text,
		lifecycle_revision uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
		document_number_fingerprint text,
		UNIQUE (developer_id, external_user_id),
		CONSTRAINT identity_profiles_document_binding_check CHECK (
			(passport_digest IS NULL AND passport_ciphertext IS NULL AND passport_fields_ciphertext IS NULL
				AND document_type IS NULL AND document_back_ciphertext IS NULL AND face_portrait_base64 IS NULL)
			OR (passport_digest IS NOT NULL AND document_type IS NOT NULL)
		)
	)`).Error; err != nil {
		t.Fatalf("create legacy identity_profiles: %v", err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS identity_profiles_document_number_unique
		ON public.identity_profiles (document_number_fingerprint)
		WHERE document_number_fingerprint IS NOT NULL`).Error; err != nil {
		t.Fatalf("create legacy fingerprint index: %v", err)
	}
	const testTenant = "11111111-2222-3333-4444-555555555555"
	if err := db.Exec(`DELETE FROM public.identity_profiles WHERE developer_id = ?`, testTenant).Error; err != nil {
		t.Fatalf("clean legacy profiles: %v", err)
	}

	engine := &engineStub{
		documentEmbedding: []float32{1, 0, 0, 0, 0, 0, 0, 0},
		liveEmbedding:     []float32{1, 0, 0, 0, 0, 0, 0, 0},
		livenessScore:     0.9, livenessPassed: true,
		fullName: "MARIA SOUZA", docNumber: "123.456.789-0", birthDate: "01/01/1990",
	}
	webhook := &webhookStub{approveCode: 200}
	webhook.start()
	t.Cleanup(webhook.server.Close)

	cfg := infra.Config{
		App: app.Config{
			FaceWebhookKey:             "test-webhook-key",
			FrontendURL:                "https://pay.example.com",
			APIKeySecret:               "test-api-key-secret",
			EmbedSessionTTL:            180 * time.Second,
			CallbackLease:              65 * time.Second,
			CallbackTimeout:            10 * time.Second,
			CallbackRetention:          30 * 24 * time.Hour,
			SimilarityThreshold:        0.65,
			EuclideanDistanceThreshold: 0.90,
			LivenessThreshold:          0.50,
		},
		DefaultAPIKey:      "ik_" + strings.Repeat("a1", 32),
		DefaultTenantID:    testTenant,
		EncryptionKey:      "test-encryption-key",
		RateLimitPerMinute: 10000,
	}
	server := newServer(cfg, &infra.Database{DB: db}, engine, "", "")
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return &integration{server: server, db: db, ts: ts, engine: engine, webhook: webhook, cfg: cfg}
}

func (g *integration) do(t *testing.T, method, path string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var payload io.Reader
	var contentType string
	switch typed := body.(type) {
	case nil:
	case *formPayload:
		payload = typed.body
		contentType = typed.contentType
	case io.Reader:
		payload = typed
	default:
		raw, _ := json.Marshal(typed)
		payload = bytes.NewReader(raw)
		contentType = "application/json"
	}
	request, err := http.NewRequest(method, g.ts.URL+path, payload)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-API-Key", g.cfg.DefaultAPIKey)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return response.StatusCode, parsed
}

func pngBytes() []byte {
	// 1×1 PNG。
	return []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D,
		'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0}
}

// formPayload 是组装好的 multipart 请求体与其 Content-Type（含 boundary）。
type formPayload struct {
	body        *bytes.Buffer
	contentType string
}

func buildForm(t *testing.T, fields map[string]string, files map[string][]byte) *formPayload {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for key, value := range fields {
		_ = writer.WriteField(key, value)
	}
	for key, data := range files {
		// CreateFormFile 默认 octet-stream；readImage 只收 jpeg/png，故显式声明 Content-Type。
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition",
			fmt.Sprintf(`form-data; name="%s"; filename="%s.png"`, key, key))
		header.Set("Content-Type", "image/png")
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &formPayload{body: body, contentType: writer.FormDataContentType()}
}

func buildCaptureForm(t *testing.T, challenge map[string]any, frames [][]byte) *formPayload {
	t.Helper()
	fields := map[string]string{
		"challenge_id": fmt.Sprint(challenge["challenge_id"]),
		"nonce":        fmt.Sprint(challenge["nonce"]),
	}
	return buildFormWithFrames(t, fields, frames)
}

func buildFormWithFrames(t *testing.T, fields map[string]string, frames [][]byte) *formPayload {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for index, data := range frames {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="frames"; filename="frame-%d.png"`, index))
		header.Set("Content-Type", "image/png")
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &formPayload{body: body, contentType: writer.FormDataContentType()}
}

func captureFrames(count int) [][]byte {
	frames := make([][]byte, count)
	for i := range frames {
		frames[i] = pngBytes()
	}
	return frames
}

func (g *integration) sessionChallenge(t *testing.T, token string) map[string]any {
	t.Helper()
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/session-info", nil,
		map[string]string{"X-Face-Embed-Token": token})
	if status != http.StatusOK {
		t.Fatalf("session-info: %d %v", status, body)
	}
	challenge, ok := body["challenge"].(map[string]any)
	if !ok || challenge == nil {
		t.Fatalf("session-info 缺少 challenge: %v", body)
	}
	return challenge
}

func sessionToken(t *testing.T, body map[string]any) string {
	t.Helper()
	embedURL, _ := body["embed_url"].(string)
	index := strings.LastIndex(embedURL, "token=")
	if index < 0 {
		t.Fatalf("embed_url 缺少 token: %v", body)
	}
	return embedURL[index+len("token="):]
}

func (g *integration) captureWithChallenge(t *testing.T, token string) (int, map[string]any) {
	t.Helper()
	challenge := g.sessionChallenge(t, token)
	frameCount := int(challenge["frame_count"].(float64))
	return g.do(t, http.MethodPost, "/api/v2/identities/capture",
		buildCaptureForm(t, challenge, captureFrames(frameCount)),
		map[string]string{"X-Face-Embed-Token": token})
}

func TestUdpayIntegrationFlow(t *testing.T) {
	g := newIntegration(t)
	userID := "udpay-user-1"

	// 1. 缺 X-API-Key → 401 AUTH_REQUIRED_API_KEY。
	request, _ := http.NewRequest(http.MethodPost, g.ts.URL+"/api/v2/identities/sessions",
		strings.NewReader(`{"user_id":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	response, _ := http.DefaultClient.Do(request)
	if response.StatusCode != 401 {
		t.Fatalf("missing key: %d", response.StatusCode)
	}
	response.Body.Close()

	// 2. 错误 Key → 401 FACE_EMBED_EXPIRED（复刻 C# 兜底码）。
	request, _ = http.NewRequest(http.MethodPost, g.ts.URL+"/api/v2/identities/sessions",
		strings.NewReader(`{"user_id":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-API-Key", "ik_wrong")
	response, _ = http.DefaultClient.Do(request)
	if response.StatusCode != 401 {
		t.Fatalf("wrong key: %d", response.StatusCode)
	}
	response.Body.Close()

	// 3. 建档（首建即带操作 ID，供第 4 步重放）：201 + document_saved + 无 document_fields。
	opID := uuid.New().String()
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)}),
		map[string]string{"X-Identity-Operation-ID": opID})
	if status != 201 || body["status"] != "document_saved" || body["document_bound"] != true {
		t.Fatalf("documents: %d %v", status, body)
	}
	if _, has := body["document_fields"]; has {
		t.Fatalf("未带 HMAC 不应回执字段: %v", body)
	}
	profileID, _ := body["profile_id"].(string)
	if profileID == "" {
		t.Fatalf("missing profile_id: %v", body)
	}
	// CPay 的补偿链要求首次建档 profile_id == operation_id，否则本地失败时无法删除远端档案。
	if profileID != opID {
		t.Fatalf("profile_id 应等于 operation_id: %s != %s", profileID, opID)
	}

	// 预识别：只识别姓名与 CPF，不建档，不带 user_id；document_number 固定空字符串。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/preview",
		buildForm(t, map[string]string{"document_type": "br_rg", "issuing_country": "BR"},
			map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)}), nil)
	if status != 200 || body["full_name"] != "MARIA SOUZA" || body["document_number"] != "" {
		t.Fatalf("preview: %d %v", status, body)
	}
	if _, has := body["cpf"]; !has {
		t.Fatalf("preview 必须包含 cpf 键: %v", body)
	}

	// 4. 幂等重放：同操作 ID 无 HMAC → 命中快照并剥离字段（同号不触发去重）。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": pngBytes(), "back": pngBytes()}),
		map[string]string{
			"X-Identity-Operation-ID": opID})
	if status != 201 {
		t.Fatalf("documents with op: %d %v", status, body)
	}
	if _, has := body["document_fields"]; has {
		t.Fatalf("未带 HMAC 的操作仍不应回执字段: %v", body)
	}
	frontData, backData := pngBytes(), append(pngBytes(), 1)
	hmac := domain.ComputeDocumentFieldsHMAC(g.cfg.App.FaceWebhookKey,
		g.cfg.DefaultAPIKey, opID, userID, "br_rg", frontData, backData)
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": frontData, "back": backData}),
		map[string]string{
			"X-Identity-Operation-ID": opID, "X-Identity-Include-Document-Fields": hmac})
	if status != 201 {
		t.Fatalf("documents replay with hmac: %d %v", status, body)
	}
	fields, _ := body["document_fields"].(map[string]any)
	if status != 201 || fields == nil || fields["document_number"] != "1234567890" {
		t.Fatalf("HMAC 重放应回执字段: %v", body)
	}
	// 错误 HMAC → 403。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": frontData, "back": backData}),
		map[string]string{
			"X-Identity-Operation-ID":            uuid.NewString(),
			"X-Identity-Include-Document-Fields": strings.Repeat("0", 64)})
	if status != 403 {
		t.Fatalf("bad hmac: %d", status)
	}
	// 已绑定另一证件号 → 409 IDENTITY_EXISTS（换证件号，避免先触发同号去重）。
	g.engine.docNumber = "987.654.321-0"
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": userID, "document_type": "br_cin"},
			map[string][]byte{"front": frontData, "back": backData}),
		map[string]string{})
	if status != 409 {
		t.Fatalf("identity exists: %d", status)
	}
	// 背面必填缺失 → 400。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": "u2", "document_type": "br_rg"},
			map[string][]byte{"front": frontData}),
		map[string]string{})
	if status != 400 {
		t.Fatalf("back required: %d", status)
	}
	// 其他用户的同号证件 → 409 IDENTITY_DOCUMENT_ALREADY_RECORDED（idswyft 全平台指纹唯一）。
	g.engine.docNumber = "123.456.789-0"
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": "u2", "document_type": "br_rg"},
			map[string][]byte{"front": frontData, "back": backData}),
		map[string]string{})
	if status != 409 {
		t.Fatalf("duplicate document number: %d", status)
	}
	g.engine.docNumber = "987.654.321-0"

	// 5. 会话：parent_origin 不同源 → 400；私有回调主机 → 400。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "authenticate", "parent_origin": "https://evil.example.com"},
		nil)
	if status != 400 {
		t.Fatalf("origin mismatch: %d", status)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "authenticate",
			"parent_origin": "https://pay.example.com", "callback_host": "https://192.168.0.1"}, nil)
	if status != 400 {
		t.Fatalf("private callback: %d", status)
	}
	// verify 未认证 → 409 IDENTITY_NOT_AUTHENTICATED。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "verify", "parent_origin": "https://pay.example.com"}, nil)
	if status != 409 {
		t.Fatalf("verify before auth: %d", status)
	}

	// 6. 抓拍（authenticate、无回调）：人证匹配 → verified + 档案绑定。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "authenticate",
			"parent_origin": "https://pay.example.com"}, nil)
	if status != 201 {
		t.Fatalf("create session: %d %v", status, body)
	}
	embedURL, _ := body["embed_url"].(string)
	token := embedURL[strings.LastIndex(embedURL, "token=")+len("token="):]
	if len(token) != 64 {
		t.Fatalf("embed token: %q", token)
	}
	embedHeaders := map[string]string{"X-Face-Embed-Token": token}
	// 未采集时会话信息返回 result=null 和服务端下发的多步动作挑战。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/session-info", nil, embedHeaders)
	if status != 200 || body["result"] != nil {
		t.Fatalf("session-info before capture: %d %v", status, body)
	}
	challenge, _ := body["challenge"].(map[string]any)
	if challenge == nil {
		t.Fatalf("session-info 缺少 challenge: %v", body)
	}
	actions, _ := challenge["actions"].([]any)
	if len(actions) != 5 || actions[0] != domain.LivenessActionStraight || actions[2] != domain.LivenessActionStraight || actions[4] != domain.LivenessActionStraight ||
		challenge["frames_per_action"] != float64(5) || challenge["frame_count"] != float64(len(actions)*5) ||
		challenge["challenge_id"] == "" || challenge["nonce"] == "" || challenge["expires_at"] == "" {
		t.Fatalf("challenge 契约不符: %v", challenge)
	}
	frameCount := int(challenge["frame_count"].(float64))
	frames := captureFrames(frameCount)
	// 错误 nonce → 409 且不消费挑战。
	wrongNonce := map[string]any{"challenge_id": challenge["challenge_id"], "nonce": "wrong-nonce"}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", buildCaptureForm(t, wrongNonce, frames), embedHeaders)
	if status != 409 || body["code"] != "LIVENESS_CHALLENGE_INVALID" {
		t.Fatalf("wrong nonce: %d %v", status, body)
	}
	// 帧数不匹配 → 422 且不消费挑战。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", buildCaptureForm(t, challenge, frames[:1]), embedHeaders)
	if status != 422 || body["code"] != "LIVENESS_ACTION_MISMATCH" {
		t.Fatalf("wrong frame count: %d %v", status, body)
	}
	if g.engine.lastCaptureFrames != 0 {
		t.Fatalf("挑战校验前不应调用引擎: %d", g.engine.lastCaptureFrames)
	}
	// 正确挑战与有序帧 → 通过并按挑战动作调用引擎。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", buildCaptureForm(t, challenge, frames), embedHeaders)
	if status != 200 {
		t.Fatalf("capture: %d %v", status, body)
	}
	if g.engine.lastCaptureFrames != frameCount || len(g.engine.lastCaptureActions) != len(actions) ||
		g.engine.lastCaptureFramesPerAction != 5 || g.engine.lastCapturePassRatio != 0.5 {
		t.Fatalf("引擎动作挑战参数不符: %d %v %d %v", g.engine.lastCaptureFrames,
			g.engine.lastCaptureActions, g.engine.lastCaptureFramesPerAction, g.engine.lastCapturePassRatio)
	}
	// 会话查询不再下发已消费的 challenge。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/session-info", nil, embedHeaders)
	if status != 200 || body["challenge"] != nil {
		t.Fatalf("session-info after consume: %d %v", status, body)
	}

	result, _ := body["result"].(map[string]any)
	if result == nil || result["matched"] != true {
		t.Fatalf("capture result: %v", body)
	}
	// 采集后会话信息返回同一结果。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/session-info", nil, embedHeaders)
	if status != 200 || body["result"].(map[string]any)["matched"] != true {
		t.Fatalf("session-info after capture: %d %v", status, body)
	}
	faceMatch, _ := result["face_match"].(map[string]any)
	if faceMatch == nil || faceMatch["similarity_score"] != 1.0 {
		t.Fatalf("face match: %v", faceMatch)
	}

	// 7. 档案与历史（通过仓储校验，查询端点已随未使用接口移除）。
	tenantID := uuid.MustParse(g.cfg.DefaultTenantID)
	profileRow, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenantID, userID)
	if err != nil {
		t.Fatal(err)
	}
	if profileRow.Status() != "verified" || !profileRow.FaceBound() || !profileRow.DocumentBound() {
		t.Fatalf("profile row status: %+v", profileRow)
	}
	if profileRow.CertifiedFaceCiphertext != nil || profileRow.CertifiedSnapshotsCiphertext != nil || profileRow.DocumentBackCiphertext != nil {
		t.Fatal("新档案不应保存认证自拍、三相抓拍或证件背面完整照片")
	}
	if embedding, embErr := g.server.Service.Repos.Profiles.OpenFaceEmbedding(profileRow); embErr != nil || len(embedding) == 0 {
		t.Fatalf("档案人脸向量缺失: %v", embErr)
	}
	historyRows, err := g.server.Service.Repos.History.ListByUser(t.Context(), tenantID, userID, nil, 10)
	if err != nil || len(historyRows) != 2 { // 证件 + 采集
		t.Fatalf("history rows: %d %v", len(historyRows), err)
	}

	// 8. 二次 authenticate → 409 IDENTITY_ALREADY_AUTHENTICATED。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "authenticate",
			"parent_origin": "https://pay.example.com"}, nil)
	if status != 409 {
		t.Fatalf("already authenticated: %d", status)
	}

	// 9. verify 会话（带回调）→ approved(prepare 不适用 verify) 无 enrollment_phase + 通过。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "verify",
			"parent_origin": "https://pay.example.com",
			"callback_host": "http://localhost:" + g.webhookPort()}, nil)
	if status != 201 || body["callback_enabled"] != true {
		t.Fatalf("verify session: %d %v", status, body)
	}
	verifyURL, _ := body["embed_url"].(string)
	verifyToken := verifyURL[strings.LastIndex(verifyURL, "token=")+len("token="):]
	status, body = g.captureWithChallenge(t, verifyToken)
	if status != 200 || body["result"].(map[string]any)["matched"] != true {
		t.Fatalf("verify capture: %d %v", status, body)
	}
	if len(g.webhook.approved) != 1 {
		t.Fatalf("verify approved 回调: %d", len(g.webhook.approved))
	}
	if _, has := g.webhook.approved[0]["enrollment_phase"]; has {
		t.Fatalf("verify 回调不应带 enrollment_phase: %v", g.webhook.approved[0])
	}
	// CPay 的 decodeFaceCaptures 要求恰好三张动作帧，reference 不能混入回调。
	photos, _ := g.webhook.approved[0]["photos"].([]any)
	if len(photos) != 3 {
		t.Fatalf("approved 回调应带三张动作帧: %v", g.webhook.approved[0]["photos"])
	}
	firstPhoto, _ := photos[0].(map[string]any)
	peakPhoto, _ := photos[1].(map[string]any)
	lastPhoto, _ := photos[2].(map[string]any)
	if firstPhoto["action"] != "straight" || lastPhoto["action"] != "straight" {
		t.Fatalf("首尾抓拍动作应为 straight: %v", photos)
	}
	if peak := peakPhoto["action"]; peak != "turn_left" && peak != "turn_right" && peak != "mouth_open" {
		t.Fatalf("峰值抓拍应带实际随机动作: %v", photos)
	}
	if g.webhook.lastAPIKey != g.cfg.App.FaceWebhookKey {
		t.Fatalf("回调 X-API-Key 不符: %q", g.webhook.lastAPIKey)
	}
	// 10. 会话重用 → 409。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/capture", buildForm(t, map[string]string{}, nil),
		map[string]string{"X-Face-Embed-Token": verifyToken})
	if status != 409 {
		t.Fatalf("session reused: %d", status)
	}

	// 11. 回调拒绝 → IDENTITY_CALLBACK_FAILED 结果 + 历史失败。
	g.engine.liveEmbedding = []float32{1, 0, 0, 0, 0, 0, 0, 0}
	g.webhook.approveCode = 500
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "verify",
			"parent_origin": "https://pay.example.com",
			"callback_host": "http://localhost:" + g.webhookPort()}, nil)
	if status != 201 {
		t.Fatalf("session 3: %d %v", status, body)
	}
	rejectURL, _ := body["embed_url"].(string)
	rejectToken := rejectURL[strings.LastIndex(rejectURL, "token=")+len("token="):]
	status, body = g.captureWithChallenge(t, rejectToken)
	if status != 200 || body["result"].(map[string]any)["failure_code"] != "IDENTITY_CALLBACK_FAILED" {
		t.Fatalf("callback failed: %d %v", status, body)
	}
	g.webhook.approveCode = 200

	// 12. 解绑人脸 → 回到 document_saved；profile delete 幂等。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/face/unlink", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("face unlink: %d", status)
	}
	unlinked, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenantID, userID)
	if err != nil || unlinked.Status() != "document_saved" || unlinked.FaceBound() {
		t.Fatalf("after face unlink: %+v %v", unlinked, err)
	}
	// 本来无人脸绑定时再次解绑成功且不轮换档案版本，避免无谓让进行中的会话失效。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/face/unlink", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("face unlink without bound face: %d", status)
	}
	unlinkedAgain, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenantID, userID)
	if err != nil || unlinkedAgain.Revision() != unlinked.Revision() {
		t.Fatalf("face unlink without bound face changed revision: %+v %v", unlinkedAgain, err)
	}
	// If-Match 与档案不匹配 → 412。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete",
		map[string]any{"user_id": userID}, map[string]string{"If-Match": `"` + uuid.NewString() + `"`})
	if status != 412 {
		t.Fatalf("if-match mismatch: %d", status)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("delete: %d", status)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("delete idempotent: %d", status)
	}
	if _, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenantID, userID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}

	// 13. authenticate 人证不匹配 → failed 回调 + failed_mismatch 重提交回放。
	mismatchUser := "udpay-user-mismatch"
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": mismatchUser, "document_type": "br_rg"},
			map[string][]byte{"front": frontData, "back": backData}),
		map[string]string{})
	if status != 201 {
		t.Fatalf("mismatch doc: %d", status)
	}
	g.webhook.failed = nil
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": mismatchUser, "mode": "authenticate",
			"parent_origin": "https://pay.example.com",
			"callback_host": "http://localhost:" + g.webhookPort()}, nil)
	if status != 201 {
		t.Fatalf("mismatch session: %d %v", status, body)
	}
	mismatchURL, _ := body["embed_url"].(string)
	mismatchToken := mismatchURL[strings.LastIndex(mismatchURL, "token=")+len("token="):]
	g.engine.liveEmbedding = []float32{0, 1, 0, 0, 0, 0, 0, 0} // 与证件嵌入正交。
	status, body = g.captureWithChallenge(t, mismatchToken)
	if status != 200 {
		t.Fatalf("mismatch capture: %d %v", status, body)
	}
	mismatchResult, _ := body["result"].(map[string]any)
	if mismatchResult == nil || mismatchResult["matched"] != false ||
		mismatchResult["failure_code"] != "IDENTITY_DOCUMENT_FACE_MISMATCH" {
		t.Fatalf("mismatch result: %v", body)
	}
	if len(g.webhook.failed) != 1 || g.webhook.failed[0]["failure_code"] != "IDENTITY_DOCUMENT_FACE_MISMATCH" {
		t.Fatalf("failed webhook: %v", g.webhook.failed)
	}
	// 重提交同一令牌：回放结果 + 再次补发 failed（挑战已消费，不重新校验）。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", buildForm(t, map[string]string{}, nil),
		map[string]string{"X-Face-Embed-Token": mismatchToken})
	if status != 200 || body["result"].(map[string]any)["matched"] != false {
		t.Fatalf("mismatch replay: %d %v", status, body)
	}
	if len(g.webhook.failed) != 2 {
		t.Fatalf("failed replay webhook: %d", len(g.webhook.failed))
	}

	// 14. authenticate + 回调 + review_after_enrollment → prepare + saved 双回调。
	enrollUser := "udpay-user-enroll"
	// idswyft 证件号指纹为全平台唯一：为新用户换一个证件号，避免与前面用户撞 409。
	g.engine.docNumber = "555.666.777-8"
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": enrollUser, "document_type": "br_rg"},
			map[string][]byte{"front": frontData, "back": backData}),
		map[string]string{})
	if status != 201 {
		t.Fatalf("enroll doc: %d", status)
	}
	g.engine.liveEmbedding = []float32{1, 0, 0, 0, 0, 0, 0, 0}
	g.webhook.reviewAfter = true
	g.webhook.approved = nil
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": enrollUser, "mode": "authenticate",
			"parent_origin": "https://pay.example.com",
			"callback_host": "http://localhost:" + g.webhookPort()}, nil)
	if status != 201 {
		t.Fatalf("enroll session: %d %v", status, body)
	}
	enrollURL, _ := body["embed_url"].(string)
	enrollToken := enrollURL[strings.LastIndex(enrollURL, "token=")+len("token="):]
	status, body = g.captureWithChallenge(t, enrollToken)
	if status != 200 || body["result"].(map[string]any)["matched"] != true {
		t.Fatalf("enroll capture: %d %v", status, body)
	}
	if len(g.webhook.approved) != 2 ||
		g.webhook.approved[0]["enrollment_phase"] != "prepare" ||
		g.webhook.approved[1]["enrollment_phase"] != "saved" {
		t.Fatalf("approved phases: %v", g.webhook.approved)
	}

	// 15. 未使用端点已移除（JSON 404）+ 健康探针 + 兜底。
	for _, removed := range []struct{ method, path string }{
		{http.MethodPost, "/api/v2/identities/passport"},
		{http.MethodPost, "/api/v2/identities/profile"},
		{http.MethodPost, "/api/v2/identities/photos"},
		{http.MethodPost, "/api/v2/identities/history"},
		{http.MethodPost, "/api/v2/identities/history/detail"},
		{http.MethodPost, "/api/v2/identities/documents/unlink"},
		{http.MethodGet, "/api/v2/identities/sessions/" + uuid.NewString() + "/callback"},
		{http.MethodGet, "/api/v2/identities/sessions/" + uuid.NewString() + "/result"},
	} {
		status, body = g.do(t, removed.method, removed.path, map[string]any{"user_id": "x"}, nil)
		if status != 404 || body["code"] != "NOT_FOUND" {
			t.Fatalf("removed endpoint %s %s: %d %v", removed.method, removed.path, status, body)
		}
	}
	status, body = g.do(t, http.MethodGet, "/health/live", nil, nil)
	if status != 200 || body["status"] != "live" {
		t.Fatalf("health: %d %v", status, body)
	}
	status, body = g.do(t, http.MethodGet, "/api/v2/identities/nope", nil, nil)
	if status != 404 || body["code"] != "NOT_FOUND" || body["status"] != "error" {
		t.Fatalf("fallback: %d %v", status, body)
	}
	if _, has := body["requestId"]; !has {
		t.Fatalf("错误体缺 requestId: %v", body)
	}
}

// TestUdpayVerifyTicketReuse 钉住只读核验与票据复用：verify 跑一次引擎，enroll 不再推理，
// 票据消费后不可跨用户或重复使用。
func TestUdpayVerifyTicketReuse(t *testing.T) {
	g := newIntegration(t)
	userID := "verify-user-" + uuid.NewString()
	files := map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)}
	form := func() *formPayload {
		return buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"}, files)
	}
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/documents/verify", form(), nil)
	if status != http.StatusOK {
		t.Fatalf("verify: %d %v", status, body)
	}
	ticket, _ := body["verification_id"].(string)
	if ticket == "" || g.engine.extractCalls.Load() != 1 {
		t.Fatalf("verify ticket=%q extract=%d", ticket, g.engine.extractCalls.Load())
	}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", form(),
		map[string]string{"X-Identity-Verification-ID": ticket})
	if status != http.StatusCreated || body["status"] != "document_saved" {
		t.Fatalf("enroll: %d %v", status, body)
	}
	if g.engine.extractCalls.Load() != 1 {
		t.Fatalf("enroll re-ran extraction: %d", g.engine.extractCalls.Load())
	}
	// 票据已消费：换用户重放必须拒绝。
	otherUser := "verify-user-" + uuid.NewString()
	reuse := buildForm(t, map[string]string{"user_id": otherUser, "document_type": "br_rg"}, files)
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", reuse,
		map[string]string{"X-Identity-Verification-ID": ticket})
	if status != http.StatusConflict || body["code"] != "IDENTITY_VERIFICATION_INVALID" {
		t.Fatalf("reused ticket: %d %v", status, body)
	}
	// 未知票据同样拒绝。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", form(),
		map[string]string{"X-Identity-Verification-ID": uuid.NewString()})
	if status != http.StatusConflict || body["code"] != "IDENTITY_VERIFICATION_INVALID" {
		t.Fatalf("unknown ticket: %d %v", status, body)
	}
}

// TestUdpayPortraitGateAndExpiryRejections 钉住正面人像门禁与有效期的端到端打回：
// 预识别、只读核验与建档在引擎报告正面无清晰人像或证件已过期时返回 422 与错误目录文案，
// 打回不签发票据、不落档案。
func TestUdpayPortraitGateAndExpiryRejections(t *testing.T) {
	g := newIntegration(t)
	userID := "gate-user-" + uuid.NewString()
	back := append(pngBytes(), 1)
	previewForm := func(docType string, files map[string][]byte) *formPayload {
		return buildForm(t, map[string]string{"document_type": docType, "issuing_country": "BR"}, files)
	}
	documentForm := func(docType string, files map[string][]byte) *formPayload {
		return buildForm(t, map[string]string{"user_id": userID, "document_type": docType}, files)
	}
	expectReject := func(step string, status int, body map[string]any, code, message string) {
		t.Helper()
		if status != http.StatusUnprocessableEntity || body["code"] != code || body["message"] != message ||
			body["status"] != "error" {
			t.Fatalf("%s: %d %v", step, status, body)
		}
	}
	sides := map[string][]byte{"front": pngBytes(), "back": back}
	frontOnly := map[string][]byte{"front": pngBytes()}

	const (
		noFaceMessage     = "证件照片不清晰或者照片前后顺序相反，请重新上传。"
		lowQualityMessage = "证件人像不清晰（模糊、反光或过小），请重新拍摄清晰、无反光遮挡的证件人像面。"
		expiredMessage    = "该身份证已过期。"
		passportInvalid   = "请上传完整清晰的护照资料页，确保机读码有效且能识别人像。"
		passportExpired   = "护照已过期，请上传有效护照。"
	)

	// 预识别：正面无清晰人像 → 422，不回填字段。
	g.engine.previewErrorCode = "IDENTITY_DOCUMENT_NO_FACE"
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/documents/preview", previewForm("br_rg", sides), nil)
	expectReject("preview no face", status, body, "IDENTITY_DOCUMENT_NO_FACE", noFaceMessage)
	g.engine.previewErrorCode = "IDENTITY_DOCUMENT_LOW_QUALITY"
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/preview", previewForm("br_rg", sides), nil)
	expectReject("preview low quality", status, body, "IDENTITY_DOCUMENT_LOW_QUALITY", lowQualityMessage)

	// 预识别：识别出有效期且已过期 → 422，护照使用独立的护照错误码。
	g.engine.previewErrorCode, g.engine.previewExpired = "", true
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/preview", previewForm("br_rg", sides), nil)
	expectReject("preview expired", status, body, "IDENTITY_DOCUMENT_EXPIRED", expiredMessage)
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/preview", previewForm("passport", frontOnly), nil)
	expectReject("preview passport expired", status, body, "IDENTITY_PASSPORT_EXPIRED", passportExpired)
	g.engine.previewExpired = false

	// 核验与建档：正面无清晰人像 → 422，不签发票据、不落档案；护照使用独立的护照错误码。
	g.engine.noFace = true
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/verify", documentForm("br_rg", sides), nil)
	expectReject("verify no face", status, body, "IDENTITY_DOCUMENT_NO_FACE", noFaceMessage)
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", documentForm("br_rg", sides), nil)
	expectReject("enroll no face", status, body, "IDENTITY_DOCUMENT_NO_FACE", noFaceMessage)
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/verify", documentForm("passport", frontOnly), nil)
	expectReject("verify passport invalid", status, body, "IDENTITY_PASSPORT_INVALID", passportInvalid)
	g.engine.noFace = false

	// 建档：证件已过期 → 422，不落档案。
	g.engine.expired = true
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", documentForm("br_rg", sides), nil)
	expectReject("enroll expired", status, body, "IDENTITY_DOCUMENT_EXPIRED", expiredMessage)
	g.engine.expired = false

	// 以上打回均未落库：同一用户随后可正常建档。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", documentForm("br_rg", sides), nil)
	if status != http.StatusCreated || body["status"] != "document_saved" {
		t.Fatalf("enroll after rejections: %d %v", status, body)
	}
}

func (g *integration) webhookPort() string {
	return strings.TrimPrefix(strings.TrimPrefix(g.webhook.server.URL, "http://"), "127.0.0.1:")
}

// multipartContentType 由携带 *bytes.Buffer 的请求补 boundary。
func multipartContentType(t *testing.T, g *integration) string {
	t.Helper()
	return "multipart/form-data"
}

var _ = fmt.Sprintf

func TestUdpayChallengeExpiredAndActionFailure(t *testing.T) {
	g := newIntegration(t)
	userID := "challenge-user-" + uuid.NewString()
	front, back := pngBytes(), append(pngBytes(), 1)
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/documents",
		buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": front, "back": back}), nil)
	if status != http.StatusCreated {
		t.Fatalf("save document: %d %v", status, body)
	}

	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "authenticate", "parent_origin": "https://pay.example.com"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create session: %d %v", status, body)
	}
	token := sessionToken(t, body)
	embedHeaders := map[string]string{"X-Face-Embed-Token": token}
	challenge := g.sessionChallenge(t, token)
	past := time.Now().UTC().Add(-time.Minute)
	if err := g.db.Model(&infra.EmbedSessionRow{}).
		Where("challenge_id = ?", challenge["challenge_id"]).
		Update("challenge_expires_at", past).Error; err != nil {
		t.Fatal(err)
	}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture",
		buildCaptureForm(t, challenge, captureFrames(int(challenge["frame_count"].(float64)))), embedHeaders)
	if status != 410 || body["code"] != "LIVENESS_CHALLENGE_EXPIRED" {
		t.Fatalf("expired challenge: %d %v", status, body)
	}

	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions",
		map[string]any{"user_id": userID, "mode": "authenticate", "parent_origin": "https://pay.example.com"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create action-fail session: %d %v", status, body)
	}
	actionToken := sessionToken(t, body)
	g.engine.actionFailed = true
	status, body = g.captureWithChallenge(t, actionToken)
	if status != http.StatusOK {
		t.Fatalf("action fail capture: %d %v", status, body)
	}
	result, _ := body["result"].(map[string]any)
	if result == nil || result["matched"] != false || result["failure_code"] != "LIVENESS_ACTION_MISMATCH" {
		t.Fatalf("action fail result: %v", body)
	}
	tenantID := uuid.MustParse(g.cfg.DefaultTenantID)
	profile, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenantID, userID)
	if err != nil || profile.AuthenticatedAt != nil || profile.FaceBound() {
		t.Fatalf("动作失败不应认证档案: %+v %v", profile, err)
	}
}
