package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// SessionInfo 镜像 idswyft 同名端点：采集页启动时用嵌入令牌查询会话状态与已有结果，
// 令牌解析与过期判定与 Capture 一致；result 为最近一次活体结果（未采集时 null）。
func (s *Service) SessionInfo(ctx context.Context, rawEmbedToken string) (*SessionResponse, *domain.APIError) {
	if rawEmbedToken == "" {
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	tokenHash := domain.SHA256HexString(trimSpace(rawEmbedToken))
	session, err := s.Repos.Sessions.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			slog.Error("按嵌入令牌查询人脸会话失败", "err", err)
		}
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	if apiErr := session.EnsureActive(time.Now().UTC()); apiErr != nil {
		return nil, apiErr
	}
	var prev *CaptureOutcome
	if session.ResultJSON != nil {
		if err := json.Unmarshal([]byte(*session.ResultJSON), &prev); err != nil {
			slog.Warn("解析会话上次结果失败", "err", err)
		}
	}
	return sessionResponse(session, prev), nil
}

// Capture 复刻 CaptureAsync：嵌入令牌校验 → 状态机（active/processing/completed/
// failed_mismatch）→ 引擎活体 → 阈值比对 → 回调链（approved prepare/saved、failed）→
// 档案绑定与历史。
func (s *Service) Capture(ctx context.Context, rawEmbedToken string, selfie []byte,
	selfieContentType string, metadata *domain.LivenessMetadata) (*SessionResponse, *domain.APIError) {
	if rawEmbedToken == "" {
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	tokenHash := domain.SHA256HexString(trimSpace(rawEmbedToken))
	session, err := s.Repos.Sessions.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			slog.Error("按嵌入令牌查询人脸会话失败", "err", err)
		}
		return nil, domain.NewError("FACE_EMBED_EXPIRED")
	}
	now := time.Now().UTC()
	if apiErr := session.EnsureCapturable(now); apiErr != nil {
		return nil, apiErr
	}

	row, findErr := s.Repos.Profiles.FindByID(ctx, session.TenantID, session.ProfileID)
	if findErr != nil {
		if !errors.Is(findErr, domain.ErrNotFound) {
			slog.Error("查询人证会话对应档案失败", "err", findErr)
		}
		return nil, domain.NewError("IDENTITY_NOT_FOUND")
	}
	if !session.MatchesProfileRevision(row) {
		return nil, domain.NewError("IDENTITY_CHANGED")
	}

	// failed_mismatch 重提交：仅补发失败回调并回放上次结果。
	if session.IsMismatchReplay() {
		if session.CallbackHost != nil && *session.CallbackHost != "" {
			savedPhotos := s.decryptPhotos(session.TenantID, session.MismatchPhotosEnc)
			s.deliverFailedWebhook(ctx, session, savedPhotos, now)
		}
		var prev *CaptureOutcome
		if session.ResultJSON != nil {
			if err := json.Unmarshal([]byte(*session.ResultJSON), &prev); err != nil {
				slog.Warn("解析会话上次结果失败", "err", err)
			}
		}
		return sessionResponse(session, prev), nil
	}

	if err := s.Repos.Sessions.SetStatus(ctx, session.ID, "processing"); err != nil {
		slog.Error("更新人脸会话为处理中状态失败", "err", err, "session_id", session.ID.String())
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}

	live, engineErr := s.Engine.AnalyzeLiveCapture(ctx, selfie, selfieContentType, metadata)
	if engineErr != nil {
		slog.Error("活体采集分析失败", "err", engineErr, "session_id", session.ID.String())
		s.resetSession(ctx, session.ID, "active")
		return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
	}
	if !live.Success || len(live.FaceEmbedding) == 0 {
		s.resetSession(ctx, session.ID, "active")
		return nil, domain.NewError(live.ErrorCode)
	}

	livenessPassed := domain.LivenessPassed(live, s.Config.LivenessThreshold)
	liveness := LivenessResult{Passed: livenessPassed, Score: domain.Round4(live.LivenessScore)}
	capturedPhotos := buildCapturedPhotos(selfie, selfieContentType, metadata, now)

	var faceMatch *FaceMatchResult
	matched := livenessPassed
	var failureCode *string

	// 人脸认证必须与已录入的证件人像比对：新档案直接读取独立保存的人脸向量，
	// 旧档案没有向量时解密证件正面密文/认证参考照后实时抽取；取不到参考向量则本次认证失败，不能跳过比对。
	var referenceEmbedding []float32
	var legacyDocumentPortrait []byte
	compareDocument := session.Mode == "authenticate"
	if compareDocument || session.Mode == "verify" {
		embedding, embErr := s.Repos.Profiles.OpenFaceEmbedding(row)
		if embErr == nil && len(embedding) > 0 {
			referenceEmbedding = embedding
		} else {
			var referenceImage []byte
			var refErr error
			if compareDocument {
				referenceImage, refErr = s.Repos.Profiles.OpenDocumentImage(row)
			} else {
				referenceImage, refErr = s.Repos.Profiles.OpenCertifiedFaceImage(row)
			}
			if refErr == nil {
				if compareDocument {
					referenceEmbedding, legacyDocumentPortrait, refErr = s.Engine.ExtractFacePortrait(ctx, referenceImage)
				} else {
					referenceEmbedding, refErr = s.Engine.ExtractFaceEmbedding(ctx, referenceImage)
				}
			}
			if refErr != nil {
				slog.Error("提取档案证件人像人脸特征失败", "err", refErr, "profile_id", session.ProfileID.String())
				s.resetSession(ctx, session.ID, "active")
				return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
			}
		}
	}
	if compareDocument && len(legacyDocumentPortrait) > 0 && len(referenceEmbedding) > 0 {
		if _, backfillErr := s.Repos.Profiles.BackfillFacePortrait(ctx, row, legacyDocumentPortrait, referenceEmbedding); backfillErr != nil {
			slog.Warn("回填旧档案证件人像与向量失败", "err", backfillErr, "profile_id", session.ProfileID.String())
		}
	}
	if referenceEmbedding != nil {
		sim, dist := domain.CompareEmbeddings(referenceEmbedding, live.FaceEmbedding)
		pairPassed, pairReason := domain.EvaluateFaceMatch(sim, dist, s.Config.SimilarityThreshold, s.Config.EuclideanDistanceThreshold)
		faceMatch = &FaceMatchResult{
			SimilarityScore: sim, Passed: pairPassed,
			ThresholdUsed:         s.Config.SimilarityThreshold,
			ComparisonMetric:      "euclidean_and_cosine",
			EuclideanDistance:     dist,
			DistanceThresholdUsed: s.Config.EuclideanDistanceThreshold,
			FailureReason:         pairReason, // 空串在存储格式中省略（C# WhenWritingNull）。
		}
		if !pairPassed {
			matched = false
			code := domain.FaceMismatchCode(session.Mode)
			failureCode = &code
		}
	}

	// 处理期间档案版本复核（复刻 ReloadAsync + 比对）。
	fresh, freshErr := s.Repos.Profiles.FindByID(ctx, session.TenantID, session.ProfileID)
	if freshErr != nil {
		if !errors.Is(freshErr, domain.ErrNotFound) {
			slog.Warn("复核会话档案版本失败", "err", freshErr, "session_id", session.ID.String())
		}
	} else if !session.MatchesProfileRevision(fresh) {
		s.resetSession(ctx, session.ID, "active")
		return nil, domain.NewError("IDENTITY_CHANGED")
	}

	buildResult := func(matched bool, code *string) *CaptureOutcome {
		result := &CaptureOutcome{
			Matched: matched, ExpiresAt: formatO(session.ExpiresAt), Liveness: liveness,
		}
		if code != nil { // 空串在存储格式中省略（C# WhenWritingNull）。
			result.FailureCode = *code
		}
		if faceMatch != nil {
			result.FaceMatch = faceMatch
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
		resultJSON := jsonString(mustJSON(mismatchResult))
		if err := s.Repos.Sessions.Update(ctx, session.ID, domain.SessionUpdate{
			Status: "failed_mismatch", ResultJSON: &resultJSON, MismatchPhotosEnc: &mismatchPhotosEnc,
		}); err != nil {
			slog.Error("更新人证不匹配会话结果失败", "err", err, "session_id", session.ID.String())
			return nil, domain.NewError("IDENTITY_UNAVAILABLE")
		}
		if session.CallbackHost != nil && *session.CallbackHost != "" {
			s.deliverFailedWebhook(ctx, session, capturedPhotos, now)
		}
		s.recordHistory(ctx, session, false, *failureCode, live.LivenessScore, distanceOf(faceMatch), capturedPhotos, now)
		return sessionResponse(session, mismatchResult), nil
	}

	needSavedFollowUp := false
	if matched && session.CallbackHost != nil && *session.CallbackHost != "" {
		enrollmentPhase := ""
		if session.Mode == "authenticate" {
			enrollmentPhase = "prepare"
		}
		cbResult := s.deliverApprovedWebhook(ctx, session, capturedPhotos, enrollmentPhase, now)
		if !cbResult.Accepted {
			failedResult := buildResult(false, strPtr("IDENTITY_CALLBACK_FAILED"))
			resultJSON := jsonString(mustJSON(failedResult))
			if err := s.Repos.Sessions.Update(ctx, session.ID, domain.SessionUpdate{
				Status: "completed", ResultJSON: &resultJSON,
			}); err != nil {
				slog.Error("更新回调失败会话结果失败", "err", err, "session_id", session.ID.String())
				return nil, domain.NewError("IDENTITY_UNAVAILABLE")
			}
			s.recordHistory(ctx, session, false, "IDENTITY_CALLBACK_FAILED", live.LivenessScore,
				distanceOf(faceMatch), capturedPhotos, now)
			return sessionResponse(session, failedResult), nil
		}
		needSavedFollowUp = session.Mode == "authenticate" && cbResult.ReviewAfterEnrollment
	}

	if matched && session.Mode == "authenticate" {
		snapshots := snapshotsFromMetadata(metadata)
		if len(snapshots) != 3 {
			slog.Warn("认证抓拍帧不完整", "count", len(snapshots), "session_id", session.ID.String())
			s.resetSession(ctx, session.ID, "active")
			return nil, domain.NewError("FACE_DEMO_UNAVAILABLE")
		}
		certified, certErr := s.Repos.Profiles.Certify(ctx, row, selfie,
			[3]domain.SnapshotFrame{snapshots[0], snapshots[1], snapshots[2]})
		if certErr != nil {
			certAPIErr := apiError(certErr, "IDENTITY_UNAVAILABLE")
			slog.Error("写入认证人脸与抓拍失败", "code", certAPIErr.Code, "status", certAPIErr.Status,
				"session_id", session.ID.String())
			s.resetSession(ctx, session.ID, "active")
			return nil, certAPIErr
		}
		// 认证会轮换档案 revision；同步到会话，结果查询不能再用旧版本判定冲突。
		session.ProfileRevisionUUID = certified.Revision()
	}

	finalResult := buildResult(matched, failureCode)
	finalJSON := jsonString(mustJSON(finalResult))
	revision := session.ProfileRevisionUUID
	if err := s.Repos.Sessions.Update(ctx, session.ID, domain.SessionUpdate{
		Status: "completed", ResultJSON: &finalJSON, ProfileRevisionUUID: &revision,
	}); err != nil {
		slog.Error("更新人脸会话完成结果失败", "err", err, "session_id", session.ID.String())
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}

	if needSavedFollowUp && session.CallbackHost != nil && *session.CallbackHost != "" {
		for attempt := 0; attempt < 2; attempt++ {
			if saved := s.deliverApprovedWebhook(ctx, session, capturedPhotos, "saved", time.Now().UTC()); saved.Accepted {
				break
			}
		}
	}

	var codeForHistory string
	if failureCode != nil {
		codeForHistory = *failureCode
	}
	s.recordHistory(ctx, session, matched, codeForHistory, live.LivenessScore,
		distanceOf(faceMatch), capturedPhotos, now)
	return sessionResponse(session, finalResult), nil
}

