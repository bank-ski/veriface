package udpay

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"

	"github.com/google/uuid"

	"veriface/internal/core/face"
)

// TestArchivePhotoKeepsOriginalWhenNotSmaller 钉住入口压缩的取舍：长边超 1280 缩到 1280、
// JPEG 质量 90，压完确实变小才用归档图；解不开的图原样保留。
func TestArchivePhotoKeepsOriginalWhenNotSmaller(t *testing.T) {
	t.Run("存得很精的大图重新编码后变小：用压缩图并缩到长边上限", func(t *testing.T) {
		source := archiveTestJPEG(t, 2600, 1950, 98)
		got, contentType := archivePhoto(source, "image/jpeg")
		cfg, format, err := image.DecodeConfig(bytes.NewReader(got))
		if err != nil || format != "jpeg" || cfg.Width != face.ArchiveMaxSide || cfg.Height != 960 {
			t.Fatalf("归档图 = %s %dx%d %v，want jpeg %dx960", format, cfg.Width, cfg.Height, err, face.ArchiveMaxSide)
		}
		if bytes.Equal(got, source) || len(got) >= len(source) {
			t.Fatalf("存得很精的图应被重新编码且变小：same=%v %d -> %d 字节", bytes.Equal(got, source), len(source), len(got))
		}
		if contentType != "image/jpeg" {
			t.Fatalf("contentType = %s，want image/jpeg", contentType)
		}
	})

	t.Run("本来就压得很狠的小图：保留原图", func(t *testing.T) {
		source := archiveTestJPEG(t, 640, 480, 40)
		got, contentType := archivePhoto(source, "image/jpeg")
		if !bytes.Equal(got, source) || contentType != "image/jpeg" {
			t.Fatalf("没有变小的图应原样保留：same=%v contentType=%s %d -> %d 字节", bytes.Equal(got, source), contentType, len(source), len(got))
		}
	})

	t.Run("压不下来的大图：缩到长边上限", func(t *testing.T) {
		source := archiveNoiseJPEG(t, 3200, 2400)
		got, _ := archivePhoto(source, "image/jpeg")
		cfg, format, err := image.DecodeConfig(bytes.NewReader(got))
		if err != nil || format != "jpeg" || cfg.Width != face.ArchiveMaxSide || cfg.Height != 960 {
			t.Fatalf("归档图 = %s %dx%d %v，want jpeg %dx960", format, cfg.Width, cfg.Height, err, face.ArchiveMaxSide)
		}
	})

	t.Run("解不开的图：保留原图", func(t *testing.T) {
		source := pngBytes()
		got, contentType := archivePhoto(source, "image/png")
		if !bytes.Equal(got, source) || contentType != "image/png" {
			t.Fatalf("解不开的图应原样保留：same=%v contentType=%s", bytes.Equal(got, source), contentType)
		}
	})
}

