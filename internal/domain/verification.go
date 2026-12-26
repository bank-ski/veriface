package domain

import (
	"time"

	"github.com/google/uuid"
)

// VerificationTTL 是只读核验票据的有效期；enroll 必须在有效期内复用。
const VerificationTTL = 10 * time.Minute

// Matches 校验票据归属与图片摘要：租户、用户、证件类型、正反面摘要与有效期任一不符即拒绝。
func (v *IdentityVerification) Matches(tenantID uuid.UUID, userID, documentType string, front, back []byte, now time.Time) bool {
	if v == nil || v.TenantID != tenantID || v.UserID != userID ||
		v.DocumentType != documentType || !now.Before(v.ExpiresAt) {
		return false
	}
	return v.FrontDigest == SHA256Hex(front) && v.BackDigest == SHA256Hex(back)
}
