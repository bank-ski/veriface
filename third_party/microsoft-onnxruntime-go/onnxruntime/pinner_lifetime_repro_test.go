package onnxruntime

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestSequenceRetainsGoBackedElementData(t *testing.T) {
	source := newFloatTensor(t)
	sequence, err := NewSequence([]*Tensor{source})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sequence.Close() }()

	// 源张量关闭后，序列仍须固定其底层 Go 缓冲区。
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.GC()

	element, err := sequence.SequenceAt(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = element.Close() }()
	got, err := TensorData[float32](element)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("element data was invalidated: got %v, want [1 2]", got)
	}
}

func TestBoundOutputsRetainGoBuffers(t *testing.T) {
	session, err := NewSession(testdataPath("add_f32.onnx"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	binding, err := NewIOBinding(session)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = binding.Close() })
	input, err := CreateTensor([]int64{2, 3}, []float32{1, 2, 3, 4, 5, 6})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = input.Close() })
	output, err := CreateTensor([]int64{2, 3}, make([]float32, 6))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = output.Close() })
	for _, name := range session.Inputs() {
		if err := binding.BindInput(name.Name, input); err != nil {
			t.Fatal(err)
		}
	}
	if err := binding.BindOutput(session.Outputs()[0].Name, output); err != nil {
		t.Fatal(err)
	}
	pins := output.buffers[0]
	_ = input.Close()
	_ = output.Close()
	if n := pins.refs.Load(); n != 1 {
		t.Fatalf("binding holds %d references to the output buffer, want 1", n)
	}
	runtime.GC()
	if err := binding.Run(nil); err != nil {
		t.Fatal(err)
	}
	values, err := binding.OutputValues()
	if err != nil || len(values) != 1 {
		t.Fatalf("bound outputs: count=%d, err=%v", len(values), err)
	}
	t.Cleanup(func() { _ = values[0].Close() })
	_ = session.Close()
	if err := Shutdown(); err == nil {
		t.Fatal("Shutdown must wait until the binding releases the native session")
	}
	_ = binding.Close()
	runtime.GC()

	got, err := TensorData[float32](values[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := []float32{2, 4, 6, 8, 10, 12}; !slices.Equal(got, want) {
		t.Fatalf("bound output = %v, want %v", got, want)
	}
	_ = values[0].Close()
	if n := pins.refs.Load(); n != 0 {
		t.Fatalf("closed output holds %d references to the buffer, want 0", n)
	}
}

func TestSessionKeepsDirectModelBytesPinned(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.ort")
	export, err := NewSessionOptions()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = export.Close() })
	if err := export.SetOptimizedModelFilePath(path); err != nil {
		t.Fatal(err)
	}
	exported, err := NewSession(testdataPath("add_f32.onnx"), export)
	if err != nil {
		t.Fatal(err)
	}
	_ = exported.Close()
	model, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	options, err := NewSessionOptions()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = options.Close() })
	if err := options.AddConfigEntry(useModelBytesDirectly, "1"); err != nil {
		t.Fatal(err)
	}
	clone, err := options.Clone()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clone.Close() })
	session, err := NewSessionFromBytes(model, clone)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	buffer := session.modelBuffer
	if buffer == nil {
		t.Fatal("session did not pin the direct model buffer")
	}
	runtime.GC()
	input, err := CreateTensor([]int64{2, 3}, []float32{1, 2, 3, 4, 5, 6})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = input.Close() })
	outputs, err := session.Run(t.Context(), map[string]*Tensor{"A": input, "B": input}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = outputs["C"].Close() })
	_ = session.Close()
	got, err := TensorData[float32](outputs["C"])
	if err != nil {
		t.Fatal(err)
	}
	if want := []float32{2, 4, 6, 8, 10, 12}; !slices.Equal(got, want) {
		t.Fatalf("direct model output = %v, want %v", got, want)
	}
	_ = outputs["C"].Close()
	if n := buffer.refs.Load(); n != 0 {
		t.Fatalf("closed session and output hold %d model buffer references, want 0", n)
	}
}
