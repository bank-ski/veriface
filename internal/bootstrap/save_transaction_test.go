package bootstrap

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/infra"
)

// TestSaveDocumentAtomicAndRevisionRollback 验证 enroll 的原子性、operation 重放和 revision 条件删除。
func TestSaveDocumentAtomicAndRevisionRollback(t *testing.T) {
	g := newIntegration(t)
	userID := "atomic-user"
	opID := uuid.NewString()
	form := func() *formPayload {
		return buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)})
	}
	headers := map[string]string{"X-Identity-Operation-ID": opID}

	if err := g.db.Exec(`CREATE OR REPLACE FUNCTION reject_identity_history() RETURNS trigger
LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic history failure'; END $$`).Error; err != nil {
		t.Fatal(err)
	}
	if err := g.db.Exec(`CREATE TRIGGER reject_identity_history BEFORE INSERT ON public.identity_history
FOR EACH ROW EXECUTE FUNCTION reject_identity_history()`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = g.db.Exec("DROP TRIGGER IF EXISTS reject_identity_history ON public.identity_history").Error
		_ = g.db.Exec("DROP FUNCTION IF EXISTS reject_identity_history()").Error
	})

	// history 写入失败时，profile/operation 也必须随事务回滚。
	status, body := g.do(t, http.MethodPost, "/api/v2/identities/documents", form(), headers)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("history failure status=%d body=%v", status, body)
	}
	var profiles, operations, histories int64
	g.db.Model(&infra.IdentityProfileRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	g.db.Model(&infra.IdentityOperationRow{}).Where("operation_id = ?", opID).Count(&operations)
	g.db.Model(&infra.IdentityHistoryRow{}).Where("user_id = ?", userID).Count(&histories)
	if profiles != 0 || operations != 0 || histories != 0 {
		t.Fatalf("partial write after rollback: profiles=%d operations=%d histories=%d", profiles, operations, histories)
	}

	if err := g.db.Exec("DROP TRIGGER reject_identity_history ON public.identity_history").Error; err != nil {
		t.Fatal(err)
	}

	// 同一 operation 重试：原子写入成功并返回 revision。
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/documents", form(), headers)
	if status != http.StatusCreated {
		t.Fatalf("retry status=%d body=%v", status, body)
	}
	profileID, _ := body["profile_id"].(string)
	revision, _ := body["profile_revision"].(string)
	if profileID == "" || revision == "" {
		t.Fatalf("missing profile id/revision: %v", body)
	}

	// 重放同一 operation：返回首次结果，不新增 profile/history/operation。
	status, replay := g.do(t, http.MethodPost, "/api/v2/identities/documents", form(), headers)
	if status != http.StatusCreated || replay["profile_id"] != profileID || replay["profile_revision"] != revision {
		t.Fatalf("replay mismatch: %d %v", status, replay)
	}
	g.db.Model(&infra.IdentityProfileRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	g.db.Model(&infra.IdentityOperationRow{}).Where("operation_id = ?", opID).Count(&operations)
	if profiles != 1 || operations != 1 {
		t.Fatalf("replay duplicated rows: profiles=%d operations=%d", profiles, operations)
	}

	// 不带 revision 的旧删除语义（只允许初始档案）应被拒绝。
	deleteHeaders := map[string]string{"If-Match": `"` + profileID + `"`}
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete",
		map[string]any{"user_id": userID}, deleteHeaders)
	if status != http.StatusPreconditionFailed {
		t.Fatalf("delete without revision status=%d body=%v", status, body)
	}

	// 带 enroll 返回的 revision 才能回滚本次绑定的档案。
	deleteHeaders["X-Identity-Profile-Revision"] = revision
	status, body = g.do(t, http.MethodPost, "/api/v2/identities/profile/delete",
		map[string]any{"user_id": userID}, deleteHeaders)
	if status != http.StatusNoContent {
		t.Fatalf("delete with revision status=%d body=%v", status, body)
	}
	g.db.Model(&infra.IdentityProfileRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	if profiles != 0 {
		t.Fatalf("profile not deleted: %d", profiles)
	}
}

type documentResult struct {
	status int
	body   map[string]any
	err    error
}

// postDocumentRaw 供并发用例使用：不调用 t.Fatal，避免在 goroutine 中提前退出。
func postDocumentRaw(g *integration, userID, operationID string, form *formPayload) documentResult {
	request, err := http.NewRequest(http.MethodPost, g.ts.URL+"/api/v2/identities/documents", form.body)
	if err != nil {
		return documentResult{err: err}
	}
	request.Header.Set("X-API-Key", g.cfg.DefaultAPIKey)
	request.Header.Set("Content-Type", form.contentType)
	request.Header.Set("X-Identity-Operation-ID", operationID)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return documentResult{err: err}
	}
	defer response.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(response.Body).Decode(&body)
	return documentResult{status: response.StatusCode, body: body}
}

