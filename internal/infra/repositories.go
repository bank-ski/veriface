package infra

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"veriface/internal/domain"
)

// notFoundOr 把 GORM 未命中翻译为领域统一未命中错误，其余错误原样返回。
func notFoundOr(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrNotFound
	}
	return err
}

// repositoriesWithDB 返回全部绑定到给定连接的仓储集合。
func repositoriesWithDB(db *gorm.DB, profiles *ProfileRepository) domain.Repositories {
	return domain.Repositories{
		Profiles:      profiles,
		Operations:    &operationRepository{db: db},
		Sessions:      &sessionRepository{db: db},
		History:       &historyRepository{db: db},
		Callbacks:     &callbackEventRepository{db: db},
		Verifications: &verificationRepository{db: db},
	}
}

// NewRepositories 返回绑定到主连接的仓储集合。
func NewRepositories(db *gorm.DB, profiles *ProfileRepository) domain.Repositories {
	return repositoriesWithDB(db, profiles)
}

// TxManager 在单个数据库事务内提供绑定同一事务连接的仓储。
type TxManager struct {
	db       *gorm.DB
	profiles *ProfileRepository
}

// NewTxManager 构造事务管理器；profiles 用于在同一事务连接上构建档案仓储。
func NewTxManager(db *gorm.DB, profiles *ProfileRepository) *TxManager {
	return &TxManager{db: db, profiles: profiles}
}

// WithinTx 在事务内执行 fn，fn 返回错误时回滚。
func (m *TxManager) WithinTx(ctx context.Context, fn func(ctx context.Context, repos domain.Repositories) error) error {
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(ctx, repositoriesWithDB(tx, m.profiles.WithDB(tx)))
	})
}

// ---------- 幂等操作快照 ----------

type operationRepository struct{ db *gorm.DB }

func (r *operationRepository) FindByOperation(ctx context.Context, tenantID, operationID uuid.UUID) (*domain.IdentityOperation, error) {
	var row IdentityOperationRow
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND operation_id = ?", tenantID, operationID).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return operationToEntity(&row), nil
}

func (r *operationRepository) Create(ctx context.Context, operation *domain.IdentityOperation) error {
	return r.db.WithContext(ctx).Create(operationFromEntity(operation)).Error
}

func (r *operationRepository) DeleteByProfile(ctx context.Context, tenantID, profileID uuid.UUID) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND profile_id = ?", tenantID, profileID).
		Delete(&IdentityOperationRow{}).Error
}

// ---------- 人脸采集会话 ----------

type sessionRepository struct{ db *gorm.DB }

func (r *sessionRepository) FindByTokenHash(ctx context.Context, tokenHash string) (*domain.EmbedSession, error) {
	var row EmbedSessionRow
	err := r.db.WithContext(ctx).Where("token_hash = ?", tokenHash).Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return sessionToEntity(&row), nil
}

func (r *sessionRepository) FindByID(ctx context.Context, tenantID, id uuid.UUID) (*domain.EmbedSession, error) {
	var row EmbedSessionRow
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return sessionToEntity(&row), nil
}

func (r *sessionRepository) Create(ctx context.Context, session *domain.EmbedSession) error {
	return r.db.WithContext(ctx).Create(sessionFromEntity(session)).Error
}

func (r *sessionRepository) SetStatus(ctx context.Context, id uuid.UUID, status string) error {
	return r.db.WithContext(ctx).Model(&EmbedSessionRow{}).
		Where("id = ?", id).Update("status", status).Error
}

