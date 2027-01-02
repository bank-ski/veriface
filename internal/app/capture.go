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
	return s.sessionResponseFor(session), nil
}

// ExchangeEmbedToken 用 URL 中的一次性嵌入令牌换取新的会话令牌：
// 旧令牌立即失效，新令牌仅在采集页同源脚本内存中使用，父页面与 URL 日志不再持有有效令牌。
func (s *Service) ExchangeEmbedToken(ctx context.Context, rawEmbedToken string) (*SessionResponse, string, *domain.APIError) {
	if rawEmbedToken == "" {
		return nil, "", domain.NewError("FACE_EMBED_EXPIRED")
	}
	oldHash := domain.SHA256HexString(trimSpace(rawEmbedToken))
	session, err := s.Repos.Sessions.FindByTokenHash(ctx, oldHash)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			slog.Error("按嵌入令牌查询人脸会话失败", "err", err)
		}
		return nil, "", domain.NewError("FACE_EMBED_EXPIRED")
	}
	if apiErr := session.EnsureActive(time.Now().UTC()); apiErr != nil {
		return nil, "", apiErr
	}
	newToken, tokenErr := randomTokenHex(32)
	if tokenErr != nil {
		slog.Error("生成人脸会话令牌失败", "err", tokenErr)
		return nil, "", domain.NewError("INTERNAL_ERROR")
	}
	rotated, rotateErr := s.Repos.Sessions.RotateTokenHash(ctx, session.ID, oldHash, domain.SHA256HexString(newToken))
	if rotateErr != nil {
		slog.Error("轮换人脸会话嵌入令牌失败", "err", rotateErr, "session_id", session.ID.String())
		return nil, "", domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if !rotated {
		return nil, "", domain.NewError("FACE_EMBED_EXPIRED")
	}
	return s.sessionResponseFor(session), newToken, nil
}

// sessionResponseFor 组装会话响应及最近一次采集结果。
func (s *Service) sessionResponseFor(session *domain.EmbedSession) *SessionResponse {
	var prev *CaptureOutcome
	if session.ResultJSON != nil {
		if err := json.Unmarshal([]byte(*session.ResultJSON), &prev); err != nil {
			slog.Warn("解析会话上次结果失败", "err", err)
		}
	}
	return sessionResponse(session, prev)
}

