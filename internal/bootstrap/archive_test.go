package bootstrap

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/app"
	"veriface/internal/core/imageutil"
	"veriface/internal/domain"
	"veriface/internal/infra"
)

// TestSaveDocumentStoresPortraitAndEmbedding 钉住建档档案存储规格：
// 档案只保存证件提取的人像裁剪图与人脸向量，不再保存证件正反面完整照片；
// 历史副本只记录同一份人像裁剪图；证件摘要仍按上传原图计算。
func TestSaveDocumentStoresPortraitAndEmbedding(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	front := archiveTestJPEG(t, 2600, 1950, 98)
	back := pngBytes()
	portrait := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02, 0x03}
	g.engine.documentPortrait = portrait
	caller := &domain.AuthenticatedCaller{TenantID: uuid.MustParse(g.cfg.DefaultTenantID)}
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "archive-user", "br_rg", "BR",
		front, "image/jpeg", back, "image/png", nil, nil, "", "", false, ""); apiErr != nil {
		t.Fatalf("save document: %+v", apiErr)
	}

	// 识别仍使用归档规格的证件图：长边超 1280 的正面被缩到 1280x960 再送引擎。
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(g.engine.lastDocumentFront)); err != nil || format != "jpeg" || cfg.Width != imageutil.ArchiveMaxSide || cfg.Height != 960 {
		t.Fatalf("引擎收到的正面不是归档图：%s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}
	var history infra.IdentityHistoryRow
	if err := g.db.Where("user_id = ?", "archive-user").Take(&history).Error; err != nil {
		t.Fatal(err)
	}
	photos := decryptHistoryPhotos(t, svc, &history)
	if len(photos) != 1 || photos[0].Type != "document_portrait" || photos[0].MimeType != "image/jpeg" {
		t.Fatalf("历史照片应只包含证件人像：%+v", photos)
	}
	historyPortrait, err := base64.StdEncoding.DecodeString(photos[0].Base64)
	if err != nil || !bytes.Equal(historyPortrait, portrait) {
		t.Fatalf("历史人像裁剪图与提取结果不一致：equal=%v err=%v", bytes.Equal(historyPortrait, portrait), err)
	}

	row, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "archive-user")
	if err != nil {
		t.Fatal(err)
	}
	if row.DocumentBackCiphertext != nil || row.DocumentFrontCiphertext != nil {
		t.Fatal("档案不应再保存证件正反面密文照片")
	}
	if row.FacePortraitBase64 == nil || *row.FacePortraitBase64 != base64.StdEncoding.EncodeToString(portrait) {
		t.Fatal("档案未按简单 base64 单独保存证件人脸照片")
	}
	archivedPortrait, err := svc.Repos.Profiles.OpenDocumentImage(row)
	if err != nil || !bytes.Equal(archivedPortrait, portrait) {
		t.Fatalf("档案人脸照片缺失或与原图不符：equal=%v err=%v", bytes.Equal(archivedPortrait, portrait), err)
	}
	if bytes.Equal(archivedPortrait, front) || bytes.Equal(archivedPortrait, back) {
		t.Fatal("档案不应保存证件完整照片")
	}
	embedding, err := svc.Repos.Profiles.OpenFaceEmbedding(row)
	if err != nil || len(embedding) != len(g.engine.documentEmbedding) || embedding[0] != g.engine.documentEmbedding[0] {
		t.Fatalf("档案人脸向量缺失或错误：%v %v", embedding, err)
	}
	if row.DocumentFieldsCiphertext != nil {
		t.Fatal("档案不应再保存证件字段 JSON")
	}
	if row.FaceEmbedding == nil {
		t.Fatal("档案人脸向量独立字段缺失")
	}
	var storedEmbedding []float32
	if err := json.Unmarshal([]byte(*row.FaceEmbedding), &storedEmbedding); err != nil || len(storedEmbedding) != len(embedding) || storedEmbedding[0] != embedding[0] {
		t.Fatalf("档案独立人脸向量与提取结果不一致: %v %v", storedEmbedding, err)
	}
	if bytes.Contains([]byte(*row.FaceEmbedding), []byte("full_name")) || bytes.Contains([]byte(*row.FaceEmbedding), []byte("cpf")) ||
		bytes.Contains([]byte(*row.FaceEmbedding), []byte("document_number")) {
		t.Fatalf("人脸向量列不应包含证件字段: %s", *row.FaceEmbedding)
	}
	profilePhotos, err := svc.Repos.Profiles.OpenPhotos(row)
	if err != nil || len(profilePhotos) != 1 || profilePhotos[0].Type != "document_portrait" {
		t.Fatalf("档案照片应只有证件人像裁剪图：%+v %v", profilePhotos, err)
	}

	// 摘要按上传原图算：存的是重新编码后的人像，同图重试判定不受影响。
	if got := row.DocumentDigest; got == nil || *got != domain.DocumentDigest("br_rg", front, back) {
		t.Fatalf("证件摘要未按上传原图计算：%v", got)
	}
}

