package infra

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// GORM 持久化模型：表名与列与既有迁移（C# InitialUdpay 与 idswyft）保持一致。
// 业务语义字段名在 domain 实体上，列名差异只留在本文件的 column tag 与映射函数里。

// IdentityProfileRow 映射直连的 idswyft public.identity_profiles。
// 刻意保留的列名差异：passport_digest / passport_ciphertext / passport_fields_ciphertext
// 在业务语义上分别是证件摘要、旧档案证件正面密文、旧档案证件字段密文；
// 新档案的证件人像 base64 保存在 face_portrait_base64，人脸向量单独明文保存在 face_embedding。
type IdentityProfileRow struct {
	ID                           uuid.UUID  `gorm:"column:id"`
	DeveloperID                  uuid.UUID  `gorm:"column:developer_id"`
	ExternalUserID               string     `gorm:"column:external_user_id"`
	DocumentType                 *string    `gorm:"column:document_type"`
	PassportDigest               *string    `gorm:"column:passport_digest"`
	PassportCiphertext           *string    `gorm:"column:passport_ciphertext"`
	DocumentBackCiphertext       *string    `gorm:"column:document_back_ciphertext"`
	PassportFieldsCiphertext     *string    `gorm:"column:passport_fields_ciphertext"`
	FacePortraitBase64           *string    `gorm:"column:face_portrait_base64"`
	FaceEmbedding                *string    `gorm:"column:face_embedding"`
	CertifiedFaceCiphertext      *string    `gorm:"column:certified_face_ciphertext"`
	CertifiedSnapshotsCiphertext *string    `gorm:"column:certified_snapshots_ciphertext"`
	DocumentNumberFingerprint    *string    `gorm:"column:document_number_fingerprint"`
	LifecycleRevision            *string    `gorm:"column:lifecycle_revision"`
	AuthenticatedAt              *time.Time `gorm:"column:authenticated_at"`
	CreatedAt                    time.Time  `gorm:"column:created_at"`
}

func (IdentityProfileRow) TableName() string { return "identity_profiles" }

// IdentityProfileTombstoneRow 映射 public.identity_profile_tombstones（只保存已被物理删除的档案 UUID）。
type IdentityProfileTombstoneRow struct {
	ID uuid.UUID `gorm:"column:id"`
}

func (IdentityProfileTombstoneRow) TableName() string { return "identity_profile_tombstones" }

func profileToEntity(row *IdentityProfileRow) *domain.IdentityProfile {
	if row == nil {
		return nil
	}
	return &domain.IdentityProfile{
		ID:                           row.ID,
		DeveloperID:                  row.DeveloperID,
		ExternalUserID:               row.ExternalUserID,
		DocumentType:                 row.DocumentType,
		DocumentDigest:               row.PassportDigest,
		DocumentFrontCiphertext:      row.PassportCiphertext,
		DocumentBackCiphertext:       row.DocumentBackCiphertext,
		DocumentFieldsCiphertext:     row.PassportFieldsCiphertext,
		FacePortraitBase64:           row.FacePortraitBase64,
		FaceEmbedding:                row.FaceEmbedding,
		CertifiedFaceCiphertext:      row.CertifiedFaceCiphertext,
		CertifiedSnapshotsCiphertext: row.CertifiedSnapshotsCiphertext,
		DocumentNumberFingerprint:    row.DocumentNumberFingerprint,
		LifecycleRevision:            row.LifecycleRevision,
		AuthenticatedAt:              row.AuthenticatedAt,
		CreatedAt:                    row.CreatedAt,
	}
}