// Capture 执行服务端多步动作挑战：嵌入令牌校验 → 一次性挑战校验与原子消费 →
// 引擎静默活体 + 多步动作复核 → 阈值比对 → 回调链 → 档案绑定与历史。
func (s *Service) Capture(ctx context.Context, rawEmbedToken, challengeID, nonce string,
	frames [][]byte, frameContentTypes []string) (*SessionResponse, *domain.APIError) {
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

	// failed_mismatch 重提交：仅补发失败回调并回放上次结果，不重新消费挑战。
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

	if apiErr := session.ValidateChallenge(challengeID, nonce, now); apiErr != nil {
		return nil, apiErr
	}
	expectedFrames := session.ExpectedFrameCount()
	if expectedFrames == 0 || len(frames) != expectedFrames {
		return nil, domain.NewError("LIVENESS_ACTION_MISMATCH")
	}
	for _, frame := range frames {
		if len(frame) == 0 {
			return nil, domain.NewError("LIVENESS_ACTION_MISMATCH")
		}
	}
	if len(frameContentTypes) != len(frames) {
		frameContentTypes = make([]string, len(frames))
		for i := range frameContentTypes {
			frameContentTypes[i] = "image/jpeg"
		}
	}

	consumed, consumeErr := s.Repos.Sessions.ConsumeChallenge(ctx, session.ID, challengeID, nonce, now)
	if consumeErr != nil {
		slog.Error("消费人脸活体挑战失败", "err", consumeErr, "session_id", session.ID.String())
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if !consumed {
		fresh, freshErr := s.Repos.Sessions.FindByID(ctx, session.TenantID, session.ID)
		if freshErr != nil {
			if !errors.Is(freshErr, domain.ErrNotFound) {
				slog.Error("回读会话挑战状态失败", "err", freshErr, "session_id", session.ID.String())
			}
			return nil, domain.NewError("FACE_EMBED_EXPIRED")
		}
		if apiErr := fresh.EnsureCapturable(now); apiErr != nil {
			return nil, apiErr
		}
		if apiErr := fresh.ValidateChallenge(challengeID, nonce, now); apiErr != nil {
			return nil, apiErr
		}
		return nil, domain.NewError("FACE_EMBED_BUSY")
	}
	session.Status = "processing"
	session.ChallengeConsumedAt = &now

	capturedPhotos := buildCapturedPhotos(frames, frameContentTypes, session.ChallengeActions,
		session.ChallengeFramesPerAction, now)
	selfie := frames[0]

	_, _, passRatio := s.Config.LivenessSettings()
	live, engineErr := s.Engine.AnalyzeLiveCapture(ctx, frames, session.ChallengeActions,
		session.ChallengeFramesPerAction, passRatio)
	if engineErr != nil {
		slog.Error("活体采集分析失败", "err", engineErr, "session_id", session.ID.String())
		return nil, s.failCapture(ctx, session, "FACE_DEMO_UNAVAILABLE", 0, nil, capturedPhotos, now)
	}
	if live == nil {
		live = &domain.LiveCaptureOutcome{Success: false, ErrorCode: "FACE_DEMO_NO_FACE"}
	}

	livenessPassed := false
	var failureCode *string
	liveScore := live.LivenessScore
	if !live.Success || len(live.FaceEmbedding) == 0 {
		code := live.ErrorCode
		if code == "" {
			code = "FACE_DEMO_NO_FACE"
		}
		failureCode = &code
	} else {
		livenessPassed = domain.LivenessPassed(live, s.Config.LivenessThreshold)
		if !livenessPassed {
			code := "FACE_DEMO_LIVENESS_FAILED"
			if !live.ActionPassed {
				code = "LIVENESS_ACTION_MISMATCH"
			}
			failureCode = &code
		}
	}
	liveness := LivenessResult{Passed: livenessPassed, Score: domain.Round4(liveScore)}
	matched := livenessPassed
	var faceMatch *FaceMatchResult

	// 人脸认证必须与已录入的证件人像比对：新档案直接读取独立保存的人脸向量，
	// 旧档案没有向量时解密证件正面密文/认证参考照后实时抽取；旧档案首次人证比对
	// 提取成功后回填独立字段。取不到参考向量时本次认证失败，不跳过比对。
	// 证件认证走人工审核（FaceReviewRequired）时活体通过即进入人工审核，不要求档案存在参考向量。
	var referenceEmbedding []float32
	var legacyDocumentPortrait []byte
	compareDocument := session.Mode == "authenticate" && !session.FaceReviewRequired
	if (compareDocument || session.Mode == "verify") && live.Success && len(live.FaceEmbedding) > 0 {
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
				return nil, s.failCapture(ctx, session, "FACE_DEMO_UNAVAILABLE", liveScore, nil, capturedPhotos, now)
			}
		}
		if compareDocument && len(legacyDocumentPortrait) > 0 && len(referenceEmbedding) > 0 {
			if _, backfillErr := s.Repos.Profiles.BackfillFacePortrait(ctx, row, legacyDocumentPortrait, referenceEmbedding); backfillErr != nil {
				slog.Warn("回填旧档案证件人像与向量失败", "err", backfillErr, "profile_id", session.ProfileID.String())
			}
		}
		if referenceEmbedding != nil && livenessPassed {
			sim, dist := domain.CompareEmbeddings(referenceEmbedding, live.FaceEmbedding)
			pairPassed, pairReason := domain.EvaluateFaceMatch(sim, dist, s.Config.SimilarityThreshold, s.Config.EuclideanDistanceThreshold)
			faceMatch = &FaceMatchResult{
				SimilarityScore: sim, Passed: pairPassed,
				ThresholdUsed:         s.Config.SimilarityThreshold,
				ComparisonMetric:      "euclidean_and_cosine",
				EuclideanDistance:     dist,
				DistanceThresholdUsed: s.Config.EuclideanDistanceThreshold,
				FailureReason:         pairReason,
			}
			if !pairPassed {
				matched = false
				code := domain.FaceMismatchCode(session.Mode)
				failureCode = &code
			}
		}
	}

	// 处理期间档案版本复核（复刻 ReloadAsync + 比对）。
	fresh, freshErr := s.Repos.Profiles.FindByID(ctx, session.TenantID, session.ProfileID)
	if freshErr != nil {
		if !errors.Is(freshErr, domain.ErrNotFound) {
			slog.Warn("复核会话档案版本失败", "err", freshErr, "session_id", session.ID.String())
		}
	} else if !session.MatchesProfileRevision(fresh) {
		slog.Warn("会话处理期间档案版本发生变化", "session_id", session.ID.String())
		return nil, s.failCapture(ctx, session, "IDENTITY_CHANGED", liveScore, nil, capturedPhotos, now)
	}

	buildResult := func(matched bool, code *string) *CaptureOutcome {
		result := &CaptureOutcome{
			Matched: matched, ExpiresAt: formatO(session.ExpiresAt), Liveness: liveness,
		}
		if code != nil {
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
		s.recordHistory(ctx, session, false, *failureCode, liveScore, distanceOf(faceMatch), capturedPhotos, now)
		return sessionResponse(session, mismatchResult), nil
	}

	manual := session.Mode == "authenticate" && session.FaceReviewRequired
	hasCallback := session.CallbackHost != nil && *session.CallbackHost != ""
	needSavedFollowUp := false
	if matched && (manual || hasCallback) {
		phase := ""
		if session.Mode == "authenticate" {
			phase = "prepare"
		}
		var ack WebhookDeliveryResult
		if hasCallback {
			ack = s.deliverApprovedWebhook(ctx, session, capturedPhotos, phase, now)
		}
		needSavedFollowUp = session.Mode == "authenticate" && ack.ReviewAfterEnrollment
		// 人工会话没有比对证件，必须由接收端明确确认送审。
		if !ack.Accepted || (manual && !needSavedFollowUp) {
			matched = false
			failureCode = strPtr("IDENTITY_CALLBACK_FAILED")
		}
	}

	if matched && session.Mode == "authenticate" && !session.FaceReviewRequired {
		snapshots := snapshotsFromFrames(frames, session.ChallengeActions,
			session.ChallengeFramesPerAction, now)
		if len(snapshots) != 3 {
			slog.Warn("认证抓拍帧不完整", "count", len(snapshots), "session_id", session.ID.String())
			return nil, s.failCapture(ctx, session, "FACE_DEMO_UNAVAILABLE", liveScore, nil, capturedPhotos, now)
		}
		certified, certErr := s.Repos.Profiles.Certify(ctx, row, selfie,
			[3]domain.SnapshotFrame{snapshots[0], snapshots[1], snapshots[2]})
		if certErr != nil {
			certAPIErr := apiError(certErr, "IDENTITY_UNAVAILABLE")
			slog.Error("写入认证人脸与抓拍失败", "code", certAPIErr.Code, "status", certAPIErr.Status,
				"session_id", session.ID.String())
			return nil, s.failCapture(ctx, session, certAPIErr.Code, liveScore, nil, capturedPhotos, now)
		}
		session.ProfileRevisionUUID = certified.Revision()
	}

	// saved 才创建待审核记录。重试必须复用原抓拍，避免回执丢失后重复建单。
	if matched && needSavedFollowUp {
		accepted := false
		for attempt := 0; attempt < 2; attempt++ {
			if s.deliverApprovedWebhook(ctx, session, capturedPhotos, "saved", time.Now().UTC()).Accepted {
				accepted = true
				break
			}
		}
		if !accepted {
			matched = false
			failureCode = strPtr("IDENTITY_CALLBACK_FAILED")
		}
	}

	finalResult := buildResult(matched, failureCode)
	finalJSON := jsonString(mustJSON(finalResult))
	revision := session.ProfileRevisionUUID
	// 回调可能耗尽请求期限，使用独立的短时上下文保存最终结果和历史。
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.Repos.Sessions.Update(saveCtx, session.ID, domain.SessionUpdate{
		Status: "completed", ResultJSON: &finalJSON, ProfileRevisionUUID: &revision,
	}); err != nil {
		slog.Error("更新人脸会话完成结果失败", "err", err, "session_id", session.ID.String())
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}

	var codeForHistory string
	if failureCode != nil {
		codeForHistory = *failureCode
	}
	s.recordHistory(saveCtx, session, matched, codeForHistory, liveScore,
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
	var profileTarget FaceTarget
	if session.FaceReviewRequired || enrollmentPhase == "saved" {
		profileTarget = FaceTarget{ProfileID: session.ProfileID.String(), Revision: session.ProfileRevisionUUID}
	}
	result := s.Webhook.SendApproved(ctx, *session.CallbackHost, session.UserID, photos, enrollmentPhase, profileTarget)
	var failureCode *string
	if !result.Accepted {
		failureCode = strPtr("IDENTITY_CALLBACK_FAILED")
	}
	s.completeEvent(ctx, &event, result, failureCode)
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
			event.EventID.String(), formatO(now), "IDENTITY_DOCUMENT_FACE_MISMATCH", photos, FaceTarget{ProfileID: session.ProfileID.String(), Revision: session.ProfileRevisionUUID})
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
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.Repos.Callbacks.UpdateStatus(saveCtx, event.EventID, domain.CallbackEventUpdate{
		Status: status, LastHTTPStatus: httpStatus, FailureCode: failureCode, CompletedAt: &completed,
	}); err != nil {
		slog.Error("更新人脸回调事件状态失败", "err", err, "event_id", event.EventID.String())
	}
}

