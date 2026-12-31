package face

import (
	"fmt"
	"io"
	"os"
	"slices"

	"veriface/internal/core/ort"
)

type modelSpec struct {
	file   string
	sha256 string
	size   int64
	shapes map[string][]int64
}

var (
	yunetModel = modelSpec{
		file:   "face_detection_yunet_2023mar.onnx",
		sha256: "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4",
		size:   yunetInputSize,
		shapes: yunetOutputShapes(),
	}
	sfaceModel = modelSpec{
		file:   "face_recognition_sface_2021dec.onnx",
		sha256: "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79",
		size:   112,
		shapes: map[string][]int64{"fc1": {1, 128}},
	}
	miniFASModel = modelSpec{
		file:   "2.7_80x80_MiniFASNetV2.onnx",
		sha256: "0cbe5caec95c31de9d2ef845cb85407d76aecd1b6a2c0e343f7d35306bfbccb8",
		size:   fasInputSize,
		shapes: map[string][]int64{"output": {1, 3}},
	}
)

func yunetOutputShapes() map[string][]int64 {
	shapes := make(map[string][]int64, 12)
	for _, stride := range []int64{8, 16, 32} {
		grid := yunetInputSize / stride
		for name, width := range map[string]int64{"cls": 1, "obj": 1, "bbox": 4, "kps": 10} {
			shapes[fmt.Sprintf("%s_%d", name, stride)] = []int64{1, grid * grid, width}
		}
	}
	return shapes
}

// execModel 保存预处理和解码所用的、已校验的输入输出名称及形状。
type execModel struct {
	session  *ort.Session
	input    string
	outputs  []string
	outIndex map[string]int
	shape    []int64
	expected map[string][]int64
}

func loadModel(cfg Config, spec modelSpec) (*execModel, error) {
	dir := cfg.ModelDir
	if dir == "" {
		dir = "."
	}
	modelPath := dir + "/" + spec.file
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", modelPath, err)
	}
	defer root.Close()
	file, err := root.Open(spec.file)
	if err != nil {
		return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", modelPath, err)
	}
	defer file.Close()
	modelBytes, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", modelPath, err)
	}
	digest := spec.sha256
	if cfg.SkipModelCheck {
		digest = ""
	}
	session, err := ort.NewSession(modelBytes, digest)
	if err != nil {
		return nil, fmt.Errorf("加载 ONNX 模型 %s: %w", modelPath, err)
	}
	model, err := configureModel(session, spec)
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	return model, nil
}

func configureModel(session *ort.Session, spec modelSpec) (*execModel, error) {
	input, err := session.SingleFloatInput()
	if err != nil {
		return nil, err
	}
	dims := []int64{1, 3, spec.size, spec.size}
	if !matchesModelShape(input.Shape, dims) {
		return nil, fmt.Errorf("ONNX 输入 %q 形状 %v，预期 %v", input.Name, input.Shape, dims)
	}
	metadata := session.Outputs()
	if len(metadata) != len(spec.shapes) {
		return nil, fmt.Errorf("ONNX 输出数量 %d，预期 %d", len(metadata), len(spec.shapes))
	}
	names := make([]string, len(metadata))
	index := make(map[string]int, len(metadata))
	for i, output := range metadata {
		expected, known := spec.shapes[output.Name]
		_, duplicate := index[output.Name]
		if !known || duplicate || !output.IsFloat32 || !matchesModelShape(output.Shape, expected) {
			return nil, fmt.Errorf("ONNX 输出 %q 非 float32 或形状不符合模型契约: %v", output.Name, output.Shape)
		}
		names[i], index[output.Name] = output.Name, i
	}
	return &execModel{session: session, input: input.Name, outputs: names, outIndex: index, shape: dims, expected: spec.shapes}, nil
}

func matchesModelShape(metadata, concrete []int64) bool {
	if len(metadata) != len(concrete) {
		return false
	}
	for i, dim := range metadata {
		if dim != -1 && dim != concrete[i] {
			return false
		}
	}
	return true
}

func (m *execModel) run(input []float32) ([]ort.Output, error) {
	outputs, err := m.session.Run(m.outputs, ort.Input{Name: m.input, Shape: m.shape, Float32: input})
	if err != nil {
		return nil, err
	}
	for i, output := range outputs {
		name := m.outputs[i]
		if output.Float32 == nil || !slices.Equal(output.Shape, m.expected[name]) {
			return nil, fmt.Errorf("ONNX 输出 %q 形状 %v，预期 float32 %v", name, output.Shape, m.expected[name])
		}
	}
	return outputs, nil
}

func (m *execModel) get(outputs []ort.Output, name string) []float32 {
	return outputs[m.outIndex[name]].Float32
}

func (m *execModel) close() {
	_ = m.session.Close()
}
