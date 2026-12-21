package udpay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"veriface/internal/core/face"
	"veriface/internal/core/ocr/fraud"
)

// archivePhoto 把上传的证件图换成归档规格：长边超 1280 缩到 1280、JPEG 质量 90（见 face.ArchiveJPEG）。
// 预识别、质检、建档存储与之后的认证比对都用这一份，保证口径一致，入库体积也不再随上传图增长。
// 图片解不开、编码失败或压完没有变小时保留上传原图：压缩只是体积优化，不能阻断请求。
func archivePhoto(data []byte, contentType string) ([]byte, string) {
	archived, err := face.ArchiveJPEG(data)
	if err != nil {
		slog.Warn("证件图归档处理失败，保留原图", "err", err)
		return data, contentType
	}
	if len(archived) >= len(data) {
		return data, contentType
	}
	return archived, "image/jpeg"
}

// Service 复刻 C# UdpayIdentityService（全部业务语义逐段对应）。
type Service struct {
	DB       *gorm.DB
	Crypto   *Crypto
	Engine   Engine
	Webhook  *WebhookClient
	Config   Config
	Profiles *LegacyProfiles
}

// sameSourceSides 判断同一请求内的正反面是否同一张底图：先比字节，再走
// fraud.CompareSameSource（SIFT + 重合率/细节块），命中 exact/review 视为同源。
// 检测异常（图片解不开等）只记日志按不同源继续，由后续 OCR/引擎处理。
func sameSourceSides(front, back []byte) bool {
	if len(front) == 0 || len(back) == 0 {
		return false
	}
	if bytes.Equal(front, back) {
		return true
	}
	result, err := fraud.CompareSameSource(front, back, fraud.DefaultSameSourceOptions())
	if err != nil {
		slog.Warn("正反面同源检测失败，按不同源继续", "err", err)
		return false
	}
	return result.Rejected()
}

// DocumentFields 复刻 C# DocumentFieldsDto，并补 CPay 需求的卡面 CPF。
// cpf 为 omitempty：仅巴西证件识别出校验位有效的印刷 CPF 时回传。
type DocumentFields struct {
	FullName       string `json:"full_name"`
	DocumentNumber string `json:"document_number"`
	CPF            string `json:"cpf,omitempty"`
}

// documentNumberOptional 表示证件号可缺省的类型：护照与外国身份证的卡面号码
// 并非所有国家都会印刷，业务只要求清晰人像与姓名；空缺时不阻断建档，仅跳过号码查重。
func documentNumberOptional(documentType string) bool {
	return documentType == "passport" || documentType == "national_id"
}

// resolveDocumentNumber 归一化证件号；可缺省类型在缺失或格式非法时按空号码处理，
// 由调用方跳过指纹查重；其余类型保持原有 REQUIRED / INVALID 打回。
func resolveDocumentNumber(documentType, raw string) (string, *APIError) {
	if normalized, ok := NormalizeDocumentNumber(raw); ok {
		return normalized, nil
	}
	if documentNumberOptional(documentType) {
		return "", nil
	}
	if strings.TrimSpace(raw) == "" {
		return "", NewError("IDENTITY_DOCUMENT_NUMBER_REQUIRED")
	}
	return "", NewError("IDENTITY_DOCUMENT_NUMBER_INVALID")
}

