package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestVerificationMatches 钉住票据绑定口径：租户、用户、类型、图片摘要与有效期任一不符即拒绝。
func TestVerificationMatches(t *testing.T) {
	tenant := uuid.New()
	now := time.Now().UTC()
	front, back := []byte("front-bytes"), []byte("back-bytes")
	record := &IdentityVerification{
		TenantID: tenant, UserID: "901", DocumentType: "national_id",
		FrontDigest: SHA256Hex(front), BackDigest: SHA256Hex(back),
		ExpiresAt: now.Add(5 * time.Minute),
	}
	if !record.Matches(tenant, "901", "national_id", front, back, now) {
		t.Fatal("matching ticket rejected")
	}
	for name, check := range map[string]bool{
		"tenant":  record.Matches(uuid.New(), "901", "national_id", front, back, now),
		"user":    record.Matches(tenant, "902", "national_id", front, back, now),
		"type":    record.Matches(tenant, "901", "passport", front, back, now),
		"front":   record.Matches(tenant, "901", "national_id", []byte("other"), back, now),
		"back":    record.Matches(tenant, "901", "national_id", front, []byte("other"), now),
		"expired": record.Matches(tenant, "901", "national_id", front, back, record.ExpiresAt),
		"nil":     (*IdentityVerification)(nil).Matches(tenant, "901", "national_id", front, back, now),
	} {
		if check {
			t.Fatalf("%s mismatch accepted", name)
		}
	}
}

func TestVerificationTTL(t *testing.T) {
	if VerificationTTL != 10*time.Minute {
		t.Fatalf("VerificationTTL = %v，want 10m", VerificationTTL)
	}
}
