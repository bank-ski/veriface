package domain

import "testing"

// DetectStoredImageMime 照片字节签名只接受 jpeg/png。
func TestDetectStoredImageMime(t *testing.T) {
	if mime, ok := DetectStoredImageMime([]byte{0xFF, 0xD8, 0xFF, 0xE0}); !ok || mime != "image/jpeg" {
		t.Fatalf("jpeg detect: %v %v", mime, ok)
	}
	if mime, ok := DetectStoredImageMime([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}); !ok || mime != "image/png" {
		t.Fatalf("png detect: %v %v", mime, ok)
	}
	if _, ok := DetectStoredImageMime([]byte("not an image")); ok {
		t.Fatalf("expected unknown bytes to fail")
	}
}
