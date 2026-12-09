// UDPay 适配层集成测试：UDPAY_TEST_URL（PG DSN，独立库）时启用。
// 引擎与 UDPay 回调均为 httptest 桩；覆盖建档/幂等/HMAC/会话/活体抓拍/双向回调/
// 状态机/删除全链（对应 C# FaceService.Adapter.Udpay.Tests 的 15 条本机用例口径）。
package udpay

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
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
)

type integration struct {
	server  *Server
	db      *gorm.DB
	ts      *httptest.Server
	engine  *engineStub
	webhook *webhookStub
}

// engineStub 是进程内 Engine 假实现：适配器只允许使用项目内 CoreEngine，
// 集成测试不再通过 HTTP 兼容引擎桩验证外部契约。
type engineStub struct {
	// documentEmbedding 是证件人像嵌入；liveEmbedding 是抓拍嵌入（可切换匹配/不匹配）。
	documentEmbedding []float32
	liveEmbedding     []float32
	livenessScore     float64
	livenessPassed    bool
	expired           bool
	fullName          string
	docNumber         string
	noFace            bool
	extractCalls      atomic.Int32
	// lastDocumentFront / lastDocumentBack 是最近一次建档识别收到的图，lastPreviewFront 是最近一次预识别收到的正面。
	lastDocumentFront []byte
	lastDocumentBack  []byte
	lastPreviewFront  []byte
}

func (e *engineStub) ExtractDocument(_ context.Context, documentType string,
	front []byte, _ string, back []byte, _ string) (*DocumentExtractionOutcome, error) {
	e.extractCalls.Add(1)
	e.lastDocumentFront, e.lastDocumentBack = front, back
	out := &DocumentExtractionOutcome{FullName: e.fullName, DocumentNumber: e.docNumber, IsExpired: e.expired}
	if e.noFace {
		out.ErrorCode = "IDENTITY_DOCUMENT_NO_FACE"
		if documentType == "passport" {
			out.ErrorCode = "IDENTITY_PASSPORT_INVALID"
		}
		return out, nil
	}
	out.Success = true
	out.FaceEmbedding = e.documentEmbedding
	return out, nil
}

func (e *engineStub) ExtractPreview(_ context.Context, _ string,
	front []byte, _ string, _ []byte, _ string) (*DocumentPreviewOutcome, error) {
	e.lastPreviewFront = front
	return &DocumentPreviewOutcome{FullName: e.fullName, DocumentNumber: e.docNumber, IsExpired: e.expired}, nil
}

// ExtractFaceEmbedding 返回证件嵌入，模拟直连档案解密参考照后的实时抽取。
func (e *engineStub) ExtractFaceEmbedding(_ context.Context, _ []byte) ([]float32, error) {
	return e.documentEmbedding, nil
}

