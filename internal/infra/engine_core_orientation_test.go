package infra

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"veriface/internal/core/face"
	"veriface/internal/core/llm"
	"veriface/internal/core/llm/openai"
)

// orientationTestPNG 生成 w×h 的纯色 PNG，用于验证多方向人像门禁不会改写送 OCR 的原图。
func orientationTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 120, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// captureOCRSizes 启动假 OCR 服务：记录每次请求中图片的宽高，并返回空字段 JSON。
func captureOCRSizes(t *testing.T) (*httptest.Server, *[]image.Point) {
	t.Helper()
	var sizes []image.Point
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("解析 OCR 请求失败: %v", err)
		}
		for _, msg := range payload.Messages {
			if msg.Role == "system" {
				continue
			}
			var parts []struct {
				Type     string `json:"type"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if err := json.Unmarshal(msg.Content, &parts); err != nil {
				t.Errorf("解析用户消息失败: %v", err)
				continue
			}
			for _, part := range parts {
				if part.Type != "image_url" {
					continue
				}
				_, b64, ok := strings.Cut(part.ImageURL.URL, ",")
				if !ok {
					continue
				}
				raw, err := base64.StdEncoding.DecodeString(b64)
				if err != nil {
					t.Errorf("解码图片失败: %v", err)
					continue
				}
				cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
				if err != nil {
					t.Errorf("读取图片尺寸失败: %v", err)
					continue
				}
				sizes = append(sizes, image.Pt(cfg.Width, cfg.Height))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"stub-model","choices":[{"finish_reason":"stop","message":{"content":"{\"name\":\"###\",\"cpf\":\"###\"}"}}]}`))
	}))
	return server, &sizes
}

