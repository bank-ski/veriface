package udpay

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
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
	g.db.Model(&LegacyIdentityRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	g.db.Model(&IdentityOperation{}).Where("operation_id = ?", opID).Count(&operations)
	g.db.Model(&IdentityHistory{}).Where("user_id = ?", userID).Count(&histories)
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
	g.db.Model(&LegacyIdentityRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	g.db.Model(&IdentityOperation{}).Where("operation_id = ?", opID).Count(&operations)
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
	g.db.Model(&LegacyIdentityRow{}).Where("external_user_id = ?", userID).Count(&profiles)
	if profiles != 0 {
		t.Fatalf("profile not deleted: %d", profiles)
	}
}
