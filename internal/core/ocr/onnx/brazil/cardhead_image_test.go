package brazil_test

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"veriface/internal/core/ocr/onnx"
	"veriface/internal/core/ocr/onnx/pipeline"
)

// TestCardHeadImageClassifierWiring 卡头图像分类器的通路测试。
//
// 商业 KYC 的分类器是图像分类模型（小 CNN 直接看图，不依赖 OCR 文本）。
// 本仓库的接入形态与 doc-ori 完全同构：224×224 NCHW 输入 → 类别概率
// 向量，经 pipeline.OnnxRunner 加载推理。将来训练好 5 类卡头模型
// （br_cnh / br_cin / identity 家族 / foreign_ctps / unknown）放入
// models/ppocr/card_head.onnx 后，本通路即插即用——测试只需把替身
// 换成真模型、类数改为 5。
//
// 现阶段用 doc-ori（同为 224×224 分类头）作替身，验证「加载 → 预处理
// （短边 256 / 中心裁 224 / ImageNet 归一）→ 推理 → 概率输出」整条链
// 在真实证件图上可用。
func TestCardHeadImageClassifierWiring(t *testing.T) {
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	models := onnx.NewModels(filepath.Join("..", "..", "..", "..", "models", "ppocr"))
	if err := models.Load(); err != nil {
		t.Skipf("本地 ONNX 模型缺失: %v", err)
	}
	if models.DocOri == nil {
		t.Skip("doc_ori.onnx 未加载")
	}
	// 图片自适应取"正面"：前缀归面 + 二进制头验证（pipeline.DecodeImage
	// 的 image.Decode 按魔数嗅探格式，jpeg/png/webp 皆可，不依赖扩展名）。
	raw, err := readFrontSide(filepath.Join("..", "..", "..", "..", "testdata", "巴西证件", "RG", "1"))
	if err != nil {
		t.Skip("测试证件缺失（testdata 不入库）")
	}
	img, err := pipeline.DecodeImage(raw)
	if err != nil {
		t.Fatal(err)
	}

	// 替身推理：doc-ori 的 DocOriScores 就是通用「图 → 概率向量」通路。
	_, probs, err := pipeline.DocOriScores(models.DocOri, img)
	if err != nil {
		t.Fatalf("图像分类推理: %v", err)
	}
	sum := 0.0
	best := 0.0
	for _, p := range probs {
		if p < 0 || p > 1 {
			t.Fatalf("概率越界: %v", probs)
		}
		sum += p
		if p > best {
			best = p
		}
	}
	if math.Abs(sum-1) > 0.01 {
		t.Fatalf("概率和 = %.4f，应为 1（softmax 输出）", sum)
	}
	if best <= 0.5 {
		t.Fatalf("证件图上主类置信 %.3f 过低，分类头通路异常", best)
	}
}

// readFrontSide 取样本套目录里的"正面"图：文件名前缀归面，内容用
// pipeline.DecodeImage 按二进制头（魔数）验证——JPEG SOI / PNG 签名 /
// RIFF-WEBP 均可解码通过，不依赖扩展名是否正确。
func readFrontSide(dir string) ([]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "正面") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if _, err := pipeline.DecodeImage(b); err == nil {
			return b, nil
		}
	}
	return nil, os.ErrNotExist
}
