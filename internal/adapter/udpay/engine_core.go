package udpay

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"minicpm-ocr-demo/internal/core/face"
	"minicpm-ocr-demo/internal/core/ocr"
)

// CoreEngine implements the identity extraction port in-process: MiniCPM-OCR
// for document fields and the local ONNX engine for faces and liveness.
// Everything udpay-specific (document types, field mapping, expiry) stays here.
type CoreEngine struct {
	Face *face.Engine
	OCR  *ocr.Client

	LivenessThreshold float64
	LiveRatio         float64
}

var coreDocumentFields = map[string][]string{
	"passport":       {"full_name", "passport_number", "expiry_date"},
	"br_cin":         {"name", "cpf", "valid_until"},
	"br_rg":          {"name", "rg_number"},
	"br_cnh":         {"name", "register_number", "valid_until"},
	"national_id":    {"name", "document_number", "expiry_date"},
	"cn_resident_id": {"name", "document_number", "expiry_date"},
}

// ExtractDocument reads the document fields and the portrait embedding.
func (e *CoreEngine) ExtractDocument(ctx context.Context, documentType string,
	front []byte, _ string, _ []byte, _ string) (*DocumentExtractionOutcome, error) {
	fields, ok := coreDocumentFields[documentType]
	if !ok {
		fields = []string{"name", "document_number", "expiry_date"}
	}
	result, err := e.OCR.Chat(ctx, front, ocr.KIEPrompt(fields), 4096)
	if err != nil {
		return nil, err
	}

	fullName, docNumber := "", ""
	isExpired := false
	if parsed := ocr.ParseJSONObject(result.Text); parsed != nil {
		fullName = coreField(parsed, "name", "full_name")
		switch documentType {
		case "passport":
			docNumber = coreField(parsed, "passport_number")
		case "br_cin":
			docNumber = coreField(parsed, "cpf")
		case "br_rg":
			docNumber = coreField(parsed, "rg_number")
		case "br_cnh":
			docNumber = coreField(parsed, "register_number")
		default:
			docNumber = coreField(parsed, "document_number")
		}
		if docNumber == "" {
			docNumber = coreField(parsed, "cpf", "rg_number", "register_number", "passport_number", "document_number")
		}
		isExpired = coreExpired(coreField(parsed, "valid_until", "expiry_date", "expiry"))
	}

	embedding, _, faceErr := e.Face.Extract(front)
	if faceErr != nil || len(embedding) == 0 {
		code := "IDENTITY_DOCUMENT_NO_FACE"
		if documentType == "passport" {
			code = "IDENTITY_PASSPORT_INVALID"
		}
		return &DocumentExtractionOutcome{
			Success: false, ErrorCode: code,
			FullName: fullName, DocumentNumber: docNumber, IsExpired: isExpired,
		}, nil
	}
	return &DocumentExtractionOutcome{
		Success: true, FullName: fullName, DocumentNumber: docNumber,
		IsExpired: isExpired, FaceEmbedding: embedding,
	}, nil
}

// AnalyzeLiveCapture votes liveness across the captured frames and returns the
// best embedding.
func (e *CoreEngine) AnalyzeLiveCapture(_ context.Context, selfie []byte,
	_ string, metadata *LivenessMetadata) (*LiveCaptureOutcome, error) {
	frames := [][]byte{selfie}
	if metadata != nil {
		for _, frame := range metadata.Frames {
			if decoded := coreDecodeBase64(frame.FrameBase64); len(decoded) > 0 {
				frames = append(frames, decoded)
			}
		}
	}

	threshold := e.LivenessThreshold
	if threshold <= 0 {
		threshold = 0.85
	}
	ratio := e.LiveRatio
	if ratio <= 0 {
		ratio = 0.5
	}

	score := 0.0
	passed := false
	if vote, err := e.Face.CheckLiveness(frames, threshold, ratio); err == nil {
		score = vote.MinScore
		passed = vote.Status == face.LivenessReal
	}

	embedding, err := e.Face.ExtractLargest(frames)
	if err != nil || len(embedding) == 0 {
		return &LiveCaptureOutcome{
			Success: false, ErrorCode: "FACE_DEMO_NO_FACE",
			LivenessPassed: passed, LivenessScore: score,
		}, nil
	}
	return &LiveCaptureOutcome{
		Success: true, LivenessPassed: passed, LivenessScore: score,
		FaceEmbedding: embedding,
	}, nil
}

func coreField(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := fields[key]
		if !ok {
			continue
		}
		text, ok := value.(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" || text == "###" {
			continue
		}
		return text
	}
	return ""
}

func coreExpired(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "###" {
		return false
	}
	for _, layout := range []string{"02/01/2006", "2006-01-02", "02-01-2006", "02/01/2006 15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.Before(time.Now())
		}
	}
	return false
}

func coreDecodeBase64(raw string) []byte {
	if raw == "" {
		return nil
	}
	if idx := strings.Index(raw, ","); idx >= 0 && strings.Contains(raw[:idx], "base64") {
		raw = raw[idx+1:]
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	return decoded
}
