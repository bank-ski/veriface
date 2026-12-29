package infra

import (
	"testing"

	"veriface/internal/domain"
)

func TestParseExtraction(t *testing.T) {
	// 截断输出即使前缀是合法 JSON，也整段丢弃。
	truncated := parseExtraction(`{"name":"MARIA","cpf":"529.982.247-25"}`, true, "br_cin")
	if !truncated.truncated || truncated.fullName != "" || truncated.docNumber != "" || truncated.cpf != "" {
		t.Fatalf("截断应判为不可读: %+v", truncated)
	}

	read := parseExtraction(`{"name":"MARIA SOUZA","cpf":"529.982.247-25","birth_date":"01/01/1990","valid_until":"20/06/2035"}`,
		false, "br_cin")
	if read.fullName != "MARIA SOUZA" || read.docNumber != "52998224725" ||
		read.cpf != "52998224725" || read.birthDate != "01/01/1990" || read.isExpired {
		t.Fatalf("unexpected extraction: %+v", read)
	}

	// 1983 SP RG 的斜杠 CPF 也要归一化为纯数字，并作为 CIN 的证件号。
	slash := parseExtraction(`{"name":"MARIA SOUZA","cpf":"529982247/25"}`, false, "br_cin")
	if slash.docNumber != "52998224725" || slash.cpf != "52998224725" {
		t.Fatalf("slash CPF not normalized: %+v", slash)
	}

	// 校验位错误的 CPF 不回传，避免与用户输入比对时误打回。
	bad := parseExtraction(`{"name":"X","cpf":"123.456.789-00"}`, false, "br_cin")
	if bad.cpf != "" {
		t.Fatalf("无效 CPF 不应回传: %+v", bad)
	}

	// 护照按预设字段：full_name/passport_number/birth_date/expiry_date。
	passport := parseExtraction(`{"full_name":"ANNA MARIA","passport_number":"L898902C3","birth_date":"1990-01-01","expiry_date":"2012-04-15"}`,
		false, "passport")
	if passport.fullName != "ANNA MARIA" || passport.docNumber != "L898902C3" ||
		passport.birthDate != "1990-01-01" || !passport.isExpired {
		t.Fatalf("unexpected passport extraction: %+v", passport)
	}

	// 巴西证件号统一取校验位有效的 CPF：RG / CNH 不取各自的登记号。
	rg := parseExtraction(`{"name":"MARIA","rg_number":"12.345.678-9","cpf":"529.982.247-25"}`, false, "br_rg_2018")
	if rg.docNumber != "52998224725" || rg.cpf != "52998224725" {
		t.Fatalf("br_rg_2018 证件号应取 CPF: %+v", rg)
	}
	cnh := parseExtraction(`{"name":"MARIA","register_number":"12345678901","cpf":"529.982.247-25"}`,
		false, "br_cnh_legacy_denatran")
	if cnh.docNumber != "52998224725" || cnh.cpf != "52998224725" {
		t.Fatalf("br_cnh_legacy_denatran 证件号应取 CPF: %+v", cnh)
	}
	rgOnly := parseExtraction(`{"name":"MARIA","rg_number":"12.345.678-9"}`, false, "br_rg")
	if rgOnly.docNumber != "" || rgOnly.cpf != "" {
		t.Fatalf("无 CPF 时证件号应留空: %+v", rgOnly)
	}
	// 旋转 CNH 把 CPF 放进 register_number 时按形状与校验位恢复。
	rotated := parseExtraction(`{"name":"MARIA","register_number":"529.982.247-25"}`, false, "br_cnh")
	if rotated.cpf != "52998224725" || rotated.docNumber != "52998224725" {
		t.Fatalf("旋转 CNH 应恢复 CPF: %+v", rotated)
	}

	// 非巴西证件取 document_number；有效期已过时标记过期。
	other := parseExtraction(`{"name":"MARIA","document_number":"AB123456","expiry_date":"20/06/2020"}`,
		false, "national_id")
	if other.docNumber != "AB123456" || !other.isExpired {
		t.Fatalf("unexpected national_id extraction: %+v", other)
	}
	expired := parseExtraction(`{"name":"MARIA","cpf":"529.982.247-25","valid_until":"20/06/2020"}`, false, "br_cin")
	if !expired.isExpired || expired.docNumber != "52998224725" {
		t.Fatalf("过期巴西证件应标记过期: %+v", expired)
	}

	// 非法 JSON 按不可读处理。
	if empty := parseExtraction("not json", false, "passport"); empty.fullName != "" || empty.docNumber != "" {
		t.Fatalf("非 JSON 应留空: %+v", empty)
	}
}

func TestCallbackPhotosExcludeReference(t *testing.T) {
	photos := []domain.FacePhoto{{Type: "reference"}, {Type: "turn_start", Action: "straight"},
		{Type: "turn_peak", Action: "mouth_open"}, {Type: "turn_return", Action: "straight"}}
	kept := callbackPhotos(photos)
	if len(kept) != 3 || kept[0].Type != "turn_start" ||
		kept[1].Type != "turn_peak" || kept[2].Type != "turn_return" {
		t.Fatalf("回调只应带三相帧: %+v", kept)
	}
	if kept[1].Action != "mouth_open" {
		t.Fatalf("回调应保留抓拍动作: %+v", kept)
	}
}

func TestParseExtractionMatchFlags(t *testing.T) {
	matched := parseExtraction(`{"name":"MARIA","cpf":"52998224725","country_matches":"yes","document_type_matches":"yes"}`, false, "br_cin")
	if !matched.countryMatchKnown || !matched.countryMatched || !matched.documentTypeMatchKnown || !matched.documentTypeMatched {
		t.Fatalf("match flags = %+v", matched)
	}
	mismatch := parseExtraction(`{"name":"MARIA","cpf":"52998224725","country_matches":"no","document_type_matches":"yes"}`, false, "br_cin")
	if !mismatch.countryMatchKnown || mismatch.countryMatched || !mismatch.documentTypeMatchKnown || !mismatch.documentTypeMatched {
		t.Fatalf("country mismatch flags = %+v", mismatch)
	}
	unknown := parseExtraction(`{"name":"MARIA","cpf":"52998224725"}`, false, "br_cin")
	if unknown.countryMatchKnown || unknown.documentTypeMatchKnown {
		t.Fatalf("缺省匹配标记应按未知忽略: %+v", unknown)
	}
	actual := parseExtraction(`{"name":"MARIA","country_matches":"no","actual_country":"BR","actual_document_type":"br_rg"}`, false, "br_cin")
	if actual.actualCountry != "BR" || actual.actualDocumentType != "br_rg" {
		t.Fatalf("actual suggestion fields = %+v", actual)
	}
}