// failCapture 在挑战消费后发生不可恢复错误时结束会话并写入失败结果，避免会话卡在 processing。
func (s *Service) failCapture(ctx context.Context, session *domain.EmbedSession, code string,
	liveScore float64, faceDistance *float64, photos []domain.FacePhoto, now time.Time) *domain.APIError {
	result := &CaptureOutcome{
		Matched: false, ExpiresAt: formatO(session.ExpiresAt),
		Liveness:    LivenessResult{Passed: false, Score: domain.Round4(liveScore)},
		FailureCode: code,
	}
	resultJSON := jsonString(mustJSON(result))
	if err := s.Repos.Sessions.Update(ctx, session.ID, domain.SessionUpdate{
		Status: "completed", ResultJSON: &resultJSON,
	}); err != nil {
		slog.Error("写入抓拍失败结果失败", "err", err, "session_id", session.ID.String())
	}
	s.recordHistory(ctx, session, false, code, liveScore, faceDistance, photos, now)
	return domain.NewError(code)
}

// pickActionFrameIndices 从有序动作帧中选三张代表帧供回调与旧档案抓拍：
// straight 首帧作为起点、首个非 straight 动作的中间帧作为峰值、末帧作为回正。
func pickActionFrameIndices(actions []string, framesPerAction, total int) [3]int {
	if total <= 0 {
		return [3]int{}
	}
	peak := total / 2
	for i := 1; i < len(actions) && framesPerAction > 0; i++ {
		if !domain.ValidLivenessAction(actions[i]) {
			continue
		}
		candidate := i*framesPerAction + framesPerAction/2
		if candidate < total {
			peak = candidate
			break
		}
	}
	start := 0
	last := total - 1
	if peak < start {
		peak = start
	}
	if peak > last {
		peak = last
	}
	return [3]int{start, peak, last}
}

