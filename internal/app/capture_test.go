package app

import (
	"testing"
	"time"

	"veriface/internal/domain"
)

func TestBuildCapturedPhotosActionLabels(t *testing.T) {
	actions := []string{
		domain.LivenessActionStraight, domain.LivenessActionMouthOpen, domain.LivenessActionStraight,
		domain.LivenessActionTurnLeft, domain.LivenessActionStraight,
	}
	frames := make([][]byte, len(actions)*5)
	for i := range frames {
		frames[i] = []byte{byte(i + 1)}
	}
	photos := buildCapturedPhotos(frames, nil, actions, 5, time.Unix(100, 0))
	if len(photos) != 4 {
		t.Fatalf("应生成 reference + 三张动作帧: %d", len(photos))
	}
	if photos[0].Type != "reference" || photos[0].Action != "" {
		t.Fatalf("reference 不应带动作: %+v", photos[0])
	}
	want := []struct {
		phase  string
		action string
	}{
		{"turn_start", domain.LivenessActionStraight},
		{"turn_peak", domain.LivenessActionMouthOpen},
		{"turn_return", domain.LivenessActionStraight},
	}
	for i, item := range want {
		photo := photos[i+1]
		if photo.Type != item.phase || photo.Action != item.action {
			t.Fatalf("抓拍动作不符: got %+v want %s/%s", photo, item.phase, item.action)
		}
	}
}

func TestBuildCapturedPhotosActionLabelsWithTurn(t *testing.T) {
	actions := []string{
		domain.LivenessActionStraight, domain.LivenessActionTurnRight, domain.LivenessActionStraight,
		domain.LivenessActionMouthOpen, domain.LivenessActionStraight,
	}
	frames := make([][]byte, len(actions)*5)
	for i := range frames {
		frames[i] = []byte{byte(i + 1)}
	}
	photos := buildCapturedPhotos(frames, nil, actions, 5, time.Unix(100, 0))
	if photos[2].Action != domain.LivenessActionTurnRight || photos[3].Action != domain.LivenessActionStraight {
		t.Fatalf("抓拍动作应按代表帧所在段: %+v", photos)
	}
}
