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

// CreateSession 复刻 CreateSessionAsync。
func (s *Service) CreateSession(ctx context.Context, tenantID uuid.UUID,
	userID, mode, parentOrigin, callbackHost string) (*CreateSessionResult, string, *domain.APIError) {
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
	case !errors.Is(findErr, domain.ErrNotFound):
		slog.Error("查询人脸会话用户档案失败", "err", findErr, "user_id", userID)
		return nil, "", domain.NewError("IDENTITY_UNAVAILABLE")
	default:
		row, findErr = s.Repos.Profiles.Ensure(ctx, tenantID, userID, nil)
		if findErr != nil {
			slog.Error("创建人脸会话用户档案失败", "err", findErr, "user_id", userID)
			return nil, "", domain.NewError("IDENTITY_UNAVAILABLE")
		}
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
		Status: "active", ChallengeID: "ch_" + challengeID, ChallengeActions: actions,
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