// ---------- 内部辅助 ----------

func (s *Service) decryptPhotos(tenantID uuid.UUID, enc *string) []domain.FacePhoto {
	if enc == nil || *enc == "" {
		return []domain.FacePhoto{}
	}
	plain, err := s.Crypto.Decrypt(tenantID, *enc)
	if err != nil {
		slog.Error("解密会话照片失败", "err", err)
		return []domain.FacePhoto{}
	}
	var photos []domain.FacePhoto
	if err := json.Unmarshal([]byte(plain), &photos); err != nil {
		slog.Warn("解析会话照片失败", "err", err)
	}
	if photos == nil {
		photos = []domain.FacePhoto{}
	}
	return photos
}

func (s *Service) resetSession(ctx context.Context, id uuid.UUID, status string) {
	if err := s.Repos.Sessions.SetStatus(ctx, id, status); err != nil {
		slog.Error("重置人脸会话状态失败", "err", err, "status", status, "session_id", id.String())
	}
}

func (s *Service) recordHistory(ctx context.Context, session *domain.EmbedSession, passed bool,
	failureCode string, livenessScore float64, faceDistance *float64,
	photos []domain.FacePhoto, now time.Time) {
	var code *string
	if failureCode != "" {
		code = &failureCode
	}
	score := domain.Round4(livenessScore)
	var photosEnc *string
	if encoded, err := s.Crypto.Encrypt(session.TenantID, jsonString(mustJSON(photos))); err != nil {
		slog.Error("加密认证历史照片失败", "err", err, "user_id", session.UserID)
	} else {
		photosEnc = &encoded
	}
	completed := time.Now().UTC()
	history := domain.IdentityHistory{
		RecordID: uuid.New(), TenantID: session.TenantID, UserID: session.UserID,
		Operation: session.Mode, Status: historyStatus(passed), FailureCode: code,
		LivenessScore: &score, FaceDistance: faceDistance, PhotoCount: len(photos),
		PhotosEnc: photosEnc, CreatedAt: now, CompletedAt: &completed,
	}
	if err := s.Repos.History.Create(ctx, &history); err != nil {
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
func (s *Service) deliverApprovedWebhook(ctx context.Context, session *domain.EmbedSession,
	photos []domain.FacePhoto, enrollmentPhase string, now time.Time) WebhookDeliveryResult {
	eventType := "approved_prepare"
	if enrollmentPhase == "saved" {
		eventType = "approved_saved"
	}
	target := *session.CallbackHost + "/w/v1/webhooks/face-kyc/approved"
	lease := now.Add(s.Config.CallbackLease)
	event := domain.CallbackEvent{
		EventID: uuid.New(), EmbedSessionID: session.ID, TenantID: session.TenantID,
		EventType: eventType, TargetURL: target, Status: "delivering", Attempts: 1,
		LeaseExpiresAt: &lease, CreatedAt: now,
	}
	if err := s.Repos.Callbacks.Create(ctx, &event); err != nil {
		slog.Error("创建人脸回调事件失败", "err", err, "event_type", eventType)
		return WebhookDeliveryResult{FailureCode: "IDENTITY_CALLBACK_FAILED"}
	}
	result := s.Webhook.SendApproved(ctx, *session.CallbackHost, session.UserID, photos, enrollmentPhase)
	s.completeEvent(ctx, &event, result, nil)
	return result
}

// deliverFailedWebhook 复刻 DeliverFailedWebhookAsync：最多 2 次尝试。
func (s *Service) deliverFailedWebhook(ctx context.Context, session *domain.EmbedSession,
	photos []domain.FacePhoto, now time.Time) {
	target := *session.CallbackHost + "/w/v1/webhooks/face-kyc/failed"
	lease := now.Add(s.Config.CallbackLease)
	event := domain.CallbackEvent{
		EventID: uuid.New(), EmbedSessionID: session.ID, TenantID: session.TenantID,
		EventType: "failed", TargetURL: target, Status: "delivering", Attempts: 0,
		LeaseExpiresAt: &lease, CreatedAt: now,
	}
	if err := s.Repos.Callbacks.Create(ctx, &event); err != nil {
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

func (s *Service) completeEvent(ctx context.Context, event *domain.CallbackEvent, result WebhookDeliveryResult, failureCode *string) {
	status := "failed"
	if result.Accepted {
		status = "delivered"
	}
	httpStatus := &result.HTTPStatus
	if result.HTTPStatus == 0 {
		httpStatus = nil
	}
	completed := time.Now().UTC()
	if err := s.Repos.Callbacks.UpdateStatus(ctx, event.EventID, domain.CallbackEventUpdate{
		Status: status, LastHTTPStatus: httpStatus, FailureCode: failureCode, CompletedAt: &completed,
	}); err != nil {
		slog.Error("更新人脸回调事件状态失败", "err", err, "event_id", event.EventID.String())
	}
}

// buildCapturedPhotos 复刻 BuildCapturedPhotos：reference 自拍 + turn 三相帧。
func buildCapturedPhotos(selfie []byte, contentType string, metadata *domain.LivenessMetadata, now time.Time) []domain.FacePhoto {
	photos := []domain.FacePhoto{
		{Type: "reference", MimeType: contentType, Timestamp: now.UnixMilli(), Base64: base64Std(selfie)},
	}
	if metadata == nil {
		return photos
	}
	for _, phase := range []string{"turn_start", "turn_peak", "turn_return"} {
		for _, frame := range metadata.Frames {
			if frame.Phase == phase || frame.Phase == strings.Replace(phase, "turn_", "turn1_", 1) {
				if strings.TrimSpace(frame.FrameBase64) != "" {
					photos = append(photos, domain.FacePhoto{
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

// snapshotsFromMetadata 取三相帧并规范化 base64；缺帧或格式非法时返回不足三帧。
func snapshotsFromMetadata(metadata *domain.LivenessMetadata) []domain.SnapshotFrame {
	if metadata == nil {
		return nil
	}
	frames := make([]domain.SnapshotFrame, 0, 3)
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
			if _, ok := domain.DetectStoredImageMime(image); !ok {
				slog.Warn("抓拍帧图片格式非法", "phase", frame.Phase)
				break
			}
			frames = append(frames, domain.SnapshotFrame{
				Phase: phase, Timestamp: int64(frame.Timestamp),
				ImageBase64: base64.StdEncoding.EncodeToString(image),
			})
			break
		}
	}
	return frames
}

func distanceOf(faceMatch *FaceMatchResult) *float64 {
	if faceMatch == nil {
		return nil
	}
	dist := faceMatch.EuclideanDistance
	return &dist
}