func (e *engineStub) AnalyzeLiveCapture(_ context.Context, _ []byte, _ string,
	_ *LivenessMetadata) (*LiveCaptureOutcome, error) {
	if len(e.liveEmbedding) == 0 {
		return &LiveCaptureOutcome{Success: false, ErrorCode: "FACE_DEMO_NO_FACE"}, nil
	}
	return &LiveCaptureOutcome{Success: true, LivenessPassed: e.livenessPassed,
		LivenessScore: e.livenessScore, FaceEmbedding: e.liveEmbedding}, nil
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
	if err := db.AutoMigrate(AllModels()...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, index := range PartialIndexes {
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
				AND document_type IS NULL AND document_back_ciphertext IS NULL)
			OR (passport_digest IS NOT NULL AND passport_ciphertext IS NOT NULL
				AND passport_fields_ciphertext IS NOT NULL AND document_type IS NOT NULL)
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
		fullName: "MARIA SOUZA", docNumber: "123.456.789-0",
	}
	webhook := &webhookStub{approveCode: 200}
	webhook.start()
	t.Cleanup(webhook.server.Close)

	cfg := Config{
		DefaultAPIKey:              "ik_" + strings.Repeat("a1", 32),
		DefaultTenantID:            testTenant,
		APIKeySecret:               "test-api-key-secret",
		FaceWebhookKey:             "test-webhook-key",
		EncryptionKey:              "test-encryption-key",
		FrontendURL:                "https://pay.example.com",
		EmbedSessionTTL:            180 * time.Second,
		CallbackLease:              65 * time.Second,
		CallbackTimeout:            10 * time.Second,
		CallbackRetention:          30 * 24 * time.Hour,
		SimilarityThreshold:        0.65,
		EuclideanDistanceThreshold: 0.90,
		LivenessThreshold:          0.50,
		RateLimitPerMinute:         10000,
	}
	server := &Server{
		Config: cfg,
		Auth:   &Authenticator{Config: cfg},
		Service: &Service{DB: db, Crypto: NewCrypto(cfg.EncryptionKey),
			Engine: engine, Webhook: &WebhookClient{Config: cfg}, Config: cfg,
			Profiles: NewLegacyProfiles(db, cfg.EncryptionKey, "", cfg.APIKeySecret)},
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return &integration{server: server, db: db, ts: ts, engine: engine, webhook: webhook}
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
	request.Header.Set("X-API-Key", g.server.Config.DefaultAPIKey)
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

func livenessJSON() string {
	frames := make([]map[string]any, 0, 6)
	for i, phase := range []string{"turn_start", "turn_peak", "turn_return",
		"turn1_start", "turn1_peak", "turn1_return"} {
		frames = append(frames, map[string]any{
			"frame_base64": base64.StdEncoding.EncodeToString(pngBytes()),
			"timestamp":    float64(i), "phase": phase,
		})
	}
	raw, _ := json.Marshal(map[string]any{
		"challenge_type": "head_turn", "challenge_direction": "left",
		"frames": frames, "start_timestamp": 1.0, "end_timestamp": 9.0,
	})
	return string(raw)
}

func TestUdpayIntegrationFlow(t *testing.T) {
	g := newIntegration(t)
	userID := "udpay-user-1"

	// 1. 缺 X-API-Key → 401 AUTH_REQUIRED_API_KEY。
	request, _ := http.NewRequest(http.MethodPost, g.ts.URL+"/api/v2/identities/profile",
		strings.NewReader(`{"user_id":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	response, _ := http.DefaultClient.Do(request)
	if response.StatusCode != 401 {
		t.Fatalf("missing key: %d", response.StatusCode)
	}
	response.Body.Close()

	// 2. 错误 Key → 401 FACE_EMBED_EXPIRED（复刻 C# 兜底码）。
	request, _ = http.NewRequest(http.MethodPost, g.ts.URL+"/api/v2/identities/profile",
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

	// 预识别：只识别不建档，不带 user_id，返回三项固定字段。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents/preview",
		buildForm(t, map[string]string{"document_type": "br_rg", "issuing_country": "BR"},
			map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)}), nil)
	if status != 200 || body["full_name"] != "MARIA SOUZA" || body["document_number"] != "1234567890" {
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
	hmac := ComputeDocumentFieldsHMAC(g.server.Config.FaceWebhookKey,
		g.server.Config.DefaultAPIKey, opID, userID, "br_rg", frontData, backData)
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
	sessionID, _ := body["embed_session_id"].(string)
	// 未采集时结果端点返回 null。
	status, body = g.do(t, http.MethodGet, "/api/v2/identities/sessions/"+sessionID+"/result", nil, nil)
	if status != 200 || body["result"] != nil {
		t.Fatalf("session result before capture: %d %v", status, body)
	}
	captureForm := buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
		map[string]string{"X-Face-Embed-Token": token})
	if status != 200 {
		t.Fatalf("capture: %d %v", status, body)
	}
	result, _ := body["result"].(map[string]any)
	if result == nil || result["matched"] != true {
		t.Fatalf("capture result: %v", body)
	}
	// 采集后结果端点返回同一结果。
	status, body = g.do(t, http.MethodGet, "/api/v2/identities/sessions/"+sessionID+"/result", nil, nil)
	if status != 200 || body["result"].(map[string]any)["matched"] != true {
		t.Fatalf("session result after capture: %d %v", status, body)
	}
	faceMatch, _ := result["face_match"].(map[string]any)
	if faceMatch == nil || faceMatch["similarity_score"] != 1.0 {
		t.Fatalf("face match: %v", faceMatch)
	}

	// 7. 档案/照片/历史。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/profile", map[string]any{"user_id": userID}, nil)
	if status != 200 || body["status"] != "verified" || body["face_bound"] != true {
		t.Fatalf("profile: %d %v", status, body)
	}
	photos, _ := body["photos"].([]any)
	if len(photos) != 4 { // reference + 三相帧
		t.Fatalf("photos: %d", len(photos))
	}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/history", map[string]any{"user_id": userID}, nil)
	if status != 200 {
		t.Fatalf("history: %d %v", status, body)
	}
	records, _ := body["records"].([]any)
	if len(records) != 2 { // document + capture
		t.Fatalf("records: %d", len(records))
	}
	firstRecord, _ := records[0].(map[string]any)
	recordID, _ := firstRecord["record_id"].(string)
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/history/detail",
		map[string]any{"user_id": userID, "record_id": recordID}, nil)
	if status != 200 {
		t.Fatalf("history detail: %d %v", status, body)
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
	captureForm = buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
		map[string]string{"X-Face-Embed-Token": verifyToken})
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
	if photos, _ := g.webhook.approved[0]["photos"].([]any); len(photos) != 3 {
		t.Fatalf("approved 回调应带三张动作帧: %v", g.webhook.approved[0]["photos"])
	}
	if g.webhook.lastAPIKey != g.server.Config.FaceWebhookKey {
		t.Fatalf("回调 X-API-Key 不符: %q", g.webhook.lastAPIKey)
	}
	// 回调状态查询。
	sessionID, _ = body["embed_session_id"].(string)
	status, body = g.do(t, http.MethodGet, "/api/v2/identities/sessions/"+sessionID+"/callback", nil, nil)
	if status != 200 || body["status"] != "delivered" {
		t.Fatalf("callback status: %d %v", status, body)
	}

	// 10. 会话重用 → 409。
	captureForm = buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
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
	captureForm = buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
		map[string]string{"X-Face-Embed-Token": rejectToken})
	if status != 200 || body["result"].(map[string]any)["failure_code"] != "IDENTITY_CALLBACK_FAILED" {
		t.Fatalf("callback failed: %d %v", status, body)
	}
	g.webhook.approveCode = 200

	// 12. 解绑人脸 → 回到 document_saved；再解绑证件 → empty；profile delete 幂等。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/face/unlink", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("face unlink: %d", status)
	}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/profile", map[string]any{"user_id": userID}, nil)
	if status != 200 || body["status"] != "document_saved" || body["face_bound"] != false {
		t.Fatalf("after face unlink: %v", body)
	}
	// If-Match 已认证（曾经）→ 412（当前 face 未绑但档案未认证过？——authenticated_at 已被
	// face unlink 清空，此处分两种：以错误 profile id 断言 412）。
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete",
		map[string]any{"user_id": userID}, map[string]string{"If-Match": `"` + uuid.NewString() + `"`})
	if status != 412 {
		t.Fatalf("if-match mismatch: %d", status)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/documents/unlink", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("documents unlink: %d", status)
	}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/profile", map[string]any{"user_id": userID}, nil)
	if status != 200 || body["status"] != "empty" || body["document_bound"] != false {
		t.Fatalf("after documents unlink: %v", body)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("delete: %d", status)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete", map[string]any{"user_id": userID}, nil)
	if status != 204 {
		t.Fatalf("delete idempotent: %d", status)
	}
	status, _ = g.do(t, http.MethodPost, "/api/v2/identities/profile", map[string]any{"user_id": userID}, nil)
	if status != 404 {
		t.Fatalf("after delete: %d", status)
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
	captureForm = buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
		map[string]string{"X-Face-Embed-Token": mismatchToken})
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
	// 重提交同一令牌：回放结果 + 再次补发 failed。
	captureForm = buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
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
	captureForm = buildForm(t,
		map[string]string{"liveness_metadata": livenessJSON()},
		map[string][]byte{"selfie": pngBytes()})
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/capture", captureForm,
		map[string]string{"X-Face-Embed-Token": enrollToken})
	if status != 200 || body["result"].(map[string]any)["matched"] != true {
		t.Fatalf("enroll capture: %d %v", status, body)
	}
	if len(g.webhook.approved) != 2 ||
		g.webhook.approved[0]["enrollment_phase"] != "prepare" ||
		g.webhook.approved[1]["enrollment_phase"] != "saved" {
		t.Fatalf("approved phases: %v", g.webhook.approved)
	}

	// 15. 健康探针 + JSON 404 兜底。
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

func (g *integration) webhookPort() string {
	return strings.TrimPrefix(strings.TrimPrefix(g.webhook.server.URL, "http://"), "127.0.0.1:")
}

// multipartContentType 由携带 *bytes.Buffer 的请求补 boundary。
func multipartContentType(t *testing.T, g *integration) string {
	t.Helper()
	return "multipart/form-data"
}

var _ = fmt.Sprintf
