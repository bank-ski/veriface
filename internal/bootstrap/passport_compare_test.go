package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"veriface/internal/app"
	"veriface/internal/domain"
	"veriface/internal/infra"
)

func captureWithChallenge(t *testing.T, svc *app.Service, token string) (*app.SessionResponse, *domain.APIError) {
	t.Helper()
	info, apiErr := svc.SessionInfo(t.Context(), token)
	if apiErr != nil {
		t.Fatalf("session-info: %+v", apiErr)
	}
	if info.Challenge == nil {
		t.Fatalf("session 缺少 challenge: %+v", info)
	}
	frames := make([][]byte, info.Challenge.FrameCount)
	contentTypes := make([]string, info.Challenge.FrameCount)
	for i := range frames {
		frames[i] = pngBytes()
		contentTypes[i] = "image/png"
	}
	return svc.Capture(t.Context(), token, info.Challenge.ChallengeID, info.Challenge.Nonce, frames, contentTypes)
}

// TestPassportAuthenticateComparesDocumentEmbedding 钉住护照人脸认证也必须与档案已录入的
// 证件人像向量比对：不匹配返回 IDENTITY_DOCUMENT_FACE_MISMATCH，匹配后才完成认证。
func TestPassportAuthenticateComparesDocumentEmbedding(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	tenantID := uuid.MustParse(g.cfg.DefaultTenantID)
	caller := &domain.AuthenticatedCaller{TenantID: tenantID}
	userID := "passport-face-user"
	if _, apiErr := svc.SaveDocument(t.Context(), caller, userID, "passport", "US",
		pngBytes(), "image/png", nil, "", nil, nil, "", "", false, ""); apiErr != nil {
		t.Fatalf("save passport: %+v", apiErr)
	}

	// 人脸向量与证件人像正交：必须判定人证不符，不能只凭活体通过。
	g.engine.liveEmbedding = []float32{0, 1, 0, 0, 0, 0, 0, 0}
	_, token, apiErr := svc.CreateSession(t.Context(), tenantID, userID, "authenticate", "https://pay.example.com", "", false)
	if apiErr != nil {
		t.Fatalf("create mismatch session: %+v", apiErr)
	}
	response, apiErr := captureWithChallenge(t, svc, token)
	if apiErr != nil {
		t.Fatalf("mismatch capture: %+v", apiErr)
	}
	if response.Result == nil || response.Result.Matched ||
		response.Result.FailureCode != "IDENTITY_DOCUMENT_FACE_MISMATCH" ||
		response.Result.FaceMatch == nil || response.Result.FaceMatch.Passed {
		t.Fatalf("护照人证不符应失败并带比对结果: %+v", response.Result)
	}

	// 人脸向量与证件人像一致：人证比对通过后才完成认证。
	g.engine.liveEmbedding = []float32{1, 0, 0, 0, 0, 0, 0, 0}
	_, token, apiErr = svc.CreateSession(t.Context(), tenantID, userID, "authenticate", "https://pay.example.com", "", false)
	if apiErr != nil {
		t.Fatalf("create match session: %+v", apiErr)
	}
	response, apiErr = captureWithChallenge(t, svc, token)
	if apiErr != nil {
		t.Fatalf("match capture: %+v", apiErr)
	}
	if response.Result == nil || !response.Result.Matched || response.Result.FaceMatch == nil ||
		!response.Result.FaceMatch.Passed || response.Result.FaceMatch.SimilarityScore < 0.99 {
		t.Fatalf("护照人证一致应比对通过: %+v", response.Result)
	}
	row, err := svc.Repos.Profiles.Find(t.Context(), tenantID, userID)
	if err != nil || row.AuthenticatedAt == nil || row.CertifiedFaceCiphertext != nil || row.CertifiedSnapshotsCiphertext != nil {
		t.Fatalf("认证后档案状态不符: %+v %v", row, err)
	}
}

