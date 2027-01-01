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

// SaveDocument 复刻 SaveDocumentAsync：HMAC 字段回执校验 → 幂等重放 → 引擎提取 →
// 过期/号码校验 → 同证件号去重 → 档案 upsert + 历史与幂等快照。
// portraitOnly 为人工审核补建档专用：尝试正面人像门禁并保存人像裁剪图与向量，
// 门禁不通过时按无人像兜底建档；跳过证件字段校验与大模型抽取；确认证件号 confirmedDocumentNumber
// 用于证件号指纹查重。
func (s *Service) SaveDocument(ctx context.Context, caller *domain.AuthenticatedCaller,
	userID, documentType, issuingCountry string, front []byte, frontContentType string,
	back []byte, backContentType string, verificationID, operationID *uuid.UUID, rawOperationID,
	includeFieldsHeader string, portraitOnly bool, confirmedDocumentNumber string) (*ProfileResult, *domain.APIError) {
	submittedType := documentType
	documentType, ok := domain.ResolveDocumentType(documentType)
	if !ok {
		return nil, domain.NewError("IDENTITY_INVALID")
	}
	includeFields := false
	if portraitOnly {
		if verificationID != nil || strings.TrimSpace(includeFieldsHeader) != "" {
			return nil, domain.NewError("IDENTITY_INVALID")
		}
	} else {
		issuingCountry = strings.ToUpper(strings.TrimSpace(issuingCountry))
		if apiErr := domain.ValidateDocumentIssuingCountry(documentType, issuingCountry); apiErr != nil {
			return nil, apiErr
		}
		var apiErr *domain.APIError
		includeFields, apiErr = domain.ValidateFieldsReceipt(s.Config.FaceWebhookKey, caller.RawAPIKey,
			rawOperationID, userID, submittedType, includeFieldsHeader, front, back, operationID != nil)
		if apiErr != nil {
			return nil, apiErr
		}
	}

	if operationID != nil {
		existing, err := s.Repos.Operations.FindByOperation(ctx, caller.TenantID, *operationID)
		if err == nil {
			snapshot, decErr := decryptOperationSnapshot(s.Crypto, caller.TenantID, existing)
			if decErr != nil {
				slog.Error("解密幂等操作快照失败", "err", decErr, "operation_id", *operationID)
				return nil, domain.NewError("IDENTITY_UNAVAILABLE")
			}
			if snapshot.UserID != userID {
				return nil, domain.NewError("IDENTITY_INVALID")
			}
			if !includeFields {
				snapshot.DocumentFields = nil
			}
			return snapshot, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			slog.Error("查询幂等操作快照失败", "err", err, "operation_id", *operationID)
			return nil, domain.NewError("IDENTITY_UNAVAILABLE")
		}
	}

	// 正反面同一张图：idswyft 对 br_cnh 保留兼容（老客户端会把正面传两次），
	// 其余类型一律 422；CPay 以 _DUPLICATE_SIDES 后缀映射为“证件异常”。
	if same, tolerated := domain.SameSides(documentType, front, back); same {
		if tolerated {
			back, backContentType = nil, ""
		} else {
			return nil, domain.NewError("IDENTITY_DOCUMENT_DUPLICATE_SIDES")
		}
	}

	// 识别与人像提取都在归档规格的图上做；档案只保存提取出的人像裁剪图与人脸向量。
	// HMAC、票据摘要、同图判定与证件摘要仍按上传原图计算。
	storedFront, storedFrontType := s.archivePhoto(front, frontContentType)
	var storedBack []byte
	var storedBackType string
	if !portraitOnly {
		storedBack, storedBackType = s.archivePhoto(back, backContentType)
	}

	var extracted *domain.DocumentExtractionOutcome
	var verification *domain.IdentityVerification
	if portraitOnly {
		outcome, engineErr := s.Engine.ExtractPortraitOnly(ctx, documentType, storedFront)
		if engineErr != nil {
			slog.Error("证件人像门禁失败", "err", engineErr, "document_type", documentType, "user_id", userID)
			return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
		}
		if outcome == nil || !outcome.Success {
			code := "IDENTITY_DOCUMENT_NO_FACE"
			if outcome != nil && outcome.ErrorCode != "" {
				code = outcome.ErrorCode
			}
			slog.Info("人工补建档人像门禁未通过，按无人像建档", "code", code, "document_type", documentType, "user_id", userID)
			extracted = &domain.DocumentExtractionOutcome{Success: true}
		} else {
			extracted = outcome
		}
	} else if verificationID != nil {
		loaded, record, apiErr := s.loadVerification(ctx, caller.TenantID, *verificationID, userID, documentType, issuingCountry, front, back, time.Now().UTC())
		if apiErr != nil {
			return nil, apiErr
		}
		extracted, verification = loaded, record
	} else {
		outcome, engineErr := s.Engine.ExtractDocument(ctx, documentType, issuingCountry, storedFront, storedFrontType, storedBack, storedBackType)
		if engineErr != nil {
			slog.Error("证件提取失败", "err", engineErr, "document_type", documentType, "user_id", userID)
			return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
		}
		extracted = outcome
	}
	var normalizedDocNumber string
	if portraitOnly {
		if len(extracted.Portrait) > 0 || len(extracted.FaceEmbedding) > 0 {
			if apiErr := domain.ValidateDocumentPortrait(documentType, extracted); apiErr != nil {
				return nil, apiErr
			}
		}
		if normalized, ok := domain.NormalizeDocumentNumber(confirmedDocumentNumber); ok {
			normalizedDocNumber = normalized
		}
	} else {
		var apiErr *domain.APIError
		normalizedDocNumber, apiErr = domain.ValidateDocumentExtraction(documentType, extracted, includeFields)
		if apiErr != nil {
			return nil, apiErr
		}
		if apiErr := domain.ValidateDocumentPortrait(documentType, extracted); apiErr != nil {
			return nil, apiErr
		}
	}
	fingerprint := ""
	if normalizedDocNumber != "" {
		fingerprint = domain.DocumentNumberFingerprint(s.Config.APIKeySecret, normalizedDocNumber)
	}

	now := time.Now().UTC()
	docFields := domain.DocumentFields{FullName: strings.TrimSpace(extracted.FullName),
		DocumentNumber: normalizedDocNumber, CPF: strings.TrimSpace(extracted.CPF)}
	archivePhotos := []domain.FacePhoto{}
	if len(extracted.Portrait) > 0 {
		portraitMime, ok := domain.DetectStoredImageMime(extracted.Portrait)
		if !ok {
			portraitMime = "image/jpeg"
		}
		archivePhotos = []domain.FacePhoto{
			{Type: "document_portrait", MimeType: portraitMime, Timestamp: now.UnixMilli(), Base64: base64Std(extracted.Portrait)},
		}
	}
	// 档案只保存证件提取的人像裁剪图与人脸向量，不再保存证件完整照片与认证自拍照。
	binding := domain.DocumentBinding{
		DocumentType: documentType, Portrait: extracted.Portrait, Embedding: extracted.FaceEmbedding,
		Digest:      domain.DocumentDigest(documentType, front, back),
		Fingerprint: fingerprint, Fields: docFields,
	}
	photosEnc, photosEncErr := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(archivePhotos)))
	if photosEncErr != nil {
		slog.Error("加密证件归档照片失败", "err", photosEncErr, "user_id", userID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	history := domain.IdentityHistory{
		RecordID: uuid.New(), TenantID: caller.TenantID, UserID: userID,
		Operation: "document", DocumentType: &documentType, Status: "passed",
		PhotoCount: len(archivePhotos), PhotosEnc: &photosEnc,
		CreatedAt: now, CompletedAt: &now,
	}

	var response *ProfileResult
	var txAPIErr *domain.APIError
	errRollback := errors.New("save document rollback")
	err := s.Tx.WithinTx(ctx, func(ctx context.Context, repos domain.Repositories) error {
		// 事务内再次检查操作快照，兼容并发重放：命中即返回首次结果。
		if operationID != nil {
			existing, findErr := repos.Operations.FindByOperation(ctx, caller.TenantID, *operationID)
			switch {
			case findErr == nil:
				snapshot, decErr := decryptOperationSnapshot(s.Crypto, caller.TenantID, existing)
				if decErr != nil {
					slog.Error("解密幂等操作快照失败", "err", decErr, "operation_id", *operationID)
					txAPIErr = domain.NewError("IDENTITY_UNAVAILABLE")
					return errRollback
				}
				if snapshot.UserID != userID {
					txAPIErr = domain.NewError("IDENTITY_INVALID")
					return errRollback
				}
				if !includeFields {
					snapshot.DocumentFields = nil
				}
				response = snapshot
				return nil
			case !errors.Is(findErr, domain.ErrNotFound):
				slog.Error("查询幂等操作快照失败", "err", findErr, "operation_id", *operationID)
				txAPIErr = domain.NewError("IDENTITY_UNAVAILABLE")
				return errRollback
			}
		}
		if normalizedDocNumber != "" {
			existing, findErr := repos.Profiles.FindByFingerprint(ctx, fingerprint)
			if findErr != nil && !errors.Is(findErr, domain.ErrNotFound) {
				slog.Error("按证件号指纹查重失败", "err", findErr)
				txAPIErr = domain.NewError("IDENTITY_UNAVAILABLE")
				return errRollback
			}
			if apiErr := domain.CheckDocumentFingerprint(existing); apiErr != nil {
				txAPIErr = apiErr
				return errRollback
			}
		}
		row, findErr := repos.Profiles.Find(ctx, caller.TenantID, userID)
		if findErr != nil && !errors.Is(findErr, domain.ErrNotFound) {
			slog.Error("查询身份档案失败", "err", findErr, "user_id", userID)
			txAPIErr = domain.NewError("IDENTITY_UNAVAILABLE")
			return errRollback
		}
		if findErr == nil {
			if apiErr := domain.CheckDocumentBinding(row); apiErr != nil {
				txAPIErr = apiErr
				return errRollback
			}
		} else {
			var preferredID *uuid.UUID
			if operationID != nil {
				preferredID = operationID
			}
			row, findErr = repos.Profiles.Ensure(ctx, caller.TenantID, userID, preferredID)
			if findErr != nil {
				// 并发同用户/同 operation 可能由另一事务先创建；回滚后统一回读并归类。
				slog.Warn("创建身份档案失败，回滚后回读确认", "err", findErr, "user_id", userID)
				return errRollback
			}
		}
		row, bindErr := repos.Profiles.BindDocument(ctx, row, binding)
		if bindErr != nil {
			txAPIErr = apiError(bindErr, "IDENTITY_UNAVAILABLE")
			return errRollback
		}
		if err := repos.History.Create(ctx, &history); err != nil {
			slog.Error("写入证件认证历史失败", "err", err, "user_id", userID)
			txAPIErr = domain.NewError("IDENTITY_UNAVAILABLE")
			return errRollback
		}
		if verification != nil {
			// 票据删除失败不影响档案事务；过期清理会兜底。
			if delErr := repos.Verifications.Delete(ctx, verification.ID); delErr != nil {
				slog.Warn("清理已使用核验票据失败", "err", delErr)
			}
		}
		var responseFields *domain.DocumentFields
		if includeFields {
			responseFields = &docFields
		}
		fullResponse := profileResult(row, responseFields, row.Revision())
		if operationID != nil {
			snapshotWithFields := profileResult(row, &docFields, row.Revision())
			snapshotEnc, encErr := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(snapshotWithFields)))
			if encErr != nil {
				slog.Error("加密幂等操作快照失败", "err", encErr, "operation_id", *operationID)
				txAPIErr = domain.NewError("IDENTITY_UNAVAILABLE")
				return errRollback
			}
			operation := domain.IdentityOperation{
				ID: uuid.New(), TenantID: caller.TenantID, OperationID: *operationID,
				UserID: userID, ProfileID: row.ID, ResponseSnapshotEnc: snapshotEnc, CreatedAt: now,
			}
			if err := repos.Operations.Create(ctx, &operation); err != nil {
				// operation 唯一冲突通常来自同 operation 并发首建；回滚后读取已提交快照。
				slog.Warn("写入幂等操作快照失败，回滚后回读确认", "err", err, "operation_id", *operationID)
				return errRollback
			}
		}
		response = fullResponse
		return nil
	})
	if txAPIErr != nil {
		// 事务内可能在操作快照检查之后看到并发同请求已提交的档案（指纹/用户已绑定冲突），
		// 再回读一次操作快照，命中则返回首次结果。
		if snapshot, ok := s.loadOperationSnapshot(ctx, caller.TenantID, operationID, userID, includeFields); ok {
			return snapshot, nil
		}
		return nil, txAPIErr
	}
	if err != nil {
		// 并发首建冲突后，优先返回另一事务已提交的同一 operation 快照。
		if snapshot, ok := s.loadOperationSnapshot(ctx, caller.TenantID, operationID, userID, includeFields); ok {
			return snapshot, nil
		}
		// 同用户不同 operation 并发时，另一个事务可能已绑定档案。
		if row, findErr := s.Repos.Profiles.Find(ctx, caller.TenantID, userID); findErr == nil {
			if apiErr := domain.CheckDocumentBinding(row); apiErr != nil {
				return nil, apiErr
			}
		} else if !errors.Is(findErr, domain.ErrNotFound) {
			slog.Error("回读身份档案失败", "err", findErr, "user_id", userID)
		}
		slog.Error("保存证件档案事务失败", "err", err, "user_id", userID, "document_type", documentType)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return response, nil
}

