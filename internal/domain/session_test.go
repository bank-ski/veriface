package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEmbedSessionEnsureActive(t *testing.T) {
	now := time.Now().UTC()
	session := &EmbedSession{ExpiresAt: now.Add(time.Minute)}
	if apiErr := session.EnsureActive(now); apiErr != nil {
		t.Fatalf("有效会话被拒: %v", apiErr)
	}
	session.ExpiresAt = now
	if apiErr := session.EnsureActive(now); apiErr == nil || apiErr.Code != "FACE_EMBED_EXPIRED" || apiErr.Status != 401 {
		t.Fatalf("过期会话应判 FACE_EMBED_EXPIRED: %v", apiErr)
	}
}

func TestEmbedSessionEnsureCapturable(t *testing.T) {
	now := time.Now().UTC()
	base := &EmbedSession{ExpiresAt: now.Add(time.Minute), Status: "active"}
	for _, tc := range []struct {
		name, status, wantCode string
	}{
		{"active", "active", ""},
		{"failed_mismatch", "failed_mismatch", ""},
		{"completed", "completed", "IDENTITY_SESSION_USED"},
		{"processing", "processing", "FACE_EMBED_BUSY"},
	} {
		session := *base
		session.Status = tc.status
		apiErr := session.EnsureCapturable(now)
		if tc.wantCode == "" {
			if apiErr != nil {
				t.Fatalf("%s: %v", tc.name, apiErr)
			}
		} else if apiErr == nil || apiErr.Code != tc.wantCode {
			t.Fatalf("%s: want %s, got %v", tc.name, tc.wantCode, apiErr)
		}
	}
	expired := *base
	expired.ExpiresAt = now.Add(-time.Second)
	if apiErr := expired.EnsureCapturable(now); apiErr == nil || apiErr.Code != "FACE_EMBED_EXPIRED" {
		t.Fatalf("过期会话应先判过期: %v", apiErr)
	}
}

func TestEmbedSessionIsMismatchReplay(t *testing.T) {
	for _, tc := range []struct {
		status, mode string
		want         bool
	}{
		{"failed_mismatch", "authenticate", true},
		{"failed_mismatch", "verify", false},
		{"active", "authenticate", false},
		{"completed", "authenticate", false},
	} {
		if got := (&EmbedSession{Status: tc.status, Mode: tc.mode}).IsMismatchReplay(); got != tc.want {
			t.Fatalf("%s/%s = %v，want %v", tc.status, tc.mode, got, tc.want)
		}
	}
}

func TestEmbedSessionMatchesProfile(t *testing.T) {
	profileID := uuid.New()
	revision := "rev-1"
	profile := &IdentityProfile{ID: profileID, ExternalUserID: "u1", LifecycleRevision: &revision}
	session := &EmbedSession{ProfileID: profileID, UserID: "u1", ProfileRevisionUUID: "rev-1"}
	if !session.MatchesProfile(profile) || !session.MatchesProfileRevision(profile) {
		t.Fatal("一致会话应匹配")
	}
	otherRevision := &EmbedSession{ProfileID: profileID, UserID: "u1", ProfileRevisionUUID: "rev-0"}
	if otherRevision.MatchesProfileRevision(profile) {
		t.Fatal("版本不符应拒绝")
	}
	otherUser := &EmbedSession{ProfileID: profileID, UserID: "u2", ProfileRevisionUUID: "rev-1"}
	if otherUser.MatchesProfile(profile) {
		t.Fatal("用户不符应拒绝")
	}
	otherID := &EmbedSession{ProfileID: uuid.New(), UserID: "u1", ProfileRevisionUUID: "rev-1"}
	if otherID.MatchesProfile(profile) {
		t.Fatal("档案 ID 不符应拒绝")
	}
	if session.MatchesProfileRevision(nil) || session.MatchesProfile(nil) {
		t.Fatal("nil 档案应拒绝")
	}
}

