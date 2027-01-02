package bootstrap

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"veriface/internal/app"
	"veriface/internal/domain"
)

type reviewWebhook struct {
	app.Webhook
	t                  *testing.T
	attempts, failures int
	noReview           bool
	photos             []domain.FacePhoto
	target             app.FaceTarget
}

func (w *reviewWebhook) SendApproved(_ context.Context, _ string, _ string, photos []domain.FacePhoto, phase string, target app.FaceTarget) app.WebhookDeliveryResult {
	if phase == "prepare" {
		w.photos, w.target = photos, target
		return app.WebhookDeliveryResult{Accepted: true, HTTPStatus: 200, ReviewAfterEnrollment: !w.noReview}
	}
	w.attempts++
	if phase != "saved" || target.ProfileID == "" || target.Revision == "" || target != w.target || !reflect.DeepEqual(w.photos, photos) {
		w.t.Error("重试改变了抓拍或审核目标")
	}
	if w.attempts <= w.failures {
		return app.WebhookDeliveryResult{HTTPStatus: 503}
	}
	return app.WebhookDeliveryResult{HTTPStatus: 200, Accepted: true}
}

func reviewInit(t *testing.T) (*integration, uuid.UUID) {
	g := newIntegration(t)
	tenant := uuid.MustParse(g.cfg.DefaultTenantID)
	if _, e := g.server.Service.SaveDocument(t.Context(), &domain.AuthenticatedCaller{TenantID: tenant}, "review-test", "br_rg", "BR", archiveTestJPEG(t, 800, 600, 90), "image/jpeg", archiveTestJPEG(t, 640, 480, 90), "image/jpeg", nil, nil, "", "", false, ""); e != nil {
		t.Fatal(e)
	}
	return g, tenant
}

func TestReviewSavedConfirmation(t *testing.T) {
	g, tenant := reviewInit(t)
	s := g.server.Service
	if _, _, err := s.CreateSession(t.Context(), tenant, "review-test", "authenticate", "https://pay.example.com", "", true); err == nil || err.Code != "IDENTITY_CALLBACK_HOST_INVALID" {
		t.Fatal("人工送审必须配置回调")
	}
	for _, tc := range []struct {
		name               string
		failures, attempts int
		noReview, matched  bool
	}{
		{"prepare_not_confirmed", 0, 0, true, false},
		{"saved_twice_failed", 2, 2, false, false},
		{"second_saved_confirmed", 1, 2, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &reviewWebhook{Webhook: s.Webhook, t: t, failures: tc.failures, noReview: tc.noReview}
			s.Webhook = stub
			defer func() { s.Webhook = stub.Webhook }()
			_, token, e := s.CreateSession(t.Context(), tenant, "review-test", "authenticate", "https://pay.example.com", "http://localhost:"+g.webhookPort(), true)
			if e != nil {
				t.Fatal(e)
			}
			status, body := g.captureWithChallenge(t, token)
			if status != 200 || stub.attempts != tc.attempts || body["result"].(map[string]any)["matched"] != tc.matched {
				t.Fatalf("送审结果不符 HTTP %d, saved %d 次", status, stub.attempts)
			}
			info, e := s.SessionInfo(t.Context(), token)
			if e != nil || info.Result == nil || !info.Result.Liveness.Passed || info.Result.Matched != tc.matched || (!tc.matched && info.Result.FailureCode != "IDENTITY_CALLBACK_FAILED") {
				t.Fatal("会话未保存正确的活体及回调结果")
			}
			row, err := s.Repos.Profiles.Find(t.Context(), tenant, "review-test")
			if err != nil || row.AuthenticatedAt != nil {
				t.Fatal("采集阶段不应认证档案")
			}
		})
	}
}

// TestFaceEmbeddingHTTP 确认旧请求不能绕过版本校验，丢失回执的重试不会重复写。
func TestFaceEmbeddingHTTP(t *testing.T) {
	g, tenant := reviewInit(t)
	row, err := g.server.Service.Repos.Profiles.Find(t.Context(), tenant, "review-test")
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"user_id": "review-test"}
	post := func(want int) {
		t.Helper()
		status, body := g.do(t, http.MethodPost, "/api/v2/identities/face/embedding", buildForm(t, fields, map[string][]byte{"image": pngBytes()}), nil)
		if status != want || (want == 412 && body["code"] != "IDENTITY_CHANGED") {
			t.Fatalf("HTTP %d, want %d, code %v", status, want, body["code"])
		}
	}
	post(400)
	fields["profile_id"] = row.ID.String()
	fields["profile_revision"] = row.Revision()
	fields["operation_id"] = uuid.NewString()
	post(204)
	post(204)
	fields["operation_id"] = uuid.NewString()
	post(412)
}

