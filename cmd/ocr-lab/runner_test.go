package main

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"veriface/internal/core/ocr/engine"
)

func TestOCRDetectionStableDuringBatchCPUProfile(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" || os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 macOS arm64 和 ORT_LIB_PATH")
	}
	const dir = "../../models/ppocr"
	path := filepath.Join(dir, "ch_PP-OCRv4_det_mobile.onnx")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("缺少本地文本检测模型")
	} else if err != nil {
		t.Fatal(err)
	}

	models := newOCRModels(dir)
	models.CPUProfile = true
	runner, err := models.OpenRunner(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)

	// 使用接近整图检测尺寸的合成输入，让采样覆盖原生模型调用。
	const height, width = 736, 1280
	shape := []int64{1, 3, height, width}
	input := make([]float32, 3*height*width)
	for i := range input {
		input[i] = float32((i/7+i/width*11+i/(height*width)*13)%32-16) / 8
	}
	wantShape, want, err := runner.Run(runner.Name, shape, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("文本检测输出为空")
	}
	stop, err := startBatchCPUProfile(filepath.Join(t.TempDir(), "batch.pprof"))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for i := range 24 {
		gotShape, got, err := runner.Run(runner.Name, shape, input)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(gotShape, wantShape) || !slices.EqualFunc(got, want, func(a, b float32) bool {
			return math.Float32bits(a) == math.Float32bits(b)
		}) {
			t.Fatalf("CPU 采样期间第 %d 次检测输出发生变化", i+1)
		}
	}
}

func TestOCRModelsValidateRecognitionDictionary(t *testing.T) {
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	const dir = "../../models/ppocr"
	for _, file := range []string{
		"ch_PP-OCRv4_det_mobile.onnx",
		"ch_ppocr_mobile_v2.0_cls_mobile.onnx",
		"ppocrv6_medium_rec.onnx",
		"ppocrv6_tiny_rec.onnx",
		"ppocrv6_dict.txt",
		"ppocrv6_tiny_dict.txt",
	} {
		if _, err := os.Stat(filepath.Join(dir, file)); os.IsNotExist(err) {
			t.Skipf("缺少本地测试模型或字典 %s", file)
		} else if err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name      string
		model     string
		dict      string
		dictSize  int
		wantError []string
	}{
		{name: "default_medium_pair", dictSize: 18708},
		{name: "matching_tiny_pair", model: "ppocrv6_tiny_rec.onnx", dict: "ppocrv6_tiny_dict.txt", dictSize: 6904},
		{
			name:      "tiny_with_default_medium_dictionary",
			model:     "ppocrv6_tiny_rec.onnx",
			wantError: []string{"ppocrv6_tiny_rec.onnx", "ppocrv6_dict.txt", "6906", "18710"},
		},
		{
			name:      "medium_with_tiny_dictionary",
			dict:      "ppocrv6_tiny_dict.txt",
			wantError: []string{"ppocrv6_medium_rec.onnx", "ppocrv6_tiny_dict.txt", "18710", "6906"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			models := newOCRModels(dir).WithRec(tc.model, tc.dict)
			err := models.Load()
			for _, runner := range []*engine.Runner{models.Det, models.Cls, models.DocOri} {
				if runner != nil {
					t.Cleanup(runner.Close)
				}
			}
			if models.Rec != nil {
				t.Cleanup(models.Rec.Runner.(*engine.Runner).Close)
			}
			if len(tc.wantError) != 0 {
				if err == nil || models.Rec != nil {
					t.Fatalf("字典不匹配时应拒绝加载，实际 err=%v，识别模型已装配=%t", err, models.Rec != nil)
				}
				for _, part := range tc.wantError {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("加载错误缺少 %q，实际 %v", part, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if models.Rec == nil || len(models.Rec.Dictionary) != tc.dictSize {
				t.Fatalf("未加载预期的 %d 项识别字典", tc.dictSize)
			}
		})
	}
}
