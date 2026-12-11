package main

import "veriface/internal/core/ocr/engine"

// ocrModels 是共享模型装载器的本地别名；评测台与 a2a-server 使用同一套
// 模型文件、字典校验与默认 rec 选型。
type ocrModels = engine.Models

func newOCRModels(dir string) *engine.Models { return engine.NewModels(dir) }

func defaultModelDir() string { return engine.DefaultModelDir() }