// SaveDocument 复刻 SaveDocumentAsync：HMAC 字段回执校验 → 幂等重放 → 引擎提取 →
// 过期/号码校验 → 同证件号去重 → 档案 upsert + 历史与幂等快照。
func (s *Service) SaveDocument(ctx context.Context, caller *AuthenticatedCaller,
	userID, documentType string, front []byte, frontContentType string,
	back []byte, backContentType string, verificationID, operationID *uuid.UUID, rawOperationID,
	includeFieldsHeader string) (map[string]any, *APIError) {
	engineType, businessType, ok := resolveDocumentType(documentType)
	if !ok {
		return nil, NewError("IDENTITY_INVALID")
	}
	submittedType := documentType
	documentType = businessType
	includeFields := strings.TrimSpace(includeFieldsHeader) != ""
	if includeFields {
		if operationID == nil || strings.TrimSpace(rawOperationID) == "" {
			return nil, NewError("IDENTITY_DOCUMENT_FIELDS_FORBIDDEN")
		}
		if s.Config.FaceWebhookKey == "" {
			return nil, NewError("IDENTITY_CALLBACK_NOT_CONFIGURED")
		}
		expected := ComputeDocumentFieldsHMAC(s.Config.FaceWebhookKey, caller.RawAPIKey,
			strings.TrimSpace(rawOperationID), userID, submittedType, front, back)
		if !FixedTimeEquals(strings.ToLower(strings.TrimSpace(includeFieldsHeader)), expected) {
			return nil, NewError("IDENTITY_DOCUMENT_FIELDS_FORBIDDEN")
		}
	}

	if operationID != nil {
		var existing IdentityOperation
		err := s.DB.WithContext(ctx).
			Where("tenant_id = ? AND operation_id = ?", caller.TenantID, *operationID).
			Take(&existing).Error
		if err == nil {
			snapshotJSON, decErr := s.Crypto.Decrypt(caller.TenantID, existing.ResponseSnapshotEnc)
			if decErr != nil {
				slog.Error("解密幂等操作快照失败", "err", decErr, "operation_id", *operationID)
				return nil, NewError("IDENTITY_UNAVAILABLE")
			}
			var snapshot map[string]any
			if unmarshalErr := json.Unmarshal([]byte(snapshotJSON), &snapshot); unmarshalErr != nil {
				slog.Error("解析幂等操作快照失败", "err", unmarshalErr, "operation_id", *operationID)
				return nil, NewError("IDENTITY_UNAVAILABLE")
			}
			if got, _ := snapshot["user_id"].(string); got != userID {
				return nil, NewError("IDENTITY_INVALID")
			}
			if !includeFields {
				delete(snapshot, "document_fields")
			}
			return snapshot, nil
		}
		if !isDBNotFound(err) {
			slog.Error("查询幂等操作快照失败", "err", err, "operation_id", *operationID)
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
	}

	// 正反面同一张底图（字节相同或同源 PS）：idswyft 对 br_cnh 保留兼容
	// （老客户端会把正面传两次），其余类型一律 422；CPay 以 _DUPLICATE_SIDES
	// 后缀映射为“证件异常”。
	if sameSourceSides(front, back) {
		if documentType == "br_cnh" {
			back, backContentType = nil, ""
		} else {
			return nil, NewError("IDENTITY_DOCUMENT_DUPLICATE_SIDES")
		}
	}

	// 识别、人像校验与存储都用归档规格的那一份：质检能过的图，建档后一定能比对。
	// HMAC、票据摘要、同图判定与证件摘要仍按上传原图计算。
	storedFront, storedFrontType := archivePhoto(front, frontContentType)
	storedBack, storedBackType := archivePhoto(back, backContentType)

	var extracted *DocumentExtractionOutcome
	var verification *IdentityVerification
	if verificationID != nil {
		loaded, record, apiErr := s.loadVerification(ctx, caller.TenantID, *verificationID, userID, documentType, front, back, time.Now().UTC())
		if apiErr != nil {
			return nil, apiErr
		}
		extracted, verification = loaded, record
	} else {
		outcome, engineErr := s.Engine.ExtractDocument(ctx, engineType, storedFront, storedFrontType, storedBack, storedBackType)
		if engineErr != nil {
			slog.Error("证件提取失败", "err", engineErr, "document_type", documentType, "user_id", userID)
			return nil, NewError("FACE_DEMO_UNAVAILABLE")
		}
		extracted = outcome
	}
	normalizedDocNumber, apiErr := s.validateExtraction(documentType, extracted, includeFields)
	if apiErr != nil {
		return nil, apiErr
	}
	fingerprint := ""
	if normalizedDocNumber != "" {
		fingerprint = IdswyftDocumentNumberFingerprint(s.Config.APIKeySecret, normalizedDocNumber)
	}

	now := time.Now().UTC()
	docFields := DocumentFields{FullName: strings.TrimSpace(extracted.FullName),
		DocumentNumber: normalizedDocNumber, CPF: strings.TrimSpace(extracted.CPF)}
	// 入库体积不再随上传大图增长。
	binding := LegacyDocumentBinding{
		DocumentType: documentType, Front: storedFront, Back: storedBack,
		Digest:      IdswyftDocumentDigest(documentType, front, back),
		Fingerprint: fingerprint, Fields: docFields,
	}
	archivePhotos := []FacePhoto{
		{Type: "document_front", MimeType: storedFrontType, Timestamp: now.UnixMilli(), Base64: base64Std(storedFront)},
	}
	if len(back) > 0 && backContentType != "" {
		archivePhotos = append(archivePhotos, FacePhoto{
			Type: "document_back", MimeType: storedBackType, Timestamp: now.UnixMilli(), Base64: base64Std(storedBack),
		})
	}
	photosEnc, photosEncErr := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(archivePhotos)))
	if photosEncErr != nil {
		slog.Error("加密证件归档照片失败", "err", photosEncErr, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	history := IdentityHistory{
		RecordID: uuid.New(), TenantID: caller.TenantID, UserID: userID,
		Operation: "document", DocumentType: &documentType, Status: "passed",
		PhotoCount: len(archivePhotos), PhotosEnc: &photosEnc,
		CreatedAt: now, CompletedAt: &now,
	}

	var response map[string]any
	var txAPIErr *APIError
	errRollback := errors.New("save document rollback")
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		profiles := *s.Profiles
		profiles.DB = tx
		// 事务内再次检查操作快照，兼容并发重放：命中即返回首次结果。
		if operationID != nil {
			var existing IdentityOperation
			findErr := tx.WithContext(ctx).
				Where("tenant_id = ? AND operation_id = ?", caller.TenantID, *operationID).
				Take(&existing).Error
			switch {
			case findErr == nil:
				snapshot, decErr := decryptOperationSnapshot(s.Crypto, caller.TenantID, &existing)
				if decErr != nil {
					slog.Error("解密幂等操作快照失败", "err", decErr, "operation_id", *operationID)
					txAPIErr = NewError("IDENTITY_UNAVAILABLE")
					return errRollback
				}
				if got, _ := snapshot["user_id"].(string); got != userID {
					txAPIErr = NewError("IDENTITY_INVALID")
					return errRollback
				}
				if !includeFields {
					delete(snapshot, "document_fields")
				}
				response = snapshot
				return nil
			case !isDBNotFound(findErr):
				slog.Error("查询幂等操作快照失败", "err", findErr, "operation_id", *operationID)
				txAPIErr = NewError("IDENTITY_UNAVAILABLE")
				return errRollback
			}
		}
		if normalizedDocNumber != "" {
			if existing, findErr := profiles.FindByFingerprint(ctx, fingerprint); findErr == nil && existing != nil {
				txAPIErr = NewError("IDENTITY_DOCUMENT_ALREADY_RECORDED")
				return errRollback
			} else if findErr != nil && !isDBNotFound(findErr) {
				slog.Error("按证件号指纹查重失败", "err", findErr)
				txAPIErr = NewError("IDENTITY_UNAVAILABLE")
				return errRollback
			}
		}
		row, findErr := profiles.Find(ctx, caller.TenantID, userID)
		switch {
		case findErr == nil && row.PassportDigest != nil:
			txAPIErr = NewError("IDENTITY_EXISTS")
			return errRollback
		case findErr != nil && !isDBNotFound(findErr):
			slog.Error("查询身份档案失败", "err", findErr, "user_id", userID)
			txAPIErr = NewError("IDENTITY_UNAVAILABLE")
			return errRollback
		}
		if isDBNotFound(findErr) {
			var preferredID *uuid.UUID
			if operationID != nil {
				preferredID = operationID
			}
			row, findErr = profiles.Ensure(ctx, caller.TenantID, userID, preferredID)
			if findErr != nil {
				// 并发同用户/同 operation 可能由另一事务先创建；回滚后统一回读并归类。
				slog.Warn("创建身份档案失败，回滚后回读确认", "err", findErr, "user_id", userID)
				return errRollback
			}
		}
		row, bindErr := profiles.BindDocument(ctx, row, binding)
		if bindErr != nil {
			txAPIErr = bindErr
			return errRollback
		}
		if err := tx.WithContext(ctx).Create(&history).Error; err != nil {
			slog.Error("写入证件认证历史失败", "err", err, "user_id", userID)
			txAPIErr = NewError("IDENTITY_UNAVAILABLE")
			return errRollback
		}
		if verification != nil {
			// 票据删除失败不影响档案事务；过期清理会兜底。
			if delErr := tx.WithContext(ctx).Delete(&IdentityVerification{}, "id = ?", verification.ID).Error; delErr != nil {
				slog.Warn("清理已使用核验票据失败", "err", delErr)
			}
		}
		var responseFields *DocumentFields
		if includeFields {
			responseFields = &docFields
		}
		fullResponse := legacyProfileResponse(row, responseFields, nil)
		fullResponse["profile_revision"] = legacyRevision(row)
		if operationID != nil {
			snapshotWithFields := legacyProfileResponse(row, &docFields, nil)
			snapshotWithFields["profile_revision"] = legacyRevision(row)
			snapshotEnc, encErr := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(snapshotWithFields)))
			if encErr != nil {
				slog.Error("加密幂等操作快照失败", "err", encErr, "operation_id", *operationID)
				txAPIErr = NewError("IDENTITY_UNAVAILABLE")
				return errRollback
			}
			operation := IdentityOperation{
				ID: uuid.New(), TenantID: caller.TenantID, OperationID: *operationID,
				UserID: userID, ProfileID: row.ID, ResponseSnapshotEnc: snapshotEnc, CreatedAt: now,
			}
			if err := tx.WithContext(ctx).Create(&operation).Error; err != nil {
				// operation 唯一冲突通常来自同 operation 并发首建；回滚后读取已提交快照。
				slog.Warn("写入幂等操作快照失败，回滚后回读确认", "err", err, "operation_id", *operationID)
				return errRollback
			}
		}
		response = fullResponse
		return nil
	})
	if txAPIErr != nil {
		return nil, txAPIErr
	}
	if err != nil {
		// 并发首建冲突后，优先返回另一事务已提交的同一 operation 快照。
		if operationID != nil {
			var existing IdentityOperation
			if findErr := s.DB.WithContext(ctx).
				Where("tenant_id = ? AND operation_id = ?", caller.TenantID, *operationID).
				Take(&existing).Error; findErr == nil {
				snapshot, decErr := decryptOperationSnapshot(s.Crypto, caller.TenantID, &existing)
				if decErr == nil {
					if got, _ := snapshot["user_id"].(string); got == userID {
						if !includeFields {
							delete(snapshot, "document_fields")
						}
						return snapshot, nil
					}
				} else {
					slog.Error("解密幂等操作快照失败", "err", decErr, "operation_id", *operationID)
				}
			} else if !isDBNotFound(findErr) {
				slog.Error("查询幂等操作快照失败", "err", findErr, "operation_id", *operationID)
			}
		}
		// 同用户不同 operation 并发时，另一个事务可能已绑定档案。
		if row, findErr := s.Profiles.Find(ctx, caller.TenantID, userID); findErr == nil && row.PassportDigest != nil {
			return nil, NewError("IDENTITY_EXISTS")
		} else if findErr != nil && !isDBNotFound(findErr) {
			slog.Error("回读身份档案失败", "err", findErr, "user_id", userID)
		}
		slog.Error("保存证件档案事务失败", "err", err, "user_id", userID, "document_type", documentType)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	return response, nil
}

