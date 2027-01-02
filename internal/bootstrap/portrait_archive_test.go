package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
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

// TestManualArchiveDocumentsHTTP 验证人工补建档接受缺背面和重复背面，普通请求仍按原规则退回。
func TestManualArchiveDocumentsHTTP(t *testing.T) {
	g := newIntegration(t)
	g.engine.noFace = true
	front := archiveTestJPEG(t, 640, 480, 90)
	tenant := uuid.MustParse(g.cfg.DefaultTenantID)
	const path = "/api/v2/identities/documents"
	for _, tc := range []struct {
		name         string
		back         []byte
		normalStatus int
		normalCode   string
	}{
		{"no_back", nil, 400, "IDENTITY_DOCUMENT_BACK_REQUIRED"},
		{"duplicate_back", front, 422, "IDENTITY_DOCUMENT_DUPLICATE_SIDES"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]string{"user_id": tc.name, "document_type": "br_rg", "issuing_country": "BR"}
			images := map[string][]byte{"front": front}
			if len(tc.back) > 0 {
				images["back"] = tc.back
			}
			status, body := g.do(t, http.MethodPost, path, buildForm(t, fields, images), nil)
			if status != tc.normalStatus || body["code"] != tc.normalCode {
				t.Fatalf("普通建档未保留校验 HTTP %d %v", status, body["code"])
			}
			headers := map[string]string{"X-Identity-Portrait-Only": "true", "X-Identity-Operation-ID": uuid.NewString()}
			status, body = g.do(t, http.MethodPost, path, buildForm(t, fields, images), headers)
			if status != 201 {
				t.Fatalf("人工补建档 HTTP %d %v", status, body["code"])
			}
			row, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenant, tc.name)
			if err != nil || !row.DocumentBound() || row.AuthenticatedAt != nil || row.FaceEmbedding != nil || *row.DocumentDigest != domain.DocumentDigest("br_rg", front, nil) {
				t.Fatal("人工补建档须按正面绑定证件，保留人脸待认证", err)
			}
			status, replay := g.do(t, http.MethodPost, path, buildForm(t, fields, images), headers)
			if status != 201 || replay["profile_id"] != body["profile_id"] || replay["profile_revision"] != body["profile_revision"] {
				t.Fatal("同操作重试本应回放原档案")
			}
			status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions", map[string]any{
				"user_id": tc.name, "mode": "authenticate", "parent_origin": "https://pay.example.com",
				"callback_host": "http://localhost:" + g.webhookPort(), "face_review_required": true,
			}, nil)
			if status != 201 {
				t.Fatalf("建档后应允许进入人脸采集 HTTP %d %v", status, body["code"])
			}
		})
	}
	if g.engine.extractCalls.Load() != 0 {
		t.Fatal("人工补建档不应调用证件 OCR")
	}
}
