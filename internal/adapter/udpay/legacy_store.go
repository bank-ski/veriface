package udpay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// LegacyProfiles 是 idswyft 档案表的直连存储：原地读写 public.identity_profiles，
// 加密沿用 IDSW 信封（ENCRYPTION_KEY），使 udpay 与 idswyft 双方可互读同一份档案。
type LegacyProfiles struct {
	DB           *gorm.DB
	SealKey      string   // ENCRYPTION_KEY：新写入
	OpenKeys     []string // ENCRYPTION_KEY + ENCRYPTION_KEY_PREVIOUS：读取
	APIKeySecret string   // API_KEY_SECRET：证件号指纹口径
}

// NewLegacyProfiles 装配直连档案存储。
func NewLegacyProfiles(db *gorm.DB, encryptionKey, encryptionKeyPrevious, apiKeySecret string) *LegacyProfiles {
	keys := make([]string, 0, 2)
	if strings.TrimSpace(encryptionKey) != "" {
		keys = append(keys, encryptionKey)
	}
	if strings.TrimSpace(encryptionKeyPrevious) != "" {
		keys = append(keys, encryptionKeyPrevious)
	}
	return &LegacyProfiles{DB: db, SealKey: encryptionKey, OpenKeys: keys, APIKeySecret: apiKeySecret}
}