func TestSessionModeRules(t *testing.T) {
	if apiErr := ValidateSessionMode("authenticate"); apiErr != nil {
		t.Fatalf("authenticate 应合法: %v", apiErr)
	}
	if apiErr := ValidateSessionMode("verify"); apiErr != nil {
		t.Fatalf("verify 应合法: %v", apiErr)
	}
	if apiErr := ValidateSessionMode("other"); apiErr == nil || apiErr.Code != "IDENTITY_INVALID" {
		t.Fatalf("未知模式应拒绝: %v", apiErr)
	}
	now := time.Now().UTC()
	digest := "digest-1"
	documentBound := &IdentityProfile{DocumentDigest: &digest}
	authenticated := &IdentityProfile{DocumentDigest: &digest, AuthenticatedAt: &now}
	if apiErr := SessionModeConflict("authenticate", nil); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_REQUIRED" {
		t.Fatalf("无档案不能 authenticate: %v", apiErr)
	}
	if apiErr := SessionModeConflict("authenticate", &IdentityProfile{}); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_REQUIRED" {
		t.Fatalf("未绑定证件不能 authenticate: %v", apiErr)
	}
	if apiErr := SessionModeConflict("authenticate", documentBound); apiErr != nil {
		t.Fatalf("已绑定证件的未认证档案可 authenticate: %v", apiErr)
	}
	if apiErr := SessionModeConflict("authenticate", authenticated); apiErr == nil || apiErr.Code != "IDENTITY_ALREADY_AUTHENTICATED" {
		t.Fatalf("已认证档案不能 authenticate: %v", apiErr)
	}
	if apiErr := SessionModeConflict("verify", authenticated); apiErr != nil {
		t.Fatalf("已认证档案可 verify: %v", apiErr)
	}
	if apiErr := SessionModeConflict("verify", documentBound); apiErr == nil || apiErr.Code != "IDENTITY_NOT_AUTHENTICATED" {
		t.Fatalf("未认证档案不能 verify: %v", apiErr)
	}
	if apiErr := SessionModeConflict("verify", nil); apiErr == nil || apiErr.Code != "IDENTITY_NOT_AUTHENTICATED" {
		t.Fatalf("无档案不能 verify: %v", apiErr)
	}
}

func TestEmbedSessionValidateChallenge(t *testing.T) {
	now := time.Now().UTC()
	expires := now.Add(time.Minute)
	base := EmbedSession{
		ChallengeID: "ch_1", ChallengeNonce: "nonce-1",
		ChallengeActions:         []string{LivenessActionStraight, LivenessActionTurnLeft, LivenessActionMouthOpen},
		ChallengeFramesPerAction: 5, ChallengeFrameCount: 15, ChallengeExpiresAt: &expires,
	}
	if apiErr := base.ValidateChallenge("ch_1", "nonce-1", now); apiErr != nil {
		t.Fatalf("有效挑战被拒: %v", apiErr)
	}
	if got := base.ExpectedFrameCount(); got != 15 {
		t.Fatalf("应期待 15 帧: %d", got)
	}
	for name, tc := range map[string]struct {
		id, nonce string
		mutate    func(*EmbedSession)
		want      string
	}{
		"编号不符":    {"ch_2", "nonce-1", nil, "LIVENESS_CHALLENGE_INVALID"},
		"nonce不符": {"ch_1", "wrong", nil, "LIVENESS_CHALLENGE_INVALID"},
		"已消费":     {"ch_1", "nonce-1", func(s *EmbedSession) { s.ChallengeConsumedAt = &now }, "LIVENESS_CHALLENGE_INVALID"},
		"已过期":     {"ch_1", "nonce-1", func(s *EmbedSession) { old := now; s.ChallengeExpiresAt = &old }, "LIVENESS_CHALLENGE_EXPIRED"},
		"缺挑战":     {"", "", func(s *EmbedSession) { s.ChallengeID = "" }, "LIVENESS_CHALLENGE_INVALID"},
	} {
		session := base
		if tc.mutate != nil {
			tc.mutate(&session)
		}
		apiErr := session.ValidateChallenge(tc.id, tc.nonce, now)
		if apiErr == nil || apiErr.Code != tc.want {
			t.Fatalf("%s: want %s got %v", name, tc.want, apiErr)
		}
	}
	empty := EmbedSession{}
	if empty.ExpectedFrameCount() != 0 {
		t.Fatal("无挑战时应期待 0 帧")
	}
}
