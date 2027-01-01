package direction

import (
	"fmt"
	"path/filepath"

	"veriface/internal/core/ort"
)

// Runner 将 ort.Session 适配为 ONNXRunner（取首个输出）。
type Runner struct {
	session *ort.Session
	name    string
}

// OpenModel 打开单个 ONNX 模型并读取输入名。
func OpenModel(path string) (*Runner, error) {
	session, err := ort.Load(path)
	if err != nil {
		return nil, err
	}
	inputs := session.Inputs()
	if len(inputs) < 1 {
		_ = session.Close()
		return nil, fmt.Errorf("模型 %s 没有输入", path)
	}
	return &Runner{session: session, name: inputs[0].Name}, nil
}

// OpenDocOri 打开模型目录下的 doc_ori.onnx 方向分类模型。
func OpenDocOri(dir string) (*Runner, error) {
	return OpenModel(filepath.Join(dir, "doc_ori.onnx"))
}

// InputName 返回模型首个输入名。
func (r *Runner) InputName() (string, error) {
	if r.name == "" {
		return "", fmt.Errorf("模型输入名为空")
	}
	return r.name, nil
}

// Run 执行推理并返回首个输出的形状与数据。
func (r *Runner) Run(inputName string, inputShape []int64, input []float32) ([]int64, []float32, error) {
	outs, err := r.session.Run(nil, ort.Input{Name: inputName, Shape: inputShape, Float32: input})
	if err != nil {
		return nil, nil, err
	}
	if len(outs) == 0 {
		return nil, nil, fmt.Errorf("模型没有输出")
	}
	out := outs[0]
	return out.Shape, out.Float32, nil
}

// Close 释放模型会话。
func (r *Runner) Close() { _ = r.session.Close() }
