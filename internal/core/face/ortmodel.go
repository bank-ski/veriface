package face

import (
	"context"
	"fmt"
	"slices"

	ort "github.com/microsoft/onnxruntime/go/onnxruntime"
)

// Input is one named ONNX input tensor.
type Input struct {
	Name    string
	Shape   []int64
	Float32 []float32
	Int64   []int64
}

// Output is one named ONNX output tensor.
type Output struct {
	Shape   []int64
	Float32 []float32
	Bool    []bool
}

// Session is an ONNX Runtime inference session.
type Session struct {
	*ort.Session
}

// Open loads a model. The native library is resolved from ORT_LIB_PATH (or the
// platform default search path) by the binding.
func Open(path string) (*Session, error) {
	if err := ort.Init(); err != nil {
		return nil, fmt.Errorf("初始化 ONNX Runtime（可通过 ORT_LIB_PATH 指定原生库）: %w", err)
	}
	s, err := ort.NewSession(path, nil)
	if err != nil {
		return nil, fmt.Errorf("加载 ONNX 模型 %s: %w", path, err)
	}
	return &Session{Session: s}, nil
}

// SingleFloatInput returns the model's only float32 input.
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

// Run executes the model and copies outputs into Go-owned slices.
func (s *Session) Run(outputNames []string, inputs ...Input) ([]Output, error) {
	nativeInputs := make(map[string]*ort.Tensor, len(inputs))
	for _, input := range inputs {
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
