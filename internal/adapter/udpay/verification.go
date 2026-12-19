package udpay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

// verificationTTL 是只读核验票据的有效期；enroll 必须在有效期内复用。
const verificationTTL = 10 * time.Minute

// verificationPayload 是票据加密保存的识别结果：仅字段与人脸向量，不含图片。
type verificationPayload struct {
	FullName       string    `json:"full_name"`
	DocumentNumber string    `json:"document_number"`
	CPF            string    `json:"cpf"`
	Embedding      []float32 `json:"embedding"`
}

// VerifyDocument 只读核验：完成建档同等的证件判定（人像、姓名、有效期、号码、查重、
// 用户绑定），不写档案，通过后签发短期票据供 enroll 复用识别结果。
func (s *Service) VerifyDocument(ctx context.Context, caller *AuthenticatedCaller,
	userID, documentType string, front []byte, frontContentType string,
	back []byte, backContentType string) (map[string]any, *APIError) {
	engineType, businessType, ok := resolveDocumentType(documentType)
	if !ok {
		return nil, NewError("IDENTITY_INVALID")
	}
	documentType = businessType
	if documentType == "passport" && len(back) > 0 {
		return nil, NewError("IDENTITY_INVALID")
	}
	if len(back) == 0 && !backOptionalDocumentTypes[documentType] {
		return nil, NewError("IDENTITY_DOCUMENT_BACK_REQUIRED")
	}
	if len(back) > 0 && bytes.Equal(front, back) {
		if documentType != "br_cnh" {
			return nil, NewError("IDENTITY_DOCUMENT_DUPLICATE_SIDES")
		}
		back, backContentType = nil, ""
	}

	// 防伪检测用原始上传图（归档重编码会干扰文件/纹理信号），未通过直接中断。
	if apiErr := s.checkFraud(front); apiErr != nil {
		return nil, apiErr
	}

	// 识别与人像校验都在归档规格的图上做，与建档存下的是同一份：质检能过，之后认证就一定能比对。
	// 票据摘要仍按上传原图记录，供建档时校验两次上传的是同一份文件。
	procFront, procFrontType := archivePhoto(front, frontContentType)
	procBack, procBackType := archivePhoto(back, backContentType)

	extracted, engineErr := s.Engine.ExtractDocument(ctx, engineType, procFront, procFrontType, procBack, procBackType)
	if engineErr != nil {
		slog.Error("证件核验失败", "err", engineErr, "document_type", documentType, "user_id", userID)
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	normalizedDocNumber, apiErr := s.validateExtraction(documentType, extracted, true)
	if apiErr != nil {
		return nil, apiErr
	}
	// 票据保存归一化后的号码，enroll 复用时不因原始格式差异重复换算。
	extracted.DocumentNumber = normalizedDocNumber
	if apiErr := s.checkFingerprint(ctx, normalizedDocNumber); apiErr != nil {
		return nil, apiErr
	}
	if apiErr := s.checkUserBinding(ctx, caller.TenantID, userID); apiErr != nil {
		return nil, apiErr
	}

	now := time.Now().UTC()
	verification, apiErr := s.issueVerification(ctx, caller.TenantID, userID, documentType, front, back, extracted, now)
	if apiErr != nil {
		return nil, apiErr
	}
	return map[string]any{
		"verification_id": verification.ID.String(),
		"expires_at":      verification.ExpiresAt.Format(time.RFC3339),
		"full_name":       strings.TrimSpace(extracted.FullName),
		"document_number": normalizedDocNumber,
		"cpf":             strings.TrimSpace(extracted.CPF),
	}, nil
}

// validateExtraction 对引擎结果做成功、过期、号码与姓名判定；verify 与 enroll 共用。
func (s *Service) validateExtraction(documentType string, extracted *DocumentExtractionOutcome, requireName bool) (string, *APIError) {
	if extracted == nil {
		return "", NewError("IDENTITY_DOCUMENT_FIELDS_UNREADABLE")
	}
	if !extracted.Success {
		return "", NewError(extracted.ErrorCode)
	}
	if extracted.IsExpired {
		if documentType == "passport" {
			return "", NewError("IDENTITY_PASSPORT_EXPIRED")
		}
		return "", NewError("IDENTITY_DOCUMENT_EXPIRED")
	}
	normalized, apiErr := resolveDocumentNumber(documentType, extracted.DocumentNumber)
	if apiErr != nil {
		return "", apiErr
	}
	if requireName && strings.TrimSpace(extracted.FullName) == "" {
		return "", NewError("IDENTITY_DOCUMENT_FIELDS_UNREADABLE")
	}
	return normalized, nil
}

// checkFingerprint 按证件号指纹查重；无号码时跳过。
func (s *Service) checkFingerprint(ctx context.Context, normalizedDocNumber string) *APIError {
	if normalizedDocNumber == "" {
		return nil
	}
	fingerprint := IdswyftDocumentNumberFingerprint(s.Config.APIKeySecret, normalizedDocNumber)
	if existing, findErr := s.Profiles.FindByFingerprint(ctx, fingerprint); findErr == nil && existing != nil {
		return NewError("IDENTITY_DOCUMENT_ALREADY_RECORDED")
	} else if findErr != nil && !isDBNotFound(findErr) {
		slog.Error("按证件号指纹查重失败", "err", findErr)
		return NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
}

// checkUserBinding 检查该用户是否已绑定其他证件；一人一档。
func (s *Service) checkUserBinding(ctx context.Context, tenantID uuid.UUID, userID string) *APIError {
	row, findErr := s.Profiles.Find(ctx, tenantID, userID)
	switch {
	case findErr == nil && row.PassportDigest != nil:
		return NewError("IDENTITY_EXISTS")
	case findErr != nil && !isDBNotFound(findErr):
		slog.Error("查询用户档案绑定失败", "err", findErr, "user_id", userID)
		return NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
}

// issueVerification 加密保存识别字段与人脸向量并签发票据；同一用户的历史过期票据顺手清理。
func (s *Service) issueVerification(ctx context.Context, tenantID uuid.UUID, userID, documentType string,
	front, back []byte, extracted *DocumentExtractionOutcome, now time.Time) (*IdentityVerification, *APIError) {
	payload := verificationPayload{FullName: strings.TrimSpace(extracted.FullName),
		DocumentNumber: strings.TrimSpace(extracted.DocumentNumber), CPF: strings.TrimSpace(extracted.CPF),
		Embedding: extracted.FaceEmbedding}
	encoded, err := json.Marshal(payload)
	if err != nil {
		slog.Error("序列化核验票据内容失败", "err", err, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	sealed, err := s.Crypto.Encrypt(tenantID, string(encoded))
	if err != nil {
		slog.Error("加密核验票据失败", "err", err, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	if delErr := s.DB.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND expires_at < ?", tenantID, userID, now).
		Delete(&IdentityVerification{}).Error; delErr != nil {
		slog.Warn("清理过期核验票据失败", "err", delErr, "user_id", userID)
	}
	record := IdentityVerification{
		ID: uuid.New(), TenantID: tenantID, UserID: userID, DocumentType: documentType,
		FrontDigest: sha256Hex(front), BackDigest: sha256Hex(back),
		FieldsCiphertext: sealed, ExpiresAt: now.Add(verificationTTL), CreatedAt: now,
	}
	if err := s.DB.WithContext(ctx).Create(&record).Error; err != nil {
		slog.Error("写入核验票据失败", "err", err, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	return &record, nil
}

// loadVerification 读取并校验票据；过期返回 EXPIRED，内容不符返回 INVALID。
func (s *Service) loadVerification(ctx context.Context, tenantID uuid.UUID, verificationID uuid.UUID,
	userID, documentType string, front, back []byte, now time.Time) (*DocumentExtractionOutcome, *IdentityVerification, *APIError) {
	var record IdentityVerification
	if err := s.DB.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", verificationID, tenantID).Take(&record).Error; err != nil {
		if isDBNotFound(err) {
			return nil, nil, NewError("IDENTITY_VERIFICATION_INVALID")
		}
		slog.Error("查询核验票据失败", "err", err, "user_id", userID)
		return nil, nil, NewError("IDENTITY_UNAVAILABLE")
	}
	if !now.Before(record.ExpiresAt) {
		if delErr := s.DB.WithContext(ctx).Delete(&IdentityVerification{}, "id = ?", record.ID).Error; delErr != nil {
			slog.Warn("删除过期核验票据失败", "err", delErr)
		}
		return nil, nil, NewError("IDENTITY_VERIFICATION_EXPIRED")
	}
	if !verificationMatches(&record, tenantID, userID, documentType, front, back, now) {
		return nil, nil, NewError("IDENTITY_VERIFICATION_INVALID")
	}
	plaintext, err := s.Crypto.Decrypt(tenantID, record.FieldsCiphertext)
	if err != nil {
		slog.Error("解密核验票据失败", "err", err, "user_id", userID)
		return nil, nil, NewError("IDENTITY_VERIFICATION_INVALID")
	}
	var payload verificationPayload
	if unmarshalErr := json.Unmarshal([]byte(plaintext), &payload); unmarshalErr != nil {
		slog.Error("解析核验票据内容失败", "err", unmarshalErr, "user_id", userID)
		return nil, nil, NewError("IDENTITY_VERIFICATION_INVALID")
	}
	return &DocumentExtractionOutcome{
		Success: true, FullName: payload.FullName, DocumentNumber: payload.DocumentNumber,
		CPF: payload.CPF, FaceEmbedding: payload.Embedding,
	}, &record, nil
}

// verificationMatches 校验票据归属与图片摘要；纯函数便于单测。
func verificationMatches(record *IdentityVerification, tenantID uuid.UUID, userID, documentType string,
	front, back []byte, now time.Time) bool {
	if record == nil || record.TenantID != tenantID || record.UserID != userID ||
		record.DocumentType != documentType || !now.Before(record.ExpiresAt) {
		return false
	}
	return record.FrontDigest == sha256Hex(front) && record.BackDigest == sha256Hex(back)
}

// consumeVerification 删除已复用的票据；删除失败由过期清理兜底，不影响建档结果。
func (s *Service) consumeVerification(ctx context.Context, record *IdentityVerification) {
	if record == nil {
		return
	}
	if err := s.DB.WithContext(ctx).Delete(&IdentityVerification{}, "id = ?", record.ID).Error; err != nil {
		slog.Warn("删除已使用核验票据失败", "err", err)
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