// TestSaveDocumentStoresArchivedImages 钉住建档的存储规格：档案与历史里的证件图都是归档规格——
// 长边超 1280 缩到 1280、JPEG 质量 90；正面在两处是同一份字节；
// 解不开的图片原样保存，不阻断建档；证件摘要仍按上传原图算。
func TestSaveDocumentStoresArchivedImages(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	front := archiveTestJPEG(t, 2600, 1950, 98)
	back := pngBytes()
	caller := &AuthenticatedCaller{TenantID: uuid.MustParse(g.server.Config.DefaultTenantID)}
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "archive-user", "br_rg",
		front, "image/jpeg", back, "image/png", nil, nil, "", ""); apiErr != nil {
		t.Fatalf("save document: %+v", apiErr)
	}

	var history IdentityHistory
	if err := g.db.Where("user_id = ?", "archive-user").Take(&history).Error; err != nil {
		t.Fatal(err)
	}
	photos := svc.decryptPhotos(history.TenantID, history.PhotosEnc)
	if len(photos) != 2 {
		t.Fatalf("历史照片数量 = %d，want 2", len(photos))
	}

	// 档案里的证件正面：长边 1280 的 JPEG，字节已重新编码，与历史副本是同一份。
	row, err := svc.Profiles.Find(t.Context(), caller.TenantID, "archive-user")
	if err != nil {
		t.Fatal(err)
	}
	document, err := svc.Profiles.OpenDocumentImage(row)
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(document))
	if err != nil || format != "jpeg" || cfg.Width != face.ArchiveMaxSide || cfg.Height != 960 {
		t.Fatalf("档案正面 = %s %dx%d %v，want jpeg %dx960", format, cfg.Width, cfg.Height, err, face.ArchiveMaxSide)
	}
	if bytes.Equal(document, front) || len(document) >= len(front) {
		t.Fatalf("档案正面应是被重新编码且变小的图：same=%v %d -> %d 字节", bytes.Equal(document, front), len(front), len(document))
	}
	historyFront, err := base64.StdEncoding.DecodeString(photos[0].Base64)
	if err != nil || !bytes.Equal(historyFront, document) || photos[0].MimeType != "image/jpeg" {
		t.Fatalf("历史正面与档案正面不一致：equal=%v mime=%s err=%v", bytes.Equal(historyFront, document), photos[0].MimeType, err)
	}

	// 档案里的证件背面（生产代码不读取，这里直接解密）：残缺的 PNG 解不开，原样保存。
	if row.DocumentBackCiphertext == nil {
		t.Fatal("档案背面缺失")
	}
	archiveBack, err := OpenIDSWValue(*row.DocumentBackCiphertext, svc.Profiles.OpenKeys,
		IDSWScope(row.DeveloperID, row.ID, "document-back"))
	if err != nil || !bytes.Equal(archiveBack, back) {
		t.Fatalf("档案背面未按原图保存：equal=%v err=%v", bytes.Equal(archiveBack, back), err)
	}
	storedBack, err := base64.StdEncoding.DecodeString(photos[1].Base64)
	if err != nil || !bytes.Equal(storedBack, back) || photos[1].MimeType != "image/png" {
		t.Fatalf("历史背面未按原图归档：equal=%v mime=%s err=%v", bytes.Equal(storedBack, back), photos[1].MimeType, err)
	}

	// 摘要按上传原图算：存的是重新编码后的图，同图重试判定不受影响。
	if got := row.PassportDigest; got == nil || *got != IdswyftDocumentDigest("br_rg", front, back) {
		t.Fatalf("证件摘要未按上传原图计算：%v", got)
	}

	// 压不下来的大图才缩小：竖图按高度封顶，档案与历史一致。换一个证件号，避免被全局查重拦下。
	g.engine.docNumber = "987.654.321-0"
	tallBack := archiveNoiseJPEG(t, 1900, 2600)
	if _, apiErr := svc.SaveDocument(t.Context(), caller, "archive-user-2", "br_rg",
		front, "image/jpeg", tallBack, "image/jpeg", nil, nil, "", ""); apiErr != nil {
		t.Fatalf("save document: %+v", apiErr)
	}
	row2, err := svc.Profiles.Find(t.Context(), caller.TenantID, "archive-user-2")
	if err != nil || row2.DocumentBackCiphertext == nil {
		t.Fatalf("档案背面缺失：%v", err)
	}
	archiveBack2, err := OpenIDSWValue(*row2.DocumentBackCiphertext, svc.Profiles.OpenKeys,
		IDSWScope(row2.DeveloperID, row2.ID, "document-back"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(archiveBack2)); err != nil || format != "jpeg" || cfg.Width != 935 || cfg.Height != face.ArchiveMaxSide {
		t.Fatalf("档案背面 = %s %dx%d %v，want jpeg 935x%d", format, cfg.Width, cfg.Height, err, face.ArchiveMaxSide)
	}
	var history2 IdentityHistory
	if err := g.db.Where("user_id = ?", "archive-user-2").Take(&history2).Error; err != nil {
		t.Fatal(err)
	}
	photos2 := svc.decryptPhotos(history2.TenantID, history2.PhotosEnc)
	historyBack2, err := base64.StdEncoding.DecodeString(photos2[1].Base64)
	if err != nil || !bytes.Equal(historyBack2, archiveBack2) || photos2[1].MimeType != "image/jpeg" {
		t.Fatalf("历史背面与档案背面不一致：equal=%v mime=%s err=%v", bytes.Equal(historyBack2, archiveBack2), photos2[1].MimeType, err)
	}
}