// TestLegacyProfileBackfillsPortraitAndEmbeddingOnAuthenticate 钉住旧档案兼容：
// 旧档案没有新字段时，首次 authenticate 解密旧证件图并提取人像与向量，回填到独立字段后再完成比对。
func TestLegacyProfileBackfillsPortraitAndEmbeddingOnAuthenticate(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	tenantID := uuid.MustParse(g.cfg.DefaultTenantID)
	userID := "legacy-backfill-user"
	now := time.Now().UTC()
	profileID := uuid.New()
	frontEnc, err := infra.SealIDSWValue(g.cfg.EncryptionKey, infra.IDSWScope(tenantID, profileID, "passport"), pngBytes())
	if err != nil {
		t.Fatal(err)
	}
	fieldsEnc, err := infra.SealIDSWValue(g.cfg.EncryptionKey, infra.IDSWScope(tenantID, profileID, "fields"),
		[]byte(`{"document_type":"br_rg","full_name":"LEGACY PERSON","document_number":"1234567890"}`))
	if err != nil {
		t.Fatal(err)
	}
	docType := "br_rg"
	digest := "legacy-digest"
	revision := domain.InitialProfileRevision
	legacyRow := infra.IdentityProfileRow{
		ID: profileID, DeveloperID: tenantID, ExternalUserID: userID,
		DocumentType: &docType, PassportDigest: &digest,
		PassportCiphertext: &frontEnc, PassportFieldsCiphertext: &fieldsEnc,
		LifecycleRevision: &revision, CreatedAt: now,
	}
	if err := g.db.Create(&legacyRow).Error; err != nil {
		t.Fatal(err)
	}
	embedding := []float32{1, 0, 0, 0, 0, 0, 0, 0}
	portrait := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x11, 0x22, 0x33}
	g.engine.documentEmbedding = embedding
	g.engine.documentPortrait = portrait
	g.engine.liveEmbedding = embedding

	_, token, apiErr := svc.CreateSession(t.Context(), tenantID, userID, "authenticate", "https://pay.example.com", "", false)
	if apiErr != nil {
		t.Fatalf("create legacy session: %+v", apiErr)
	}
	response, apiErr := captureWithChallenge(t, svc, token)
	if apiErr != nil {
		t.Fatalf("legacy capture: %+v", apiErr)
	}
	if response.Result == nil || !response.Result.Matched || response.Result.FaceMatch == nil || !response.Result.FaceMatch.Passed {
		t.Fatalf("legacy authenticate result: %+v", response.Result)
	}
	var stored infra.IdentityProfileRow
	if err := g.db.Where("id = ?", profileID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.FacePortraitBase64 == nil || *stored.FacePortraitBase64 != base64.StdEncoding.EncodeToString(portrait) {
		t.Fatalf("旧档案未回填 face_portrait_base64: %v", stored.FacePortraitBase64)
	}
	if stored.FaceEmbedding == nil {
		t.Fatal("旧档案未回填 face_embedding")
	}
	var storedEmbedding []float32
	if err := json.Unmarshal([]byte(*stored.FaceEmbedding), &storedEmbedding); err != nil || len(storedEmbedding) != len(embedding) || storedEmbedding[0] != embedding[0] {
		t.Fatalf("旧档案回填向量不符: %v %v", storedEmbedding, err)
	}
	if !strings.Contains(*stored.FaceEmbedding, "[1,0,0") {
		t.Fatalf("向量应为明文 JSON 数组: %s", *stored.FaceEmbedding)
	}
	if stored.AuthenticatedAt == nil {
		t.Fatal("旧档案认证后应设置 authenticated_at")
	}
	if stored.CertifiedFaceCiphertext != nil || stored.CertifiedSnapshotsCiphertext != nil {
		t.Fatal("回填向量后认证不应再写入认证自拍/抓拍")
	}
	if stored.PassportCiphertext == nil {
		t.Fatal("旧档案原有证件密文应保留兼容")
	}
}
