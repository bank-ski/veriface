package udpay

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Service 复刻 C# UdpayIdentityService（全部业务语义逐段对应）。
type Service struct {
	DB      *gorm.DB
	Crypto  *Crypto
	Engine  Engine
	Webhook *WebhookClient
	Config  Config
}

// DocumentFields 复刻 C# DocumentFieldsDto。
type DocumentFields struct {
	FullName       string `json:"full_name"`
	DocumentNumber string `json:"document_number"`
}

// SaveDocument 复刻 SaveDocumentAsync：HMAC 字段回执校验 → 幂等重放 → 引擎提取 →
// 过期/号码校验 → 同证件号去重 → 档案 upsert + 历史与幂等快照。
func (s *Service) SaveDocument(ctx context.Context, caller *AuthenticatedCaller,
	userID, documentType string, front []byte, frontContentType string,
	back []byte, backContentType string, operationID *uuid.UUID, rawOperationID,
	includeFieldsHeader string) (map[string]any, *APIError) {
	includeFields := strings.TrimSpace(includeFieldsHeader) != ""
	if includeFields {
		if operationID == nil || strings.TrimSpace(rawOperationID) == "" {
			return nil, NewError("IDENTITY_DOCUMENT_FIELDS_FORBIDDEN")
		}
		if s.Config.FaceWebhookKey == "" {
			return nil, NewError("IDENTITY_CALLBACK_NOT_CONFIGURED")
		}
		expected := ComputeDocumentFieldsHMAC(s.Config.FaceWebhookKey, caller.RawAPIKey,
			strings.TrimSpace(rawOperationID), userID, documentType, front, back)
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
				return nil, NewError("IDENTITY_UNAVAILABLE")
			}
			var snapshot map[string]any
			if json.Unmarshal([]byte(snapshotJSON), &snapshot) != nil {
				return nil, NewError("IDENTITY_UNAVAILABLE")
			}
			if !includeFields {
				delete(snapshot, "document_fields")
			}
			return snapshot, nil
		}
		if !isDBNotFound(err) {
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
	}

	extracted, engineErr := s.Engine.ExtractDocument(ctx, documentType, front, frontContentType, back, backContentType)
	if engineErr != nil {
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	if !extracted.Success {
		return nil, NewError(extracted.ErrorCode)
	}
	if extracted.IsExpired {
		if documentType == "passport" {
			return nil, NewError("IDENTITY_PASSPORT_EXPIRED")
		}
		return nil, NewError("IDENTITY_DOCUMENT_EXPIRED")
	}
	normalizedDocNumber, ok := NormalizeDocumentNumber(extracted.DocumentNumber)
	if !ok {
		if strings.TrimSpace(extracted.DocumentNumber) == "" {
			return nil, NewError("IDENTITY_DOCUMENT_NUMBER_REQUIRED")
		}
		return nil, NewError("IDENTITY_DOCUMENT_NUMBER_INVALID")
	}
	if includeFields && strings.TrimSpace(extracted.FullName) == "" {
		return nil, NewError("IDENTITY_DOCUMENT_FIELDS_UNREADABLE")
	}

	docNumberHash := SHA256HexString(caller.TenantID.String() + ":" + normalizedDocNumber)
	var duplicate int64
	if err := s.DB.WithContext(ctx).Model(&IdentityProfile{}).
		Where("tenant_id = ? AND user_id = ? AND document_number_hash = ?",
			caller.TenantID, userID, docNumberHash).
		Count(&duplicate).Error; err != nil || duplicate > 0 {
		if err != nil {
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
		return nil, NewError("IDENTITY_DOCUMENT_ALREADY_RECORDED")
	}

	now := time.Now().UTC()
	var profile IdentityProfile
	err := s.DB.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ?", caller.TenantID, userID).
		Take(&profile).Error
	switch {
	case err == nil && profile.DocumentBound:
		return nil, NewError("IDENTITY_EXISTS")
	case err != nil && !isDBNotFound(err):
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}

	docFields := DocumentFields{FullName: strings.TrimSpace(extracted.FullName), DocumentNumber: normalizedDocNumber}
	fieldsEnc, encErr := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(docFields)))
	if encErr != nil {
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	embEnc, embErr := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(extracted.FaceEmbedding)))
	if embErr != nil {
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}

	savedStatus := documentType
	if documentType != "passport" {
		savedStatus = "document_saved"
	} else {
		savedStatus = "passport_saved"
	}

	createProfile := isDBNotFound(err)
	if createProfile {
		profile = IdentityProfile{
			ID: uuid.New(), TenantID: caller.TenantID, UserID: userID,
			Status: savedStatus, DocumentType: &documentType, DocumentBound: true,
			DocumentNumberHash: &docNumberHash, DocumentFieldsEnc: &fieldsEnc,
			DocumentFaceEmbeddingEnc: &embEnc, LifecycleRevision: 1,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := s.DB.WithContext(ctx).Create(&profile).Error; err != nil {
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
	} else {
		updates := map[string]any{
			"document_type": documentType, "document_bound": true,
			"document_number_hash": docNumberHash,
			"document_fields_enc":  fieldsEnc, "document_face_embedding_enc": embEnc,
			"lifecycle_revision": profile.LifecycleRevision + 1, "updated_at": now,
		}
		if !profile.FaceBound {
			updates["status"] = savedStatus
		}
		if err := s.DB.WithContext(ctx).Model(&IdentityProfile{}).
			Where("id = ?", profile.ID).Updates(updates).Error; err != nil {
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
		profile.DocumentType = &documentType
		profile.DocumentNumberHash = &docNumberHash
		profile.LifecycleRevision++
		if !profile.FaceBound {
			profile.Status = savedStatus
		}
	}

	archivePhotos := []FacePhoto{
		{Type: "document_front", MimeType: frontContentType, Timestamp: now.UnixMilli(), Base64: base64Std(front)},
	}
	if len(back) > 0 && backContentType != "" {
		archivePhotos = append(archivePhotos, FacePhoto{
			Type: "document_back", MimeType: backContentType, Timestamp: now.UnixMilli(), Base64: base64Std(back),
		})
	}
	photosEnc, _ := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(archivePhotos)))
	history := IdentityHistory{
		RecordID: uuid.New(), TenantID: caller.TenantID, UserID: userID,
		Operation: "document", DocumentType: &documentType, Status: "passed",
		PhotoCount: len(archivePhotos), PhotosEnc: &photosEnc,
		CreatedAt: now, CompletedAt: &now,
	}
	if err := s.DB.WithContext(ctx).Create(&history).Error; err != nil {
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}

	var responseFields *DocumentFields
	if includeFields {
		responseFields = &docFields
	}
	fullResponse := profileResponse(&profile, responseFields, nil)
	if operationID != nil {
		snapshotWithFields := profileResponse(&profile, &docFields, nil)
		snapshotEnc, _ := s.Crypto.Encrypt(caller.TenantID, string(mustJSON(snapshotWithFields)))
		operation := IdentityOperation{
			ID: uuid.New(), TenantID: caller.TenantID, OperationID: *operationID,
			UserID: userID, ProfileID: profile.ID, ResponseSnapshotEnc: snapshotEnc, CreatedAt: now,
		}
		if err := s.DB.WithContext(ctx).Create(&operation).Error; err != nil {
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
	}
	return fullResponse, nil
}

// GetProfile 复刻 GetProfileAsync：内联全部人脸照片。
func (s *Service) GetProfile(ctx context.Context, tenantID uuid.UUID, userID string) (map[string]any, *APIError) {
	profile, err := s.findProfile(ctx, tenantID, userID)
	if err != nil {
		return nil, NewError("IDENTITY_NOT_FOUND")
	}
	photos := s.decryptPhotos(tenantID, profile.FacePhotosEnc)
	return profileResponse(profile, nil, photos), nil
}

// GetPhotos 复刻 GetPhotosAsync。
func (s *Service) GetPhotos(ctx context.Context, tenantID uuid.UUID, userID string) (map[string]any, *APIError) {
	profile, err := s.findProfile(ctx, tenantID, userID)
	if err != nil {
		return nil, NewError("IDENTITY_NOT_FOUND")
	}
	photos := s.decryptPhotos(tenantID, profile.FacePhotosEnc)
	authenticatedAt := any(nil)
	if profile.AuthenticatedAt != nil {
		authenticatedAt = formatO(*profile.AuthenticatedAt)
	}
	return map[string]any{
		"profile_id": profile.ID.String(), "user_id": profile.UserID,
		"authenticated_at": authenticatedAt, "face_photo_count": profile.FacePhotoCount,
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
		return nil, NewError("IDENTITY_HISTORY_NOT_FOUND")
	}
	photos := s.decryptPhotos(tenantID, row.PhotosEnc)
	return map[string]any{"user_id": userID, "record": historyDTO(&row), "photos": photos}, nil
}

// UnlinkDocuments 复刻 UnlinkDocumentsAsync。
func (s *Service) UnlinkDocuments(ctx context.Context, tenantID uuid.UUID, userID string) *APIError {
	profile, err := s.findProfile(ctx, tenantID, userID)
	if err != nil {
		return NewError("IDENTITY_NOT_FOUND")
	}
	status := profile.Status
	if !profile.FaceBound {
		status = "empty"
	}
	updates := map[string]any{
		"document_bound": false, "document_type": nil, "document_number_hash": nil,
		"document_fields_enc": nil, "document_face_embedding_enc": nil,
		"status": status, "lifecycle_revision": profile.LifecycleRevision + 1,
		"updated_at": time.Now().UTC(),
	}
	if dbErr := s.DB.WithContext(ctx).Model(&IdentityProfile{}).
		Where("id = ?", profile.ID).Updates(updates).Error; dbErr != nil {
		return NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
}

// UnlinkFace 复刻 UnlinkFaceAsync。
func (s *Service) UnlinkFace(ctx context.Context, tenantID uuid.UUID, userID string) *APIError {
	profile, err := s.findProfile(ctx, tenantID, userID)
	if err != nil {
		return NewError("IDENTITY_NOT_FOUND")
	}
	status := "empty"
	if profile.DocumentBound {
		if profile.DocumentType != nil && *profile.DocumentType == "passport" {
			status = "passport_saved"
		} else {
			status = "document_saved"
		}
	}
	updates := map[string]any{
		"face_bound": false, "face_embedding_enc": nil, "face_photos_enc": nil,
		"face_photo_count": 0, "authenticated_at": nil,
		"status": status, "lifecycle_revision": profile.LifecycleRevision + 1,
		"updated_at": time.Now().UTC(),
	}
	if dbErr := s.DB.WithContext(ctx).Model(&IdentityProfile{}).
		Where("id = ?", profile.ID).Updates(updates).Error; dbErr != nil {
		return NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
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
	var normalizedCallbackHost *string
	if strings.TrimSpace(callbackHost) != "" {
		if s.Config.FaceWebhookKey == "" {
			return nil, "", NewError("IDENTITY_CALLBACK_NOT_CONFIGURED")
		}
		validated, invalidErr := ValidateCallbackHost(ctx, callbackHost)
		if invalidErr != nil {
			return nil, "", invalidErr
		}
		normalizedCallbackHost = &validated.NormalizedOrigin
	}

	now := time.Now().UTC()
	var profile IdentityProfile
	err := s.DB.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ?", tenantID, userID).
		Take(&profile).Error
	if mode == "authenticate" {
		switch {
		case err == nil && profile.FaceBound && profile.Status == "verified":
			return nil, "", NewError("IDENTITY_ALREADY_AUTHENTICATED")
		case err != nil && !isDBNotFound(err):
			return nil, "", NewError("IDENTITY_UNAVAILABLE")
		case isDBNotFound(err):
			profile = IdentityProfile{
				ID: uuid.New(), TenantID: tenantID, UserID: userID, Status: "empty",
				LifecycleRevision: 1, CreatedAt: now, UpdatedAt: now,
			}
			if createErr := s.DB.WithContext(ctx).Create(&profile).Error; createErr != nil {
				return nil, "", NewError("IDENTITY_UNAVAILABLE")
			}
		}
	} else {
		if err != nil {
			return nil, "", NewError("IDENTITY_NOT_FOUND")
		}
		if !profile.FaceBound || profile.Status != "verified" {
			return nil, "", NewError("IDENTITY_NOT_AUTHENTICATED")
		}
	}

	rawToken, tokenErr := randomTokenHex(32)
	if tokenErr != nil {
		return nil, "", NewError("INTERNAL_ERROR")
	}
	session := EmbedSession{
		ID: uuid.New(), TenantID: tenantID, ProfileID: profile.ID, UserID: userID,
		Mode: mode, TokenHash: SHA256HexString(rawToken), ParentOrigin: normalizedParentOrigin,
		CallbackHost: normalizedCallbackHost, ProfileRevision: profile.LifecycleRevision,
		Status: "active", ExpiresAt: now.Add(s.Config.EmbedSessionTTLClamped()), CreatedAt: now,
	}
	if createErr := s.DB.WithContext(ctx).Create(&session).Error; createErr != nil {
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