// loadOperationSnapshot 在并发建档冲突后回读已提交的幂等操作快照。
func (s *Service) loadOperationSnapshot(ctx context.Context, tenantID uuid.UUID, operationID *uuid.UUID,
	userID string, includeFields bool) (*ProfileResult, bool) {
	if operationID == nil {
		return nil, false
	}
	existing, findErr := s.Repos.Operations.FindByOperation(ctx, tenantID, *operationID)
	if findErr != nil {
		if !errors.Is(findErr, domain.ErrNotFound) {
			slog.Error("查询幂等操作快照失败", "err", findErr, "operation_id", *operationID)
		}
		return nil, false
	}
	snapshot, decErr := decryptOperationSnapshot(s.Crypto, tenantID, existing)
	if decErr != nil {
		slog.Error("解密幂等操作快照失败", "err", decErr, "operation_id", *operationID)
		return nil, false
	}
	if snapshot.UserID != userID {
		return nil, false
	}
	if !includeFields {
		snapshot.DocumentFields = nil
	}
	return snapshot, true
}

// decryptOperationSnapshot 解密幂等快照，供 SaveDocument 的首次/事务内重放共用。
func decryptOperationSnapshot(cipher Cipher, tenantID uuid.UUID, operation *domain.IdentityOperation) (*ProfileResult, error) {
	snapshotJSON, err := cipher.Decrypt(tenantID, operation.ResponseSnapshotEnc)
	if err != nil {
		return nil, err
	}
	var snapshot ProfileResult
	if json.Unmarshal([]byte(snapshotJSON), &snapshot) != nil {
		return nil, errors.New("snapshot invalid")
	}
	return &snapshot, nil
}

