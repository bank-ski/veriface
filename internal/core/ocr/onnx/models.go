// Package onnx 提供 doc-ori 文档方向分类模型的 ONNX 装载
// 与 pipeline 图像工具共用的 Runner 适配。
package onnx

import (
	"fmt"
	"path/filepath"

	"veriface/internal/core/face"
)

// Runner 把 face.Session 适配为 pipeline.OnnxRunner（取首个输出）。
type Runner struct {
	s    *face.Session
	Name string
}

// Models 持有模型目录，按需打开单个模型。
type Models struct {
	Dir string
}

// NewModels 创建按需打开模型的模型集合。
func NewModels(dir string) *Models { return &Models{Dir: dir} }

// OpenRunner 打开单个 ONNX 模型并读取输入名。
func (m *Models) OpenRunner(path string) (*Runner, error) {
	session, err := face.Open(path)
	if err != nil {
		return nil, err
	}
	inputs := session.Inputs()
	if len(inputs) < 1 {
		_ = session.Close()
		return nil, fmt.Errorf("模型 %s 没有输入", path)
	}
	return &Runner{s: session, Name: inputs[0].Name}, nil
}

func (r *Runner) InputName() (string, error) {
	if r.Name == "" {
		return "", fmt.Errorf("模型输入名为空")
	}
	return r.Name, nil
}

func (r *Runner) Run(inputName string, inputShape []int64, input []float32) ([]int64, []float32, error) {
	outs, err := r.s.Run(nil, face.Input{Name: inputName, Shape: inputShape, Float32: input})
	if err != nil {
		return nil, nil, err
	}
	out := outs[0]
	// 直接返回已复制的输出数据。
	return out.Shape, out.Float32, nil
}

func (r *Runner) Close() { _ = r.s.Close() }

// OpenDocOri 打开模型目录下的文档方向分类模型（doc_ori.onnx），
// 供大模型 OCR 复用作方向归一前置。
func OpenDocOri(dir string) (*Runner, error) {
	return NewModels(dir).OpenRunner(filepath.Join(dir, "doc_ori.onnx"))
}
