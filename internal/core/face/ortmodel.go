package face

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	ort "github.com/microsoft/onnxruntime/go/onnxruntime"
)

// Input 表示一个具名的 ONNX 输入张量。
type Input struct {
	Name    string
	Shape   []int64
	Float32 []float32
	Int64   []int64
}

// Output 保存指定 ONNX 输出张量的形状和数据。
type Output struct {
	Shape   []int64
	Float32 []float32
	Bool    []bool
}

// Session 封装 ONNX Runtime 推理会话。
type Session struct {
	*ort.Session
}

// Open 加载模型。绑定通过 ORT_LIB_PATH 或平台默认搜索路径定位原生库。
func Open(path string) (*Session, error) {
	return openModel(path, "")
}

func openModel(path, digest string) (*Session, error) {
	var model []byte
	if digest != "" {
		var err error
		model, err = os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", path, err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(model)); got != digest {
			return nil, fmt.Errorf("ONNX 模型 %s SHA-256 不匹配: %s", path, got)
		}
	}
	if err := ort.Init(); err != nil {
		return nil, fmt.Errorf("初始化 ONNX Runtime（可通过 ORT_LIB_PATH 指定原生库）: %w", err)
	}
	var s *ort.Session
	var err error
	if digest == "" {
		s, err = ort.NewSession(path, nil)
	} else {
		s, err = ort.NewSessionFromBytes(model, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("加载 ONNX 模型 %s: %w", path, err)
	}
	return &Session{Session: s}, nil
}

// SingleFloatInput 返回模型唯一的 float32 输入。
func (s *Session) SingleFloatInput() (ort.IOInfo, error) {
	inputs := s.Inputs()
	if len(inputs) != 1 || inputs[0].DataType != ort.TensorElementDataTypeFloat32 {
		return ort.IOInfo{}, fmt.Errorf("模型需要一个 float32 输入，实际为 %v", inputs)
	}
	if len(s.Outputs()) == 0 {
		return ort.IOInfo{}, fmt.Errorf("模型没有输出")
	}
	return inputs[0], nil
}

// Run 执行模型推理，并将输出复制到 Go 管理的切片。
func (s *Session) Run(outputNames []string, inputs ...Input) ([]Output, error) {
	nativeInputs := make(map[string]*ort.Tensor, len(inputs))
	for _, input := range inputs {
		if _, exists := nativeInputs[input.Name]; exists {
			return nil, fmt.Errorf("ONNX 输入名称重复: %q", input.Name)
		}
		var t *ort.Tensor
		var err error
		if input.Int64 != nil {
			t, err = ort.CreateTensor(input.Shape, input.Int64)
		} else {
			t, err = ort.CreateTensor(input.Shape, input.Float32)
		}
		if err != nil {
			return nil, fmt.Errorf("ONNX 输入 %q: %w", input.Name, err)
		}
		defer t.Close()
		nativeInputs[input.Name] = t
	}
	if outputNames == nil {
		for _, info := range s.Outputs() {
			outputNames = append(outputNames, info.Name)
		}
	}
	nativeOutputs, err := s.Session.Run(context.Background(), nativeInputs, outputNames)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, output := range nativeOutputs {
			_ = output.Close()
		}
	}()
	outputs := make([]Output, len(outputNames))
	for i, name := range outputNames {
		t := nativeOutputs[name]
		outputs[i].Shape = t.Shape()
		switch t.DataType() {
		case ort.TensorElementDataTypeFloat32:
			data, err := ort.TensorData[float32](t)
			if err != nil {
				return nil, err
			}
			outputs[i].Float32 = slices.Clone(data)
		case ort.TensorElementDataTypeBool:
			data, err := ort.TensorData[bool](t)
			if err != nil {
				return nil, err
			}
			outputs[i].Bool = slices.Clone(data)
		default:
			return nil, fmt.Errorf("ONNX 输出 %q 类型不支持: %s", name, t.DataType())
		}
	}
	return outputs, nil
}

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
	session  *Session
	input    string
	outputs  []string
	outIndex map[string]int
	shape    []int64
	expected map[string][]int64
}

func loadModel(cfg Config, spec modelSpec) (*execModel, error) {
	digest := spec.sha256
	if cfg.SkipModelCheck {
		digest = ""
	}
	session, err := openModel(filepath.Join(cfg.ModelDir, spec.file), digest)
	if err != nil {
		return nil, err
	}
	model, err := configureModel(session, spec)
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	return model, nil
}

func configureModel(session *Session, spec modelSpec) (*execModel, error) {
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
		if !known || duplicate || output.DataType != ort.TensorElementDataTypeFloat32 || !matchesModelShape(output.Shape, expected) {
			return nil, fmt.Errorf("ONNX 输出 %q 类型或形状不符合模型契约: %s %v", output.Name, output.DataType, output.Shape)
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

func (m *execModel) run(input []float32) ([]Output, error) {
	outputs, err := m.session.Run(m.outputs, Input{Name: m.input, Shape: m.shape, Float32: input})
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

func (m *execModel) get(outputs []Output, name string) []float32 {
	return outputs[m.outIndex[name]].Float32
}

func (m *execModel) close() {
	_ = m.session.Close()
}
