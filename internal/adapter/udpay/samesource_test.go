package udpay

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand"
	"net/http"
	"testing"

	"veriface/internal/core/ocr/fraud"
)

// syntheticSourceDoc 生成带纹理与细节块的确定性合成证件图，供同源检测用例使用。
func syntheticSourceDoc(seed int64, w, h int) *image.NRGBA {
	rng := rand.New(rand.NewSource(seed))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(205 + 20*math.Sin(float64(x)/17)*math.Cos(float64(y)/23))
			img.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	for i := 0; i < 45; i++ {
		c := color.NRGBA{uint8(rng.Intn(100)), uint8(rng.Intn(120)), uint8(rng.Intn(140)), 255}
		switch rng.Intn(3) {
		case 0:
			x0, y0 := rng.Intn(w-60), rng.Intn(h-30)
			for y := y0; y < y0+rng.Intn(24)+8 && y < h; y++ {
				for x := x0; x < x0+rng.Intn(50)+10 && x < w; x++ {
					img.SetNRGBA(x, y, c)
				}
			}
		case 1:
			x0, y0 := rng.Intn(w-20), rng.Intn(h-20)
			r := rng.Intn(12) + 4
			for y := y0 - r; y <= y0+r; y++ {
				for x := x0 - r; x <= x0+r; x++ {
					if x >= 0 && x < w && y >= 0 && y < h && (x-x0)*(x-x0)+(y-y0)*(y-y0) <= r*r {
						img.SetNRGBA(x, y, c)
					}
				}
			}
		default:
			x0, y0 := rng.Intn(w-20), rng.Intn(h-20)
			for k := 0; k < 30; k++ {
				x, y := x0+k, y0+k/3
				if x < w && y < h {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}
	return img
}

func encodeSameSourceJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestSameSourceSidesRejectBeforeEngine 验证同一请求内正反面同源（同一底图
// PS/重压缩）时，预识别、核验、建档都在调用引擎前返回 422。
func TestSameSourceSidesRejectBeforeEngine(t *testing.T) {
	base := syntheticSourceDoc(1, 320, 240)
	front := encodeSameSourceJPEG(t, base, 90)
	back := encodeSameSourceJPEG(t, base, 80)
	if r, err := fraud.CompareSameSource(front, back, fraud.DefaultSameSourceOptions()); err != nil || !r.Rejected() {
		t.Fatalf("测试样本应命中同源拒绝档: %+v err=%v", r, err)
	}

	engine := &countingEngine{preview: &DocumentPreviewOutcome{FullName: "X"}}
	service := &Service{Engine: engine}

	if _, apiErr := service.PreviewDocument(context.Background(), "br_cin", front, "image/jpeg", back, "image/jpeg"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_DUPLICATE_SIDES" || apiErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("preview 同源正反面应返回 422: %v", apiErr)
	}
	if _, apiErr := service.VerifyDocument(context.Background(), &AuthenticatedCaller{}, "user-1", "br_cin",
		front, "image/jpeg", back, "image/jpeg"); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_DUPLICATE_SIDES" {
		t.Fatalf("verify 同源正反面应返回 422: %v", apiErr)
	}
	if _, apiErr := service.SaveDocument(context.Background(), &AuthenticatedCaller{}, "user-1", "br_cin",
		front, "image/jpeg", back, "image/jpeg", nil, nil, "", ""); apiErr == nil || apiErr.Code != "IDENTITY_DOCUMENT_DUPLICATE_SIDES" {
		t.Fatalf("save 同源正反面应返回 422: %v", apiErr)
	}
	if engine.previewCalls != 0 || engine.documentCalls != 0 {
		t.Fatalf("同源拦截不应调用引擎，preview=%d document=%d", engine.previewCalls, engine.documentCalls)
	}

	// 不同底图正常进入引擎。
	other := encodeSameSourceJPEG(t, syntheticSourceDoc(2, 320, 240), 90)
	body, apiErr := service.PreviewDocument(context.Background(), "br_cin", front, "image/jpeg", other, "image/jpeg")
	if apiErr != nil || body["full_name"] != "X" || engine.previewCalls != 1 {
		t.Fatalf("不同底图应通过同源检查: body=%v err=%v calls=%d", body, apiErr, engine.previewCalls)
	}
}