// stubChatModel 返回指向给定地址的桩模型客户端（免密钥供应商配置），供桩模型服务测试使用。
func stubChatModel(t *testing.T, baseURL string) llm.ChatModel {
	t.Helper()
	provider := openai.Provider{
		Name: "stub", BaseURL: baseURL, Model: "stub-model",
		ResponseFormat: openai.ResponseFormatJSONObject, Timeout: 30 * time.Second,
	}
	client, err := openai.NewClient(context.Background(), openai.Config{Provider: provider})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// orientationFaceStub 按尝试的方向决定门禁结果，并记录每次调用看到的方向与原图字节。
type orientationFaceStub struct {
	embedding []float32
	portrait  []byte
	fail      func(degrees int) error
	angles    []int
	data      [][]byte
}

func (s *orientationFaceStub) Extract([]byte) ([]float32, []face.FaceBox, error) {
	return s.embedding, nil, nil
}

func (s *orientationFaceStub) ExtractPortrait([]byte) ([]float32, []byte, []face.FaceBox, error) {
	return s.embedding, s.portrait, nil, nil
}

func (s *orientationFaceStub) ExtractDocumentPortrait(data []byte) ([]float32, []byte, []face.FaceBox, error) {
	return s.attempt(data, 0)
}

func (s *orientationFaceStub) ExtractDocumentPortraitWithRotation(data []byte, clockwiseDegrees int) ([]float32, []byte, []face.FaceBox, error) {
	return s.attempt(data, clockwiseDegrees)
}

func (s *orientationFaceStub) attempt(data []byte, degrees int) ([]float32, []byte, []face.FaceBox, error) {
	s.angles = append(s.angles, degrees)
	s.data = append(s.data, append([]byte(nil), data...))
	if s.fail != nil {
		if ferr := s.fail(degrees); ferr != nil {
			return nil, nil, nil, ferr
		}
	}
	return s.embedding, s.portrait, []face.FaceBox{{Score: 0.9}}, nil
}

func (s *orientationFaceStub) Analyze([][]byte) ([]face.FrameMetric, error) { return nil, nil }

func (s *orientationFaceStub) AnalyzeCapture([][]byte, float64, float64, int) face.CaptureAnalysis {
	return face.CaptureAnalysis{}
}

func (s *orientationFaceStub) CheckLiveness([][]byte, float64, float64) (face.LivenessVote, error) {
	return face.LivenessVote{}, nil
}

// TestCoreEngineSendsOriginalImagesToOCR 验证主链路不再做 doc-ori 方向归一：
// 送入大模型的图片保持归档原图尺寸，不因方向判定被旋转。
func TestCoreEngineSendsOriginalImagesToOCR(t *testing.T) {
	server, sizes := captureOCRSizes(t)
	defer server.Close()

	engine := &CoreEngine{Face: acceptPortraitEngine(), OCR: stubChatModel(t, server.URL), ImageMode: "single"}
	front := orientationTestPNG(t, 96, 48)
	back := orientationTestPNG(t, 80, 40)
	if _, err := engine.ExtractPreview(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); err != nil {
		t.Fatal(err)
	}
	if len(*sizes) != 2 || (*sizes)[0] != image.Pt(96, 48) || (*sizes)[1] != image.Pt(80, 40) {
		t.Fatalf("预识别送入大模型的图片尺寸 = %v，期望原图 [96x48 80x40]", *sizes)
	}

	*sizes = nil
	engine.ImageMode = "multi"
	if _, err := engine.ExtractDocument(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); err != nil {
		t.Fatal(err)
	}
	if len(*sizes) != 2 || (*sizes)[0] != image.Pt(96, 48) || (*sizes)[1] != image.Pt(80, 40) {
		t.Fatalf("建档识别送入大模型的图片尺寸 = %v，期望原图 [96x48 80x40]", *sizes)
	}
}

// TestCoreEnginePortraitGateTriesRotatedOrientations 验证原图方向门禁不通过时，
// 会依次在 90/180/270° 旋转后的像素上重试（通过旋转角度参数传入，不改写原图字节），
// 但不改写送 OCR 的原图。
func TestCoreEnginePortraitGateTriesRotatedOrientations(t *testing.T) {
	server, sizes := captureOCRSizes(t)
	defer server.Close()

	gate := &orientationFaceStub{
		embedding: []float32{0.1, 0.2},
		portrait:  []byte("portrait"),
		// 原图方向门禁失败，旋转 90/180/270° 才通过。
		fail: func(degrees int) error {
			if degrees == 0 {
				return &face.Error{Code: face.CodeNoFace, Message: "原图无清晰人像"}
			}
			return nil
		},
	}
	engine := &CoreEngine{Face: gate, OCR: stubChatModel(t, server.URL), ImageMode: "single"}
	front := orientationTestPNG(t, 96, 48)

	out, err := engine.ExtractPreview(context.Background(), "br_cin", "BR", front, "image/png", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if out.ErrorCode != "" {
		t.Fatalf("旋转方向通过后不应打回，实际 ErrorCode=%q", out.ErrorCode)
	}
	if len(gate.angles) != 4 || gate.angles[0] != 0 || gate.angles[1] != 90 || gate.angles[2] != 180 || gate.angles[3] != 270 {
		t.Fatalf("门禁尝试的方向 = %v，期望 [0 90 180 270]", gate.angles)
	}
	for i, data := range gate.data {
		if !bytes.Equal(data, front) {
			t.Fatalf("第 %d 次门禁收到的图片字节被改写（角度 %d）", i, gate.angles[i])
		}
	}
	if len(*sizes) != 1 || (*sizes)[0] != image.Pt(96, 48) {
		t.Fatalf("预识别送 OCR 的图片尺寸 = %v，应保持原图 [96x48]", *sizes)
	}

	// 建档复用旋转方向的门禁结果，且不重复推理。
	gate.angles = nil
	gate.data = nil
	*sizes = nil
	extracted, err := engine.ExtractDocument(context.Background(), "br_cin", "BR", front, "image/png", nil, "")
	if err != nil || !extracted.Success || string(extracted.Portrait) != "portrait" {
		t.Fatalf("建档应复用旋转方向的人像结果: %+v err=%v", extracted, err)
	}
	if len(gate.angles) != 4 || len(*sizes) != 1 || (*sizes)[0] != image.Pt(96, 48) {
		t.Fatalf("建档门禁尝试方向 = %v，送 OCR 尺寸 = %v", gate.angles, *sizes)
	}
}

// TestCoreEnginePortraitGateAllOrientationsFail 验证四个方向都不通过时的错误码：
// 任一方检出人脸但质量不达标返回 LOW_QUALITY（护照独立码），否则按无人像返回。
func TestCoreEnginePortraitGateAllOrientationsFail(t *testing.T) {
	server, _ := captureOCRSizes(t)
	defer server.Close()

	for _, tc := range []struct {
		name    string
		docType string
		fail    func(int) error
		want    string
	}{
		{"no face all directions", "br_cin", func(int) error {
			return &face.Error{Code: face.CodeNoFace, Message: "未检测到人脸"}
		}, "IDENTITY_DOCUMENT_NO_FACE"},
		{"passport no face", "passport", func(int) error {
			return &face.Error{Code: face.CodeNoFace, Message: "未检测到人脸"}
		}, "IDENTITY_PASSPORT_INVALID"},
		{"low quality on first attempt", "br_cin", func(degrees int) error {
			if degrees == 0 {
				return &face.Error{Code: face.CodeLowQuality, Message: "模糊"}
			}
			return &face.Error{Code: face.CodeNoFace, Message: "未检测到人脸"}
		}, "IDENTITY_DOCUMENT_LOW_QUALITY"},
		{"passport low quality", "passport", func(int) error {
			return &face.Error{Code: face.CodeLowQuality, Message: "模糊"}
		}, "IDENTITY_PASSPORT_LOW_QUALITY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := &orientationFaceStub{embedding: []float32{0.1}, portrait: []byte("p"), fail: tc.fail}
			engine := &CoreEngine{Face: gate, OCR: stubChatModel(t, server.URL)}
			if tc.docType == "passport" {
				gate.embedding, gate.portrait = nil, nil
			}
			out, err := engine.ExtractPreview(context.Background(), tc.docType, "BR",
				orientationTestPNG(t, 96, 48), "image/png", nil, "")
			if err != nil || out.ErrorCode != tc.want {
				t.Fatalf("ExtractPreview = %+v err=%v, want code %q", out, err, tc.want)
			}
			if len(gate.angles) != 4 || gate.angles[0] != 0 || gate.angles[1] != 90 || gate.angles[2] != 180 || gate.angles[3] != 270 {
				t.Fatalf("应尝试 0/90/180/270 四个方向，实际 %v", gate.angles)
			}
		})
	}
}
