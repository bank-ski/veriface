package infra

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"veriface/internal/domain"
)

// ProfileRepository 是 idswyft 档案表的直连存储：原地读写 public.identity_profiles，
// 加密沿用 IDSW 信封（ENCRYPTION_KEY），使 udpay 与 idswyft 双方可互读同一份档案。
type ProfileRepository struct {
	db       *gorm.DB
	sealKey  string   // ENCRYPTION_KEY：新写入
	openKeys []string // ENCRYPTION_KEY + ENCRYPTION_KEY_PREVIOUS：读取
}

// NewProfileRepository 装配直连档案仓储。
func NewProfileRepository(db *gorm.DB, encryptionKey, encryptionKeyPrevious string) *ProfileRepository {
	keys := make([]string, 0, 2)
	if strings.TrimSpace(encryptionKey) != "" {
		keys = append(keys, encryptionKey)
	}
	if strings.TrimSpace(encryptionKeyPrevious) != "" {
		keys = append(keys, encryptionKeyPrevious)
	}
	return &ProfileRepository{db: db, sealKey: encryptionKey, openKeys: keys}
}

// WithDB 返回绑定到指定连接的副本（事务内使用）。
func (r *ProfileRepository) WithDB(db *gorm.DB) *ProfileRepository {
	return &ProfileRepository{db: db, sealKey: r.sealKey, openKeys: r.openKeys}
}

// Find 按 developer_id + user_id 读取档案；不存在返回 domain.ErrNotFound。
func (r *ProfileRepository) Find(ctx context.Context, developerID uuid.UUID, userID string) (*domain.IdentityProfile, error) {
	var row IdentityProfileRow
	err := r.db.WithContext(ctx).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return profileToEntity(&row), nil
}

// FindByID 按档案 ID 读取（会话校验使用）。
func (r *ProfileRepository) FindByID(ctx context.Context, developerID, profileID uuid.UUID) (*domain.IdentityProfile, error) {
	var row IdentityProfileRow
	err := r.db.WithContext(ctx).
		Where("id = ? AND developer_id = ?", profileID, developerID).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return profileToEntity(&row), nil
}

// FindByFingerprint 按证件号指纹查重（idswyft 为全平台唯一）。
func (r *ProfileRepository) FindByFingerprint(ctx context.Context, fingerprint string) (*domain.IdentityProfile, error) {
	var row IdentityProfileRow
	err := r.db.WithContext(ctx).
		Where("document_number_fingerprint = ?", fingerprint).
		Take(&row).Error
	if err != nil {
		return nil, notFoundOr(err)
	}
	return profileToEntity(&row), nil
}

// Ensure 在会话前确保空档案存在（idswyft profileForEnrollment 语义）；profileID 非空时用作档案 ID。
func (r *ProfileRepository) Ensure(ctx context.Context, developerID uuid.UUID, userID string, profileID *uuid.UUID) (*domain.IdentityProfile, error) {
	row, err := r.Find(ctx, developerID, userID)
	if err == nil {
		return row, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	now := time.Now().UTC()
	id := uuid.New()
	if profileID != nil && *profileID != uuid.Nil {
		id = *profileID
	}
	created := IdentityProfileRow{
		ID: id, DeveloperID: developerID, ExternalUserID: userID,
		LifecycleRevision: strPtr(domain.InitialProfileRevision), CreatedAt: now,
	}
	// 插入空档案：document_type 在 idswyft 表有默认值 'passport'，必须显式置 NULL，
	// 否则触发 identity_profiles_document_binding_check。
	insert := map[string]any{
		"id": created.ID, "developer_id": developerID, "external_user_id": userID,
		"lifecycle_revision": domain.InitialProfileRevision, "created_at": now,
		"document_type": nil, "passport_digest": nil, "passport_ciphertext": nil,
		"passport_fields_ciphertext": nil, "face_portrait_base64": nil,
		"face_embedding":           nil,
		"document_back_ciphertext": nil, "document_number_fingerprint": nil,
		"certified_face_ciphertext":      nil,
		"certified_snapshots_ciphertext": nil, "authenticated_at": nil,
	}
	if createErr := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).Create(insert).Error; createErr != nil {
		// 并发建档：回读已存在行。
		if again, findErr := r.Find(ctx, developerID, userID); findErr == nil {
			return again, nil
		} else if !errors.Is(findErr, domain.ErrNotFound) {
			slog.Error("创建身份档案后回读失败", "err", findErr, "user_id", userID)
		}
		slog.Error("创建身份档案失败", "err", createErr, "user_id", userID)
		return nil, createErr
	}
	return profileToEntity(&created), nil
}

