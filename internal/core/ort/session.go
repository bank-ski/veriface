// Package ort 封装 ONNX Runtime 推理会话与张量输入输出。
package ort

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	ortrt "github.com/microsoft/onnxruntime/go/onnxruntime"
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

// TensorInfo 描述模型输入或输出的元数据。
type TensorInfo struct {
	Name      string
	Shape     []int64
	IsFloat32 bool
}

// Session 封装 ONNX Runtime 推理会话。
type Session struct {
	session *ortrt.Session
	inputs  []TensorInfo
	outputs []TensorInfo
}

// Load 加载模型。绑定通过 ORT_LIB_PATH 或平台默认搜索路径定位原生库。
func Load(path string) (*Session, error) {
	return LoadWithDigest(path, "")
}

// LoadWithDigest 校验模型文件 SHA-256 后加载；digest 为空时跳过校验。
func LoadWithDigest(path, digest string) (*Session, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", path, err)
	}
	defer root.Close()
	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", path, err)
	}
	defer file.Close()
	model, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("读取 ONNX 模型 %s: %w", path, err)
	}
	session, err := NewSession(model, digest)
	if err != nil {
		return nil, fmt.Errorf("加载 ONNX 模型 %s: %w", path, err)
	}
	return session, nil
}

// NewSession 从模型字节创建推理会话；digest 非空时校验 SHA-256。
func NewSession(model []byte, digest string) (*Session, error) {
	if len(model) == 0 {
		return nil, fmt.Errorf("ONNX 模型为空")
	}
	if digest != "" {
		if got := fmt.Sprintf("%x", sha256.Sum256(model)); got != digest {
			return nil, fmt.Errorf("ONNX 模型 SHA-256 不匹配: %s", got)
		}
	}
	if err := ortrt.Init(); err != nil {
		return nil, fmt.Errorf("初始化 ONNX Runtime（可通过 ORT_LIB_PATH 指定原生库）: %w", err)
	}
	native, err := ortrt.NewSessionFromBytes(model, nil)
	if err != nil {
		return nil, err
	}
	return &Session{
		session: native,
		inputs:  wrapTensorInfos(native.Inputs()),
		outputs: wrapTensorInfos(native.Outputs()),
	}, nil
}

func wrapTensorInfos(infos []ortrt.IOInfo) []TensorInfo {
	out := make([]TensorInfo, len(infos))
	for i, info := range infos {
		out[i] = TensorInfo{
			Name:      info.Name,
			Shape:     slices.Clone(info.Shape),
			IsFloat32: info.DataType == ortrt.TensorElementDataTypeFloat32,
		}
	}
	return out
}

func cloneTensorInfos(infos []TensorInfo) []TensorInfo {
	out := make([]TensorInfo, len(infos))
	for i, info := range infos {
		out[i] = TensorInfo{Name: info.Name, Shape: slices.Clone(info.Shape), IsFloat32: info.IsFloat32}
	}
	return out
}

// Inputs 返回模型输入元数据。
func (s *Session) Inputs() []TensorInfo {
	return cloneTensorInfos(s.inputs)
}

// Outputs 返回模型输出元数据。
func (s *Session) Outputs() []TensorInfo {
	return cloneTensorInfos(s.outputs)
}

// SingleFloatInput 返回模型唯一的 float32 输入。
func (s *Session) SingleFloatInput() (TensorInfo, error) {
	if len(s.inputs) != 1 || !s.inputs[0].IsFloat32 {
		return TensorInfo{}, fmt.Errorf("模型需要一个 float32 输入，实际为 %v", s.Inputs())
	}
	if len(s.outputs) == 0 {
		return TensorInfo{}, fmt.Errorf("模型没有输出")
	}
	return TensorInfo{
		Name:      s.inputs[0].Name,
		Shape:     slices.Clone(s.inputs[0].Shape),
		IsFloat32: s.inputs[0].IsFloat32,
	}, nil
}

// Run 执行模型推理，并将输出复制到 Go 管理的切片。
func (s *Session) Run(outputNames []string, inputs ...Input) ([]Output, error) {
	nativeInputs := make(map[string]*ortrt.Tensor, len(inputs))
	for _, input := range inputs {
		if _, exists := nativeInputs[input.Name]; exists {
			return nil, fmt.Errorf("ONNX 输入名称重复: %q", input.Name)
		}
		var t *ortrt.Tensor
		var err error
		if input.Int64 != nil {
			t, err = ortrt.CreateTensor(input.Shape, input.Int64)
		} else {
			t, err = ortrt.CreateTensor(input.Shape, input.Float32)
		}
		if err != nil {
			return nil, fmt.Errorf("ONNX 输入 %q: %w", input.Name, err)
		}
		defer t.Close()
		nativeInputs[input.Name] = t
	}
	if outputNames == nil {
		for _, info := range s.outputs {
			outputNames = append(outputNames, info.Name)
		}
	}
	nativeOutputs, err := s.session.Run(context.Background(), nativeInputs, outputNames)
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
		case ortrt.TensorElementDataTypeFloat32:
			data, err := ortrt.TensorData[float32](t)
			if err != nil {
				return nil, err
			}
			outputs[i].Float32 = slices.Clone(data)
		case ortrt.TensorElementDataTypeBool:
			data, err := ortrt.TensorData[bool](t)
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

// Close 释放推理会话。
func (s *Session) Close() error {
	if s == nil || s.session == nil {
		return nil
	}
	return s.session.Close()
}
