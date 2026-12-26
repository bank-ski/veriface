package app

import "veriface/internal/domain"

// ProfileResult 是证件建档返回的档案画像结果。字段的 JSON 口径同时是
// 幂等操作快照的持久化格式，须兼容既有加密快照。
type ProfileResult struct {
	ProfileID       string                 `json:"profile_id"`
	UserID          string                 `json:"user_id"`
	Status          string                 `json:"status"`
	CreatedAt       string                 `json:"created_at"`
	AuthenticatedAt *string                `json:"authenticated_at"`
	Retention       string                 `json:"retention"`
	DocumentType    *string                `json:"document_type"`
	DocumentBound   bool                   `json:"document_bound"`
	FaceBound       bool                   `json:"face_bound"`
	FacePhotoCount  int                    `json:"face_photo_count"`
	DocumentFields  *domain.DocumentFields `json:"document_fields,omitempty"`
	Revision        string                 `json:"profile_revision,omitempty"`
}

// PreviewResult 是证件预识别结果。
type PreviewResult struct {
	FullName       string
	DocumentNumber string
	CPF            string
}

// VerificationResult 是只读核验结果。
type VerificationResult struct {
	VerificationID string
	ExpiresAt      string
	FullName       string
	DocumentNumber string
	CPF            string
}

// CreateSessionResult 是创建人脸会话的结果。
type CreateSessionResult struct {
	EmbedSessionID  string
	ParentOrigin    string
	ExpiresAt       string
	ProfileID       string
	UserID          string
	Mode            string
	EmbedURL        string
	CallbackEnabled *bool
}

// LivenessResult 是活体判定结果（会话 result_json 存储格式）。
type LivenessResult struct {
	Passed bool    `json:"passed"`
	Score  float64 `json:"score"`
}

// FaceMatchResult 是人脸比对结果（会话 result_json 存储格式）。
type FaceMatchResult struct {
	SimilarityScore       float64 `json:"similarity_score"`
	Passed                bool    `json:"passed"`
	ThresholdUsed         float64 `json:"threshold_used"`
	ComparisonMetric      string  `json:"comparison_metric"`
	EuclideanDistance     float64 `json:"euclidean_distance"`
	DistanceThresholdUsed float64 `json:"distance_threshold_used"`
	FailureReason         string  `json:"failure_reason,omitempty"`
}

// CaptureOutcome 是抓拍判定结果（会话 result_json 存储格式）。
type CaptureOutcome struct {
	Matched     bool             `json:"matched"`
	ExpiresAt   string           `json:"expires_at"`
	Liveness    LivenessResult   `json:"liveness"`
	FailureCode string           `json:"failure_code,omitempty"`
	FaceMatch   *FaceMatchResult `json:"face_match,omitempty"`
}

// LivenessChallengeResult 是服务端下发的一次性多步活体动作挑战。
type LivenessChallengeResult struct {
	ChallengeID     string
	Actions         []string
	FramesPerAction int
	FrameCount      int
	Nonce           string
	ExpiresAt       string
}

// SessionResponse 是会话查询与抓拍的结果。
type SessionResponse struct {
	EmbedSessionID string
	ParentOrigin   string
	ExpiresAt      string
	ProfileID      string
	UserID         string
	Mode           string
	Challenge      *LivenessChallengeResult
	Result         *CaptureOutcome
}

// profileResult 由档案实体构造建档返回结果（fields 为 nil 表示不输出字段）。
func profileResult(row *domain.IdentityProfile, fields *domain.DocumentFields, revision string) *ProfileResult {
	var authenticatedAt *string
	if row.AuthenticatedAt != nil {
		formatted := formatO(*row.AuthenticatedAt)
		authenticatedAt = &formatted
	}
	var documentType *string
	if row.DocumentBound() && row.DocumentType != nil {
		value := *row.DocumentType
		documentType = &value
	}
	facePhotoCount := 0
	if row.FaceBound() {
		facePhotoCount = 1
		if row.CertifiedSnapshotsCiphertext != nil {
			facePhotoCount = 4
		}
	}
	return &ProfileResult{
		ProfileID: row.ID.String(), UserID: row.ExternalUserID, Status: row.Status(),
		CreatedAt: formatO(row.CreatedAt), AuthenticatedAt: authenticatedAt,
		Retention: "permanent", DocumentType: documentType,
		DocumentBound: row.DocumentBound(), FaceBound: row.FaceBound(),
		FacePhotoCount: facePhotoCount, DocumentFields: fields, Revision: revision,
	}
}

// sessionResponse 由会话实体与结果构造会话响应。
func sessionResponse(session *domain.EmbedSession, result *CaptureOutcome) *SessionResponse {
	response := &SessionResponse{
		EmbedSessionID: session.ID.String(), ParentOrigin: session.ParentOrigin,
		ExpiresAt: formatO(session.ExpiresAt), ProfileID: session.ProfileID.String(),
		UserID: session.UserID, Mode: session.Mode, Result: result,
	}
	if session.ChallengeID != "" && session.ChallengeConsumedAt == nil &&
		len(session.ChallengeActions) > 0 && session.ChallengeExpiresAt != nil {
		actions := append([]string(nil), session.ChallengeActions...)
		response.Challenge = &LivenessChallengeResult{
			ChallengeID: session.ChallengeID, Actions: actions,
			FramesPerAction: session.ChallengeFramesPerAction,
			FrameCount:      session.ChallengeFrameCount, Nonce: session.ChallengeNonce,
			ExpiresAt: formatO(*session.ChallengeExpiresAt),
		}
	}
	return response
}
