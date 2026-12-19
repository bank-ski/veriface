package udpay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SessionInfo 镜像 idswyft 同名端点：采集页启动时用嵌入令牌查询会话状态与已有结果，
// 令牌解析与过期判定与 Capture 一致；result 为最近一次活体结果（未采集时 null）。
func (s *Service) SessionInfo(ctx context.Context, rawEmbedToken string) (map[string]any, *APIError) {
	if rawEmbedToken == "" {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	tokenHash := SHA256HexString(trimSpace(rawEmbedToken))
	var session EmbedSession
	if err := s.DB.WithContext(ctx).Where("token_hash = ?", tokenHash).Take(&session).Error; err != nil {
		if !isDBNotFound(err) {
			slog.Error("按嵌入令牌查询人脸会话失败", "err", err)
		}
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	if !session.ExpiresAt.After(time.Now().UTC()) {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	var prev map[string]any
	if session.ResultJSON != nil {
		if err := json.Unmarshal([]byte(*session.ResultJSON), &prev); err != nil {
			slog.Warn("解析会话上次结果失败", "err", err)
		}
	}
	return captureResponse(&session, prev), nil
}

// Capture 复刻 CaptureAsync：嵌入令牌校验 → 状态机（active/processing/completed/
// failed_mismatch）→ 引擎活体 → 阈值比对 → 回调链（approved prepare/saved、failed）→
// 档案绑定与历史。
func (s *Service) Capture(ctx context.Context, rawEmbedToken string, selfie []byte,
	selfieContentType string, metadata *LivenessMetadata) (map[string]any, *APIError) {
	if rawEmbedToken == "" {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	tokenHash := SHA256HexString(trimSpace(rawEmbedToken))
	var session EmbedSession
	if err := s.DB.WithContext(ctx).Where("token_hash = ?", tokenHash).Take(&session).Error; err != nil {
		if !isDBNotFound(err) {
			slog.Error("按嵌入令牌查询人脸会话失败", "err", err)
		}
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	now := time.Now().UTC()
	if !session.ExpiresAt.After(now) {
		return nil, NewError("FACE_EMBED_EXPIRED")
	}
	switch session.Status {
	case "completed":
		return nil, NewError("IDENTITY_SESSION_USED")
	case "processing":
		return nil, NewError("FACE_EMBED_BUSY")
	}

	row, findErr := s.Profiles.FindByID(ctx, session.TenantID, session.ProfileID)
	if findErr != nil {
		if !isDBNotFound(findErr) {
			slog.Error("查询人证会话对应档案失败", "err", findErr)
		}
		return nil, NewError("IDENTITY_NOT_FOUND")
	}
	if legacyRevision(row) != session.ProfileRevisionUUID {
		return nil, NewError("IDENTITY_CHANGED")
	}

	// failed_mismatch 重提交：仅补发失败回调并回放上次结果。
	if session.Status == "failed_mismatch" && session.Mode == "authenticate" {
		if session.CallbackHost != nil && *session.CallbackHost != "" {
			savedPhotos := s.decryptPhotos(session.TenantID, session.MismatchPhotosEnc)
			s.deliverFailedWebhook(ctx, &session, savedPhotos, now)
		}
		var prev map[string]any
		if session.ResultJSON != nil {
			if err := json.Unmarshal([]byte(*session.ResultJSON), &prev); err != nil {
				slog.Warn("解析会话上次结果失败", "err", err)
			}
		}
		return captureResponse(&session, prev), nil
	}

	if err := s.DB.WithContext(ctx).Model(&EmbedSession{}).
		Where("id = ?", session.ID).Update("status", "processing").Error; err != nil {
		slog.Error("更新人脸会话为处理中状态失败", "err", err, "session_id", session.ID.String())
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}

	live, engineErr := s.Engine.AnalyzeLiveCapture(ctx, selfie, selfieContentType, metadata)
	if engineErr != nil {
		slog.Error("活体采集分析失败", "err", engineErr, "session_id", session.ID.String())
		s.resetSession(ctx, session.ID, "active")
		return nil, NewError("FACE_DEMO_UNAVAILABLE")
	}
	if !live.Success || len(live.FaceEmbedding) == 0 {
		s.resetSession(ctx, session.ID, "active")
		return nil, NewError(live.ErrorCode)
	}

	livenessPassed := live.LivenessPassed && live.LivenessScore >= s.Config.LivenessThreshold
	liveness := map[string]any{"passed": livenessPassed, "score": round4(live.LivenessScore)}
	capturedPhotos := buildCapturedPhotos(selfie, selfieContentType, metadata, now)

	var faceMatch map[string]any
	matched := livenessPassed
	var failureCode *string

	// 直连 idswyft 档案：参考照从解密后的证件/认证照片实时抽取（不落向量）。
	var referenceEmbedding []float32
	compareDocument := session.Mode == "authenticate" && requiresLegacyDocumentPortrait(row)
	if compareDocument || session.Mode == "verify" {
		var referenceImage []byte
		var refErr error
		if compareDocument {
			referenceImage, refErr = s.Profiles.OpenDocumentImage(row)
		} else {
			referenceImage, refErr = s.Profiles.OpenCertifiedFaceImage(row)
		}
		if refErr == nil {
			referenceEmbedding, refErr = s.Engine.ExtractFaceEmbedding(ctx, referenceImage)
		}
		if refErr != nil {
			slog.Error("提取档案参考照人脸特征失败", "err", refErr, "profile_id", session.ProfileID.String())
			s.resetSession(ctx, session.ID, "active")
			return nil, NewError("FACE_DEMO_UNAVAILABLE")
		}
	}
	if referenceEmbedding != nil {
		sim, dist := CompareEmbeddings(referenceEmbedding, live.FaceEmbedding)
		simOK := sim >= s.Config.SimilarityThreshold
		distOK := dist <= s.Config.EuclideanDistanceThreshold
		pairPassed := simOK && distOK
		var pairReason any
		if !distOK {
			pairReason = "DISTANCE_EXCEEDED"
		} else if !simOK {
			pairReason = "SIMILARITY_BELOW_THRESHOLD"
		}
		faceMatch = map[string]any{
			"similarity_score": sim, "passed": pairPassed,
			"threshold_used":     s.Config.SimilarityThreshold,
			"comparison_metric":  "euclidean_and_cosine",
			"euclidean_distance": dist, "distance_threshold_used": s.Config.EuclideanDistanceThreshold,
		}
		if pairReason != nil { // C# WhenWritingNull。
			faceMatch["failure_reason"] = pairReason
		}
		if !pairPassed {
			matched = false
			if session.Mode == "authenticate" {
				code := "IDENTITY_DOCUMENT_FACE_MISMATCH"
				failureCode = &code
			} else {
				code := "IDENTITY_CAPTURE_FACE_INCONSISTENT"
				failureCode = &code
			}
		}
	}

	// 处理期间档案版本复核（复刻 ReloadAsync + 比对）。
	fresh, freshErr := s.Profiles.FindByID(ctx, session.TenantID, session.ProfileID)
	if freshErr != nil {
		if !isDBNotFound(freshErr) {
			slog.Warn("复核会话档案版本失败", "err", freshErr, "session_id", session.ID.String())
		}
	} else if legacyRevision(fresh) != session.ProfileRevisionUUID {
		s.resetSession(ctx, session.ID, "active")
		return nil, NewError("IDENTITY_CHANGED")
	}

	buildResult := func(matched bool, code *string) map[string]any {
		result := map[string]any{
			"matched": matched, "expires_at": formatO(session.ExpiresAt), "liveness": liveness,
		}
		if code != nil { // C# WhenWritingNull。
			result["failure_code"] = *code
		}
		if faceMatch != nil {
			result["face_match"] = faceMatch
		}
		return result
	}

	// authenticate 人证不匹配 → failed_mismatch + 失败回调 + 历史。
	if !matched && failureCode != nil && *failureCode == "IDENTITY_DOCUMENT_FACE_MISMATCH" && session.Mode == "authenticate" {
		mismatchResult := buildResult(false, failureCode)
		mismatchPhotosEnc, encErr := s.Crypto.Encrypt(session.TenantID, jsonString(mustJSON(capturedPhotos)))
		if encErr != nil {
			slog.Error("加密人证不匹配抓拍照片失败", "err", encErr, "session_id", session.ID.String())
		}
		if err := s.DB.WithContext(ctx).Model(&EmbedSession{}).Where("id = ?", session.ID).
			Updates(map[string]any{"status": "failed_mismatch",
				"result_json": jsonString(mustJSON(mismatchResult)), "mismatch_photos_enc": mismatchPhotosEnc}).Error; err != nil {
			slog.Error("更新人证不匹配会话结果失败", "err", err, "session_id", session.ID.String())
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
		if session.CallbackHost != nil && *session.CallbackHost != "" {
			s.deliverFailedWebhook(ctx, &session, capturedPhotos, now)
		}
		s.recordHistory(ctx, &session, false, *failureCode, live.LivenessScore, distanceOf(faceMatch), capturedPhotos, now)
		return captureResponse(&session, mismatchResult), nil
	}

	needSavedFollowUp := false
	if matched && session.CallbackHost != nil && *session.CallbackHost != "" {
		enrollmentPhase := ""
		if session.Mode == "authenticate" {
			enrollmentPhase = "prepare"
		}
		cbResult := s.deliverApprovedWebhook(ctx, &session, capturedPhotos, enrollmentPhase, now)
		if !cbResult.Accepted {
			failedResult := buildResult(false, strPtr("IDENTITY_CALLBACK_FAILED"))
			if err := s.DB.WithContext(ctx).Model(&EmbedSession{}).Where("id = ?", session.ID).
				Updates(map[string]any{"status": "completed", "result_json": jsonString(mustJSON(failedResult))}).Error; err != nil {
				slog.Error("更新回调失败会话结果失败", "err", err, "session_id", session.ID.String())
				return nil, NewError("IDENTITY_UNAVAILABLE")
			}
			s.recordHistory(ctx, &session, false, "IDENTITY_CALLBACK_FAILED", live.LivenessScore,
				distanceOf(faceMatch), capturedPhotos, now)
			return captureResponse(&session, failedResult), nil
		}
		needSavedFollowUp = session.Mode == "authenticate" && cbResult.ReviewAfterEnrollment
	}

	if matched && session.Mode == "authenticate" {
		snapshots := legacySnapshotsFromMetadata(metadata)
		if len(snapshots) != 3 {
			slog.Warn("认证抓拍帧不完整", "count", len(snapshots), "session_id", session.ID.String())
			s.resetSession(ctx, session.ID, "active")
			return nil, NewError("FACE_DEMO_UNAVAILABLE")
		}
		certified, certErr := s.Profiles.Certify(ctx, row, selfie, snapshots)
		if certErr != nil {
			slog.Error("写入认证人脸与抓拍失败", "code", certErr.Code, "status", certErr.Status,
				"session_id", session.ID.String())
			s.resetSession(ctx, session.ID, "active")
			return nil, certErr
		}
		// 认证会轮换档案 revision；同步到会话，结果查询不能再用旧版本判定冲突。
		session.ProfileRevisionUUID = legacyRevision(certified)
	}

	finalResult := buildResult(matched, failureCode)
	if err := s.DB.WithContext(ctx).Model(&EmbedSession{}).Where("id = ?", session.ID).
		Updates(map[string]any{"status": "completed", "result_json": jsonString(mustJSON(finalResult)),
			"profile_revision_uuid": session.ProfileRevisionUUID}).Error; err != nil {
		slog.Error("更新人脸会话完成结果失败", "err", err, "session_id", session.ID.String())
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}

	if needSavedFollowUp && session.CallbackHost != nil && *session.CallbackHost != "" {
		for attempt := 0; attempt < 2; attempt++ {
			if saved := s.deliverApprovedWebhook(ctx, &session, capturedPhotos, "saved", time.Now().UTC()); saved.Accepted {
				break
			}
		}
	}

	var codeForHistory string
	if failureCode != nil {
		codeForHistory = *failureCode
	}
	s.recordHistory(ctx, &session, matched, codeForHistory, live.LivenessScore,
		distanceOf(faceMatch), capturedPhotos, now)
	return captureResponse(&session, finalResult), nil
}

// DeleteProfile 复刻 idswyft 语义：If-Match 仅允许删除未认证的初始档案（否则 412），
// 无 If-Match 时幂等整档删除；墓碑由 idswyft 表触发器写入。
func (s *Service) DeleteProfile(ctx context.Context, tenantID uuid.UUID, userID, ifMatchHeader, revisionHeader string) *APIError {
	var expectedProfileID *uuid.UUID
	if strings.TrimSpace(ifMatchHeader) != "" {
		trimmed := strings.TrimSpace(ifMatchHeader)
		if len(trimmed) < 3 || trimmed[0] != '"' || trimmed[len(trimmed)-1] != '"' {
			return NewError("IDENTITY_INVALID")
		}
		parsed, err := uuid.Parse(trimmed[1 : len(trimmed)-1])
		if err != nil {
			return NewError("IDENTITY_INVALID")
		}
		expectedProfileID = &parsed
	}
	var expectedRevision *string
	if strings.TrimSpace(revisionHeader) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(revisionHeader))
		if err != nil {
			return NewError("IDENTITY_INVALID")
		}
		normalized := parsed.String()
		expectedRevision = &normalized
	}
	var existingID *uuid.UUID
	if expectedProfileID == nil {
		row, findErr := s.Profiles.Find(ctx, tenantID, userID)
		switch {
		case findErr == nil:
			id := row.ID
			existingID = &id
		case !isDBNotFound(findErr):
			slog.Error("删除档案前查询身份档案失败", "err", findErr, "user_id", userID)
			return NewError("IDENTITY_UNAVAILABLE")
		}
	}
	if apiErr := s.Profiles.Delete(ctx, tenantID, userID, expectedProfileID, expectedRevision); apiErr != nil {
		return apiErr
	}
	cleanupID := expectedProfileID
	if cleanupID == nil {
		cleanupID = existingID
	}
	if cleanupID != nil {
		if err := s.DB.WithContext(ctx).Where("tenant_id = ? AND profile_id = ?", tenantID, *cleanupID).
			Delete(&IdentityOperation{}).Error; err != nil {
			slog.Warn("清理档案幂等操作记录失败", "err", err, "profile_id", cleanupID.String())
		}
	}
	return nil
}

// ---------- 内部辅助 ----------

func (s *Service) decryptPhotos(tenantID uuid.UUID, enc *string) []FacePhoto {
	if enc == nil || *enc == "" {
		return []FacePhoto{}
	}
	plain, err := s.Crypto.Decrypt(tenantID, *enc)
	if err != nil {
		slog.Error("解密会话照片失败", "err", err)
		return []FacePhoto{}
	}
	var photos []FacePhoto
	if err := json.Unmarshal([]byte(plain), &photos); err != nil {
		slog.Warn("解析会话照片失败", "err", err)
	}
	if photos == nil {
		photos = []FacePhoto{}
	}
	return photos
}

func (s *Service) resetSession(ctx context.Context, id uuid.UUID, status string) {
	if err := s.DB.WithContext(ctx).Model(&EmbedSession{}).
		Where("id = ?", id).Update("status", status).Error; err != nil {
		slog.Error("重置人脸会话状态失败", "err", err, "status", status, "session_id", id.String())
	}
}

func (s *Service) recordHistory(ctx context.Context, session *EmbedSession, passed bool,
	failureCode string, livenessScore float64, faceDistance *float64,
	photos []FacePhoto, now time.Time) {
	var code *string
	if failureCode != "" {
		code = &failureCode
	}
	score := round4(livenessScore)
	var photosEnc *string
	if encoded, err := s.Crypto.Encrypt(session.TenantID, jsonString(mustJSON(photos))); err != nil {
		slog.Error("加密认证历史照片失败", "err", err, "user_id", session.UserID)
	} else {
		photosEnc = &encoded
	}
	completed := time.Now().UTC()
	history := IdentityHistory{
		RecordID: uuid.New(), TenantID: session.TenantID, UserID: session.UserID,
		Operation: session.Mode, Status: historyStatus(passed), FailureCode: code,
		LivenessScore: &score, FaceDistance: faceDistance, PhotoCount: len(photos),
		PhotosEnc: photosEnc, CreatedAt: now, CompletedAt: &completed,
	}
	if err := s.DB.WithContext(ctx).Create(&history).Error; err != nil {
		slog.Error("写入认证历史失败", "err", err, "user_id", session.UserID)
	}
}

func historyStatus(passed bool) string {
	if passed {
		return "passed"
	}
	return "failed"
}

// deliverApprovedWebhook 复刻 DeliverApprovedWebhookAsync：先落 delivering 事件（租约），
// 投递后回填状态。
func (s *Service) deliverApprovedWebhook(ctx context.Context, session *EmbedSession,
	photos []FacePhoto, enrollmentPhase string, now time.Time) WebhookDeliveryResult {
	eventType := "approved_prepare"
	if enrollmentPhase == "saved" {
		eventType = "approved_saved"
	}
	target := *session.CallbackHost + "/w/v1/webhooks/face-kyc/approved"
	lease := now.Add(s.Config.CallbackLease)
	event := CallbackEvent{
		EventID: uuid.New(), EmbedSessionID: session.ID, TenantID: session.TenantID,
		EventType: eventType, TargetURL: target, Status: "delivering", Attempts: 1,
		LeaseExpiresAt: &lease, CreatedAt: now,
	}
	if err := s.DB.WithContext(ctx).Create(&event).Error; err != nil {
		slog.Error("创建人脸回调事件失败", "err", err, "event_type", eventType)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	result := s.Webhook.SendApproved(ctx, *session.CallbackHost, session.UserID, photos, enrollmentPhase)
	s.completeEvent(ctx, &event, result, nil)
	return result
}

// deliverFailedWebhook 复刻 DeliverFailedWebhookAsync：最多 2 次尝试。
func (s *Service) deliverFailedWebhook(ctx context.Context, session *EmbedSession,
	photos []FacePhoto, now time.Time) {
	target := *session.CallbackHost + "/w/v1/webhooks/face-kyc/failed"
	lease := now.Add(s.Config.CallbackLease)
	event := CallbackEvent{
		EventID: uuid.New(), EmbedSessionID: session.ID, TenantID: session.TenantID,
		EventType: "failed", TargetURL: target, Status: "delivering", Attempts: 0,
		LeaseExpiresAt: &lease, CreatedAt: now,
	}
	if err := s.DB.WithContext(ctx).Create(&event).Error; err != nil {
		slog.Error("创建人脸失败回调事件失败", "err", err)
		return
	}
	var last *WebhookDeliveryResult
	for attempt := 1; attempt <= 2; attempt++ {
		event.Attempts = attempt
		result := s.Webhook.SendFailed(ctx, *session.CallbackHost, session.UserID,
			event.EventID.String(), formatO(now), "IDENTITY_DOCUMENT_FACE_MISMATCH", photos)
		last = &result
		if result.Accepted {
			break
		}
	}
	var failureCode *string
	if last != nil && !last.Accepted {
		failureCode = &last.FailureCode
	}
	s.completeEvent(ctx, &event, *last, failureCode)
}

func (s *Service) completeEvent(ctx context.Context, event *CallbackEvent, result WebhookDeliveryResult, failureCode *string) {
	status := "failed"
	if result.Accepted {
		status = "delivered"
	}
	httpStatus := &result.HTTPStatus
	if result.HTTPStatus == 0 {
		httpStatus = nil
	}
	completed := time.Now().UTC()
	if err := s.DB.WithContext(ctx).Model(&CallbackEvent{}).Where("event_id = ?", event.EventID).
		Updates(map[string]any{
			"status": status, "last_http_status": httpStatus,
			"failure_code": failureCode, "completed_at": completed,
		}).Error; err != nil {
		slog.Error("更新人脸回调事件状态失败", "err", err, "event_id", event.EventID.String())
	}
}

// buildCapturedPhotos 复刻 BuildCapturedPhotos：reference 自拍 + turn 三相帧。
func buildCapturedPhotos(selfie []byte, contentType string, metadata *LivenessMetadata, now time.Time) []FacePhoto {
	photos := []FacePhoto{
		{Type: "reference", MimeType: contentType, Timestamp: now.UnixMilli(), Base64: base64Std(selfie)},
	}
	if metadata == nil {
		return photos
	}
	for _, phase := range []string{"turn_start", "turn_peak", "turn_return"} {
		for _, frame := range metadata.Frames {
			if frame.Phase == phase || frame.Phase == strings.Replace(phase, "turn_", "turn1_", 1) {
				if strings.TrimSpace(frame.FrameBase64) != "" {
					photos = append(photos, FacePhoto{
						Type: phase, MimeType: "image/jpeg",
						Timestamp: int64(frame.Timestamp), Base64: frame.FrameBase64,
					})
				}
				break
			}
		}
	}
	return photos
}

// legacyProfileResponse 由 idswyft 档案行推导对外画像响应（状态按原口径聚合）。
func legacyProfileResponse(row *LegacyIdentityRow, fields *DocumentFields, photos []FacePhoto) map[string]any {
	var authenticatedAt any
	if row.AuthenticatedAt != nil {
		authenticatedAt = formatO(*row.AuthenticatedAt)
	}
	documentBound := row.PassportDigest != nil
	faceBound := row.CertifiedFaceCiphertext != nil
	var documentType any
	if documentBound && row.DocumentType != nil {
		documentType = *row.DocumentType
	}
	facePhotoCount := 0
	if photos != nil {
		facePhotoCount = len(photos)
	} else if faceBound {
		facePhotoCount = 1
		if row.CertifiedSnapshotsCiphertext != nil {
			facePhotoCount = 4
		}
	}
	response := map[string]any{
		"profile_id": row.ID.String(), "user_id": row.ExternalUserID, "status": LegacyProfileStatus(row),
		"created_at": formatO(row.CreatedAt), "authenticated_at": authenticatedAt,
		"retention": "permanent", "document_type": documentType,
		"document_bound": documentBound, "face_bound": faceBound,
		"face_photo_count": facePhotoCount,
	}
	// 对应 C# JsonIgnore(WhenWritingNull)：document_fields/photos 为 null 时整个键省略。
	if fields != nil {
		documentFields := map[string]any{
			"full_name": fields.FullName, "document_number": fields.DocumentNumber,
		}
		if fields.CPF != "" {
			documentFields["cpf"] = fields.CPF
		}
		response["document_fields"] = documentFields
	}
	if photos != nil {
		response["photos"] = photos
	}
	return response
}

// requiresLegacyDocumentPortrait 复刻 idswyft：仅这些证件在 authenticate 时做人证比对。
func requiresLegacyDocumentPortrait(row *LegacyIdentityRow) bool {
	if row.DocumentType == nil {
		return false
	}
	switch *row.DocumentType {
	case "cn_resident_id", "br_cin", "br_rg", "br_cnh":
		return true
	}
	return false
}

// legacySnapshotsFromMetadata 取三相帧并规范化 base64；缺帧或格式非法时返回不足三帧。
func legacySnapshotsFromMetadata(metadata *LivenessMetadata) []LegacySnapshotFrame {
	if metadata == nil {
		return nil
	}
	frames := make([]LegacySnapshotFrame, 0, 3)
	for _, phase := range []string{"turn_start", "turn_peak", "turn_return"} {
		for _, frame := range metadata.Frames {
			if frame.Phase != phase && frame.Phase != strings.Replace(phase, "turn_", "turn1_", 1) {
				continue
			}
			raw := strings.TrimSpace(frame.FrameBase64)
			if idx := strings.Index(raw, ";base64,"); idx >= 0 {
				raw = raw[idx+len(";base64,"):]
			}
			image, err := base64.StdEncoding.DecodeString(raw)
			if err != nil {
				slog.Warn("抓拍帧 base64 解析失败", "err", err, "phase", frame.Phase)
				break
			}
			if _, ok := DetectStoredImageMime(image); !ok {
				slog.Warn("抓拍帧图片格式非法", "phase", frame.Phase)
				break
			}
			frames = append(frames, LegacySnapshotFrame{
				Phase: phase, Timestamp: int64(frame.Timestamp),
				ImageBase64: base64.StdEncoding.EncodeToString(image),
			})
			break
		}
	}
	return frames
}

func historyDTO(row *IdentityHistory) map[string]any {
	var completedAt any
	if row.CompletedAt != nil {
		completedAt = formatO(*row.CompletedAt)
	}
	var liveness, distance any
	if row.LivenessScore != nil {
		liveness = *row.LivenessScore
	}
	if row.FaceDistance != nil {
		distance = *row.FaceDistance
	}
	return map[string]any{
		"record_id": row.RecordID.String(), "operation": row.Operation,
		"document_type": row.DocumentType, "status": row.Status, "failure_code": row.FailureCode,
		"liveness_score": liveness, "face_distance": distance, "photo_count": row.PhotoCount,
		"created_at": formatO(row.CreatedAt), "completed_at": completedAt,
	}
}

func captureResponse(session *EmbedSession, result map[string]any) map[string]any {
	var resultValue any = result
	return map[string]any{
		"embed_session_id": session.ID.String(), "parent_origin": session.ParentOrigin,
		"expires_at": formatO(session.ExpiresAt), "profile_id": session.ProfileID.String(),
		"user_id": session.UserID, "mode": session.Mode, "result": resultValue,
	}
}

func distanceOf(faceMatch map[string]any) *float64 {
	if faceMatch == nil {
		return nil
	}
	if dist, ok := faceMatch["euclidean_distance"].(float64); ok {
		return &dist
	}
	return nil
}

func strPtr(value string) *string { return &value }

// jsonString 把 JSON 字节安全转为字符串（加密接口收字符串）。
func jsonString(data []byte) string { return string(data) }

func mustJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		slog.Error("JSON 序列化失败", "err", err)
	}
	return encoded
}

func base64Std(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

// formatO 复刻 C# DateTimeOffset.ToString("O")（UTC 带 7 位小数与 +00:00 偏移）。
func formatO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.0000000+00:00")
}

func formatInt64(v int64) string { return fmt.Sprintf("%d", v) }

func parsePositiveInt64(value string, out *int64) bool {
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		return false
	}
	*out = parsed
	return true
}
