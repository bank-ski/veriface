package udpay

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
		FrontDigest: sha256Hex(front), BackDigest: sha256Hex(back),
		ExpiresAt: now.Add(5 * time.Minute),
	}
	if !verificationMatches(record, tenant, "901", "national_id", front, back, now) {
		t.Fatal("matching ticket rejected")
	}
	for name, check := range map[string]bool{
		"tenant":  verificationMatches(record, uuid.New(), "901", "national_id", front, back, now),
		"user":    verificationMatches(record, tenant, "902", "national_id", front, back, now),
		"type":    verificationMatches(record, tenant, "901", "passport", front, back, now),
		"front":   verificationMatches(record, tenant, "901", "national_id", []byte("other"), back, now),
		"back":    verificationMatches(record, tenant, "901", "national_id", front, []byte("other"), now),
		"expired": verificationMatches(record, tenant, "901", "national_id", front, back, record.ExpiresAt),
	} {
		if check {
			t.Fatalf("%s mismatch accepted", name)
		}
	}
}

// TestValidateExtractionRules 钉住 verify 与 enroll 共用的字段判定：
// 非巴西证件号可缺省，姓名在 verify 必须可读。
func TestValidateExtractionRules(t *testing.T) {
	service := &Service{}
	for _, tc := range []struct {
		name         string
		documentType string
		extracted    *DocumentExtractionOutcome
		requireName  bool
		wantNumber   string
		wantCode     string
	}{
		{name: "passport without number", documentType: "passport",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA"}, requireName: true},
		{name: "cin without number", documentType: "br_cin",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA"}, requireName: true,
			wantCode: "IDENTITY_DOCUMENT_NUMBER_REQUIRED"},
		{name: "expired passport", documentType: "passport",
			extracted: &DocumentExtractionOutcome{Success: true, FullName: "ANA", IsExpired: true},
			wantCode:  "IDENTITY_PASSPORT_EXPIRED"},
		{name: "missing name", documentType: "national_id",
			extracted: &DocumentExtractionOutcome{Success: true, DocumentNumber: "AB1"}, requireName: true,
			wantCode: "IDENTITY_DOCUMENT_FIELDS_UNREADABLE"},
		{name: "national id normalized", documentType: "national_id",
			extracted:   &DocumentExtractionOutcome{Success: true, FullName: "ANA", DocumentNumber: "ab-12"},
			requireName: true, wantNumber: "AB12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			number, apiErr := service.validateExtraction(tc.documentType, tc.extracted, tc.requireName)
			if tc.wantCode != "" {
				if apiErr == nil || apiErr.Code != tc.wantCode || number != "" {
					t.Fatalf("want %s, got %q %v", tc.wantCode, number, apiErr)
				}
				return
			}
			if apiErr != nil || number != tc.wantNumber {
				t.Fatalf("want %q, got %q %v", tc.wantNumber, number, apiErr)
			}
		})
	}
}
