package domain

import "time"

// ValidateSessionMode 校验会话模式取值。
func ValidateSessionMode(mode string) *APIError {
	if mode != "authenticate" && mode != "verify" {
		return NewError("IDENTITY_INVALID")
	}
	return nil
}

// SessionModeConflict 按档案状态判定模式冲突：authenticate 需要已绑定证件的未认证档案，
// verify 需要已完成人脸认证的档案；档案不存在时同样按未满足前提拒绝。
func SessionModeConflict(mode string, profile *IdentityProfile) *APIError {
	if profile == nil {
		switch mode {
		case "authenticate":
			return NewError("IDENTITY_DOCUMENT_REQUIRED")
		case "verify":
			return NewError("IDENTITY_NOT_AUTHENTICATED")
		}
		return nil
	}
	switch {
	case mode == "authenticate" && profile.AuthenticatedAt != nil:
		return NewError("IDENTITY_ALREADY_AUTHENTICATED")
	case mode == "authenticate" && !profile.DocumentBound():
		return NewError("IDENTITY_DOCUMENT_REQUIRED")
	case mode == "verify" && profile.AuthenticatedAt == nil:
		return NewError("IDENTITY_NOT_AUTHENTICATED")
	}
	return nil
}

// EnsureActive 校验会话存在且未过期。
func (s *EmbedSession) EnsureActive(now time.Time) *APIError {
	if !s.ExpiresAt.After(now) {
		return NewError("FACE_EMBED_EXPIRED")
	}
	return nil
}

// EnsureCapturable 校验会话可开始抓拍：未过期、未完成、未在处理中。
func (s *EmbedSession) EnsureCapturable(now time.Time) *APIError {
	if apiErr := s.EnsureActive(now); apiErr != nil {
		return apiErr
	}
	switch s.Status {
	case "completed":
		return NewError("IDENTITY_SESSION_USED")
	case "processing":
		return NewError("FACE_EMBED_BUSY")
	}
	return nil
}

// IsMismatchReplay 表示失败不匹配的 authenticate 会话重提交（补发失败回调并回放结果）。
func (s *EmbedSession) IsMismatchReplay() bool {
	return s.Status == "failed_mismatch" && s.Mode == "authenticate"
}

// MatchesProfileRevision 判断档案生命周期版本是否仍与会话一致。
func (s *EmbedSession) MatchesProfileRevision(profile *IdentityProfile) bool {
	return profile != nil && profile.Revision() == s.ProfileRevisionUUID
}

// MatchesProfile 判断档案 ID、用户与生命周期版本是否仍与会话一致。
func (s *EmbedSession) MatchesProfile(profile *IdentityProfile) bool {
	return profile != nil && profile.ID == s.ProfileID && profile.ExternalUserID == s.UserID &&
		s.MatchesProfileRevision(profile)
}
