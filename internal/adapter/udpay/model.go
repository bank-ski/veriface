package udpay

import (
	"time"

	"github.com/google/uuid"
)

// 实体复刻 C# UdpayEntities（schema=udpay，表名与列与 C# InitialUdpay 迁移一致）。

// IdentityProfile 映射 udpay.identity_profiles。
type IdentityProfile struct {
	ID                       uuid.UUID  `gorm:"column:id;type:uuid;primaryKey"`
	TenantID                 uuid.UUID  `gorm:"column:tenant_id;type:uuid;not null;uniqueIndex:ux_udpay_profiles_tenant_user"`
	UserID                   string     `gorm:"column:user_id;type:varchar(256);not null;uniqueIndex:ux_udpay_profiles_tenant_user"`
	Status                   string     `gorm:"column:status;type:varchar(32);not null;default:'empty'"`
	DocumentType             *string    `gorm:"column:document_type;type:varchar(32)"`
	DocumentBound            bool       `gorm:"column:document_bound;type:boolean;not null;default:false"`
	FaceBound                bool       `gorm:"column:face_bound;type:boolean;not null;default:false"`
	DocumentNumberHash       *string    `gorm:"column:document_number_hash;type:varchar(128)"`
	DocumentFieldsEnc        *string    `gorm:"column:document_fields_enc;type:text"`
	DocumentFaceEmbeddingEnc *string    `gorm:"column:document_face_embedding_enc;type:text"`
	FaceEmbeddingEnc         *string    `gorm:"column:face_embedding_enc;type:text"`
	FacePhotosEnc            *string    `gorm:"column:face_photos_enc;type:text"`
	FacePhotoCount           int        `gorm:"column:face_photo_count;type:integer;not null;default:0"`
	LifecycleRevision        int64      `gorm:"column:lifecycle_revision;type:bigint;not null;default:1"`
	AuthenticatedAt          *time.Time `gorm:"column:authenticated_at;type:timestamptz"`
	CreatedAt                time.Time  `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
	UpdatedAt                time.Time  `gorm:"column:updated_at;type:timestamptz;not null;autoUpdateTime:false"`
}

func (IdentityProfile) TableName() string { return "udpay.identity_profiles" }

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
	ID                uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	TenantID          uuid.UUID `gorm:"column:tenant_id;type:uuid;not null;index:ix_udpay_sessions_tenant_user"`
	ProfileID         uuid.UUID `gorm:"column:profile_id;type:uuid;not null"`
	UserID            string    `gorm:"column:user_id;type:varchar(256);not null;index:ix_udpay_sessions_tenant_user"`
	Mode              string    `gorm:"column:mode;type:varchar(32);not null;default:'authenticate'"`
	TokenHash         string    `gorm:"column:token_hash;type:varchar(128);not null;uniqueIndex:ux_udpay_sessions_token"`
	ParentOrigin      string    `gorm:"column:parent_origin;type:varchar(256);not null"`
	CallbackHost      *string   `gorm:"column:callback_host;type:varchar(256)"`
	ProfileRevision   int64     `gorm:"column:profile_revision;type:bigint;not null"`
	Status            string    `gorm:"column:status;type:varchar(32);not null;default:'active'"`
	ResultJSON        *string   `gorm:"column:result_json;type:text"`
	MismatchPhotosEnc *string   `gorm:"column:mismatch_photos_enc;type:text"`
	ExpiresAt         time.Time `gorm:"column:expires_at;type:timestamptz;not null"`
	CreatedAt         time.Time `gorm:"column:created_at;type:timestamptz;not null;autoCreateTime:false"`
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

// AllModels 返回 AutoMigrate 模型清单。
func AllModels() []any {
	return []any{&IdentityProfile{}, &IdentityOperation{}, &EmbedSession{},
		&IdentityHistory{}, &CallbackEvent{}}
}

// 证件号去重：服务层已按 tenant_id 做全局检查（对齐 CPay 的跨账号重复 409），
// 但下面这个部分唯一索引仍是 (tenant_id, user_id, document_number_hash)。
// 要把并发窗口也关死，需要单独迁移一个 (tenant_id, document_number_hash) 的唯一索引；
// 存量数据存在跨用户同号时该迁移会失败，故未放进 AutoMigrate 自动执行。
//
// partialIndexes 是需显式 SQL 的部分唯一索引（复刻 C# HasFilter）。
// PartialIndexes 返回需显式 SQL 的部分唯一索引（复刻 C# HasFilter）。
var PartialIndexes = []string{
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_udpay_profiles_tenant_user_doc
		ON udpay.identity_profiles (tenant_id, user_id, document_number_hash)
		WHERE document_number_hash IS NOT NULL`,
}
