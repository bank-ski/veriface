package infra

import (
	"os"
	"strconv"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"veriface/internal/core/face"
	"veriface/internal/domain"
)

// TestLegacyDumpDecryption 对真实 idswyft 档案库抽样验证直连解密链路：
// 字段解密、证件/认证图片解密、引擎重抽嵌入、照片载荷、证件号指纹一致性。
// 仅在设置 UDPAY_LEGACY_VERIFY_URL 与 UDPAY_LEGACY_ENCRYPTION_KEY 时运行；
// 输出只含随机档案/开发者 ID 与统计，不输出任何证件字段内容。
func TestLegacyDumpDecryption(t *testing.T) {
	dsn := os.Getenv("UDPAY_LEGACY_VERIFY_URL")
	encryptionKey := os.Getenv("UDPAY_LEGACY_ENCRYPTION_KEY")
	if dsn == "" || encryptionKey == "" {
		t.Skip("UDPAY_LEGACY_VERIFY_URL / UDPAY_LEGACY_ENCRYPTION_KEY 未设置")
	}
	previousKey := os.Getenv("UDPAY_LEGACY_ENCRYPTION_KEY_PREVIOUS")
	apiKeySecret := os.Getenv("UDPAY_LEGACY_API_KEY_SECRET")
	limit := 20
	if raw := os.Getenv("UDPAY_LEGACY_VERIFY_LIMIT"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	modelDir := os.Getenv("FACE_MODEL_DIR")
	if modelDir == "" {
		modelDir = "../../../models/face"
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("连接档案库失败: %v", err)
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		defer sqlDB.Close()
	}
	faceEngine, err := face.NewEngine(face.DefaultConfig(modelDir))
	if err != nil {
		t.Fatalf("初始化人脸引擎失败（FACE_MODEL_DIR=%s）: %v", modelDir, err)
	}
	defer faceEngine.Close()

	store := NewProfileRepository(db, encryptionKey, previousKey)
	var rows []IdentityProfileRow
	if err := db.Where("passport_ciphertext IS NOT NULL OR certified_face_ciphertext IS NOT NULL OR certified_snapshots_ciphertext IS NOT NULL").
		Order("created_at ASC").Limit(limit).Find(&rows).Error; err != nil {
		t.Fatalf("读取档案失败: %v", err)
	}
	t.Logf("抽样档案数: %d（上限 %d）", len(rows), limit)

	var fieldsFail, documentFail, faceImageFail, photosFail, fingerprintChecked, fingerprintMismatch int
	documentFaceOK := 0
	developers := map[string]int{}
	documentTypes := map[string]int{}
	for i := range rows {
		row := profileToEntity(&rows[i])
		developers[row.DeveloperID.String()]++
		documentType := "unknown"
		if row.DocumentType != nil {
			documentType = *row.DocumentType
		}
		documentTypes[documentType]++
		status := row.Status()

		var fields domain.DocumentFields
		fieldsErr := error(nil)
		if row.DocumentFieldsCiphertext != nil {
			if fields, fieldsErr = store.OpenFields(row); fieldsErr != nil {
				fieldsFail++
			}
		}
		documentMime, documentFace := "", false
		if row.DocumentFrontCiphertext != nil {
			if image, imageErr := store.OpenDocumentImage(row); imageErr != nil {
				documentFail++
			} else if mime, ok := domain.DetectStoredImageMime(image); !ok {
				documentFail++
			} else {
				documentMime = mime
				if embedding, _, embedErr := faceEngine.Extract(image); embedErr == nil && len(embedding) > 0 {
					documentFace = true
					documentFaceOK++
				}
			}
		}
		faceMime := ""
		if row.CertifiedFaceCiphertext != nil {
			if image, imageErr := store.OpenCertifiedFaceImage(row); imageErr != nil {
				faceImageFail++
			} else if mime, ok := domain.DetectStoredImageMime(image); !ok {
				faceImageFail++
			} else if _, _, embedErr := faceEngine.Extract(image); embedErr != nil {
				faceImageFail++
			} else {
				faceMime = mime
			}
		}
		photoCount := 0
		if row.CertifiedFaceCiphertext != nil {
			if photos, photoErr := store.OpenPhotos(row); photoErr != nil {
				photosFail++
			} else {
				photoCount = len(photos)
			}
		}
		fingerprintState := "skipped"
		if apiKeySecret != "" && fieldsErr == nil && row.DocumentNumberFingerprint != nil && *row.DocumentNumberFingerprint != "" {
			if normalized, ok := domain.NormalizeDocumentNumber(fields.DocumentNumber); ok {
				fingerprintChecked++
				if domain.DocumentNumberFingerprint(apiKeySecret, normalized) == *row.DocumentNumberFingerprint {
					fingerprintState = "match"
				} else {
					fingerprintState = "MISMATCH"
					fingerprintMismatch++
				}
			}
		}
		t.Logf("[%d] profile=%s type=%s status=%s fields_ok=%v doc_mime=%s doc_face=%v face_mime=%s photos=%d fingerprint=%s",
			i, row.ID, documentType, status, fieldsErr == nil, documentMime, documentFace, faceMime, photoCount, fingerprintState)
	}
	t.Logf("开发者分布: %v", developers)
	t.Logf("证件类型分布: %v", documentTypes)
	t.Logf("汇总: 字段解密失败=%d 证件图片失败=%d 认证图片失败=%d 照片载荷失败=%d 证件人像可抽取=%d 指纹校验=%d 指纹不一致=%d",
		fieldsFail, documentFail, faceImageFail, photosFail, documentFaceOK, fingerprintChecked, fingerprintMismatch)

	if fieldsFail > 0 {
		t.Errorf("存在字段解密失败：请确认 ENCRYPTION_KEY（必要时补充 ENCRYPTION_KEY_PREVIOUS）")
	}
	if documentFail > 0 {
		t.Errorf("存在证件图片解密/格式失败")
	}
	if faceImageFail > 0 {
		t.Errorf("存在认证照片解密/格式/人脸抽取失败")
	}
	if photosFail > 0 {
		t.Errorf("存在照片载荷解密失败")
	}
	if fingerprintMismatch > 0 {
		t.Errorf("证件号指纹不一致：请确认 API_KEY_SECRET 与档案库一致")
	}
}