type midChange struct {
	app.Engine
	change func()
}

func (m midChange) ExtractFacePortrait(ctx context.Context, b []byte) ([]float32, []byte, error) {
	m.change()
	return m.Engine.ExtractFacePortrait(ctx, b)
}

func TestReviewRevision(t *testing.T) {
	g, tenant := reviewInit(t)
	s := g.server.Service
	s.Engine = midChange{s.Engine, func() {
		if e := s.Repos.Profiles.DeleteByUser(t.Context(), tenant, "review-test"); e != nil {
			t.Fatal(e)
		}
		if _, e := s.SaveDocument(t.Context(), &domain.AuthenticatedCaller{TenantID: tenant}, "review-test", "br_rg", "BR", archiveTestJPEG(t, 800, 600, 90), "image/jpeg", archiveTestJPEG(t, 640, 480, 90), "image/jpeg", nil, nil, "", "", true, "NEW123"); e != nil {
			t.Fatal(e)
		}
	}}
	prev, err := s.Repos.Profiles.Find(t.Context(), tenant, "review-test")
	if err != nil {
		t.Fatal(err)
	}
	_, e := s.ReplaceFaceEmbedding(t.Context(), tenant, "review-test", pngBytes(), testFaceUpdate(prev))
	r, err := s.Repos.Profiles.Find(t.Context(), tenant, "review-test")
	if err != nil {
		t.Fatal(err)
	}
	if e == nil || e.Code != "IDENTITY_CHANGED" || r.AuthenticatedAt != nil {
		t.Error("old embedding write marked new profile authenticated")
	}
}

// 回执写入失败时，向量、认证时间和生命周期版本必须一起回滚。
func TestReviewReceiptRollback(t *testing.T) {
	g, tenant := reviewInit(t)
	svc := g.server.Service
	before, err := svc.Repos.Profiles.Find(t.Context(), tenant, "review-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.db.Exec("ALTER TABLE public.identity_operations ADD CONSTRAINT test_receipt_failure CHECK (false) NOT VALID").Error; err != nil {
		t.Fatal(err)
	}
	g.engine.documentEmbedding = []float32{0, 1, 0}
	if _, e := svc.ReplaceFaceEmbedding(t.Context(), tenant, "review-test", pngBytes(), testFaceUpdate(before)); e == nil || e.Code != "IDENTITY_UNAVAILABLE" {
		t.Fatal("回执失败仍报告写入成功")
	}
	after, err := svc.Repos.Profiles.Find(t.Context(), tenant, "review-test")
	if err != nil || after.AuthenticatedAt != nil || after.Revision() != before.Revision() || !reflect.DeepEqual(before.FaceEmbedding, after.FaceEmbedding) {
		t.Fatal("回执失败后档案未回滚", err)
	}
}

// 两个相同请求同时完成提取时，应只有一条回执，且两个请求返回同一版本。
func TestReviewConcurrentReplay(t *testing.T) {
	g, tenant := reviewInit(t)
	svc := g.server.Service
	row, err := svc.Repos.Profiles.Find(t.Context(), tenant, "review-test")
	if err != nil {
		t.Fatal(err)
	}
	target := testFaceUpdate(row)
	ready := make(chan struct{}, 2)
	proceed := make(chan struct{})
	svc.Engine = midChange{svc.Engine, func() { ready <- struct{}{}; <-proceed }}
	type result struct {
		revision string
		err      *domain.APIError
	}
	results := make(chan result, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for range 2 {
		go func() {
			revision, e := svc.ReplaceFaceEmbedding(ctx, tenant, "review-test", pngBytes(), target)
			results <- result{revision, e}
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			close(proceed)
			t.Fatal("并发请求未进入向量提取")
		}
	}
	close(proceed)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.revision == "" || a.revision != b.revision {
		t.Fatalf("并发重试回执不一致 %v %v", a.err, b.err)
	}
	current, err := svc.Repos.Profiles.Find(ctx, tenant, "review-test")
	if err != nil || current.Revision() != a.revision {
		t.Fatal("回执版本与最终档案不一致", err)
	}
	var count int64
	if err := g.db.Table("public.identity_operations").Where("tenant_id=? AND operation_id=?", tenant, target.OperationID).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("重复写入回执", err)
	}
}
