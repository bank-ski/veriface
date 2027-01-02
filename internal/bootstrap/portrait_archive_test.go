package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// TestPortraitOnlyArchiveFallsBackWithoutPortrait 验证人工审核补建档只尝试正面人像门禁：
// 跳过证件识别、字段校验与国家校验；门禁通过保存人像裁剪图与向量，未通过按无人像兜底建档，
// 均按确认证件号做指纹查重。
func TestPortraitOnlyArchiveFallsBackWithoutPortrait(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	front := archiveTestJPEG(t, 800, 600, 90)
	back := pngBytes()
	portrait := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02, 0x03}
	embedding := []float32{0.1, 0.2, 0.3}
	g.engine.fullName = ""
	g.engine.docNumber = ""
	g.engine.birthDate = ""
	g.engine.documentPortrait = portrait
	g.engine.documentEmbedding = embedding
	caller := &domain.AuthenticatedCaller{TenantID: uuid.MustParse(g.cfg.DefaultTenantID)}

	// 国家填错、出生日期/证件号为空也不影响补建档；门禁通过后保存人像与向量。
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "portrait-user", "br_rg", "US",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", true, "529.982.247-25"); apiErr != nil {
		t.Fatalf("portrait-only save: %+v", apiErr)
	}
	if g.engine.extractCalls.Load() != 0 {
		t.Fatalf("portrait-only archive must not call document engine: %d", g.engine.extractCalls.Load())
	}
	row, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "portrait-user")
	if err != nil {
		t.Fatal(err)
	}
	if row.DocumentType == nil || *row.DocumentType != "br_rg" || row.DocumentDigest == nil {
		t.Fatalf("证件绑定未写入: %+v", row)
	}
	if row.FacePortraitBase64 == nil || *row.FacePortraitBase64 != base64.StdEncoding.EncodeToString(portrait) {
		t.Fatalf("人像裁剪图未保存: %v", row.FacePortraitBase64)
	}
	var stored []float32
	if row.FaceEmbedding == nil || json.Unmarshal([]byte(*row.FaceEmbedding), &stored) != nil || len(stored) != 3 || stored[0] != 0.1 {
		t.Fatalf("人脸向量未保存: %v", row.FaceEmbedding)
	}
	wantFingerprint := domain.DocumentNumberFingerprint(svc.Config.APIKeySecret, "52998224725")
	if row.DocumentNumberFingerprint == nil || *row.DocumentNumberFingerprint != wantFingerprint {
		t.Fatalf("确认证件号指纹未写入: %v", row.DocumentNumberFingerprint)
	}

	// 确认证件号相同的另一用户按指纹查重拒绝。
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "portrait-user-2", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", true, "529.982.247-25"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_ALREADY_RECORDED" {
		t.Fatalf("重复证件号应 409: %+v", apiErr)
	}

	// 正面人像门禁不通过：按无人像兜底建档，不保存人像/向量，仍写入确认证件号指纹。
	g.engine.noFace = true
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "portrait-user-3", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", true, "111.444.777-35"); apiErr != nil {
		t.Fatalf("无人像兜底建档失败: %+v", apiErr)
	}
	fallback, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "portrait-user-3")
	if err != nil {
		t.Fatal(err)
	}
	if fallback.DocumentType == nil || *fallback.DocumentType != "br_rg" || fallback.DocumentDigest == nil ||
		fallback.FacePortraitBase64 != nil || fallback.FaceEmbedding != nil {
		t.Fatalf("无人像兜底档案异常: %+v", fallback)
	}
	wantFallbackFingerprint := domain.DocumentNumberFingerprint(svc.Config.APIKeySecret, "11144477735")
	if fallback.DocumentNumberFingerprint == nil || *fallback.DocumentNumberFingerprint != wantFallbackFingerprint {
		t.Fatalf("兜底建档确认证件号指纹未写入: %v", fallback.DocumentNumberFingerprint)
	}
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "portrait-user-4", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", true, "111.444.777-35"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_ALREADY_RECORDED" {
		t.Fatalf("兜底建档重复证件号应 409: %+v", apiErr)
	}
	// 护照无人像同样兜底建档。
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "portrait-user-5", "passport", "BR",
		front, "image/jpeg", nil, "", nil, nil, "", "", true, "AB123456"); apiErr != nil {
		t.Fatalf("护照无人像兜底建档失败: %+v", apiErr)
	}
	if passportRow, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "portrait-user-5"); err != nil ||
		passportRow.DocumentType == nil || *passportRow.DocumentType != "passport" || passportRow.FaceEmbedding != nil {
		t.Fatalf("护照兜底档案异常: %+v %v", passportRow, err)
	}

	// 人脸认证人工审核通过后写入人脸向量并补记认证时间。
	g.engine.documentEmbedding = []float32{0, 1, 0}
	if _, apiErr := svc.ReplaceFaceEmbedding(t.Context(), caller.TenantID, "portrait-user-3", pngBytes(), testFaceUpdate(fallback)); apiErr != nil {
		t.Fatalf("replace face embedding: %+v", apiErr)
	}
	updated, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "portrait-user-3")
	if err != nil {
		t.Fatal(err)
	}
	if updated.FaceEmbedding == nil || json.Unmarshal([]byte(*updated.FaceEmbedding), &stored) != nil || len(stored) != 3 || stored[1] != 1 {
		t.Fatalf("人脸向量未替换: %v", updated.FaceEmbedding)
	}
	if updated.AuthenticatedAt == nil {
		t.Fatal("人工审核通过后应补记人脸认证时间")
	}
	if updated.Revision() == fallback.Revision() {
		t.Fatal("替换向量应轮换生命周期版本")
	}
	if _, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "missing-user"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("不存在的档案应返回 NotFound: %v", err)
	}
}
