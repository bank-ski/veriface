package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// verificationPayload 是票据加密保存的识别结果：字段、人像裁剪图与人脸向量，
// 不保存证件完整照片。
type verificationPayload struct {
	FullName       string    `json:"full_name"`
	DocumentNumber string    `json:"document_number"`
	CPF            string    `json:"cpf"`
	BirthDate      string    `json:"birth_date,omitempty"`
	Embedding      []float32 `json:"embedding"`
	Portrait       []byte    `json:"portrait"`
	IssuingCountry string    `json:"issuing_country,omitempty"`
}

// VerifyDocument 只读核验：完成建档同等的证件判定（人像、姓名、有效期、号码、查重、
// 用户绑定），不写档案，通过后签发短期票据供 enroll 复用识别结果。
func (s *Service) VerifyDocument(ctx context.Context, caller *domain.AuthenticatedCaller,
	userID, documentType, issuingCountry string, front []byte, frontContentType string,
	back []byte, backContentType string) (*VerificationResult, *domain.APIError) {
	documentType, ok := domain.ResolveDocumentType(documentType)
	if !ok {
		return nil, domain.NewError("IDENTITY_INVALID")
	}
	issuingCountry = strings.ToUpper(strings.TrimSpace(issuingCountry))
	if apiErr := domain.ValidateDocumentIssuingCountry(documentType, issuingCountry); apiErr != nil {
		return nil, apiErr
	}
	if apiErr := domain.ValidateDocumentSides(documentType, back); apiErr != nil {
		return nil, apiErr
	}
	if same, tolerated := domain.SameSides(documentType, front, back); same {
		if !tolerated {
			return nil, domain.NewError("IDENTITY_DOCUMENT_DUPLICATE_SIDES")
		}
		back, backContentType = nil, ""
	}

	// 识别与人像提取都在归档规格的图上做；票据保存字段、人像裁剪图与人脸向量，
	// 供建档直接写入档案。票据摘要仍按上传原图记录，供建档时校验两次上传的是同一份文件。
	procFront, procFrontType := s.archivePhoto(front, frontContentType)
	procBack, procBackType := s.archivePhoto(back, backContentType)

	extracted, engineErr := s.Engine.ExtractDocument(ctx, documentType, issuingCountry, procFront, procFrontType, procBack, procBackType)
	if engineErr != nil {
		slog.Error("证件核验失败", "err", engineErr, "document_type", documentType, "user_id", userID)
		return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
	}
	normalizedDocNumber, apiErr := domain.ValidateDocumentExtraction(documentType, extracted, true)
	if apiErr != nil {
		return nil, apiErr
	}
	if apiErr := domain.ValidateDocumentPortrait(documentType, extracted); apiErr != nil {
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
	verification, apiErr := s.issueVerification(ctx, caller.TenantID, userID, documentType, issuingCountry, front, back, extracted, now)
	if apiErr != nil {
		return nil, apiErr
	}
	return &VerificationResult{
		VerificationID: verification.ID.String(),
		ExpiresAt:      verification.ExpiresAt.Format(time.RFC3339),
		FullName:       strings.TrimSpace(extracted.FullName),
		DocumentNumber: normalizedDocNumber,
		CPF:            strings.TrimSpace(extracted.CPF),
	}, nil
}

// checkFingerprint 按证件号指纹查重；无号码时跳过。
func (s *Service) checkFingerprint(ctx context.Context, normalizedDocNumber string) *domain.APIError {
	if normalizedDocNumber == "" {
		return nil
	}
	fingerprint := domain.DocumentNumberFingerprint(s.Config.APIKeySecret, normalizedDocNumber)
	existing, findErr := s.Repos.Profiles.FindByFingerprint(ctx, fingerprint)
	if findErr != nil && !errors.Is(findErr, domain.ErrNotFound) {
		slog.Error("按证件号指纹查重失败", "err", findErr)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return domain.CheckDocumentFingerprint(existing)
}

// checkUserBinding 检查该用户是否已绑定其他证件；一人一档。
func (s *Service) checkUserBinding(ctx context.Context, tenantID uuid.UUID, userID string) *domain.APIError {
	row, findErr := s.Repos.Profiles.Find(ctx, tenantID, userID)
	if findErr != nil {
		if errors.Is(findErr, domain.ErrNotFound) {
			return nil
		}
		slog.Error("查询用户档案绑定失败", "err", findErr, "user_id", userID)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return domain.CheckDocumentBinding(row)
}

// issueVerification 加密保存识别字段与人脸向量并签发票据；同一用户的历史过期票据顺手清理。
func (s *Service) issueVerification(ctx context.Context, tenantID uuid.UUID, userID, documentType, issuingCountry string,
	front, back []byte, extracted *domain.DocumentExtractionOutcome, now time.Time) (*domain.IdentityVerification, *domain.APIError) {
	payload := verificationPayload{FullName: strings.TrimSpace(extracted.FullName),
		DocumentNumber: strings.TrimSpace(extracted.DocumentNumber), CPF: strings.TrimSpace(extracted.CPF),
		BirthDate: strings.TrimSpace(extracted.BirthDate),
		Embedding: extracted.FaceEmbedding, Portrait: extracted.Portrait, IssuingCountry: issuingCountry}
	encoded, err := json.Marshal(payload)
	if err != nil {
		slog.Error("序列化核验票据内容失败", "err", err, "user_id", userID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	sealed, err := s.Crypto.Encrypt(tenantID, string(encoded))
	if err != nil {
		slog.Error("加密核验票据失败", "err", err, "user_id", userID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if delErr := s.Repos.Verifications.DeleteExpiredForUser(ctx, tenantID, userID, now); delErr != nil {
		slog.Warn("清理过期核验票据失败", "err", delErr, "user_id", userID)
	}
	record := domain.IdentityVerification{
		ID: uuid.New(), TenantID: tenantID, UserID: userID, DocumentType: documentType,
		FrontDigest: domain.SHA256Hex(front), BackDigest: domain.SHA256Hex(back),
		FieldsCiphertext: sealed, ExpiresAt: now.Add(domain.VerificationTTL), CreatedAt: now,
	}
	if err := s.Repos.Verifications.Create(ctx, &record); err != nil {
		slog.Error("写入核验票据失败", "err", err, "user_id", userID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return &record, nil
}

// loadVerification 读取并校验票据；过期返回 EXPIRED，内容不符返回 INVALID。
func (s *Service) loadVerification(ctx context.Context, tenantID uuid.UUID, verificationID uuid.UUID,
	userID, documentType, issuingCountry string, front, back []byte, now time.Time) (*domain.DocumentExtractionOutcome, *domain.IdentityVerification, *domain.APIError) {
	record, err := s.Repos.Verifications.FindByID(ctx, tenantID, verificationID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, domain.NewError("IDENTITY_VERIFICATION_INVALID")
		}
		slog.Error("查询核验票据失败", "err", err, "user_id", userID)
		return nil, nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if !now.Before(record.ExpiresAt) {
		if delErr := s.Repos.Verifications.Delete(ctx, record.ID); delErr != nil {
			slog.Warn("删除过期核验票据失败", "err", delErr)
		}
		return nil, nil, domain.NewError("IDENTITY_VERIFICATION_EXPIRED")
	}
	if !record.Matches(tenantID, userID, documentType, front, back, now) {
		return nil, nil, domain.NewError("IDENTITY_VERIFICATION_INVALID")
	}
	plaintext, err := s.Crypto.Decrypt(tenantID, record.FieldsCiphertext)
	if err != nil {
		slog.Error("解密核验票据失败", "err", err, "user_id", userID)
		return nil, nil, domain.NewError("IDENTITY_VERIFICATION_INVALID")
	}
	var payload verificationPayload
	if unmarshalErr := json.Unmarshal([]byte(plaintext), &payload); unmarshalErr != nil {
		slog.Error("解析核验票据内容失败", "err", unmarshalErr, "user_id", userID)
		return nil, nil, domain.NewError("IDENTITY_VERIFICATION_INVALID")
	}
	if payload.IssuingCountry != "" && strings.TrimSpace(issuingCountry) != "" &&
		!strings.EqualFold(payload.IssuingCountry, strings.TrimSpace(issuingCountry)) {
		return nil, nil, domain.NewError("IDENTITY_VERIFICATION_INVALID")
	}
	return &domain.DocumentExtractionOutcome{
		Success: true, FullName: payload.FullName, DocumentNumber: payload.DocumentNumber,
		CPF: payload.CPF, BirthDate: payload.BirthDate, FaceEmbedding: payload.Embedding, Portrait: payload.Portrait,
	}, record, nil
}

// consumeVerification 删除已复用的票据；删除失败由过期清理兜底，不影响建档结果。
func (s *Service) consumeVerification(ctx context.Context, record *domain.IdentityVerification) {
	if record == nil {
		return
	}
	if err := s.Repos.Verifications.Delete(ctx, record.ID); err != nil {
		slog.Warn("删除已使用核验票据失败", "err", err)
	}
}
