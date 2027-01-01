package bootstrap

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// TestReplaceFaceEmbedding 验证人工审核通过后用人脸照片的向量替换档案人脸向量：
// 更新 face_embedding、补记认证时间并轮换生命周期版本，保留证件绑定与证件人像裁剪图。
func TestReplaceFaceEmbedding(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	tenantID := uuid.MustParse(g.cfg.DefaultTenantID)
	caller := &domain.AuthenticatedCaller{TenantID: tenantID}
	portrait := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02, 0x03}
	g.engine.documentEmbedding = []float32{1, 0, 0}
	g.engine.documentPortrait = portrait
	front := archiveTestJPEG(t, 800, 600, 90)
	back := pngBytes()
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "face-embedding-user", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", false, ""); apiErr != nil {
		t.Fatalf("save document: %+v", apiErr)
	}
	before, err := svc.Repos.Profiles.Find(t.Context(), tenantID, "face-embedding-user")
	if err != nil {
		t.Fatal(err)
	}
	newEmbedding := []float32{0, 1, 0}
	g.engine.documentEmbedding = newEmbedding
	if apiErr := svc.ReplaceFaceEmbedding(t.Context(), tenantID, "face-embedding-user", pngBytes()); apiErr != nil {
		t.Fatalf("replace face embedding: %+v", apiErr)
	}
	after, err := svc.Repos.Profiles.Find(t.Context(), tenantID, "face-embedding-user")
	if err != nil {
		t.Fatal(err)
	}
	var stored []float32
	if after.FaceEmbedding == nil || json.Unmarshal([]byte(*after.FaceEmbedding), &stored) != nil {
		t.Fatalf("embedding missing: %v", after.FaceEmbedding)
	}
	if len(stored) != 3 || stored[0] != 0 || stored[1] != 1 {
		t.Fatalf("embedding not replaced: %v", stored)
	}
	if after.FacePortraitBase64 == nil || before.FacePortraitBase64 == nil || *after.FacePortraitBase64 != *before.FacePortraitBase64 {
		t.Fatal("证件人像裁剪图不应被替换")
	}
	if after.Revision() == before.Revision() {
		t.Fatal("替换向量应轮换生命周期版本")
	}
	if after.AuthenticatedAt == nil {
		t.Fatal("人工审核通过后应补记人脸认证时间")
	}
	if after.DocumentDigest == nil || *after.DocumentDigest != *before.DocumentDigest {
		t.Fatal("证件绑定不应变化")
	}
	if apiErr := svc.ReplaceFaceEmbedding(t.Context(), tenantID, "missing-face-user", pngBytes()); apiErr == nil || apiErr.Code != "IDENTITY_NOT_FOUND" {
		t.Fatalf("missing profile: %+v", apiErr)
	}
}