// IdentityOperationRow 映射 public.identity_operations（幂等快照）。
type IdentityOperationRow struct {
	ID                  uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	TenantID            uuid.UUID `gorm:"column:tenant_id;type:uuid;not null;uniqueIndex:ux_udpay_operations_tenant_op"`
	OperationID         uuid.UUID `gorm:"column:operation_id;type:uuid;not null;uniqueIndex:ux_udpay_operations_tenant_op"`
	UserID              string    `gorm:"column:user_id;type:varchar(256);not null"`
	ProfileID           uuid.UUID `gorm:"column:profile_id;type:uuid;not null"`
	ResponseSnapshotEnc string    `gorm:"column:response_snapshot_enc;type:text;not null"`
	CreatedAt           time.Time `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
}

func (IdentityOperationRow) TableName() string { return "identity_operations" }

func operationToEntity(row *IdentityOperationRow) *domain.IdentityOperation {
	if row == nil {
		return nil
	}
	return &domain.IdentityOperation{
		ID: row.ID, TenantID: row.TenantID, OperationID: row.OperationID, UserID: row.UserID,
		ProfileID: row.ProfileID, ResponseSnapshotEnc: row.ResponseSnapshotEnc, CreatedAt: row.CreatedAt,
	}
}

func operationFromEntity(op *domain.IdentityOperation) *IdentityOperationRow {
	return &IdentityOperationRow{
		ID: op.ID, TenantID: op.TenantID, OperationID: op.OperationID, UserID: op.UserID,
		ProfileID: op.ProfileID, ResponseSnapshotEnc: op.ResponseSnapshotEnc, CreatedAt: op.CreatedAt,
	}
}

// EmbedSessionRow 映射 public.embed_sessions。
type EmbedSessionRow struct {
	ID              uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	TenantID        uuid.UUID `gorm:"column:tenant_id;type:uuid;not null;index:ix_udpay_sessions_tenant_user"`
	ProfileID       uuid.UUID `gorm:"column:profile_id;type:uuid;not null"`
	UserID          string    `gorm:"column:user_id;type:varchar(256);not null;index:ix_udpay_sessions_tenant_user"`
	Mode            string    `gorm:"column:mode;type:varchar(32);not null;default:'authenticate'"`
	TokenHash       string    `gorm:"column:token_hash;type:varchar(128);not null;uniqueIndex:ux_udpay_sessions_token"`
	ParentOrigin    string    `gorm:"column:parent_origin;type:varchar(256);not null"`
	CallbackHost    *string   `gorm:"column:callback_host;type:varchar(256)"`
	ProfileRevision int64     `gorm:"column:profile_revision;type:bigint;not null"`
	// ProfileRevisionUUID 保存 idswyft 档案的 UUID 生命周期版本（直连档案使用）；
	// 旧 profile_revision 列保留以满足既有库的非空约束。
	ProfileRevisionUUID      string     `gorm:"column:profile_revision_uuid;type:varchar(36);not null;default:''"`
	FaceReviewRequired       bool       `gorm:"column:face_review_required;type:boolean;not null;default:false"`
	Status                   string     `gorm:"column:status;type:varchar(32);not null;default:'active'"`
	ResultJSON               *string    `gorm:"column:result_json;type:text"`
	MismatchPhotosEnc        *string    `gorm:"column:mismatch_photos_enc;type:text"`
	ChallengeID              string     `gorm:"column:challenge_id;type:varchar(64);not null;default:''"`
	ChallengeActions         *string    `gorm:"column:challenge_actions;type:text"`
	ChallengeFramesPerAction int        `gorm:"column:challenge_frames_per_action;type:integer;not null;default:0"`
	ChallengeFrameCount      int        `gorm:"column:challenge_frame_count;type:integer;not null;default:0"`
	ChallengeNonce           string     `gorm:"column:challenge_nonce;type:varchar(64);not null;default:''"`
	ChallengeExpiresAt       *time.Time `gorm:"column:challenge_expires_at;type:timestamptz"`
	ChallengeConsumedAt      *time.Time `gorm:"column:challenge_consumed_at;type:timestamptz"`
	ExpiresAt                time.Time  `gorm:"column:expires_at;type:timestamptz;not null"`
	CreatedAt                time.Time  `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
}

func (EmbedSessionRow) TableName() string { return "embed_sessions" }

func sessionToEntity(row *EmbedSessionRow) *domain.EmbedSession {
	if row == nil {
		return nil
	}
	var actions []string
	if row.ChallengeActions != nil && *row.ChallengeActions != "" {
		_ = json.Unmarshal([]byte(*row.ChallengeActions), &actions)
	}
	return &domain.EmbedSession{
		ID: row.ID, TenantID: row.TenantID, ProfileID: row.ProfileID, UserID: row.UserID,
		Mode: row.Mode, TokenHash: row.TokenHash, ParentOrigin: row.ParentOrigin,
		CallbackHost: row.CallbackHost, ProfileRevision: row.ProfileRevision,
		ProfileRevisionUUID: row.ProfileRevisionUUID, FaceReviewRequired: row.FaceReviewRequired, Status: row.Status,
		ResultJSON: row.ResultJSON, MismatchPhotosEnc: row.MismatchPhotosEnc,
		ChallengeID: row.ChallengeID, ChallengeActions: actions,
		ChallengeFramesPerAction: row.ChallengeFramesPerAction, ChallengeFrameCount: row.ChallengeFrameCount,
		ChallengeNonce: row.ChallengeNonce, ChallengeExpiresAt: row.ChallengeExpiresAt,
		ChallengeConsumedAt: row.ChallengeConsumedAt,
		ExpiresAt:           row.ExpiresAt, CreatedAt: row.CreatedAt,
	}
}

