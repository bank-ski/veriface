package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// FaceEmbeddingUpdate 固定审批对应的档案和操作号，重试不得改用当前档案。
type FaceEmbeddingUpdate struct {
	ProfileID   uuid.UUID
	Revision    string
	OperationID uuid.UUID
}

// 与建档共用已加密的幂等表。快照不保存照片或向量，不含建档回执的 user_id 字段。
type faceEmbeddingReceipt struct {
	Expected string `json:"expected_revision"`
	Digest   string `json:"face_image_digest"`
	Next     string `json:"face_revision"`
}

func (s *Service) faceReceipt(ctx context.Context, tenant uuid.UUID, user string, update FaceEmbeddingUpdate, digest string) (string, *domain.APIError) {
	op, err := s.Repos.Operations.FindByOperation(ctx, tenant, update.OperationID)
	if errors.Is(err, domain.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if op.UserID != user || op.ProfileID != update.ProfileID {
		return "", domain.NewError("IDENTITY_CHANGED")
	}
	raw, err := s.Crypto.Decrypt(tenant, op.ResponseSnapshotEnc)
	var saved faceEmbeddingReceipt
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
		return "", domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if saved.Expected != update.Revision || saved.Digest != digest || saved.Next == "" {
		return "", domain.NewError("IDENTITY_CHANGED")
	}
	return saved.Next, nil
}

// ReplaceFaceEmbedding 提取时不持有数据库锁。向量写入和幂等回执在同一事务中提交。
func (s *Service) ReplaceFaceEmbedding(ctx context.Context, tenant uuid.UUID, user string, image []byte, update FaceEmbeddingUpdate) (string, *domain.APIError) {
	if _, err := uuid.Parse(update.Revision); err != nil || update.OperationID == uuid.Nil || update.ProfileID == uuid.Nil {
		return "", domain.NewError("IDENTITY_INVALID")
	}
	digest := domain.SHA256Hex(image)
	row, err := s.Repos.Profiles.Find(ctx, tenant, user)
	if errors.Is(err, domain.ErrNotFound) {
		return "", domain.NewError("IDENTITY_NOT_FOUND")
	}
	if err != nil {
		return "", domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if row.ID != update.ProfileID || !row.DocumentBound() {
		return "", domain.NewError("IDENTITY_CHANGED")
	}
	if next, e := s.faceReceipt(ctx, tenant, user, update, digest); e != nil || next != "" {
		return next, e
	}
	if row.Revision() != update.Revision {
		return "", domain.NewError("IDENTITY_CHANGED")
	}
	embedding, _, err := s.Engine.ExtractFacePortrait(ctx, image)
	if err != nil {
		return "", apiError(err, "FACE_DEMO_UNAVAILABLE")
	}
	if len(embedding) == 0 {
		return "", domain.NewError("FACE_DEMO_NO_FACE")
	}
	next := uuid.NewString()
	receipt := faceEmbeddingReceipt{Expected: update.Revision, Digest: digest, Next: next}
	enc, err := s.Crypto.Encrypt(tenant, string(mustJSON(receipt)))
	if err != nil {
		return "", domain.NewError("IDENTITY_UNAVAILABLE")
	}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context, repos domain.Repositories) error {
		if err := repos.Profiles.ReplaceFaceEmbedding(ctx, row, embedding, next); err != nil {
			return err
		}
		return repos.Operations.Create(ctx, &domain.IdentityOperation{
			ID: uuid.New(), TenantID: tenant, OperationID: update.OperationID, UserID: user, ProfileID: row.ID,
			ResponseSnapshotEnc: enc, CreatedAt: time.Now().UTC(),
		})
	})
	if err != nil {
		// 并发同一操作可能已提交，版本冲突时只回放完全相同的请求。
		if saved, e := s.faceReceipt(ctx, tenant, user, update, digest); e != nil || saved != "" {
			return saved, e
		}
		slog.Warn("替换人脸向量事务未完成", "operation_id", update.OperationID)
		return "", apiError(err, "IDENTITY_UNAVAILABLE")
	}
	return next, nil
}