// Find 按 developer_id + user_id 读取档案；不存在返回 gorm.ErrRecordNotFound。
func (s *LegacyProfiles) Find(ctx context.Context, developerID uuid.UUID, userID string) (*LegacyIdentityRow, error) {
	var row LegacyIdentityRow
	err := s.DB.WithContext(ctx).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByID 按档案 ID 读取（会话校验使用）。
func (s *LegacyProfiles) FindByID(ctx context.Context, developerID, profileID uuid.UUID) (*LegacyIdentityRow, error) {
	var row LegacyIdentityRow
	err := s.DB.WithContext(ctx).
		Where("id = ? AND developer_id = ?", profileID, developerID).
		Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FindByFingerprint 按证件号指纹查重（idswyft 为全平台唯一）。
func (s *LegacyProfiles) FindByFingerprint(ctx context.Context, fingerprint string) (*LegacyIdentityRow, error) {
	var row LegacyIdentityRow
	err := s.DB.WithContext(ctx).
		Where("document_number_fingerprint = ?", fingerprint).
		Take(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Ensure 在会话前确保空档案存在（idswyft profileForEnrollment 语义）；profileID 非空时用作档案 ID。
func (s *LegacyProfiles) Ensure(ctx context.Context, developerID uuid.UUID, userID string, profileID *uuid.UUID) (*LegacyIdentityRow, error) {
	row, err := s.Find(ctx, developerID, userID)
	if err == nil {
		return row, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now().UTC()
	id := uuid.New()
	if profileID != nil && *profileID != uuid.Nil {
		id = *profileID
	}
	created := LegacyIdentityRow{
		ID: id, DeveloperID: developerID, ExternalUserID: userID,
		LifecycleRevision: strPtr(IdswyftInitialRevision), CreatedAt: now,
	}
	// 插入空档案：document_type 在 idswyft 表有默认值 'passport'，必须显式置 NULL，
	// 否则触发 identity_profiles_document_binding_check。
	insert := map[string]any{
		"id": created.ID, "developer_id": developerID, "external_user_id": userID,
		"lifecycle_revision": IdswyftInitialRevision, "created_at": now,
		"document_type": nil, "passport_digest": nil, "passport_ciphertext": nil,
		"passport_fields_ciphertext": nil, "document_back_ciphertext": nil,
		"document_number_fingerprint": nil, "certified_face_ciphertext": nil,
		"certified_snapshots_ciphertext": nil, "authenticated_at": nil,
	}
	if createErr := s.DB.WithContext(ctx).Model(&LegacyIdentityRow{}).Create(insert).Error; createErr != nil {
		// 并发建档：回读已存在行。
		if again, findErr := s.Find(ctx, developerID, userID); findErr == nil {
			return again, nil
		} else if !isDBNotFound(findErr) {
			slog.Error("创建身份档案后回读失败", "err", findErr, "user_id", userID)
		}
		slog.Error("创建身份档案失败", "err", createErr, "user_id", userID)
		return nil, createErr
	}
	return &created, nil
}

// LegacyDocumentBinding 是绑定证件时的写入载荷。
type LegacyDocumentBinding struct {
	DocumentType string
	Front        []byte
	Back         []byte
	Digest       string
	Fingerprint  string
	Fields       DocumentFields
}

// BindDocument 写入证件绑定并轮换生命周期版本；证件号指纹唯一冲突映射为已录入。
func (s *LegacyProfiles) BindDocument(ctx context.Context, row *LegacyIdentityRow, binding LegacyDocumentBinding) (*LegacyIdentityRow, *APIError) {
	frontEnc, err := SealIDSWValue(s.SealKey, IDSWScope(row.DeveloperID, row.ID, "passport"), binding.Front)
	if err != nil {
		slog.Error("加密证件正面存档图失败", "err", err, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	var backEnc *string
	if len(binding.Back) > 0 {
		sealed, sealErr := SealIDSWValue(s.SealKey, IDSWScope(row.DeveloperID, row.ID, "document-back"), binding.Back)
		if sealErr != nil {
			slog.Error("加密证件背面存档图失败", "err", sealErr, "user_id", row.ExternalUserID)
			return nil, NewError("IDENTITY_UNAVAILABLE")
		}
		backEnc = &sealed
	}
	fieldsJSON, err := json.Marshal(map[string]any{
		"document_type": binding.DocumentType, "full_name": binding.Fields.FullName,
		"document_number": binding.Fields.DocumentNumber, "number_source": "ocr",
		"cpf": binding.Fields.CPF,
	})
	if err != nil {
		slog.Error("序列化证件字段失败", "err", err, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	fieldsEnc, err := SealIDSWValue(s.SealKey, IDSWScope(row.DeveloperID, row.ID, "fields"), fieldsJSON)
	if err != nil {
		slog.Error("加密证件字段失败", "err", err, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}

	// 护照/外国身份证未识别到号码时不写空串，唯一索引与 CHECK 约束只接受 NULL 或合法指纹。
	var fingerprint *string
	if binding.Fingerprint != "" {
		fingerprint = &binding.Fingerprint
	}
	revision := uuid.NewString()
	updates := map[string]any{
		"document_type": binding.DocumentType, "passport_digest": binding.Digest,
		"passport_ciphertext": frontEnc, "document_back_ciphertext": backEnc,
		"passport_fields_ciphertext":  fieldsEnc,
		"document_number_fingerprint": fingerprint,
		"lifecycle_revision":          revision,
	}
	result := s.DB.WithContext(ctx).Model(&LegacyIdentityRow{}).
		Where("id = ? AND developer_id = ? AND lifecycle_revision = ?", row.ID, row.DeveloperID, legacyRevision(row)).
		Updates(updates)
	if result.Error != nil {
		if isFingerprintConflict(result.Error) {
			return nil, NewError("IDENTITY_DOCUMENT_ALREADY_RECORDED")
		}
		slog.Error("写回证件绑定失败", "err", result.Error, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return nil, NewError("IDENTITY_CHANGED")
	}
	row.DocumentType = &binding.DocumentType
	row.PassportDigest = &binding.Digest
	row.PassportCiphertext = &frontEnc
	row.PassportFieldsCiphertext = &fieldsEnc
	row.DocumentNumberFingerprint = fingerprint
	row.LifecycleRevision = &revision
	if backEnc != nil {
		row.DocumentBackCiphertext = backEnc
	}
	return row, nil
}

// LegacySnapshotFrame 是认证通过时落库的单帧抓拍。
type LegacySnapshotFrame struct {
	Phase       string
	Timestamp   int64
	ImageBase64 string
}

// Certify 写入认证人脸与三相抓拍，并要求生命周期版本与未认证状态同时匹配（CAS）。
func (s *LegacyProfiles) Certify(ctx context.Context, row *LegacyIdentityRow,
	faceImage []byte, snapshots []LegacySnapshotFrame) (*LegacyIdentityRow, *APIError) {
	if len(snapshots) != 3 {
		return nil, NewError("IDENTITY_CAPTURE_FACE_INCONSISTENT")
	}
	faceEnc, err := SealIDSWValue(s.SealKey, IDSWScope(row.DeveloperID, row.ID, "face"), faceImage)
	if err != nil {
		slog.Error("加密认证人脸参考照失败", "err", err, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	payload := map[string]any{
		"version": 1,
		"snapshots": []map[string]any{
			{"phase": snapshots[0].Phase, "timestamp": snapshots[0].Timestamp, "image_base64": snapshots[0].ImageBase64},
			{"phase": snapshots[1].Phase, "timestamp": snapshots[1].Timestamp, "image_base64": snapshots[1].ImageBase64},
			{"phase": snapshots[2].Phase, "timestamp": snapshots[2].Timestamp, "image_base64": snapshots[2].ImageBase64},
		},
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		slog.Error("序列化认证抓拍载荷失败", "err", err, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	snapshotsEnc, err := SealIDSWValue(s.SealKey, IDSWScope(row.DeveloperID, row.ID, "snapshots"), payloadJSON)
	if err != nil {
		slog.Error("加密认证抓拍载荷失败", "err", err, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	now := time.Now().UTC()
	revision := uuid.NewString()
	result := s.DB.WithContext(ctx).Model(&LegacyIdentityRow{}).
		Where("id = ? AND developer_id = ? AND lifecycle_revision = ? AND authenticated_at IS NULL",
			row.ID, row.DeveloperID, legacyRevision(row)).
		Updates(map[string]any{
			"certified_face_ciphertext":      faceEnc,
			"certified_snapshots_ciphertext": snapshotsEnc,
			"authenticated_at":               now,
			"lifecycle_revision":             revision,
		})
	if result.Error != nil {
		slog.Error("写入认证人脸与抓拍失败", "err", result.Error, "user_id", row.ExternalUserID)
		return nil, NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return nil, NewError("IDENTITY_CHANGED")
	}
	row.CertifiedFaceCiphertext = &faceEnc
	row.CertifiedSnapshotsCiphertext = &snapshotsEnc
	row.AuthenticatedAt = &now
	row.LifecycleRevision = &revision
	return row, nil
}

// UnlinkDocument 清空证件绑定并轮换版本（保留人脸绑定）。
func (s *LegacyProfiles) UnlinkDocument(ctx context.Context, developerID uuid.UUID, userID string) *APIError {
	result := s.DB.WithContext(ctx).Model(&LegacyIdentityRow{}).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Updates(map[string]any{
			"document_type": nil, "passport_digest": nil, "passport_ciphertext": nil,
			"passport_fields_ciphertext": nil, "document_back_ciphertext": nil,
			"document_number_fingerprint": nil, "lifecycle_revision": uuid.NewString(),
		})
	if result.Error != nil {
		slog.Error("解除证件绑定失败", "err", result.Error, "user_id", userID)
		return NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return NewError("IDENTITY_NOT_FOUND")
	}
	return nil
}

// UnlinkFace 清空人脸绑定并轮换版本（保留证件绑定）。
func (s *LegacyProfiles) UnlinkFace(ctx context.Context, developerID uuid.UUID, userID string) *APIError {
	result := s.DB.WithContext(ctx).Model(&LegacyIdentityRow{}).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Updates(map[string]any{
			"certified_face_ciphertext": nil, "certified_snapshots_ciphertext": nil,
			"authenticated_at": nil, "lifecycle_revision": uuid.NewString(),
		})
	if result.Error != nil {
		slog.Error("解除人脸绑定失败", "err", result.Error, "user_id", userID)
		return NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return NewError("IDENTITY_NOT_FOUND")
	}
	return nil
}

// Delete 物理删除档案（墓碑由 idswyft 触发器写入）。
// 带 expectedProfileID 时只允许删除未认证且仍是初始版本的档案，否则 412。
func (s *LegacyProfiles) Delete(ctx context.Context, developerID uuid.UUID, userID string, expectedProfileID *uuid.UUID, expectedRevision *string) *APIError {
	query := s.DB.WithContext(ctx).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID)
	if expectedProfileID != nil {
		// 指定 revision 时允许删除本次 enroll 刚绑定的档案；未指定时保留旧的“仅删除初始档案”语义。
		revision := IdswyftInitialRevision
		if expectedRevision != nil {
			revision = *expectedRevision
		}
		result := query.
			Where("id = ? AND authenticated_at IS NULL AND lifecycle_revision = ?", *expectedProfileID, revision).
			Delete(&LegacyIdentityRow{})
		if result.Error != nil {
			slog.Error("按档案 ID 删除身份档案失败", "err", result.Error, "user_id", userID)
			return NewError("IDENTITY_UNAVAILABLE")
		}
		if result.RowsAffected == 0 {
			var count int64
			if countErr := s.DB.WithContext(ctx).Model(&LegacyIdentityRow{}).
				Where("developer_id = ? AND external_user_id = ?", developerID, userID).
				Count(&count).Error; countErr != nil {
				slog.Error("回读身份档案删除结果失败", "err", countErr, "user_id", userID)
				return NewError("IDENTITY_UNAVAILABLE")
			}
			if count > 0 {
				return NewError("IDENTITY_CHANGED")
			}
		}
		return nil
	}
	if err := query.Delete(&LegacyIdentityRow{}).Error; err != nil {
		slog.Error("删除身份档案失败", "err", err, "user_id", userID)
		return NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
}

// OpenFields 解密档案字段 JSON 并映射为对外的证件字段。
func (s *LegacyProfiles) OpenFields(row *LegacyIdentityRow) (DocumentFields, error) {
	if row.PassportFieldsCiphertext == nil {
		return DocumentFields{}, fmt.Errorf("证件字段缺失")
	}
	plain, err := OpenIDSWValue(*row.PassportFieldsCiphertext, s.OpenKeys,
		IDSWScope(row.DeveloperID, row.ID, "fields"))
	if err != nil {
		return DocumentFields{}, err
	}
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		return DocumentFields{}, err
	}
	pick := func(key string) string {
		if value, ok := payload[key].(string); ok {
			return value
		}
		return ""
	}
	return DocumentFields{
		FullName:       pick("full_name"),
		DocumentNumber: pick("document_number"),
		CPF:            pick("cpf"),
	}, nil
}

// OpenDocumentImage 解密证件正面存档图（认证比对参考）。新建档的图已缩小到归档规格，
// 旧档案仍是原图，两条读取路径相同。
func (s *LegacyProfiles) OpenDocumentImage(row *LegacyIdentityRow) ([]byte, error) {
	if row.PassportCiphertext == nil {
		return nil, fmt.Errorf("证件图片缺失")
	}
	return OpenIDSWValue(*row.PassportCiphertext, s.OpenKeys,
		IDSWScope(row.DeveloperID, row.ID, "passport"))
}

// OpenCertifiedFaceImage 解密认证参考照（verify 模式比对使用）。
func (s *LegacyProfiles) OpenCertifiedFaceImage(row *LegacyIdentityRow) ([]byte, error) {
	if row.CertifiedFaceCiphertext == nil {
		return nil, fmt.Errorf("认证人脸缺失")
	}
	return OpenIDSWValue(*row.CertifiedFaceCiphertext, s.OpenKeys,
		IDSWScope(row.DeveloperID, row.ID, "face"))
}

// OpenPhotos 解密认证参考照与三相抓拍，返回与 udpay 契约一致的照片列表。
func (s *LegacyProfiles) OpenPhotos(row *LegacyIdentityRow) ([]FacePhoto, error) {
	if row.CertifiedFaceCiphertext == nil {
		return []FacePhoto{}, nil
	}
	reference, err := s.OpenCertifiedFaceImage(row)
	if err != nil {
		return nil, err
	}
	referenceMime, ok := DetectStoredImageMime(reference)
	if !ok {
		return nil, fmt.Errorf("认证照片格式非法")
	}
	referenceTime := row.CreatedAt
	if row.AuthenticatedAt != nil {
		referenceTime = *row.AuthenticatedAt
	}
	photos := []FacePhoto{{
		Type: "reference", MimeType: referenceMime,
		Timestamp: referenceTime.UTC().UnixMilli(), Base64: base64Std(reference),
	}}
	if row.CertifiedSnapshotsCiphertext == nil {
		return photos, nil
	}
	plain, err := OpenIDSWValue(*row.CertifiedSnapshotsCiphertext, s.OpenKeys,
		IDSWScope(row.DeveloperID, row.ID, "snapshots"))
	if err != nil {
		return nil, err
	}
	var payload LegacySnapshotPayload
	if err := json.Unmarshal(plain, &payload); err != nil || payload.Version != 1 || len(payload.Snapshots) != 3 {
		return nil, fmt.Errorf("抓拍载荷非法")
	}
	phases := []string{"turn_start", "turn_peak", "turn_return"}
	for i, snapshot := range payload.Snapshots {
		if snapshot.Phase != phases[i] {
			return nil, fmt.Errorf("抓拍相位顺序非法")
		}
		photos = append(photos, FacePhoto{
			Type: snapshot.Phase, MimeType: "image/jpeg",
			Timestamp: int64(snapshot.Timestamp), Base64: snapshot.ImageBase64,
		})
	}
	return photos, nil
}

// LegacyProfileStatus 按 idswyft 口径从行状态推导聚合状态。
func LegacyProfileStatus(row *LegacyIdentityRow) string {
	if row.AuthenticatedAt != nil {
		return "verified"
	}
	if row.PassportDigest == nil {
		return "empty"
	}
	if row.DocumentType != nil && *row.DocumentType != "passport" {
		return "document_saved"
	}
	return "passport_saved"
}

// legacyRevision 返回行的生命周期版本（空值按初始版本处理）。
func legacyRevision(row *LegacyIdentityRow) string {
	if row.LifecycleRevision == nil || strings.TrimSpace(*row.LifecycleRevision) == "" {
		return IdswyftInitialRevision
	}
	return *row.LifecycleRevision
}

// isFingerprintConflict 识别证件号指纹唯一索引冲突。
func isFingerprintConflict(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "duplicate key") &&
		strings.Contains(err.Error(), "identity_profiles_document_number_unique")
}
