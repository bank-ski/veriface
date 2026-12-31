package ort

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenWithDigestRejectsMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.onnx")
	if err := os.WriteFile(path, []byte("not a model"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadWithDigest(path, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("LoadWithDigest = %v, want SHA-256 error", err)
	}
}

func TestNewSessionRejectsDigestMismatch(t *testing.T) {
	_, err := NewSession([]byte("not a model"), strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("NewSession = %v, want SHA-256 error", err)
	}
}

func TestSessionCloseNilSafe(t *testing.T) {
	var nilSession *Session
	if err := nilSession.Close(); err != nil {
		t.Fatalf("nil Close = %v", err)
	}
	if err := (&Session{}).Close(); err != nil {
		t.Fatalf("empty Session Close = %v", err)
	}
}

func TestCloneTensorInfosCopiesShape(t *testing.T) {
	infos := []TensorInfo{{Name: "input", Shape: []int64{1, 3, 224, 224}, IsFloat32: true}}
	cloned := cloneTensorInfos(infos)
	cloned[0].Shape[0] = 99
	if infos[0].Shape[0] != 1 {
		t.Fatal("cloneTensorInfos 必须复制 Shape")
	}
}
