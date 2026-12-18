package main

import "veriface/internal/core/ocr/onnx"

// ocrModels 是共享模型装载器的本地别名；评测台与 ocr-server 使用同一套
// 模型文件、字典校验与默认 rec 选型。
type ocrModels = onnx.Models

func newOCRModels(dir string) *onnx.Models { return onnx.NewModels(dir) }

func defaultModelDir() string { return onnx.DefaultModelDir() }
