package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestIdentityProfileRevision(t *testing.T) {
	profile := &IdentityProfile{}
	if got := profile.Revision(); got != InitialProfileRevision {
		t.Fatalf("空 revision 应按初始版本: %q", got)
	}
	empty := "  "
	profile.LifecycleRevision = &empty
	if got := profile.Revision(); got != InitialProfileRevision {
		t.Fatalf("空白 revision 应按初始版本: %q", got)
	}
	value := "rev-1"
	profile.LifecycleRevision = &value
	if got := profile.Revision(); got != "rev-1" {
		t.Fatalf("revision = %q", got)
	}
}

func TestIdentityProfileStatus(t *testing.T) {
	docType := "br_rg"
	digest := "digest"
	now := time.Now().UTC()
	t.Run("empty", func(t *testing.T) {
		if got := (&IdentityProfile{}).Status(); got != "empty" {
			t.Fatalf("status = %q", got)
		}
	})
	t.Run("passport_saved", func(t *testing.T) {
		passport := "passport"
		profile := &IdentityProfile{DocumentDigest: &digest, DocumentType: &passport}
		if got := profile.Status(); got != "passport_saved" {
			t.Fatalf("status = %q", got)
		}
	})
	t.Run("document_saved", func(t *testing.T) {
		profile := &IdentityProfile{DocumentDigest: &digest, DocumentType: &docType}
		if got := profile.Status(); got != "document_saved" {
			t.Fatalf("status = %q", got)
		}
		if !profile.DocumentBound() || profile.FaceBound() {
			t.Fatalf("绑定判定不符: doc=%v face=%v", profile.DocumentBound(), profile.FaceBound())
		}
	})
	t.Run("verified", func(t *testing.T) {
		profile := &IdentityProfile{DocumentDigest: &digest, DocumentType: &docType, AuthenticatedAt: &now}
		if got := profile.Status(); got != "verified" {
			t.Fatalf("status = %q", got)
		}
		face := "face"
		profile.CertifiedFaceCiphertext = &face
		if !profile.FaceBound() {
			t.Fatal("认证人脸应算 face_bound")
		}
	})
}

func TestIdentityProfileRequiresDocumentPortrait(t *testing.T) {
	for _, docType := range []string{"cn_resident_id", "br_cin", "br_rg", "br_cnh", "passport", "national_id"} {
		value := docType
		if !(&IdentityProfile{DocumentType: &value}).RequiresDocumentPortrait() {
			t.Fatalf("%s 应做人证比对", docType)
		}
	}
	if (&IdentityProfile{}).RequiresDocumentPortrait() {
		t.Fatal("无证件类型不应做人证比对")
	}
	blank := " "
	if (&IdentityProfile{DocumentType: &blank}).RequiresDocumentPortrait() {
		t.Fatal("空证件类型不应做人证比对")
	}
}

func TestIdentityProfileMatchesDeleteCondition(t *testing.T) {
	id := uuid.New()
	revision := "rev-1"
	row := &IdentityProfile{ID: id, LifecycleRevision: &revision}
	if !row.MatchesDeleteCondition(id, &revision) {
		t.Fatal("未认证且版本匹配应可删")
	}
	if row.MatchesDeleteCondition(uuid.New(), &revision) {
		t.Fatal("档案 ID 不符应拒绝")
	}
	if row.MatchesDeleteCondition(id, nil) {
		t.Fatal("未指定版本时只允许初始版本")
	}
	now := time.Now().UTC()
	authenticated := &IdentityProfile{ID: id, LifecycleRevision: &revision, AuthenticatedAt: &now}
	if authenticated.MatchesDeleteCondition(id, &revision) {
		t.Fatal("已认证档案不可条件删除")
	}
	initial := &IdentityProfile{ID: id}
	if !initial.MatchesDeleteCondition(id, nil) {
		t.Fatal("初始版本档案应可条件删除")
	}
}

func TestCallbackEventRules(t *testing.T) {
	now := time.Now().UTC()
	retention := 30 * 24 * time.Hour
	if !(&CallbackEvent{CreatedAt: now.Add(-time.Hour)}).IsRetained(now, retention) {
		t.Fatal("保留期内应保留")
	}
	if (&CallbackEvent{CreatedAt: now.Add(-31 * 24 * time.Hour)}).IsRetained(now, retention) {
		t.Fatal("超保留期应拒绝")
	}

	lease := now.Add(-time.Second)
	status, failureCode := (&CallbackEvent{Status: "delivering", LeaseExpiresAt: &lease}).EffectiveStatus(now)
	if status != "failed" || failureCode == nil || *failureCode != "IDENTITY_CALLBACK_FAILED" {
		t.Fatalf("租约过期应折算 failed: %s %v", status, failureCode)
	}
	activeLease := now.Add(time.Minute)
	status, failureCode = (&CallbackEvent{Status: "delivering", LeaseExpiresAt: &activeLease}).EffectiveStatus(now)
	if status != "delivering" || failureCode != nil {
		t.Fatalf("有效租约应保持 delivering: %s %v", status, failureCode)
	}
	existing := "X"
	status, failureCode = (&CallbackEvent{Status: "delivered", FailureCode: &existing}).EffectiveStatus(now)
	if status != "delivered" || failureCode == nil || *failureCode != "X" {
		t.Fatalf("非 delivering 状态不应改写: %s %v", status, failureCode)
	}
}
