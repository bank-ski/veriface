package domain

import "strings"

// allowedPhases 复刻 C# _AllowedPhases。
var allowedPhases = map[string]bool{
	"turn1_start": true, "turn1_peak": true, "turn1_return": true,
	"turn_start": true, "turn_peak": true, "turn_return": true,
}

// ValidateLivenessMetadata 复刻 C# ValidateLivenessMetadata。
func ValidateLivenessMetadata(metadata *LivenessMetadata) *APIError {
	if metadata == nil ||
		metadata.ChallengeType != "head_turn" ||
		(metadata.ChallengeDirection != "left" && metadata.ChallengeDirection != "right") ||
		metadata.Frames == nil ||
		len(metadata.Frames) < 5 || len(metadata.Frames) > 12 ||
		metadata.EndTimestamp < metadata.StartTimestamp {
		return NewError("LIVENESS_METADATA_INVALID")
	}
	for _, frame := range metadata.Frames {
		if strings.TrimSpace(frame.FrameBase64) == "" ||
			len(frame.FrameBase64) > 200_000 ||
			strings.TrimSpace(frame.Phase) == "" ||
			!allowedPhases[frame.Phase] {
			return NewError("LIVENESS_METADATA_INVALID")
		}
	}
	return nil
}