// BindDocument 写入证件绑定并轮换生命周期版本；档案只保存证件提取的人脸照片
// （face_portrait_base64，简单 base64）与人脸向量（face_embedding，明文 JSON 数组），
// 不再保存证件字段 JSON、证件正面密文、证件正反面完整照片。人像或向量为空时写 NULL
// （人工审核无人像兜底建档）；证件号指纹唯一冲突映射为已录入。
func (r *ProfileRepository) BindDocument(ctx context.Context, row *domain.IdentityProfile, binding domain.DocumentBinding) (*domain.IdentityProfile, error) {
	var portraitBase64 *string
	var portraitValue any
	if len(binding.Portrait) > 0 {
		value := base64Std(binding.Portrait)
		portraitBase64 = &value
		portraitValue = value
	}
	var embeddingText *string
	var embeddingValue any
	if len(binding.Embedding) > 0 {
		embeddingJSON, err := json.Marshal(binding.Embedding)
		if err != nil {
			slog.Error("序列化人脸向量失败", "err", err, "user_id", row.ExternalUserID)
			return nil, domain.NewError("IDENTITY_UNAVAILABLE")
		}
		value := string(embeddingJSON)
		embeddingText = &value
		embeddingValue = value
	}

	// 护照/外国身份证未识别到号码时不写空串，唯一索引与 CHECK 约束只接受 NULL 或合法指纹。
	var fingerprint *string
	if binding.Fingerprint != "" {
		fingerprint = &binding.Fingerprint
	}
	revision := uuid.NewString()
	updates := map[string]any{
		"document_type": binding.DocumentType, "passport_digest": binding.Digest,
		"passport_ciphertext": nil, "document_back_ciphertext": nil,
		"passport_fields_ciphertext": nil, "face_portrait_base64": portraitValue,
		"face_embedding":              embeddingValue,
		"document_number_fingerprint": fingerprint,
		"lifecycle_revision":          revision,
	}
	result := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).
		Where("id = ? AND developer_id = ? AND lifecycle_revision = ?", row.ID, row.DeveloperID, row.Revision()).
		Updates(updates)
	if result.Error != nil {
		if isFingerprintConflict(result.Error) {
			return nil, domain.NewError("IDENTITY_DOCUMENT_ALREADY_RECORDED")
		}
		slog.Error("写回证件绑定失败", "err", result.Error, "user_id", row.ExternalUserID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return nil, domain.NewError("IDENTITY_CHANGED")
	}
	row.DocumentType = &binding.DocumentType
	row.DocumentDigest = &binding.Digest
	row.DocumentFrontCiphertext = nil
	row.DocumentBackCiphertext = nil
	row.DocumentFieldsCiphertext = nil
	row.FacePortraitBase64 = portraitBase64
	row.FaceEmbedding = embeddingText
	row.DocumentNumberFingerprint = fingerprint
	row.LifecycleRevision = &revision
	return row, nil
}