func sessionFromEntity(session *domain.EmbedSession) *EmbedSessionRow {
	var actions *string
	if len(session.ChallengeActions) > 0 {
		if encoded, err := json.Marshal(session.ChallengeActions); err == nil {
			value := string(encoded)
			actions = &value
		}
	}
	return &EmbedSessionRow{
		ID: session.ID, TenantID: session.TenantID, ProfileID: session.ProfileID, UserID: session.UserID,
		Mode: session.Mode, TokenHash: session.TokenHash, ParentOrigin: session.ParentOrigin,
		CallbackHost: session.CallbackHost, ProfileRevision: session.ProfileRevision,
		ProfileRevisionUUID: session.ProfileRevisionUUID, FaceReviewRequired: session.FaceReviewRequired, Status: session.Status,
		ResultJSON: session.ResultJSON, MismatchPhotosEnc: session.MismatchPhotosEnc,
		ChallengeID: session.ChallengeID, ChallengeActions: actions,
		ChallengeFramesPerAction: session.ChallengeFramesPerAction, ChallengeFrameCount: session.ChallengeFrameCount,
		ChallengeNonce: session.ChallengeNonce, ChallengeExpiresAt: session.ChallengeExpiresAt,
		ChallengeConsumedAt: session.ChallengeConsumedAt,
		ExpiresAt:           session.ExpiresAt, CreatedAt: session.CreatedAt,
	}
}

// IdentityHistoryRow 映射 public.identity_history。
type IdentityHistoryRow struct {
	SeqID         int64      `gorm:"column:seq_id;type:bigserial;primaryKey"`
	RecordID      uuid.UUID  `gorm:"column:record_id;type:uuid;not null;uniqueIndex:ux_udpay_history_record"`
	TenantID      uuid.UUID  `gorm:"column:tenant_id;type:uuid;not null;index:ix_udpay_history_tenant_user_seq"`
	UserID        string     `gorm:"column:user_id;type:varchar(256);not null;index:ix_udpay_history_tenant_user_seq"`
	Operation     string     `gorm:"column:operation;type:varchar(32);not null"`
	DocumentType  *string    `gorm:"column:document_type;type:varchar(32)"`
	Status        string     `gorm:"column:status;type:varchar(32);not null;default:'passed'"`
	FailureCode   *string    `gorm:"column:failure_code;type:varchar(64)"`
	LivenessScore *float64   `gorm:"column:liveness_score;type:double precision"`
	FaceDistance  *float64   `gorm:"column:face_distance;type:double precision"`
	PhotoCount    int        `gorm:"column:photo_count;type:integer;not null;default:0"`
	PhotosEnc     *string    `gorm:"column:photos_enc;type:text"`
	CreatedAt     time.Time  `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
	CompletedAt   *time.Time `gorm:"column:completed_at;type:timestamptz"`
}

func (IdentityHistoryRow) TableName() string { return "identity_history" }

func historyToEntity(row *IdentityHistoryRow) *domain.IdentityHistory {
	if row == nil {
		return nil
	}
	return &domain.IdentityHistory{
		SeqID: row.SeqID, RecordID: row.RecordID, TenantID: row.TenantID, UserID: row.UserID,
		Operation: row.Operation, DocumentType: row.DocumentType, Status: row.Status,
		FailureCode: row.FailureCode, LivenessScore: row.LivenessScore, FaceDistance: row.FaceDistance,
		PhotoCount: row.PhotoCount, PhotosEnc: row.PhotosEnc, CreatedAt: row.CreatedAt,
		CompletedAt: row.CompletedAt,
	}
}

func historyFromEntity(history *domain.IdentityHistory) *IdentityHistoryRow {
	return &IdentityHistoryRow{
		SeqID: history.SeqID, RecordID: history.RecordID, TenantID: history.TenantID, UserID: history.UserID,
		Operation: history.Operation, DocumentType: history.DocumentType, Status: history.Status,
		FailureCode: history.FailureCode, LivenessScore: history.LivenessScore, FaceDistance: history.FaceDistance,
		PhotoCount: history.PhotoCount, PhotosEnc: history.PhotosEnc, CreatedAt: history.CreatedAt,
		CompletedAt: history.CompletedAt,
	}
}

// CallbackEventRow 映射 public.callback_events。
type CallbackEventRow struct {
	EventID        uuid.UUID  `gorm:"column:event_id;type:uuid;primaryKey"`
	EmbedSessionID uuid.UUID  `gorm:"column:embed_session_id;type:uuid;not null;index:ix_udpay_callbacks_session_created"`
	TenantID       uuid.UUID  `gorm:"column:tenant_id;type:uuid;not null"`
	EventType      string     `gorm:"column:event_type;type:varchar(32);not null"`
	TargetURL      string     `gorm:"column:target_url;type:varchar(512);not null"`
	Status         string     `gorm:"column:status;type:varchar(32);not null;default:'pending'"`
	Attempts       int        `gorm:"column:attempts;type:integer;not null;default:0"`
	LastHTTPStatus *int       `gorm:"column:last_http_status;type:integer"`
	FailureCode    *string    `gorm:"column:failure_code;type:varchar(64)"`
	LeaseExpiresAt *time.Time `gorm:"column:lease_expires_at;type:timestamptz"`
	CreatedAt      time.Time  `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false;index:ix_udpay_callbacks_session_created,priority:2"`
	CompletedAt    *time.Time `gorm:"column:completed_at;type:timestamptz"`
}

