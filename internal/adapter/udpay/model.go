package udpay

import (
	"time"

	"github.com/google/uuid"
)

// 实体复刻 C# UdpayEntities（schema=udpay，表名与列与 C# InitialUdpay 迁移一致）。

// IdentityOperation 映射 udpay.identity_operations（幂等快照）。
type IdentityOperation struct {
	ID                  uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	TenantID            uuid.UUID `gorm:"column:tenant_id;type:uuid;not null;uniqueIndex:ux_udpay_operations_tenant_op"`
	OperationID         uuid.UUID `gorm:"column:operation_id;type:uuid;not null;uniqueIndex:ux_udpay_operations_tenant_op"`
	UserID              string    `gorm:"column:user_id;type:varchar(256);not null"`
	ProfileID           uuid.UUID `gorm:"column:profile_id;type:uuid;not null"`
	ResponseSnapshotEnc string    `gorm:"column:response_snapshot_enc;type:text;not null"`
	CreatedAt           time.Time `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
}

func (IdentityOperation) TableName() string { return "udpay.identity_operations" }

// EmbedSession 映射 udpay.embed_sessions。
type EmbedSession struct {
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
	ProfileRevisionUUID string    `gorm:"column:profile_revision_uuid;type:varchar(36);not null;default:''"`
	Status              string    `gorm:"column:status;type:varchar(32);not null;default:'active'"`
	ResultJSON          *string   `gorm:"column:result_json;type:text"`
	MismatchPhotosEnc   *string   `gorm:"column:mismatch_photos_enc;type:text"`
	ExpiresAt           time.Time `gorm:"column:expires_at;type:timestamptz;not null"`
	CreatedAt           time.Time `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
}

func (EmbedSession) TableName() string { return "udpay.embed_sessions" }

// IdentityHistory 映射 udpay.identity_history。
type IdentityHistory struct {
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

func (IdentityHistory) TableName() string { return "udpay.identity_history" }

// CallbackEvent 映射 udpay.callback_events。
type CallbackEvent struct {
	EventID        uuid.UUID  `gorm:"column:event_id;type:uuid;primaryKey"`
	EmbedSessionID uuid.UUID  `gorm:"column:embed_session_id;type:uuid;not null;index:ix_udpay_callbacks_session_created"`
	TenantID       uuid.UUID  `gorm:"column:tenant_id;type:uuid;not null"`
	EventType      string     `gorm:"column:event_type;type:varchar(32);not null"`
	TargetURL      string     `gorm:"column:target_url;type:varchar(512);not null"`
	Status         string     `gorm:"column:status;type:varchar(32);not null;default:'pending'"`
	Attempts       int        `gorm:"column:attempts;type:integer;not null;default:0"`
	LastHttpStatus *int       `gorm:"column:last_http_status;type:integer"`
	FailureCode    *string    `gorm:"column:failure_code;type:varchar(64)"`
	LeaseExpiresAt *time.Time `gorm:"column:lease_expires_at;type:timestamptz"`
	CreatedAt      time.Time  `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false;index:ix_udpay_callbacks_session_created,priority:2"`
	CompletedAt    *time.Time `gorm:"column:completed_at;type:timestamptz"`
}

func (CallbackEvent) TableName() string { return "udpay.callback_events" }

// IdentityVerification 映射 udpay.identity_verifications：证件核验票据。
// 仅保存加密的识别字段与人脸向量及正反面摘要，enroll 复用后即删除；不保存图片。
type IdentityVerification struct {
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

func (IdentityVerification) TableName() string { return "udpay.identity_verifications" }

// AllModels 返回 AutoMigrate 模型清单。
// 档案表直连 idswyft 的 public.identity_profiles，不在本 schema 维护。
func AllModels() []any {
	return []any{&IdentityOperation{}, &EmbedSession{}, &IdentityHistory{}, &CallbackEvent{}, &IdentityVerification{}}
}

// PartialIndexes 保留迁移钩子；档案唯一性沿用 idswyft 的
// identity_profiles_document_number_unique（public.identity_profiles），此处无需额外索引。
var PartialIndexes []string