// PreviewDocument 是仅识别不建档的预识别：不写 profile、历史、失败计数。
// 只提取姓名与 CPF；正面无清晰人像、证件不符合所选国家/证件类型或已过期返回 422，
// 不可读降级为空字段由用户手填。
func (s *Service) PreviewDocument(ctx context.Context, documentType, issuingCountry string,
	front []byte, frontContentType string, back []byte, backContentType string) (*PreviewResult, *domain.APIError) {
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
			return &PreviewResult{}, nil
		}
		back, backContentType = nil, ""
	}

	// 预识别与提交核验用的是同一份归档规格的图，保证回填字段与提交时的校验结果一致。
	front, frontContentType = s.archivePhoto(front, frontContentType)
	back, backContentType = s.archivePhoto(back, backContentType)
	out, err := s.Engine.ExtractPreview(ctx, documentType, issuingCountry, front, frontContentType, back, backContentType)
	if err != nil {
		slog.Error("证件预识别失败", "err", err, "document_type", documentType)
		return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
	}
	if out != nil && out.ErrorCode != "" {
		return nil, domain.NewDocumentMismatchError(out.ErrorCode, out.SuggestedCountry, out.SuggestedDocumentType)
	}
	if out != nil {
		if apiErr := domain.ValidateDocumentExpiry(documentType, out.IsExpired); apiErr != nil {
			return nil, apiErr
		}
		if apiErr := domain.ValidateDocumentPreviewAge(out.BirthDate, time.Now().UTC()); apiErr != nil {
			return nil, apiErr
		}
	}
	fields := domain.ResolvePreviewFields(out)
	return &PreviewResult{
		FullName:       fields.FullName,
		DocumentNumber: fields.DocumentNumber,
		CPF:            fields.CPF,
	}, nil
}

