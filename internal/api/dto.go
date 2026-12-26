package api

import "veriface/internal/app"

// 响应 DTO：对外 JSON 字段名与 null/省略口径集中在本文件维护。

type documentFieldsResponse struct {
	FullName       string `json:"full_name"`
	DocumentNumber string `json:"document_number"`
	CPF            string `json:"cpf,omitempty"`
}

type profileResponse struct {
	ProfileID       string                  `json:"profile_id"`
	UserID          string                  `json:"user_id"`
	Status          string                  `json:"status"`
	CreatedAt       string                  `json:"created_at"`
	AuthenticatedAt *string                 `json:"authenticated_at"`
	Retention       string                  `json:"retention"`
	DocumentType    *string                 `json:"document_type"`
	DocumentBound   bool                    `json:"document_bound"`
	FaceBound       bool                    `json:"face_bound"`
	FacePhotoCount  int                     `json:"face_photo_count"`
	DocumentFields  *documentFieldsResponse `json:"document_fields,omitempty"`
	ProfileRevision string                  `json:"profile_revision,omitempty"`
}

func profileResponseFrom(result *app.ProfileResult) profileResponse {
	response := profileResponse{
		ProfileID: result.ProfileID, UserID: result.UserID, Status: result.Status,
		CreatedAt: result.CreatedAt, AuthenticatedAt: result.AuthenticatedAt,
		Retention: result.Retention, DocumentType: result.DocumentType,
		DocumentBound: result.DocumentBound, FaceBound: result.FaceBound,
		FacePhotoCount: result.FacePhotoCount, ProfileRevision: result.Revision,
	}
	if result.DocumentFields != nil {
		response.DocumentFields = &documentFieldsResponse{
			FullName:       result.DocumentFields.FullName,
			DocumentNumber: result.DocumentFields.DocumentNumber,
			CPF:            result.DocumentFields.CPF,
		}
	}
	return response
}

type previewResponse struct {
	FullName       string `json:"full_name"`
	DocumentNumber string `json:"document_number"`
	CPF            string `json:"cpf"`
}

func previewResponseFrom(result *app.PreviewResult) previewResponse {
	return previewResponse{FullName: result.FullName, DocumentNumber: result.DocumentNumber, CPF: result.CPF}
}

type verificationResponse struct {
	VerificationID string `json:"verification_id"`
	ExpiresAt      string `json:"expires_at"`
	FullName       string `json:"full_name"`
	DocumentNumber string `json:"document_number"`
	CPF            string `json:"cpf"`
}

func verificationResponseFrom(result *app.VerificationResult) verificationResponse {
	return verificationResponse{
		VerificationID: result.VerificationID, ExpiresAt: result.ExpiresAt,
		FullName: result.FullName, DocumentNumber: result.DocumentNumber, CPF: result.CPF,
	}
}

type livenessResponse struct {
	Passed bool    `json:"passed"`
	Score  float64 `json:"score"`
}

type faceMatchResponse struct {
	SimilarityScore       float64 `json:"similarity_score"`
	Passed                bool    `json:"passed"`
	ThresholdUsed         float64 `json:"threshold_used"`
	ComparisonMetric      string  `json:"comparison_metric"`
	EuclideanDistance     float64 `json:"euclidean_distance"`
	DistanceThresholdUsed float64 `json:"distance_threshold_used"`
	FailureReason         string  `json:"failure_reason,omitempty"`
}

type captureOutcomeResponse struct {
	Matched     bool               `json:"matched"`
	ExpiresAt   string             `json:"expires_at"`
	Liveness    livenessResponse   `json:"liveness"`
	FailureCode string             `json:"failure_code,omitempty"`
	FaceMatch   *faceMatchResponse `json:"face_match,omitempty"`
}

type livenessChallengeResponse struct {
	ChallengeID     string   `json:"challenge_id"`
	Actions         []string `json:"actions"`
	FramesPerAction int      `json:"frames_per_action"`
	FrameCount      int      `json:"frame_count"`
	Nonce           string   `json:"nonce"`
	ExpiresAt       string   `json:"expires_at"`
}

type sessionResponse struct {
	EmbedSessionID string                     `json:"embed_session_id"`
	ParentOrigin   string                     `json:"parent_origin"`
	ExpiresAt      string                     `json:"expires_at"`
	ProfileID      string                     `json:"profile_id"`
	UserID         string                     `json:"user_id"`
	Mode           string                     `json:"mode"`
	Challenge      *livenessChallengeResponse `json:"challenge,omitempty"`
	Result         *captureOutcomeResponse    `json:"result"`
}

func sessionResponseFrom(result *app.SessionResponse) sessionResponse {
	response := sessionResponse{
		EmbedSessionID: result.EmbedSessionID, ParentOrigin: result.ParentOrigin,
		ExpiresAt: result.ExpiresAt, ProfileID: result.ProfileID,
		UserID: result.UserID, Mode: result.Mode,
	}
	if result.Challenge != nil {
		response.Challenge = &livenessChallengeResponse{
			ChallengeID: result.Challenge.ChallengeID, Actions: result.Challenge.Actions,
			FramesPerAction: result.Challenge.FramesPerAction, FrameCount: result.Challenge.FrameCount,
			Nonce: result.Challenge.Nonce, ExpiresAt: result.Challenge.ExpiresAt,
		}
	}
	if result.Result != nil {
		outcome := &captureOutcomeResponse{
			Matched: result.Result.Matched, ExpiresAt: result.Result.ExpiresAt,
			Liveness: livenessResponse{
				Passed: result.Result.Liveness.Passed, Score: result.Result.Liveness.Score,
			},
			FailureCode: result.Result.FailureCode,
		}
		if result.Result.FaceMatch != nil {
			match := result.Result.FaceMatch
			outcome.FaceMatch = &faceMatchResponse{
				SimilarityScore: match.SimilarityScore, Passed: match.Passed,
				ThresholdUsed: match.ThresholdUsed, ComparisonMetric: match.ComparisonMetric,
				EuclideanDistance:     match.EuclideanDistance,
				DistanceThresholdUsed: match.DistanceThresholdUsed, FailureReason: match.FailureReason,
			}
		}
		response.Result = outcome
	}
	return response
}

type createSessionResponse struct {
	EmbedSessionID  string `json:"embed_session_id"`
	ParentOrigin    string `json:"parent_origin"`
	ExpiresAt       string `json:"expires_at"`
	ProfileID       string `json:"profile_id"`
	UserID          string `json:"user_id"`
	Mode            string `json:"mode"`
	EmbedURL        string `json:"embed_url"`
	CallbackEnabled *bool  `json:"callback_enabled,omitempty"`
}

func createSessionResponseFrom(result *app.CreateSessionResult) createSessionResponse {
	return createSessionResponse{
		EmbedSessionID: result.EmbedSessionID, ParentOrigin: result.ParentOrigin,
		ExpiresAt: result.ExpiresAt, ProfileID: result.ProfileID,
		UserID: result.UserID, Mode: result.Mode, EmbedURL: result.EmbedURL,
		CallbackEnabled: result.CallbackEnabled,
	}
}
