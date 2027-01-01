package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// ProfileRepository 是身份档案（直连 idswyft public.identity_profiles）的仓储接口。
// Find/FindByID/FindByFingerprint 未命中返回 ErrNotFound；业务性失败返回 *APIError。
type ProfileRepository interface {
	Find(ctx context.Context, developerID uuid.UUID, userID string) (*IdentityProfile, error)
	FindByID(ctx context.Context, developerID, profileID uuid.UUID) (*IdentityProfile, error)
	FindByFingerprint(ctx context.Context, fingerprint string) (*IdentityProfile, error)
	Ensure(ctx context.Context, developerID uuid.UUID, userID string, profileID *uuid.UUID) (*IdentityProfile, error)
	BindDocument(ctx context.Context, row *IdentityProfile, binding DocumentBinding) (*IdentityProfile, error)
	Certify(ctx context.Context, row *IdentityProfile, faceImage []byte, snapshots [3]SnapshotFrame) (*IdentityProfile, error)
	// BackfillFacePortrait 在旧档案首次人证比对时把提取的人脸照片与向量回填到独立字段；
	// 按生命周期版本条件更新，不轮换版本。
	BackfillFacePortrait(ctx context.Context, row *IdentityProfile, portrait []byte, embedding []float32) (bool, error)
	UnlinkDocument(ctx context.Context, developerID uuid.UUID, userID string) error
	UnlinkFace(ctx context.Context, developerID uuid.UUID, userID string) error
	// ReplaceFaceEmbedding 用新的人脸向量替换档案人脸向量并轮换生命周期版本；档案不存在返回 ErrNotFound。
	ReplaceFaceEmbedding(ctx context.Context, developerID uuid.UUID, userID string, embedding []float32) error
	// DeleteByUser 物理删除该用户的档案（幂等，无档案时也成功）。
	DeleteByUser(ctx context.Context, developerID uuid.UUID, userID string) error
	// DeleteIfRevision 按档案 ID 与生命周期版本条件删除未认证档案；返回是否删除了一行。
	DeleteIfRevision(ctx context.Context, developerID, profileID uuid.UUID, userID, revision string) (bool, error)
	// OpenFields 仅用于读取旧档案保存的证件字段 JSON。
	OpenFields(row *IdentityProfile) (DocumentFields, error)
	OpenFaceEmbedding(row *IdentityProfile) ([]float32, error)
	OpenDocumentImage(row *IdentityProfile) ([]byte, error)
	OpenCertifiedFaceImage(row *IdentityProfile) ([]byte, error)
	OpenPhotos(row *IdentityProfile) ([]FacePhoto, error)
}

// OperationRepository 是幂等操作快照的仓储接口。
type OperationRepository interface {
	FindByOperation(ctx context.Context, tenantID, operationID uuid.UUID) (*IdentityOperation, error)
	Create(ctx context.Context, operation *IdentityOperation) error
	DeleteByProfile(ctx context.Context, tenantID, profileID uuid.UUID) error
}

// SessionUpdate 是会话状态与结果的更新载荷；指针为 nil 表示不修改该列。
type SessionUpdate struct {
	Status              string
	ResultJSON          *string
	MismatchPhotosEnc   *string
	ProfileRevisionUUID *string
}

// SessionRepository 是人脸采集会话的仓储接口。
type SessionRepository interface {
	FindByTokenHash(ctx context.Context, tokenHash string) (*EmbedSession, error)
	FindByID(ctx context.Context, tenantID, id uuid.UUID) (*EmbedSession, error)
	Create(ctx context.Context, session *EmbedSession) error
	SetStatus(ctx context.Context, id uuid.UUID, status string) error
	// RotateTokenHash 原子轮换采集页令牌哈希；旧哈希不匹配或并发轮换时返回 false。
	RotateTokenHash(ctx context.Context, id uuid.UUID, oldHash, newHash string) (bool, error)
	Update(ctx context.Context, id uuid.UUID, update SessionUpdate) error
	// ConsumeChallenge 原子消费会话挑战并将 active 会话推进到 processing；
	// 条件不满足（并发、重放、过期）返回 false。
	ConsumeChallenge(ctx context.Context, id uuid.UUID, challengeID, nonce string, now time.Time) (bool, error)
}

// HistoryRepository 是认证历史的仓储接口。
type HistoryRepository interface {
	Create(ctx context.Context, history *IdentityHistory) error
	ListByUser(ctx context.Context, tenantID uuid.UUID, userID string, beforeSeq *int64, limit int) ([]IdentityHistory, error)
	FindByRecordID(ctx context.Context, tenantID uuid.UUID, userID string, recordID uuid.UUID) (*IdentityHistory, error)
}

// CallbackEventUpdate 是回调事件的完成状态载荷；所有列总是写入，nil 表示 SQL NULL。
type CallbackEventUpdate struct {
	Status         string
	LastHTTPStatus *int
	FailureCode    *string
	CompletedAt    *time.Time
}

// CallbackEventRepository 是人脸回调事件的仓储接口。
type CallbackEventRepository interface {
	Create(ctx context.Context, event *CallbackEvent) error
	FindLatest(ctx context.Context, tenantID, sessionID uuid.UUID) (*CallbackEvent, error)
	UpdateStatus(ctx context.Context, eventID uuid.UUID, update CallbackEventUpdate) error
}

// VerificationRepository 是证件核验票据的仓储接口。
type VerificationRepository interface {
	Create(ctx context.Context, verification *IdentityVerification) error
	FindByID(ctx context.Context, tenantID, id uuid.UUID) (*IdentityVerification, error)
	DeleteExpiredForUser(ctx context.Context, tenantID uuid.UUID, userID string, now time.Time) error
	Delete(ctx context.Context, id uuid.UUID) error
}

// Repositories 汇总当前连接（主连接或事务连接）上的全部仓储。
type Repositories struct {
	Profiles      ProfileRepository
	Operations    OperationRepository
	Sessions      SessionRepository
	History       HistoryRepository
	Callbacks     CallbackEventRepository
	Verifications VerificationRepository
}

// TxManager 提供事务边界：fn 内的所有仓储都绑定在同一事务连接上，
// fn 返回错误即回滚。事务范围由 app 编排层决定。
type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context, repos Repositories) error) error
}
