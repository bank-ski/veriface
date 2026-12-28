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

	"veriface/internal/core/llm"
	"veriface/internal/core/llm/openai"
	"veriface/internal/core/ocr/direction"
)

// docOriRunner 固定返回指定修正角的 doc-ori 模型输出（模型类别 = 图像当前
// 已旋转角；修正角 90° 对应类别 270°，即输出索引 3 为 1）。
type docOriRunner struct{ output []float32 }

func (r docOriRunner) InputName() (string, error) { return "x", nil }

func (r docOriRunner) Run(_ string, _ []int64, _ []float32) ([]int64, []float32, error) {
	return []int64{1, 4}, r.output, nil
}

// orientationTestPNG 生成 w×h 的纯色 PNG，用于验证方向归一前后图片尺寸。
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

// stubChatModel 返回指向给定地址的云端供应商客户端，供桩模型服务测试使用。
func stubChatModel(t *testing.T, baseURL string) llm.ChatModel {
	t.Helper()
	provider, err := openai.LookupProvider("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	client, err := openai.NewClient(context.Background(), openai.Config{Provider: provider, BaseURL: baseURL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestCoreEngineNormalizesOrientationBeforeOCR(t *testing.T) {
	server, sizes := captureOCRSizes(t)
	defer server.Close()

	engine := &CoreEngine{
		OCR:       stubChatModel(t, server.URL),
		Orient:    direction.New(docOriRunner{output: []float32{0, 0, 0, 1}}),
		ImageMode: "single",
	}
	front := orientationTestPNG(t, 96, 48)
	if _, err := engine.ExtractPreview(context.Background(), "br_cin", "BR", front, "image/png", nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(*sizes) != 1 || (*sizes)[0] != image.Pt(48, 96) {
		t.Fatalf("送入大模型的图片尺寸 = %v，期望旋转后 [48x96]", *sizes)
	}

	// multi 模式正反面各自判向并旋转，两张图都应以 48x96 发送。
	*sizes = nil
	engine.ImageMode = "multi"
	back := orientationTestPNG(t, 96, 48)
	if _, err := engine.ExtractPreview(context.Background(), "br_cin", "BR", front, "image/png", back, "image/png"); err != nil {
		t.Fatal(err)
	}
	if len(*sizes) != 2 || (*sizes)[0] != image.Pt(48, 96) || (*sizes)[1] != image.Pt(48, 96) {
		t.Fatalf("multi 送入大模型的图片尺寸 = %v，期望两张均为 48x96", *sizes)
	}
}

func TestCoreEngineWithoutOrientationModelKeepsOriginal(t *testing.T) {
	server, sizes := captureOCRSizes(t)
	defer server.Close()

	engine := &CoreEngine{
		OCR:       stubChatModel(t, server.URL),
		ImageMode: "single",
	}
	front := orientationTestPNG(t, 96, 48)
	if _, err := engine.ExtractPreview(context.Background(), "br_cin", "BR", front, "image/png", nil, ""); err != nil {
		t.Fatal(err)
	}
	if len(*sizes) != 1 || (*sizes)[0] != image.Pt(96, 48) {
		t.Fatalf("未注入方向模型时应保持原图尺寸，实际 = %v", *sizes)
	}
}
