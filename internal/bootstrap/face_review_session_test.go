package bootstrap

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// TestManualReviewSessionSkipsDocumentComparison 验证证件认证走人工审核时：
// 会话携带 face_review_required 时活体通过即进入人工审核，不要求档案有可比对的人像；
// 同一无人像档案在未要求人工审核时仍拒绝认证。
func TestManualReviewSessionSkipsDocumentComparison(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	tenantID := uuid.MustParse(g.cfg.DefaultTenantID)
	caller := &domain.AuthenticatedCaller{TenantID: tenantID}
	front := archiveTestJPEG(t, 800, 600, 90)
	back := pngBytes()
	g.engine.noFace = true
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "manual-face-user", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", true, "529.982.247-25"); apiErr != nil {
		t.Fatalf("save portrait-only fallback: %+v", apiErr)
	}

	// 人工审核会话：活体通过后走 prepare/saved 两阶段，不在采集阶段写认证时间。
	g.webhook.reviewAfter = true
	g.webhook.approved = nil
	g.engine.liveEmbedding = []float32{1, 0, 0, 0, 0, 0, 0, 0}
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/sessions", map[string]any{
		"user_id": "manual-face-user", "mode": "authenticate",
		"parent_origin":        "https://pay.example.com",
		"callback_host":        "http://localhost:" + g.webhookPort(),
		"face_review_required": true,
	}, nil)
	if status != 201 {
		t.Fatalf("manual session: %d %v", status, body)
	}
	embedURL, _ := body["embed_url"].(string)
	token := embedURL[len("https://pay.example.com/identity/face#token="):]
	status, body = g.captureWithChallenge(t, token)
	if status != 200 || body["result"].(map[string]any)["matched"] != true {
		t.Fatalf("manual capture: %d %v", status, body)
	}
	if len(g.webhook.approved) != 2 ||
		g.webhook.approved[0]["enrollment_phase"] != "prepare" ||
		g.webhook.approved[1]["enrollment_phase"] != "saved" {
		t.Fatalf("approved phases: %v", g.webhook.approved)
	}
	row, err := svc.Repos.Profiles.Find(t.Context(), tenantID, "manual-face-user")
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range g.webhook.approved {
		if payload["profile_id"] != row.ID.String() || payload["profile_revision"] != row.Revision() {
			t.Fatal("送审回调缺少档案快照")
		}
	}
	if row.AuthenticatedAt != nil {
		t.Fatal("人工审核会话不应在采集阶段完成认证")
	}

	// 人工审核通过后写入人脸向量并补记认证时间。
	g.engine.documentEmbedding = []float32{0, 1, 0, 0, 0, 0, 0, 0}
	if _, apiErr := svc.ReplaceFaceEmbedding(t.Context(), tenantID, "manual-face-user", pngBytes(), testFaceUpdate(row)); apiErr != nil {
		t.Fatalf("replace face embedding: %+v", apiErr)
	}
	updated, err := svc.Repos.Profiles.Find(t.Context(), tenantID, "manual-face-user")
	if err != nil || updated.AuthenticatedAt == nil || updated.FaceEmbedding == nil {
		t.Fatalf("approved face profile: %+v %v", updated, err)
	}

	// 未要求人工审核的无人像档案仍无法完成人证比对。
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "no-manual-user", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", true, "111.444.777-35"); apiErr != nil {
		t.Fatalf("save second portrait-only fallback: %+v", apiErr)
	}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/sessions", map[string]any{
		"user_id": "no-manual-user", "mode": "authenticate",
		"parent_origin": "https://pay.example.com",
		"callback_host": "http://localhost:" + g.webhookPort(),
	}, nil)
	if status != 201 {
		t.Fatalf("plain session: %d %v", status, body)
	}
	embedURL, _ = body["embed_url"].(string)
	token = embedURL[len("https://pay.example.com/identity/face#token="):]
	status, body = g.captureWithChallenge(t, token)
	if status != http.StatusServiceUnavailable || body["code"] != "FACE_DEMO_UNAVAILABLE" {
		t.Fatalf("plain no-face capture: %d %v", status, body)
	}
}
