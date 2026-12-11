package generic

import "testing"

func TestExtractLabeledNationalID(t *testing.T) {
	rows := []string{
		"REPUBLIC OF TEST",
		"FULL NAME: JOHN DOE",
		"DOCUMENT NO: AB1234567",
		"EXPIRY DATE: 2030-12-31",
	}
	panel, fields := NewScheme().Extract(rows, nil, "national_id")
	if fields["full_name"] != "JOHN DOE" {
		t.Fatalf("full_name=%q", fields["full_name"])
	}
	if fields["document_number"] != "AB1234567" {
		t.Fatalf("document_number=%q", fields["document_number"])
	}
	if fields["expiry_date"] != "2030-12-31" {
		t.Fatalf("expiry_date=%q", fields["expiry_date"])
	}
	if panel["documentType"] != "national_id" {
		t.Fatalf("documentType=%v", panel["documentType"])
	}
}

func TestExtractChineseResidentID(t *testing.T) {
	rows := []string{
		"中华人民共和国居民身份证",
		"姓名 张三",
		"公民身份号码 11010519491231002X",
		"有效期限 2020.01.01-2040.01.01",
	}
	_, fields := NewScheme().Extract(rows, nil, "cn_resident_id")
	if fields["full_name"] != "张三" {
		t.Fatalf("full_name=%q", fields["full_name"])
	}
	if fields["document_number"] != "11010519491231002X" {
		t.Fatalf("document_number=%q", fields["document_number"])
	}
	if fields["expiry_date"] != "2040-01-01" {
		t.Fatalf("expiry_date=%q", fields["expiry_date"])
	}
}

func TestExtractMRZFallback(t *testing.T) {
	rows := []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C36UTO7408122F1204159ZE184226B<<<<<10",
	}
	_, fields := NewScheme().Extract(rows, nil, "national_id")
	if fields["full_name"] != "ERIKSSON ANNA MARIA" {
		t.Fatalf("full_name=%q", fields["full_name"])
	}
	if fields["document_number"] != "L898902C3" {
		t.Fatalf("document_number=%q", fields["document_number"])
	}
	if fields["expiry_date"] != "2012-04-15" {
		t.Fatalf("expiry_date=%q", fields["expiry_date"])
	}
}

func TestExtractWithoutLabels(t *testing.T) {
	rows := []string{"SOME HEADER", "JOHN DOE", "AB1234567", "2030-12-31"}
	_, fields := NewScheme().Extract(rows, nil, "national_id")
	if fields["full_name"] != "JOHN DOE" {
		t.Fatalf("full_name=%q", fields["full_name"])
	}
	if fields["document_number"] != "AB1234567" {
		t.Fatalf("document_number=%q", fields["document_number"])
	}
	if fields["expiry_date"] != "2030-12-31" {
		t.Fatalf("expiry_date=%q", fields["expiry_date"])
	}
}

func TestValidateGeneric(t *testing.T) {
	s := NewScheme()
	fields := map[string]string{"full_name": "JOHN DOE", "document_number": "AB1234567", "expiry_date": "2030-12-31"}
	if res := s.Validate(nil, nil, "national_id", "2026-12-12", fields); res.Verdict != "pass" {
		t.Fatalf("valid verdict=%q", res.Verdict)
	}
	expired := map[string]string{"full_name": "JOHN DOE", "document_number": "AB1234567", "expiry_date": "2012-04-15"}
	if res := s.Validate(nil, nil, "national_id", "2026-12-12", expired); res.Verdict != "expired" {
		t.Fatalf("expired verdict=%q", res.Verdict)
	}
	incomplete := map[string]string{"full_name": "", "document_number": "AB1234567"}
	if res := s.Validate(nil, nil, "national_id", "2026-12-12", incomplete); res.Verdict != "incomplete" {
		t.Fatalf("incomplete verdict=%q", res.Verdict)
	}
}
