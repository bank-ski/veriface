package udpay

import "testing"

// TestResolveDocumentNumber 钉住证件号缺省口径：护照与外国身份证允许未识别到号码，
// 巴西三类证件保持缺失/非法打回。
func TestResolveDocumentNumber(t *testing.T) {
	for _, tc := range []struct {
		name         string
		documentType string
		raw          string
		want         string
		wantCode     string
	}{
		{name: "passport empty", documentType: "passport"},
		{name: "passport invalid characters", documentType: "passport", raw: "AB/123"},
		{name: "passport normalized", documentType: "passport", raw: "ab 123.456", want: "AB123456"},
		{name: "national id empty", documentType: "national_id"},
		{name: "national id normalized", documentType: "national_id", raw: "x-9.8 7", want: "X987"},
		{name: "cin missing number", documentType: "br_cin", wantCode: "IDENTITY_DOCUMENT_NUMBER_REQUIRED"},
		{name: "rg invalid number", documentType: "br_rg", raw: "!!!", wantCode: "IDENTITY_DOCUMENT_NUMBER_INVALID"},
		{name: "cnh normalized", documentType: "br_cnh", raw: "123.456-789", want: "123456789"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, apiErr := resolveDocumentNumber(tc.documentType, tc.raw)
			if tc.wantCode != "" {
				if apiErr == nil || apiErr.Code != tc.wantCode || got != "" {
					t.Fatalf("want %s, got %q %v", tc.wantCode, got, apiErr)
				}
				return
			}
			if apiErr != nil || got != tc.want {
				t.Fatalf("want %q, got %q %v", tc.want, got, apiErr)
			}
		})
	}
}