func (CallbackEventRow) TableName() string { return "callback_events" }

func callbackEventToEntity(row *CallbackEventRow) *domain.CallbackEvent {
	if row == nil {
		return nil
	}
	return &domain.CallbackEvent{
		EventID: row.EventID, EmbedSessionID: row.EmbedSessionID, TenantID: row.TenantID,
		EventType: row.EventType, TargetURL: row.TargetURL, Status: row.Status,
		Attempts: row.Attempts, LastHTTPStatus: row.LastHTTPStatus, FailureCode: row.FailureCode,
		LeaseExpiresAt: row.LeaseExpiresAt, CreatedAt: row.CreatedAt, CompletedAt: row.CompletedAt,
	}
}

func callbackEventFromEntity(event *domain.CallbackEvent) *CallbackEventRow {
	return &CallbackEventRow{
		EventID: event.EventID, EmbedSessionID: event.EmbedSessionID, TenantID: event.TenantID,
		EventType: event.EventType, TargetURL: event.TargetURL, Status: event.Status,
		Attempts: event.Attempts, LastHTTPStatus: event.LastHTTPStatus, FailureCode: event.FailureCode,
		LeaseExpiresAt: event.LeaseExpiresAt, CreatedAt: event.CreatedAt, CompletedAt: event.CompletedAt,
	}
}

// IdentityVerificationRow 映射 public.identity_verifications：证件核验票据。
type IdentityVerificationRow struct {
	ID               uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	TenantID         uuid.UUID `gorm:"column:tenant_id;type:uuid;not null;index:ix_udpay_verifications_tenant_user,priority:1"`
	UserID           string    `gorm:"column:user_id;type:varchar(256);not null;index:ix_udpay_verifications_tenant_user,priority:2"`
	DocumentType     string    `gorm:"column:document_type;type:varchar(32);not null"`
	FrontDigest      string    `gorm:"column:front_digest;type:varchar(64);not null"`
	BackDigest       string    `gorm:"column:back_digest;type:varchar(64);not null"`
	FieldsCiphertext string    `gorm:"column:fields_ciphertext;type:text;not null"`
	ExpiresAt        time.Time `gorm:"column:expires_at;type:timestamptz;not null;index:ix_udpay_verifications_expires"`
	CreatedAt        time.Time `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
}

func (IdentityVerificationRow) TableName() string { return "identity_verifications" }

func verificationToEntity(row *IdentityVerificationRow) *domain.IdentityVerification {
	if row == nil {
		return nil
	}
	return &domain.IdentityVerification{
		ID: row.ID, TenantID: row.TenantID, UserID: row.UserID, DocumentType: row.DocumentType,
		FrontDigest: row.FrontDigest, BackDigest: row.BackDigest, FieldsCiphertext: row.FieldsCiphertext,
		ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt,
	}
}

func verificationFromEntity(verification *domain.IdentityVerification) *IdentityVerificationRow {
	return &IdentityVerificationRow{
		ID: verification.ID, TenantID: verification.TenantID, UserID: verification.UserID,
		DocumentType: verification.DocumentType, FrontDigest: verification.FrontDigest,
		BackDigest: verification.BackDigest, FieldsCiphertext: verification.FieldsCiphertext,
		ExpiresAt: verification.ExpiresAt, CreatedAt: verification.CreatedAt,
	}
}

// AllModels 返回 AutoMigrate 模型清单。
// 档案表直连 idswyft 的 public.identity_profiles，不在本 schema 维护。
func AllModels() []any {
	return []any{&IdentityOperationRow{}, &EmbedSessionRow{}, &IdentityHistoryRow{}, &CallbackEventRow{}, &IdentityVerificationRow{}}
}

// PartialIndexes 保留迁移钩子；档案唯一性沿用 idswyft 的
// identity_profiles_document_number_unique（public.identity_profiles），此处无需额外索引。
var PartialIndexes []string
