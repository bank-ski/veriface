package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// InitialProfileRevision 是档案的初始生命周期版本（全零 UUID）。
const InitialProfileRevision = "00000000-0000-0000-0000-000000000000"

// IdentityProfile 是直连 idswyft public.identity_profiles 的档案实体。
// 证件摘要、证件人像 base64（face_portrait_base64）、人脸向量（face_embedding）、
// 旧档案证件正面密文（passport_ciphertext）与证件字段密文（passport_fields_ciphertext）按业务语义命名，
// 与外部表列名的差异只在 infra 持久化模型的 column tag 中保留。
type IdentityProfile struct {
	ID                           uuid.UUID
	DeveloperID                  uuid.UUID
	ExternalUserID               string
	DocumentType                 *string
	DocumentDigest               *string
	DocumentFrontCiphertext      *string
	DocumentBackCiphertext       *string
	DocumentFieldsCiphertext     *string
	FacePortraitBase64           *string
	FaceEmbedding                *string
	CertifiedFaceCiphertext      *string
	CertifiedSnapshotsCiphertext *string
	DocumentNumberFingerprint    *string
	LifecycleRevision            *string
	AuthenticatedAt              *time.Time
	CreatedAt                    time.Time
}

// Revision 返回档案的生命周期版本；空值按初始版本处理。
func (p *IdentityProfile) Revision() string {
	if p.LifecycleRevision == nil || strings.TrimSpace(*p.LifecycleRevision) == "" {
		return InitialProfileRevision
	}
	return *p.LifecycleRevision
}

// DocumentBound 表示档案已绑定证件。
func (p *IdentityProfile) DocumentBound() bool { return p.DocumentDigest != nil }

// FaceBound 表示档案已完成人脸认证绑定（新档案不保存认证照，只记录认证时间）。
func (p *IdentityProfile) FaceBound() bool {
	return p.AuthenticatedAt != nil || p.CertifiedFaceCiphertext != nil
}

// Status 按 idswyft 口径从档案状态推导聚合状态。
func (p *IdentityProfile) Status() string {
	if p.AuthenticatedAt != nil {
		return "verified"
	}
	if p.DocumentDigest == nil {
		return "empty"
	}
	if p.DocumentType != nil && *p.DocumentType != "passport" {
		return "document_saved"
	}
	return "passport_saved"
}

// RequiresDocumentPortrait 表示 authenticate 时必须与已录入的证件人像比对：
// 所有已绑定证件类型的档案都需要做人证比对。
func (p *IdentityProfile) RequiresDocumentPortrait() bool {
	return p != nil && p.DocumentType != nil && strings.TrimSpace(*p.DocumentType) != ""
}

// MatchesDeleteCondition 判定档案是否满足条件删除：未认证且生命周期版本与期望一致
// （未指定期望版本时按初始版本）。
func (p *IdentityProfile) MatchesDeleteCondition(expectedProfileID uuid.UUID, expectedRevision *string) bool {
	if p.ID != expectedProfileID || p.AuthenticatedAt != nil {
		return false
	}
	revision := InitialProfileRevision
	if expectedRevision != nil {
		revision = *expectedRevision
	}
	return p.Revision() == revision
}

// EmbedSession 是人脸采集会话实体。
type EmbedSession struct {
	ID              uuid.UUID
	TenantID        uuid.UUID
	ProfileID       uuid.UUID
	UserID          string
	Mode            string
	TokenHash       string
	ParentOrigin    string
	CallbackHost    *string
	ProfileRevision int64
	// ProfileRevisionUUID 保存档案的 UUID 生命周期版本。
	ProfileRevisionUUID      string
	Status                   string
	ResultJSON               *string
	MismatchPhotosEnc        *string
	ChallengeID              string
	ChallengeActions         []string
	ChallengeFramesPerAction int
	ChallengeFrameCount      int
	ChallengeNonce           string
	ChallengeExpiresAt       *time.Time
	ChallengeConsumedAt      *time.Time
	ExpiresAt                time.Time
	CreatedAt                time.Time
}

// ValidateChallenge 校验客户端提交的一次性挑战编号、nonce 与时效。
func (s *EmbedSession) ValidateChallenge(challengeID, nonce string, now time.Time) *APIError {
	if s == nil || s.ChallengeID == "" || s.ChallengeNonce == "" ||
		len(s.ChallengeActions) == 0 || s.ChallengeFramesPerAction <= 0 {
		return NewError("LIVENESS_CHALLENGE_INVALID")
	}
	if challengeID != s.ChallengeID || nonce != s.ChallengeNonce || s.ChallengeConsumedAt != nil {
		return NewError("LIVENESS_CHALLENGE_INVALID")
	}
	if s.ChallengeExpiresAt == nil || !s.ChallengeExpiresAt.After(now) {
		return NewError("LIVENESS_CHALLENGE_EXPIRED")
	}
	return nil
}

// ExpectedFrameCount 返回本次挑战要求的有序帧总数。
func (s *EmbedSession) ExpectedFrameCount() int {
	if s == nil || len(s.ChallengeActions) == 0 || s.ChallengeFramesPerAction <= 0 {
		return 0
	}
	return len(s.ChallengeActions) * s.ChallengeFramesPerAction
}

// IdentityHistory 是认证历史实体。
type IdentityHistory struct {
	SeqID         int64
	RecordID      uuid.UUID
	TenantID      uuid.UUID
	UserID        string
	Operation     string
	DocumentType  *string
	Status        string
	FailureCode   *string
	LivenessScore *float64
	FaceDistance  *float64
	PhotoCount    int
	PhotosEnc     *string
	CreatedAt     time.Time
	CompletedAt   *time.Time
}

// CallbackEvent 是 face-kyc 回调事件实体。
type CallbackEvent struct {
	EventID        uuid.UUID
	EmbedSessionID uuid.UUID
	TenantID       uuid.UUID
	EventType      string
	TargetURL      string
	Status         string
	Attempts       int
	LastHTTPStatus *int
	FailureCode    *string
	LeaseExpiresAt *time.Time
	CreatedAt      time.Time
	CompletedAt    *time.Time
}

// IsRetained 判断回调事件是否仍在保留期内。
func (e *CallbackEvent) IsRetained(now time.Time, retention time.Duration) bool {
	return !e.CreatedAt.Add(retention).Before(now)
}

// EffectiveStatus 返回回调事件的对外状态：投递中但租约已过期折算为 failed。
func (e *CallbackEvent) EffectiveStatus(now time.Time) (string, *string) {
	if e.Status == "delivering" && e.LeaseExpiresAt != nil && e.LeaseExpiresAt.Before(now) {
		failed := "IDENTITY_CALLBACK_FAILED"
		return "failed", &failed
	}
	return e.Status, e.FailureCode
}

// IdentityVerification 是证件核验票据实体：保存加密的识别字段、人像裁剪图与人脸向量及
// 正反面摘要，enroll 复用后即删除；不保存证件完整照片。
type IdentityVerification struct {
	ID               uuid.UUID
	TenantID         uuid.UUID
	UserID           string
	DocumentType     string
	FrontDigest      string
	BackDigest       string
	FieldsCiphertext string
	ExpiresAt        time.Time
	CreatedAt        time.Time
}

// IdentityOperation 是幂等操作快照实体。
type IdentityOperation struct {
	ID                  uuid.UUID
	TenantID            uuid.UUID
	OperationID         uuid.UUID
	UserID              string
	ProfileID           uuid.UUID
	ResponseSnapshotEnc string
	CreatedAt           time.Time
}