// TestVerifyAndSaveUseSameArchivedImage 钉住「先压缩再处理」：质检识别的是上传证的归档图，
// 带票据建档复用票据中的识别字段、人像与向量；票据仍按上传原图的摘要校验，换一份文件复用会被拒绝。
func TestVerifyAndSaveUseSameArchivedImage(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	front := archiveTestJPEG(t, 2600, 1950, 98)
	back := archiveTestJPEG(t, 1900, 2600, 98)
	portrait := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x09, 0x08, 0x07}
	g.engine.documentPortrait = portrait
	caller := &domain.AuthenticatedCaller{TenantID: uuid.MustParse(g.cfg.DefaultTenantID)}

	preview, apiErr := svc.PreviewDocument(t.Context(), "br_rg", "BR", front, "image/jpeg", back, "image/jpeg")
	if apiErr != nil || preview.FullName != g.engine.fullName {
		t.Fatalf("preview: %+v %+v", preview, apiErr)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(g.engine.lastPreviewFront)); err != nil || format != "jpeg" || cfg.Width != imageutil.ArchiveMaxSide || cfg.Height != 960 {
		t.Fatalf("预识别收到的不是归档图：%s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}

	verification, apiErr := svc.VerifyDocument(t.Context(), caller, "verify-user", "br_rg", "BR",
		front, "image/jpeg", back, "image/jpeg")
	if apiErr != nil {
		t.Fatalf("verify: %+v", apiErr)
	}
	verifiedFront := append([]byte(nil), g.engine.lastDocumentFront...)
	verifiedBack := append([]byte(nil), g.engine.lastDocumentBack...)
	if bytes.Equal(verifiedFront, front) || bytes.Equal(verifiedBack, back) {
		t.Fatal("质检仍在上传原图上进行")
	}

	verificationID := verification.VerificationID
	if verificationID == "" {
		t.Fatalf("票据 ID 缺失：%+v", verification)
	}
	parsed := uuid.MustParse(verificationID)
	// 票据绑定的是上传原图：换一份文件复用，摘要对不上。
	_, apiErr = svc.SaveDocument(t.Context(), caller, "verify-user", "br_rg", "BR",
		archiveTestJPEG(t, 2500, 1900, 98), "image/jpeg", back, "image/jpeg", &parsed, nil, "", "", false, "")
	if apiErr == nil || apiErr.Code != "IDENTITY_VERIFICATION_INVALID" {
		t.Fatalf("换文件复用票据应被拒绝：%+v", apiErr)
	}

	// 上传同一份原图：建档复用票据，档案保存票据中的人像裁剪图。
	g.engine.documentPortrait = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x0A, 0x0B, 0x0C}
	if _, apiErr = svc.SaveDocument(t.Context(), caller, "verify-user", "br_rg", "BR",
		front, "image/jpeg", back, "image/jpeg", &parsed, nil, "", "", false, ""); apiErr != nil {
		t.Fatalf("save with verification: %+v", apiErr)
	}
	row, err := svc.Repos.Profiles.Find(t.Context(), caller.TenantID, "verify-user")
	if err != nil {
		t.Fatal(err)
	}
	archived, err := svc.Repos.Profiles.OpenDocumentImage(row)
	if err != nil || !bytes.Equal(archived, portrait) {
		t.Fatalf("档案人像裁剪图与票据保存的人像不一致：equal=%v err=%v", bytes.Equal(archived, portrait), err)
	}
	if row.DocumentBackCiphertext != nil {
		t.Fatal("档案不应保存证件背面完整照片")
	}
	if bytes.Equal(verifiedFront, front) || bytes.Equal(verifiedBack, back) {
		t.Fatal("验证样本无效")
	}
}

// decryptHistoryPhotos 解密认证历史里的照片载荷。
func decryptHistoryPhotos(t *testing.T, svc *app.Service, history *infra.IdentityHistoryRow) []domain.FacePhoto {
	t.Helper()
	if history.PhotosEnc == nil {
		return nil
	}
	plain, err := svc.Crypto.Decrypt(history.TenantID, *history.PhotosEnc)
	if err != nil {
		t.Fatalf("解密历史照片失败: %v", err)
	}
	var photos []domain.FacePhoto
	if err := json.Unmarshal([]byte(plain), &photos); err != nil {
		t.Fatalf("解析历史照片失败: %v", err)
	}
	return photos
}

// archiveTestJPEG 按给定质量生成带渐变内容的 JPEG；质量高时重新编码后一定变小。
func archiveTestJPEG(t *testing.T, w, h, quality int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, image.Rect(0, 0, w/4, h/4), image.NewUniform(color.RGBA{R: 220, G: 30, B: 30, A: 255}), image.Point{}, draw.Src)
	for y := h / 4; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(y * 255 / h), G: uint8(x * 255 / w), B: 128, A: 255})
		}
	}
	return encodeTestJPEG(t, img, quality)
}

func encodeTestJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
