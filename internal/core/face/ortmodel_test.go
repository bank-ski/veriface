package face

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFaceRejectsUnverifiedModelBeforeLoading(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, yunetModel.file), []byte("unexpected model"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := NewEngine(DefaultConfig(dir))
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("New = %v, want a digest error", err)
	}
}

func TestFaceONNXModels(t *testing.T) {
	dir := os.Getenv("VERIFACE_TEST_FACE_MODELS")
	if dir == "" {
		t.Skip("set VERIFACE_TEST_FACE_MODELS to the directory with the three model files")
	}
	engine, err := NewEngine(DefaultConfig(dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	for name, model := range map[string]*execModel{"YuNet": engine.det, "SFace": engine.rec, "MiniFASNetV2": engine.fas} {
		t.Run(name, func(t *testing.T) {
			size := int(model.shape[2])
			if _, err := model.run(make([]float32, 3*size*size)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