// buildCapturedPhotos 从多步动作帧生成 reference 自拍与三张动作代表帧。
func buildCapturedPhotos(frames [][]byte, contentTypes []string, actions []string,
	framesPerAction int, now time.Time) []domain.FacePhoto {
	if len(frames) == 0 {
		return []domain.FacePhoto{}
	}
	mimeAt := func(index int) string {
		if index >= 0 && index < len(contentTypes) && contentTypes[index] != "" {
			return contentTypes[index]
		}
		return "image/jpeg"
	}
	photos := []domain.FacePhoto{
		{Type: "reference", MimeType: mimeAt(0), Timestamp: now.UnixMilli(), Base64: base64Std(frames[0])},
	}
	actionAt := func(index int) string {
		if framesPerAction <= 0 || len(actions) == 0 {
			return ""
		}
		segment := index / framesPerAction
		if segment >= len(actions) {
			segment = len(actions) - 1
		}
		action := actions[segment]
		if !domain.ValidLivenessAction(action) {
			return ""
		}
		return action
	}
	selection := pickActionFrameIndices(actions, framesPerAction, len(frames))
	for i, phase := range []string{"turn_start", "turn_peak", "turn_return"} {
		index := selection[i]
		photos = append(photos, domain.FacePhoto{
			Type: phase, Action: actionAt(index), MimeType: mimeAt(index),
			Timestamp: now.UnixMilli() - int64(len(frames)-1-index)*100,
			Base64:    base64Std(frames[index]),
		})
	}
	return photos
}

// snapshotsFromFrames 生成旧档案认证路径需要的三张抓拍快照；新档案不持久化抓拍。
func snapshotsFromFrames(frames [][]byte, actions []string,
	framesPerAction int, now time.Time) []domain.SnapshotFrame {
	if len(frames) == 0 {
		return nil
	}
	selection := pickActionFrameIndices(actions, framesPerAction, len(frames))
	phases := []string{"turn_start", "turn_peak", "turn_return"}
	snapshots := make([]domain.SnapshotFrame, 0, 3)
	for i, phase := range phases {
		index := selection[i]
		data := frames[index]
		if _, ok := domain.DetectStoredImageMime(data); !ok {
			slog.Warn("抓拍帧图片格式非法", "phase", phase)
			continue
		}
		snapshots = append(snapshots, domain.SnapshotFrame{
			Phase: phase, Timestamp: now.UnixMilli() - int64(len(frames)-1-index)*100,
			ImageBase64: base64Std(data),
		})
	}
	return snapshots
}

func distanceOf(faceMatch *FaceMatchResult) *float64 {
	if faceMatch == nil {
		return nil
	}
	dist := faceMatch.EuclideanDistance
	return &dist
}