func TestConcurrentSameOperationIsIdempotent(t *testing.T) {
	g := newIntegration(t)
	const workers = 10
	userID := "concurrent-same-op"
	opID := uuid.NewString()
	forms := make([]*formPayload, workers)
	for i := range forms {
		forms[i] = buildForm(t, map[string]string{"user_id": userID, "document_type": "br_rg"},
			map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)})
	}
	results := make(chan documentResult, workers)
	var wg sync.WaitGroup
	for _, form := range forms {
		wg.Add(1)
		go func(form *formPayload) {
			defer wg.Done()
			results <- postDocumentRaw(g, userID, opID, form)
		}(form)
	}
	wg.Wait()
	close(results)

	profileID, revision := "", ""
	for result := range results {
		if result.err != nil || result.status != http.StatusCreated {
			t.Fatalf("concurrent same operation: status=%d err=%v body=%v", result.status, result.err, result.body)
		}
		id, _ := result.body["profile_id"].(string)
		rev, _ := result.body["profile_revision"].(string)
		if profileID == "" {
			profileID, revision = id, rev
		}
		if id != profileID || rev != revision {
			t.Fatalf("concurrent responses diverged: %v vs %s/%s", result.body, profileID, revision)
		}
	}
	var profiles, operations, histories int64
	g.db.Model(&infra.IdentityProfileRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	g.db.Model(&infra.IdentityOperationRow{}).Where("operation_id = ?", opID).Count(&operations)
	g.db.Model(&infra.IdentityHistoryRow{}).Where("user_id = ?", userID).Count(&histories)
	if profiles != 1 || operations != 1 || histories != 1 {
		t.Fatalf("concurrent writes duplicated: profiles=%d operations=%d histories=%d", profiles, operations, histories)
	}
}

func TestConcurrentFingerprintOnlyOneWins(t *testing.T) {
	g := newIntegration(t)
	type request struct {
		userID string
		opID   string
		form   *formPayload
	}
	requests := []request{
		{userID: "fingerprint-user-a", opID: uuid.NewString()},
		{userID: "fingerprint-user-b", opID: uuid.NewString()},
	}
	for i := range requests {
		requests[i].form = buildForm(t, map[string]string{"user_id": requests[i].userID, "document_type": "br_rg"},
			map[string][]byte{"front": pngBytes(), "back": append(pngBytes(), 1)})
	}
	results := make(chan documentResult, len(requests))
	var wg sync.WaitGroup
	for _, req := range requests {
		wg.Add(1)
		go func(req request) {
			defer wg.Done()
			results <- postDocumentRaw(g, req.userID, req.opID, req.form)
		}(req)
	}
	wg.Wait()
	close(results)

	statuses := map[int]int{}
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent fingerprint: %v", result.err)
		}
		statuses[result.status]++
	}
	if statuses[http.StatusCreated] != 1 || statuses[http.StatusConflict] != 1 {
		t.Fatalf("concurrent fingerprint statuses: %v", statuses)
	}
	var bound int64
	g.db.Model(&infra.IdentityProfileRow{}).Where("passport_digest IS NOT NULL").Count(&bound)
	if bound != 1 {
		t.Fatalf("fingerprint binding count: %d", bound)
	}
}