func (r *sessionRepository) RotateTokenHash(ctx context.Context, id uuid.UUID, oldHash, newHash string) (bool, error) {
	result := r.db.WithContext(ctx).Model(&EmbedSessionRow{}).
		Where("id = ? AND token_hash = ?", id, oldHash).
		Update("token_hash", newHash)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *sessionRepository) ConsumeChallenge(ctx context.Context, id uuid.UUID, challengeID, nonce string, now time.Time) (bool, error) {
	result := r.db.WithContext(ctx).Model(&EmbedSessionRow{}).
		Where("id = ? AND status = ? AND challenge_consumed_at IS NULL AND challenge_id = ? AND challenge_nonce = ? AND challenge_expires_at > ?",
			id, "active", challengeID, nonce, now).
		Updates(map[string]any{"status": "processing", "challenge_consumed_at": now})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *sessionRepository) Update(ctx context.Context, id uuid.UUID, update domain.SessionUpdate) error {
	updates := map[string]any{"status": update.Status}
	if update.ResultJSON != nil {
		updates["result_json"] = *update.ResultJSON
	}
	if update.MismatchPhotosEnc != nil {
		updates["mismatch_photos_enc"] = *update.MismatchPhotosEnc
	}
	if update.ProfileRevisionUUID != nil {
		updates["profile_revision_uuid"] = *update.ProfileRevisionUUID
	}
	return r.db.WithContext(ctx).Model(&EmbedSessionRow{}).Where("id = ?", id).Updates(updates).Error
}

// ---------- 认证历史 ----------

type historyRepository struct{ db *gorm.DB }

func (r *historyRepository) Create(ctx context.Context, history *domain.IdentityHistory) error {
	return r.db.WithContext(ctx).Create(historyFromEntity(history)).Error
}

func (r *historyRepository) ListByUser(ctx context.Context, tenantID uuid.UUID, userID string, beforeSeq *int64, limit int) ([]domain.IdentityHistory, error) {
	query := r.db.WithContext(ctx).Model(&IdentityHistoryRow{}).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID)
	if beforeSeq != nil {
		query = query.Where("seq_id < ?", *beforeSeq)
	}
	var rows []IdentityHistoryRow
	if err := query.Order("seq_id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.IdentityHistory, 0, len(rows))
	for i := range rows {
		out = append(out, *historyToEntity(&rows[i]))
	}
	return out, nil
}

func (r *historyRepository) FindByRecordID(ctx context.Context, tenantID uuid.UUID, userID string, recordID uuid.UUID) (*domain.IdentityHistory, error) {
	var row IdentityHistoryRow
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND record_id = ?", tenantID, userID, recordID).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return historyToEntity(&row), nil
}

// ---------- 回调事件 ----------

type callbackEventRepository struct{ db *gorm.DB }

func (r *callbackEventRepository) Create(ctx context.Context, event *domain.CallbackEvent) error {
	return r.db.WithContext(ctx).Create(callbackEventFromEntity(event)).Error
}

func (r *callbackEventRepository) FindLatest(ctx context.Context, tenantID, sessionID uuid.UUID) (*domain.CallbackEvent, error) {
	var row CallbackEventRow
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND embed_session_id = ?", tenantID, sessionID).
		Order("created_at DESC").Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return callbackEventToEntity(&row), nil
}

func (r *callbackEventRepository) UpdateStatus(ctx context.Context, eventID uuid.UUID, update domain.CallbackEventUpdate) error {
	return r.db.WithContext(ctx).Model(&CallbackEventRow{}).Where("event_id = ?", eventID).
		Updates(map[string]any{
			"status":           update.Status,
			"last_http_status": update.LastHTTPStatus,
			"failure_code":     update.FailureCode,
			"completed_at":     update.CompletedAt,
		}).Error
}

// ---------- 证件核验票据 ----------

type verificationRepository struct{ db *gorm.DB }

func (r *verificationRepository) Create(ctx context.Context, verification *domain.IdentityVerification) error {
	return r.db.WithContext(ctx).Create(verificationFromEntity(verification)).Error
}

func (r *verificationRepository) FindByID(ctx context.Context, tenantID, id uuid.UUID) (*domain.IdentityVerification, error) {
	var row IdentityVerificationRow
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return verificationToEntity(&row), nil
}

func (r *verificationRepository) DeleteExpiredForUser(ctx context.Context, tenantID uuid.UUID, userID string, now time.Time) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND expires_at < ?", tenantID, userID, now).
		Delete(&IdentityVerificationRow{}).Error
}

func (r *verificationRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&IdentityVerificationRow{}, "id = ?", id).Error
}