// DeleteProfile 复刻 idswyft 语义：If-Match 仅允许删除未认证且版本匹配的档案（否则 412），
// 无 If-Match 时幂等整档删除；墓碑由 idswyft 表触发器写入。
func (s *Service) DeleteProfile(ctx context.Context, tenantID uuid.UUID, userID, ifMatchHeader, revisionHeader string) *domain.APIError {
	expectedProfileID, expectedRevision, apiErr := parseDeleteCondition(ifMatchHeader, revisionHeader)
	if apiErr != nil {
		return apiErr
	}
	var cleanupID *uuid.UUID
	if expectedProfileID == nil {
		row, findErr := s.Repos.Profiles.Find(ctx, tenantID, userID)
		switch {
		case findErr == nil:
			id := row.ID
			cleanupID = &id
		case !errors.Is(findErr, domain.ErrNotFound):
			slog.Error("删除档案前查询身份档案失败", "err", findErr, "user_id", userID)
			return domain.NewError("IDENTITY_UNAVAILABLE")
		}
		if err := s.Repos.Profiles.DeleteByUser(ctx, tenantID, userID); err != nil {
			return apiError(err, "IDENTITY_UNAVAILABLE")
		}
	} else {
		cleanupID = expectedProfileID
		row, findErr := s.Repos.Profiles.Find(ctx, tenantID, userID)
		switch {
		case findErr == nil:
			if !row.MatchesDeleteCondition(*expectedProfileID, expectedRevision) {
				return domain.NewError("IDENTITY_CHANGED")
			}
			deleted, delErr := s.Repos.Profiles.DeleteIfRevision(ctx, tenantID, *expectedProfileID, userID, row.Revision())
			if delErr != nil {
				return apiError(delErr, "IDENTITY_UNAVAILABLE")
			}
			if !deleted {
				// 条件删除未命中：并发改动时档案仍在则视为版本冲突，否则幂等返回。
				if _, againErr := s.Repos.Profiles.Find(ctx, tenantID, userID); againErr == nil {
					return domain.NewError("IDENTITY_CHANGED")
				} else if !errors.Is(againErr, domain.ErrNotFound) {
					slog.Error("回读身份档案删除结果失败", "err", againErr, "user_id", userID)
					return domain.NewError("IDENTITY_UNAVAILABLE")
				}
			}
		case errors.Is(findErr, domain.ErrNotFound):
			// 档案已不存在：重复删除幂等返回。
		default:
			slog.Error("删除档案前查询身份档案失败", "err", findErr, "user_id", userID)
			return domain.NewError("IDENTITY_UNAVAILABLE")
		}
	}
	if cleanupID != nil {
		if err := s.Repos.Operations.DeleteByProfile(ctx, tenantID, *cleanupID); err != nil {
			slog.Warn("清理档案幂等操作记录失败", "err", err, "profile_id", cleanupID.String())
		}
	}
	return nil
}

// parseDeleteCondition 解析条件删除请求头：If-Match 为带引号的档案 ID，版本头为 UUID。
func parseDeleteCondition(ifMatchHeader, revisionHeader string) (*uuid.UUID, *string, *domain.APIError) {
	var expectedProfileID *uuid.UUID
	if strings.TrimSpace(ifMatchHeader) != "" {
		trimmed := strings.TrimSpace(ifMatchHeader)
		if len(trimmed) < 3 || trimmed[0] != '"' || trimmed[len(trimmed)-1] != '"' {
			return nil, nil, domain.NewError("IDENTITY_INVALID")
		}
		parsed, err := uuid.Parse(trimmed[1 : len(trimmed)-1])
		if err != nil {
			return nil, nil, domain.NewError("IDENTITY_INVALID")
		}
		expectedProfileID = &parsed
	}
	var expectedRevision *string
	if strings.TrimSpace(revisionHeader) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(revisionHeader))
		if err != nil {
			return nil, nil, domain.NewError("IDENTITY_INVALID")
		}
		normalized := parsed.String()
		expectedRevision = &normalized
	}
	return expectedProfileID, expectedRevision, nil
}
