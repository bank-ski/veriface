package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"veriface/internal/domain"
)

// UnlinkFace 复刻 UnlinkFaceAsync：清空人脸绑定并轮换生命周期版本。
func (s *Service) UnlinkFace(ctx context.Context, tenantID uuid.UUID, userID string) *domain.APIError {
	if err := s.Repos.Profiles.UnlinkFace(ctx, tenantID, userID); err != nil {
		return apiError(err, "IDENTITY_UNAVAILABLE")
	}
	return nil
}

// ReplaceFaceEmbedding 用当前用户正面人脸图片提取的向量替换档案保存的证件人像向量。
func (s *Service) ReplaceFaceEmbedding(ctx context.Context, tenantID uuid.UUID, userID string, image []byte) *domain.APIError {
	if _, err := s.Repos.Profiles.Find(ctx, tenantID, userID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.NewError("IDENTITY_NOT_FOUND")
		}
		slog.Error("查询人脸向量替换目标档案失败", "err", err, "user_id", userID)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	embedding, _, err := s.Engine.ExtractFacePortrait(ctx, image)
	if err != nil {
		if apiErr, ok := domain.AsAPIError(err); ok {
			return apiErr
		}
		slog.Warn("提取人脸向量失败", "err", err, "user_id", userID)
		return domain.NewError("FACE_DEMO_UNAVAILABLE")
	}
	if len(embedding) == 0 {
		return domain.NewError("FACE_DEMO_NO_FACE")
	}
	if err := s.Repos.Profiles.ReplaceFaceEmbedding(ctx, tenantID, userID, embedding); err != nil {
		if apiErr, ok := domain.AsAPIError(err); ok {
			return apiErr
		}
		if errors.Is(err, domain.ErrNotFound) {
			return domain.NewError("IDENTITY_NOT_FOUND")
		}
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
}

// CreateSession 复刻 CreateSessionAsync；faceReviewRequired 表示证件认证走人工审核，
// 人脸认证活体通过后直接进入人工审核，不要求档案存在可比对的人像参考。
func (s *Service) CreateSession(ctx context.Context, tenantID uuid.UUID,
	userID, mode, parentOrigin, callbackHost string, faceReviewRequired bool) (*CreateSessionResult, string, *domain.APIError) {
	if apiErr := domain.ValidateSessionMode(mode); apiErr != nil {
		return nil, "", apiErr
	}
	normalizedParentOrigin, apiErr := domain.ValidateSameOrigin(parentOrigin, s.Config.FrontendURL)
	if apiErr != nil {
		return nil, "", apiErr
	}
	// 请求未带 callback_host 时回退 IDENTITY_FACE_WEBHOOK_HOST（idswyft 行为）；
	// 容器运行时自动把回环主机改写为 host.docker.internal，使回调可达宿主。
	effectiveCallbackHost := strings.TrimSpace(callbackHost)
	if effectiveCallbackHost == "" {
		effectiveCallbackHost = strings.TrimSpace(s.Config.FaceWebhookHost)
	}
	effectiveCallbackHost = domain.RewriteLoopbackCallbackHost(effectiveCallbackHost, s.Config.InContainer)
	var normalizedCallbackHost *string
	if effectiveCallbackHost != "" {
		if s.Config.FaceWebhookKey == "" {
			return nil, "", domain.NewError("IDENTITY_CALLBACK_NOT_CONFIGURED")
		}
		validated, invalidErr := s.CallbackHosts.Validate(ctx, effectiveCallbackHost, s.Config.FaceWebhookHost)
		if invalidErr != nil {
			return nil, "", invalidErr
		}
		normalizedCallbackHost = &validated.NormalizedOrigin
	}

	now := time.Now().UTC()
	row, findErr := s.Repos.Profiles.Find(ctx, tenantID, userID)
	switch {
	case findErr == nil:
		if apiErr := domain.SessionModeConflict(mode, row); apiErr != nil {
			return nil, "", apiErr
		}
	case errors.Is(findErr, domain.ErrNotFound):
		// 未建档用户不能创建会话：authenticate 需先绑定证件，verify 需先完成人脸认证。
		return nil, "", domain.SessionModeConflict(mode, nil)
	default:
		slog.Error("查询人脸会话用户档案失败", "err", findErr, "user_id", userID)
		return nil, "", domain.NewError("IDENTITY_UNAVAILABLE")
	}

	rawToken, tokenErr := randomTokenHex(32)
	if tokenErr != nil {
		slog.Error("生成人脸会话令牌失败", "err", tokenErr)
		return nil, "", domain.NewError("INTERNAL_ERROR")
	}
	actionsCount, framesPerAction, _ := s.Config.LivenessSettings()
	actions, actionErr := buildLivenessActions(actionsCount)
	if actionErr != nil {
		slog.Error("生成活体动作挑战失败", "err", actionErr)
		return nil, "", domain.NewError("INTERNAL_ERROR")
	}
	challengeID, challengeErr := randomTokenHex(16)
	if challengeErr != nil {
		slog.Error("生成活体挑战编号失败", "err", challengeErr)
		return nil, "", domain.NewError("INTERNAL_ERROR")
	}
	challengeNonce, nonceErr := randomTokenHex(8)
	if nonceErr != nil {
		slog.Error("生成活体挑战 nonce 失败", "err", nonceErr)
		return nil, "", domain.NewError("INTERNAL_ERROR")
	}
	sessionExpires := now.Add(s.Config.EmbedSessionTTLClamped())
	challengeExpires := now.Add(livenessChallengeTTL)
	if sessionExpires.Before(challengeExpires) {
		challengeExpires = sessionExpires
	}
	session := domain.EmbedSession{
		ID: uuid.New(), TenantID: tenantID, ProfileID: row.ID, UserID: userID,
		Mode: mode, TokenHash: domain.SHA256HexString(rawToken), ParentOrigin: normalizedParentOrigin,
		CallbackHost: normalizedCallbackHost, ProfileRevisionUUID: row.Revision(),
		FaceReviewRequired: faceReviewRequired, Status: "active", ChallengeID: "ch_" + challengeID, ChallengeActions: actions,
		ChallengeFramesPerAction: framesPerAction, ChallengeFrameCount: len(actions) * framesPerAction,
		ChallengeNonce: challengeNonce, ChallengeExpiresAt: &challengeExpires,
		ExpiresAt: sessionExpires, CreatedAt: now,
	}
	if createErr := s.Repos.Sessions.Create(ctx, &session); createErr != nil {
		slog.Error("创建人脸会话失败", "err", createErr, "user_id", userID)
		return nil, "", domain.NewError("IDENTITY_UNAVAILABLE")
	}

	embedURL := strings.TrimRight(s.Config.FrontendURL, "/") + "/identity/face#token=" + rawToken
	response := &CreateSessionResult{
		EmbedSessionID: session.ID.String(), ParentOrigin: session.ParentOrigin,
		ExpiresAt: formatO(session.ExpiresAt), ProfileID: session.ProfileID.String(),
		UserID: session.UserID, Mode: session.Mode, EmbedURL: embedURL,
	}
	// callback_enabled 为可空布尔：仅在配置回调时输出（C# WhenWritingNull）。
	if normalizedCallbackHost != nil {
		enabled := true
		response.CallbackEnabled = &enabled
	}
	return response, rawToken, nil
}
