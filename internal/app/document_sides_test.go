package app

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

	"veriface/internal/domain"
	"veriface/internal/lab/fraud"
)

// syntheticSourceDoc 生成带纹理与细节块的确定性合成证件图，供正反面校验用例使用。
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

// TestByteEqualSidesPreserveExistingSemantics 验证正反面字节相同时保持既有语义：
// 建档/核验返回 422 IDENTITY_DOCUMENT_DUPLICATE_SIDES，预识别降级为空字段，br_cnh 忽略背面。
func TestByteEqualSidesPreserveExistingSemantics(t *testing.T) {
	img := encodeSameSourceJPEG(t, syntheticSourceDoc(1, 320, 240), 90)

	engine := &countingEngine{preview: &domain.DocumentPreviewOutcome{FullName: "X"}}
	service := &Service{Engine: engine}

	body, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", img, "image/jpeg", img, "image/jpeg")
	if apiErr != nil || body.FullName != "" || engine.previewCalls != 0 {
		t.Fatalf("预识别字节相同应降级为空字段且不调用引擎: body=%+v err=%v calls=%d", body, apiErr, engine.previewCalls)
	}
	if _, apiErr := service.VerifyDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1", "br_cin", "BR",
		img, "image/jpeg", img, "image/jpeg"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_DUPLICATE_SIDES" || apiErr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("核验字节相同应返回 422: %v", apiErr)
	}
	if _, apiErr := service.SaveDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1", "br_cin", "BR",
		img, "image/jpeg", img, "image/jpeg", nil, nil, "", "", false, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_DUPLICATE_SIDES" {
		t.Fatalf("建档字节相同应返回 422: %v", apiErr)
	}
	if engine.documentCalls != 0 {
		t.Fatalf("字节相同拦截不应调用引擎，document=%d", engine.documentCalls)
	}

	// br_cnh 字节相同：忽略背面，按单面继续调用引擎。
	engine = &countingEngine{preview: &domain.DocumentPreviewOutcome{FullName: "X"}}
	service.Engine = engine
	body, apiErr = service.PreviewDocument(context.Background(), "br_cnh", "BR", img, "image/jpeg", img, "image/jpeg")
	if apiErr != nil || body.FullName != "X" || engine.previewCalls != 1 {
		t.Fatalf("br_cnh 字节相同应忽略背面继续: body=%+v err=%v calls=%d", body, apiErr, engine.previewCalls)
	}
}

// TestSameSourceVariantsNotBlockedInMainFlow 验证同一底图的重压缩/裁剪变体不再被主链路拦截，
// 证件建档、核验、预识别均直接交给引擎处理。
func TestSameSourceVariantsNotBlockedInMainFlow(t *testing.T) {
	base := syntheticSourceDoc(1, 320, 240)
	front := encodeSameSourceJPEG(t, base, 90)
	back := encodeSameSourceJPEG(t, base, 80)
	if bytes.Equal(front, back) {
		t.Fatal("测试样本正反面应为不同字节")
	}
	if r, err := fraud.CompareSameSource(front, back, fraud.DefaultSameSourceOptions()); err != nil || !r.Rejected() {
		t.Fatalf("测试样本应命中同源拒绝档: %+v err=%v", r, err)
	}

	engine := &countingEngine{
		preview: &domain.DocumentPreviewOutcome{FullName: "X"},
		extracted: &domain.DocumentExtractionOutcome{
			Success: false, ErrorCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE",
		},
	}
	service := &Service{Engine: engine}

	body, apiErr := service.PreviewDocument(context.Background(), "br_cin", "BR", front, "image/jpeg", back, "image/jpeg")
	if apiErr != nil || body.FullName != "X" || engine.previewCalls != 1 {
		t.Fatalf("预识别应直接调用引擎: body=%+v err=%v calls=%d", body, apiErr, engine.previewCalls)
	}
	if _, apiErr := service.VerifyDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1", "br_cin", "BR",
		front, "image/jpeg", back, "image/jpeg"); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_FIELDS_UNREADABLE" {
		t.Fatalf("核验应直接调用引擎并返回字段错误: %v", apiErr)
	}
	if _, apiErr := service.SaveDocument(context.Background(), &domain.AuthenticatedCaller{}, "user-1", "br_cin", "BR",
		front, "image/jpeg", back, "image/jpeg", nil, nil, "", "", false, ""); apiErr == nil ||
		apiErr.Code != "IDENTITY_DOCUMENT_FIELDS_UNREADABLE" {
		t.Fatalf("建档应直接调用引擎并返回字段错误: %v", apiErr)
	}
	if engine.documentCalls != 2 {
		t.Fatalf("核验与建档都应调用引擎，实际 %d", engine.documentCalls)
	}
}