// Certify 完成人脸认证绑定，要求生命周期版本与未认证状态同时匹配（CAS）。
// 新档案只记录认证状态，不再保存认证自拍与三相抓拍；旧档案沿用原有照片存储。
func (r *ProfileRepository) Certify(ctx context.Context, row *domain.IdentityProfile,
	faceImage []byte, snapshots [3]domain.SnapshotFrame) (*domain.IdentityProfile, error) {
	hasEmbedding := false
	if embedding, err := r.OpenFaceEmbedding(row); err == nil && len(embedding) > 0 {
		hasEmbedding = true
	}
	if hasEmbedding {
		now := time.Now().UTC()
		revision := uuid.NewString()
		result := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).
			Where("id = ? AND developer_id = ? AND lifecycle_revision = ? AND authenticated_at IS NULL",
				row.ID, row.DeveloperID, row.Revision()).
			Updates(map[string]any{"authenticated_at": now, "lifecycle_revision": revision})
		if result.Error != nil {
			slog.Error("写入认证状态失败", "err", result.Error, "user_id", row.ExternalUserID)
			return nil, domain.NewError("IDENTITY_UNAVAILABLE")
		}
		if result.RowsAffected == 0 {
			return nil, domain.NewError("IDENTITY_CHANGED")
		}
		row.AuthenticatedAt = &now
		row.LifecycleRevision = &revision
		return row, nil
	}
	faceEnc, err := SealIDSWValue(r.sealKey, IDSWScope(row.DeveloperID, row.ID, "face"), faceImage)
	if err != nil {
		slog.Error("加密认证人脸参考照失败", "err", err, "user_id", row.ExternalUserID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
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
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	snapshotsEnc, err := SealIDSWValue(r.sealKey, IDSWScope(row.DeveloperID, row.ID, "snapshots"), payloadJSON)
	if err != nil {
		slog.Error("加密认证抓拍载荷失败", "err", err, "user_id", row.ExternalUserID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	now := time.Now().UTC()
	revision := uuid.NewString()
	result := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).
		Where("id = ? AND developer_id = ? AND lifecycle_revision = ? AND authenticated_at IS NULL",
			row.ID, row.DeveloperID, row.Revision()).
		Updates(map[string]any{
			"certified_face_ciphertext":      faceEnc,
			"certified_snapshots_ciphertext": snapshotsEnc,
			"authenticated_at":               now,
			"lifecycle_revision":             revision,
		})
	if result.Error != nil {
		slog.Error("写入认证人脸与抓拍失败", "err", result.Error, "user_id", row.ExternalUserID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return nil, domain.NewError("IDENTITY_CHANGED")
	}
	row.CertifiedFaceCiphertext = &faceEnc
	row.CertifiedSnapshotsCiphertext = &snapshotsEnc
	row.AuthenticatedAt = &now
	row.LifecycleRevision = &revision
	return row, nil
}

// BackfillFacePortrait 在旧档案首次人证比对时把提取的人脸照片与向量回填到独立字段；
// 按档案 ID 与生命周期版本条件更新，不轮换版本，已有新字段时不覆盖。
func (r *ProfileRepository) BackfillFacePortrait(ctx context.Context, row *domain.IdentityProfile,
	portrait []byte, embedding []float32) (bool, error) {
	if row == nil || len(portrait) == 0 || len(embedding) == 0 {
		return false, nil
	}
	embeddingJSON, err := json.Marshal(embedding)
	if err != nil {
		slog.Error("序列化旧档案人脸向量失败", "err", err, "user_id", row.ExternalUserID)
		return false, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	portraitBase64 := base64Std(portrait)
	embeddingText := string(embeddingJSON)
	result := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).
		Where("id = ? AND developer_id = ? AND lifecycle_revision = ? AND passport_digest IS NOT NULL AND (face_portrait_base64 IS NULL OR face_embedding IS NULL)",
			row.ID, row.DeveloperID, row.Revision()).
		Updates(map[string]any{
			"face_portrait_base64": portraitBase64,
			"face_embedding":       embeddingText,
		})
	if result.Error != nil {
		slog.Error("回填旧档案人脸照片与向量失败", "err", result.Error, "user_id", row.ExternalUserID)
		return false, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	row.FacePortraitBase64 = &portraitBase64
	row.FaceEmbedding = &embeddingText
	return true, nil
}

// ReplaceFaceEmbedding 用新的人脸向量替换档案人脸向量，轮换生命周期版本并补记人脸认证时间；
// 并发解绑或重新建档返回 IDENTITY_CHANGED。
func (r *ProfileRepository) ReplaceFaceEmbedding(ctx context.Context, row *domain.IdentityProfile, embedding []float32, revision string) error {
	if len(embedding) == 0 {
		return domain.NewError("FACE_DEMO_NO_FACE")
	}
	encoded, err := json.Marshal(embedding)
	if err != nil {
		slog.Error("序列化档案人脸向量失败", "err", err, "user_id", row.ExternalUserID)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	now := time.Now().UTC()
	result := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).
		Where("developer_id = ? AND external_user_id = ? AND id = ? AND lifecycle_revision = ? AND passport_digest IS NOT NULL",
			row.DeveloperID, row.ExternalUserID, row.ID, row.Revision()).
		Updates(map[string]any{
			"face_embedding":     string(encoded),
			"authenticated_at":   gorm.Expr("COALESCE(authenticated_at, ?)", now),
			"lifecycle_revision": revision,
		})
	if result.Error != nil {
		slog.Error("替换档案人脸向量失败", "err", result.Error, "user_id", row.ExternalUserID)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return domain.NewError("IDENTITY_CHANGED")
	}
	return nil
}

// UnlinkDocument 清空证件绑定并轮换版本（保留人脸绑定）。
func (r *ProfileRepository) UnlinkDocument(ctx context.Context, developerID uuid.UUID, userID string) error {
	result := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Updates(map[string]any{
			"document_type": nil, "passport_digest": nil, "passport_ciphertext": nil,
			"passport_fields_ciphertext": nil, "face_portrait_base64": nil,
			"document_back_ciphertext":    nil,
			"document_number_fingerprint": nil, "lifecycle_revision": uuid.NewString(),
		})
	if result.Error != nil {
		slog.Error("解除证件绑定失败", "err", result.Error, "user_id", userID)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected == 0 {
		return domain.NewError("IDENTITY_NOT_FOUND")
	}
	return nil
}

// UnlinkFace 清空人脸绑定并轮换版本（保留证件绑定）；本来无人脸绑定时不轮换版本。
func (r *ProfileRepository) UnlinkFace(ctx context.Context, developerID uuid.UUID, userID string) (*domain.IdentityProfile, error) {
	var target IdentityProfileRow
	result := r.db.WithContext(ctx).Model(&target).Clauses(clause.Returning{Columns: []clause.Column{{Name: "id"}, {Name: "lifecycle_revision"}}}).
		Where("developer_id = ? AND external_user_id = ? AND (certified_face_ciphertext IS NOT NULL OR authenticated_at IS NOT NULL)", developerID, userID).
		Updates(map[string]any{
			"certified_face_ciphertext": nil, "certified_snapshots_ciphertext": nil,
			"authenticated_at": nil, "lifecycle_revision": uuid.NewString(),
		})
	if result.Error != nil {
		slog.Error("解除人脸绑定失败", "err", result.Error, "user_id", userID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	if result.RowsAffected > 0 {
		return profileToEntity(&target), nil
	}
	// 已解绑时直接返回现有版本，避免丢失回执重试再次轮换。
	err := r.db.WithContext(ctx).Model(&IdentityProfileRow{}).Select("id", "lifecycle_revision").
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).Take(&target).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.NewError("IDENTITY_NOT_FOUND")
	}
	if err != nil {
		slog.Error("查询待解除人脸档案失败", "err", err, "user_id", userID)
		return nil, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return profileToEntity(&target), nil
}

// DeleteByUser 物理删除该用户的档案（墓碑由 idswyft 触发器写入；无档案时也成功）。
func (r *ProfileRepository) DeleteByUser(ctx context.Context, developerID uuid.UUID, userID string) error {
	if err := r.db.WithContext(ctx).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Delete(&IdentityProfileRow{}).Error; err != nil {
		slog.Error("删除身份档案失败", "err", err, "user_id", userID)
		return domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return nil
}

// DeleteIfRevision 按档案 ID 与生命周期版本条件删除未认证档案（CAS）；返回是否删除了一行。
func (r *ProfileRepository) DeleteIfRevision(ctx context.Context, developerID, profileID uuid.UUID, userID, revision string) (bool, error) {
	result := r.db.WithContext(ctx).
		Where("developer_id = ? AND external_user_id = ?", developerID, userID).
		Where("id = ? AND authenticated_at IS NULL AND lifecycle_revision = ?", profileID, revision).
		Delete(&IdentityProfileRow{})
	if result.Error != nil {
		slog.Error("按档案 ID 删除身份档案失败", "err", result.Error, "user_id", userID)
		return false, domain.NewError("IDENTITY_UNAVAILABLE")
	}
	return result.RowsAffected > 0, nil
}

// OpenFields 解密旧档案中的证件字段 JSON 并映射为对外的证件字段；新档案不保存字段 JSON，
// 未保存字段时返回空字段。
func (r *ProfileRepository) OpenFields(row *domain.IdentityProfile) (domain.DocumentFields, error) {
	if row.DocumentFieldsCiphertext == nil {
		return domain.DocumentFields{}, nil
	}
	plain, err := OpenIDSWValue(*row.DocumentFieldsCiphertext, r.openKeys,
		IDSWScope(row.DeveloperID, row.ID, "fields"))
	if err != nil {
		return domain.DocumentFields{}, err
	}
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		return domain.DocumentFields{}, err
	}
	pick := func(key string) string {
		if value, ok := payload[key].(string); ok {
			return value
		}
		return ""
	}
	return domain.DocumentFields{
		FullName:       pick("full_name"),
		DocumentNumber: pick("document_number"),
		CPF:            pick("cpf"),
	}, nil
}

// OpenFaceEmbedding 读取档案单独保存的人脸向量；旧档案未保存向量时返回 nil。
func (r *ProfileRepository) OpenFaceEmbedding(row *domain.IdentityProfile) ([]float32, error) {
	if row.FaceEmbedding != nil {
		var embedding []float32
		if err := json.Unmarshal([]byte(*row.FaceEmbedding), &embedding); err != nil {
			return nil, err
		}
		return embedding, nil
	}
	if row.DocumentFieldsCiphertext == nil {
		return nil, nil
	}
	// 兼容早期写入字段密文 JSON 的向量。
	plain, err := OpenIDSWValue(*row.DocumentFieldsCiphertext, r.openKeys,
		IDSWScope(row.DeveloperID, row.ID, "fields"))
	if err != nil {
		return nil, err
	}
	var payload struct {
		FaceEmbedding []float32 `json:"face_embedding"`
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, err
	}
	return payload.FaceEmbedding, nil
}

// OpenDocumentImage 读取档案中保存的证件人脸照片（认证比对参考）：新档案直接解码
// face_portrait_base64，旧档案解密证件正面密文。
func (r *ProfileRepository) OpenDocumentImage(row *domain.IdentityProfile) ([]byte, error) {
	if row.FacePortraitBase64 != nil {
		decoded, err := base64.StdEncoding.DecodeString(*row.FacePortraitBase64)
		if err != nil || len(decoded) == 0 {
			return nil, fmt.Errorf("证件人脸照片格式非法")
		}
		return decoded, nil
	}
	if row.DocumentFrontCiphertext == nil {
		return nil, fmt.Errorf("证件图片缺失")
	}
	return OpenIDSWValue(*row.DocumentFrontCiphertext, r.openKeys,
		IDSWScope(row.DeveloperID, row.ID, "passport"))
}

// OpenCertifiedFaceImage 解密认证参考照（verify 模式比对使用）。
func (r *ProfileRepository) OpenCertifiedFaceImage(row *domain.IdentityProfile) ([]byte, error) {
	if row.CertifiedFaceCiphertext == nil {
		return nil, fmt.Errorf("认证人脸缺失")
	}
	return OpenIDSWValue(*row.CertifiedFaceCiphertext, r.openKeys,
		IDSWScope(row.DeveloperID, row.ID, "face"))
}

// OpenPhotos 解密档案中保存的照片：旧档案返回认证参考照与三相抓拍，
// 新档案仅返回证件人像裁剪图，不再返回完整证件照或认证自拍。
func (r *ProfileRepository) OpenPhotos(row *domain.IdentityProfile) ([]domain.FacePhoto, error) {
	if row.CertifiedFaceCiphertext == nil {
		if embedding, err := r.OpenFaceEmbedding(row); err != nil || len(embedding) == 0 ||
			(row.FacePortraitBase64 == nil && row.DocumentFrontCiphertext == nil) {
			return []domain.FacePhoto{}, nil
		}
		portrait, err := r.OpenDocumentImage(row)
		if err != nil {
			return nil, err
		}
		mime, ok := domain.DetectStoredImageMime(portrait)
		if !ok {
			return nil, fmt.Errorf("证件人像格式非法")
		}
		return []domain.FacePhoto{{
			Type: "document_portrait", MimeType: mime,
			Timestamp: row.CreatedAt.UTC().UnixMilli(), Base64: base64Std(portrait),
		}}, nil
	}
	reference, err := r.OpenCertifiedFaceImage(row)
	if err != nil {
		return nil, err
	}
	referenceMime, ok := domain.DetectStoredImageMime(reference)
	if !ok {
		return nil, fmt.Errorf("认证照片格式非法")
	}
	referenceTime := row.CreatedAt
	if row.AuthenticatedAt != nil {
		referenceTime = *row.AuthenticatedAt
	}
	photos := []domain.FacePhoto{{
		Type: "reference", MimeType: referenceMime,
		Timestamp: referenceTime.UTC().UnixMilli(), Base64: base64Std(reference),
	}}
	if row.CertifiedSnapshotsCiphertext == nil {
		return photos, nil
	}
	plain, err := OpenIDSWValue(*row.CertifiedSnapshotsCiphertext, r.openKeys,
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
		photos = append(photos, domain.FacePhoto{
			Type: snapshot.Phase, MimeType: "image/jpeg",
			Timestamp: int64(snapshot.Timestamp), Base64: snapshot.ImageBase64,
		})
	}
	return photos, nil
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

func strPtr(value string) *string { return &value }

func base64Std(data []byte) string { return base64.StdEncoding.EncodeToString(data) }
