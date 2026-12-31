package domain

import (
	"strings"
	"testing"
)

func TestDocumentPortraitRejectErrors(t *testing.T) {
	for _, code := range []string{
		"IDENTITY_DOCUMENT_NO_FACE", "IDENTITY_DOCUMENT_LOW_QUALITY",
		"IDENTITY_PASSPORT_INVALID", "IDENTITY_PASSPORT_LOW_QUALITY",
	} {
		err := NewError(code)
		if err.Status != 422 || err.Code != code || err.Message == "" {
			t.Fatalf("NewError(%q) = %+v，应为 422 且错误码不被回落为 INTERNAL_ERROR", code, err)
		}
	}
	// 正面没有清晰人像时无法区分照片模糊与正反面顺序相反，文案同时覆盖两种情况。
	noFace := NewError("IDENTITY_DOCUMENT_NO_FACE")
	if !strings.Contains(noFace.Message, "照片不清晰") || !strings.Contains(noFace.Message, "照片前后顺序相反") {
		t.Fatalf("NO_FACE 文案应同时提示照片不清晰与前后顺序相反: %q", noFace.Message)
	}
}

func TestDocumentExpiredErrors(t *testing.T) {
	for _, code := range []string{"IDENTITY_DOCUMENT_EXPIRED", "IDENTITY_PASSPORT_EXPIRED"} {
		err := NewError(code)
		if err.Status != 422 || err.Code != code || !strings.Contains(err.Message, "过期") {
			t.Fatalf("NewError(%q) = %+v，应为 422 且提示已过期", code, err)
		}
	}
}