// TestVerifyAndSaveUseSameArchivedImage 钉住「先压缩再处理」：质检识别的是归档图，带票据建档存进档案的
// 与它是同一份字节；票据仍按上传原图的摘要校验，换一份文件复用会被拒绝。
func TestVerifyAndSaveUseSameArchivedImage(t *testing.T) {
	g := newIntegration(t)
	svc := g.server.Service
	front := archiveTestJPEG(t, 2600, 1950, 98)
	back := archiveTestJPEG(t, 1900, 2600, 98)
	caller := &AuthenticatedCaller{TenantID: uuid.MustParse(g.server.Config.DefaultTenantID)}

	preview, apiErr := svc.PreviewDocument(t.Context(), "br_rg", front, "image/jpeg", back, "image/jpeg")
	if apiErr != nil || preview["full_name"] != g.engine.fullName {
		t.Fatalf("preview: %+v %+v", preview, apiErr)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(g.engine.lastPreviewFront)); err != nil || format != "jpeg" || cfg.Width != face.ArchiveMaxSide || cfg.Height != 960 {
		t.Fatalf("预识别收到的不是归档图：%s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}

	verification, apiErr := svc.VerifyDocument(t.Context(), caller, "verify-user", "br_rg",
		front, "image/jpeg", back, "image/jpeg")
	if apiErr != nil {
		t.Fatalf("verify: %+v", apiErr)
	}
	verifiedFront := append([]byte(nil), g.engine.lastDocumentFront...)
	verifiedBack := append([]byte(nil), g.engine.lastDocumentBack...)
	if bytes.Equal(verifiedFront, front) || bytes.Equal(verifiedBack, back) {
		t.Fatal("质检仍在上传原图上进行")
	}

	verificationID, ok := verification["verification_id"].(string)
	if !ok {
		t.Fatalf("票据 ID 缺失：%+v", verification)
	}
	parsed := uuid.MustParse(verificationID)
	// 票据绑定的是上传原图：换一份文件复用，摘要对不上。
	_, apiErr = svc.SaveDocument(t.Context(), caller, "verify-user", "br_rg",
		archiveTestJPEG(t, 2500, 1900, 98), "image/jpeg", back, "image/jpeg", &parsed, nil, "", "")
	if apiErr == nil || apiErr.Code != "IDENTITY_VERIFICATION_INVALID" {
		t.Fatalf("换文件复用票据应被拒绝：%+v", apiErr)
	}

	// 上传同一份原图：建档复用票据，存进档案的图与质检处理的逐字节相同。
	if _, apiErr = svc.SaveDocument(t.Context(), caller, "verify-user", "br_rg",
		front, "image/jpeg", back, "image/jpeg", &parsed, nil, "", ""); apiErr != nil {
		t.Fatalf("save with verification: %+v", apiErr)
	}
	row, err := svc.Profiles.Find(t.Context(), caller.TenantID, "verify-user")
	if err != nil {
		t.Fatal(err)
	}
	document, err := svc.Profiles.OpenDocumentImage(row)
	if err != nil || !bytes.Equal(document, verifiedFront) {
		t.Fatalf("档案图与质检处理的图不一致：equal=%v err=%v", bytes.Equal(document, verifiedFront), err)
	}
	archiveBack, err := OpenIDSWValue(*row.DocumentBackCiphertext, svc.Profiles.OpenKeys,
		IDSWScope(row.DeveloperID, row.ID, "document-back"))
	if err != nil || !bytes.Equal(archiveBack, verifiedBack) {
		t.Fatalf("档案背面与质检处理的图不一致：equal=%v err=%v", bytes.Equal(archiveBack, verifiedBack), err)
	}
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

// archiveNoiseJPEG 生成逐像素不同的噪点图：重新编码后体积压不下来，用来触发大图的缩小兜底。
func archiveNoiseJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(0x9E3779B9)
	for i := 0; i+3 < len(img.Pix); i += 4 {
		seed = seed*1664525 + 1013904223
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(seed>>24), byte(seed>>16), byte(seed>>8), 255
	}
	return encodeTestJPEG(t, img, 98)
}

func encodeTestJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