// decryptOperationSnapshot 解密幂等快照，供 SaveDocument 的首次/事务内重放共用。
func decryptOperationSnapshot(crypto *Crypto, tenantID uuid.UUID, operation *IdentityOperation) (map[string]any, error) {
	snapshotJSON, err := crypto.Decrypt(tenantID, operation.ResponseSnapshotEnc)
	if err != nil {
		return nil, err
	}
	var snapshot map[string]any
	if json.Unmarshal([]byte(snapshotJSON), &snapshot) != nil {
		return nil, errors.New("snapshot invalid")
	}
	return snapshot, nil
}

// PreviewDocument 是仅识别不建档的预识别：不写 profile、历史、失败计数。
// 过期或不可读降级为空字段，由用户手填；正反面同源（同一底图 PS/裁剪/缩放）
// 返回 422 IDENTITY_DOCUMENT_DUPLICATE_SIDES；请求本身非法同样返回非 2xx。
func (s *Service) PreviewDocument(ctx context.Context, documentType string,
	front []byte, frontContentType string, back []byte, backContentType string) (map[string]any, *APIError) {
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
	if len(back) > 0 && sameSourceSides(front, back) {
		if documentType == "br_cnh" {
			back, backContentType = nil, ""
		} else if bytes.Equal(front, back) {
			// 正反面字节相同：降级为空字段而不是报错（对齐 idswyft 的 preview 语义）。
			return emptyPreview(), nil
		} else {
			return nil, NewError("IDENTITY_DOCUMENT_DUPLICATE_SIDES")
		}
	}

	// 预识别与提交核验用的是同一份归档规格的图，保证回填字段与提交时的校验结果一致。
	front, frontContentType = archivePhoto(front, frontContentType)
	back, backContentType = archivePhoto(back, backContentType)
	out, err := s.Engine.ExtractPreview(ctx, engineType, front, frontContentType, back, backContentType)
	if err != nil {
		slog.Error("证件预识别失败", "err", err, "document_type", documentType)
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	if out.IsExpired {
		return emptyPreview(), nil
	}
	number := ""
	if normalized, ok := NormalizeDocumentNumber(out.DocumentNumber); ok {
		number = normalized
	}
	return map[string]any{
		"full_name":       strings.TrimSpace(out.FullName),
		"document_number": number,
		"cpf":             strings.TrimSpace(out.CPF),
	}, nil
}

func emptyPreview() map[string]any {
	return map[string]any{"full_name": "", "document_number": "", "cpf": ""}
}

// GetProfile 复刻 GetProfileAsync：直连 idswyft 档案并内联人脸照片。
func (s *Service) GetProfile(ctx context.Context, tenantID uuid.UUID, userID string) (map[string]any, *APIError) {
	row, err := s.Profiles.Find(ctx, tenantID, userID)
	if err != nil {
		if !isDBNotFound(err) {
			slog.Error("查询身份档案失败", "err", err, "user_id", userID)
		}
		return nil, NewError("IDENTITY_NOT_FOUND")
	}
	photos, photoErr := s.Profiles.OpenPhotos(row)
	if photoErr != nil {
		slog.Error("解密身份档案照片失败", "err", photoErr, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	return legacyProfileResponse(row, nil, photos), nil
}

// GetPhotos 复刻 GetPhotosAsync。
func (s *Service) GetPhotos(ctx context.Context, tenantID uuid.UUID, userID string) (map[string]any, *APIError) {
	row, err := s.Profiles.Find(ctx, tenantID, userID)
	if err != nil {
		if !isDBNotFound(err) {
			slog.Error("查询身份档案失败", "err", err, "user_id", userID)
		}
		return nil, NewError("IDENTITY_NOT_FOUND")
	}
	photos, photoErr := s.Profiles.OpenPhotos(row)
	if photoErr != nil {
		slog.Error("解密身份档案照片失败", "err", photoErr, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	authenticatedAt := any(nil)
	if row.AuthenticatedAt != nil {
		authenticatedAt = formatO(*row.AuthenticatedAt)
	}
	return map[string]any{
		"profile_id": row.ID.String(), "user_id": row.ExternalUserID,
		"authenticated_at": authenticatedAt, "face_photo_count": len(photos),
		"photos": photos,
	}, nil
}

// GetHistoryList 复刻 GetHistoryListAsync：游标分页（21 取 20）。
func (s *Service) GetHistoryList(ctx context.Context, tenantID uuid.UUID, userID, before string) (map[string]any, *APIError) {
	var beforeSeq *int64
	if strings.TrimSpace(before) != "" {
		var parsed int64
		if !parsePositiveInt64(strings.TrimSpace(before), &parsed) {
			return nil, NewError("IDENTITY_INVALID")
		}
		beforeSeq = &parsed
	}
	query := s.DB.WithContext(ctx).Model(&IdentityHistory{}).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID)
	if beforeSeq != nil {
		query = query.Where("seq_id < ?", *beforeSeq)
	}
	var rows []IdentityHistory
	if err := query.Order("seq_id DESC").Limit(21).Find(&rows).Error; err != nil {
		slog.Error("查询认证历史列表失败", "err", err, "user_id", userID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	hasMore := len(rows) > 20
	if hasMore {
		rows = rows[:20]
	}
	var nextCursor any
	if hasMore {
		nextCursor = formatInt64(rows[len(rows)-1].SeqID)
	}
	records := make([]map[string]any, 0, len(rows))
	for i := range rows {
		records = append(records, historyDTO(&rows[i]))
	}
	return map[string]any{"user_id": userID, "records": records, "next_cursor": nextCursor}, nil
}

// GetHistoryDetail 复刻 GetHistoryDetailAsync。
func (s *Service) GetHistoryDetail(ctx context.Context, tenantID uuid.UUID, userID, recordID string) (map[string]any, *APIError) {
	parsedID, err := uuid.Parse(strings.TrimSpace(recordID))
	if err != nil {
		return nil, NewError("IDENTITY_INVALID")
	}
	var row IdentityHistory
	dbErr := s.DB.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND record_id = ?", tenantID, userID, parsedID).
		Take(&row).Error
	if dbErr != nil {
		if !isDBNotFound(dbErr) {
			slog.Error("查询认证历史详情失败", "err", dbErr, "user_id", userID)
		}
		return nil, NewError("IDENTITY_HISTORY_NOT_FOUND")
	}
	photos := s.decryptPhotos(tenantID, row.PhotosEnc)
	return map[string]any{"user_id": userID, "record": historyDTO(&row), "photos": photos}, nil
}

// UnlinkDocuments 复刻 UnlinkDocumentsAsync：清空证件绑定并轮换生命周期版本。
func (s *Service) UnlinkDocuments(ctx context.Context, tenantID uuid.UUID, userID string) *APIError {
	return s.Profiles.UnlinkDocument(ctx, tenantID, userID)
}

// UnlinkFace 复刻 UnlinkFaceAsync：清空人脸绑定并轮换生命周期版本。
func (s *Service) UnlinkFace(ctx context.Context, tenantID uuid.UUID, userID string) *APIError {
	return s.Profiles.UnlinkFace(ctx, tenantID, userID)
}

// GetSessionCallbackStatus 复刻 GetSessionCallbackStatusAsync：最近事件 + 租约过期折算 failed。
func (s *Service) GetSessionCallbackStatus(ctx context.Context, tenantID uuid.UUID, sessionID string) (map[string]any, *APIError) {
	parsedID, err := uuid.Parse(strings.TrimSpace(sessionID))
	if err != nil {
		return nil, NewError("IDENTITY_INVALID")
	}
	var event CallbackEvent
	dbErr := s.DB.WithContext(ctx).
		Where("tenant_id = ? AND embed_session_id = ?", tenantID, parsedID).
		Order("created_at DESC").Take(&event).Error
	if dbErr != nil {
		if !isDBNotFound(dbErr) {
			slog.Error("查询会话回调状态失败", "err", dbErr)
		}
		return nil, NewError("IDENTITY_CALLBACK_NOT_FOUND")
	}
	now := time.Now().UTC()
	if event.CreatedAt.Add(s.Config.CallbackRetention).Before(now) {
		return nil, NewError("IDENTITY_CALLBACK_NOT_FOUND")
	}
	status, failureCode := event.Status, event.FailureCode
	if status == "delivering" && event.LeaseExpiresAt != nil && event.LeaseExpiresAt.Before(now) {
		status = "failed"
		failed := "IDENTITY_CALLBACK_FAILED"
		failureCode = &failed
	}
	var completedAt any
	if event.CompletedAt != nil {
		completedAt = formatO(*event.CompletedAt)
	}
	return map[string]any{
		"event_id": event.EventID.String(), "embed_session_id": event.EmbedSessionID.String(),
		"status": status, "attempts": event.Attempts, "next_attempt_at": nil,
		"last_http_status": event.LastHttpStatus, "created_at": formatO(event.CreatedAt),
		"completed_at": completedAt, "failure_code": failureCode,
	}, nil
}

// GetSessionResult 复刻 GET /sessions/{id}/result：API Key 鉴权后按租户读取会话，
// 校验档案 ID/用户/revision 未变化，返回会话信息与最近结果（未采集为 null）。
func (s *Service) GetSessionResult(ctx context.Context, tenantID uuid.UUID, sessionID string) (map[string]any, *APIError) {
	parsedID, err := uuid.Parse(strings.TrimSpace(sessionID))
	if err != nil {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	var session EmbedSession
	if err := s.DB.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, parsedID).
		Take(&session).Error; err != nil {
		if !isDBNotFound(err) {
			slog.Error("查询人脸会话结果失败", "err", err)
		}
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	if !session.ExpiresAt.After(time.Now().UTC()) {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	row, findErr := s.Profiles.FindByID(ctx, tenantID, session.ProfileID)
	if findErr != nil {
		if isDBNotFound(findErr) {
			return nil, NewError("IDENTITY_NOT_FOUND")
		}
		slog.Error("查询会话对应档案失败", "err", findErr)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	if row.ID != session.ProfileID || row.ExternalUserID != session.UserID ||
		legacyRevision(row) != session.ProfileRevisionUUID {
		return nil, NewError("IDENTITY_CHANGED")
	}
	var result map[string]any
	if session.ResultJSON != nil {
		if err := json.Unmarshal([]byte(*session.ResultJSON), &result); err != nil {
			slog.Error("解析会话结果失败", "err", err)
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
	}
	return captureResponse(&session, result), nil
}

// CreateSession 复刻 CreateSessionAsync。
func (s *Service) CreateSession(ctx context.Context, tenantID uuid.UUID,
	userID, mode, parentOrigin, callbackHost string) (map[string]any, string, *APIError) {
	if mode != "authenticate" && mode != "verify" {
		return nil, "", NewError("IDENTITY_INVALID")
	}
	normalizedParentOrigin, apiErr := ValidateSameOrigin(parentOrigin, s.Config.FrontendURL)
	if apiErr != nil {
		return nil, "", apiErr
	}
	// 请求未带 callback_host 时回退 IDENTITY_FACE_WEBHOOK_HOST（idswyft 行为）；
	// 容器运行时自动把回环主机改写为 host.docker.internal，使回调可达宿主。
	effectiveCallbackHost := strings.TrimSpace(callbackHost)
	if effectiveCallbackHost == "" {
		effectiveCallbackHost = strings.TrimSpace(s.Config.FaceWebhookHost)
	}
	effectiveCallbackHost = RewriteLoopbackCallbackHost(effectiveCallbackHost, s.Config.InContainer)
	var normalizedCallbackHost *string
	if effectiveCallbackHost != "" {
		if s.Config.FaceWebhookKey == "" {
			return nil, "", NewError("IDENTITY_CALLBACK_NOT_CONFIGURED")
		}
		validated, invalidErr := ValidateCallbackHost(ctx, effectiveCallbackHost, s.Config.FaceWebhookHost)
		if invalidErr != nil {
			return nil, "", invalidErr
		}
		normalizedCallbackHost = &validated.NormalizedOrigin
	}

	now := time.Now().UTC()
	row, findErr := s.Profiles.Find(ctx, tenantID, userID)
	switch {
	case findErr == nil && mode == "authenticate" && row.AuthenticatedAt != nil:
		return nil, "", NewError("IDENTITY_ALREADY_AUTHENTICATED")
	case findErr == nil && mode == "verify" && row.AuthenticatedAt == nil:
		return nil, "", NewError("IDENTITY_NOT_AUTHENTICATED")
	case findErr != nil && !isDBNotFound(findErr):
		slog.Error("查询人脸会话用户档案失败", "err", findErr, "user_id", userID)
		return nil, "", NewError("IDENTITY_UNAVAILABLE")
	case isDBNotFound(findErr):
		row, findErr = s.Profiles.Ensure(ctx, tenantID, userID, nil)
		if findErr != nil {
			slog.Error("创建人脸会话用户档案失败", "err", findErr, "user_id", userID)
			return nil, "", NewError("IDENTITY_UNAVAILABLE")
		}
	}

	rawToken, tokenErr := randomTokenHex(32)
	if tokenErr != nil {
		slog.Error("生成人脸会话令牌失败", "err", tokenErr)
		return nil, "", NewError("INTERNAL_ERROR")
	}
	session := EmbedSession{
		ID: uuid.New(), TenantID: tenantID, ProfileID: row.ID, UserID: userID,
		Mode: mode, TokenHash: SHA256HexString(rawToken), ParentOrigin: normalizedParentOrigin,
		CallbackHost: normalizedCallbackHost, ProfileRevisionUUID: legacyRevision(row),
		Status: "active", ExpiresAt: now.Add(s.Config.EmbedSessionTTLClamped()), CreatedAt: now,
	}
	if createErr := s.DB.WithContext(ctx).Create(&session).Error; createErr != nil {
		slog.Error("创建人脸会话失败", "err", createErr, "user_id", userID)
		return nil, "", NewError("IDENTITY_UNAVAILABLE")
	}

	embedURL := strings.TrimRight(s.Config.FrontendURL, "/") + "/identity/face#token=" + rawToken
	response := map[string]any{
		"embed_session_id": session.ID.String(), "parent_origin": session.ParentOrigin,
		"expires_at": formatO(session.ExpiresAt), "profile_id": session.ProfileID.String(),
		"user_id": session.UserID, "mode": session.Mode, "embed_url": embedURL,
	}
	// callback_enabled 为可空布尔：仅在配置回调时输出（C# WhenWritingNull）。
	if normalizedCallbackHost != nil {
		response["callback_enabled"] = true
	}
	return response, rawToken, nil
}
