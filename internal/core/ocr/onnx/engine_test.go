package onnx

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"veriface/internal/core/ocr/onnx/pipeline"
)

func TestDeclaredFromSchema(t *testing.T) {
	tests := []struct {
		name   string
		fields []string
		want   string
	}{
		{name: "通用", fields: []string{"name", "cpf"}, want: ""},
		{name: "CNH", fields: []string{"name", "cpf", "register_number", "category"}, want: "br_cnh"},
		{name: "RG", fields: []string{"name", "rg_number", "cpf"}, want: "br_rg"},
		{name: "CIN", fields: []string{"name", "cpf", "sex", "nationality", "naturalidade"}, want: "br_cin"},
		{name: "护照", fields: []string{"full_name", "passport_number", "expiry_date"}, want: "passport"},
		{name: "外国证件", fields: []string{"name", "document_number", "expiry_date"}, want: "generic"},
		{name: "中国居民身份证", fields: []string{"name", "document_number", "expiry_date"}, want: "generic"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := declaredFromSchema(tc.fields); got != tc.want {
				t.Fatalf("got=%q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestHasPassportMRZ 固定 generic name/cpf schema 下用 TD3 识别护照的路由信号。
func TestRecipeForGeneric(t *testing.T) {
	eng := New(NewModels("models/ppocr"))
	if eng.recipeFor("generic") != eng.Generic {
		t.Fatal("document_number/expiry_date schema 应走通用配方")
	}
	if eng.recipeFor("") != eng.Scheme {
		t.Fatal("name/cpf schema 应继续走巴西配方")
	}
}

func TestHasPassportMRZ(t *testing.T) {
	td3 := []*side{{fieldRows: []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C36UTO7408122F1204159ZE184226B<<<<<10",
	}}}
	if !hasPassportMRZ(td3) {
		t.Fatal("TD3 机读区应识别为护照")
	}
	td1 := []*side{{fieldRows: []string{
		"IDBRA354449028335444902850<<8",
		"8605054F3507175BRA<<<<<<<<<<<4",
		"PRISC<RIBEIRO<SIQUEIRA<ARIANE",
	}}}
	if hasPassportMRZ(td1) {
		t.Fatal("TD1 证件卡不应识别为护照")
	}
}

func TestPassportFieldsTD3(t *testing.T) { // ICAO 9303 标准示例（TD3 2×44）。
	lines := []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C36UTO7408122F1204159ZE184226B<<<<<10",
	}
	fields, docType := passportFields([]*side{{fieldRows: lines}})
	if docType != "passport" {
		t.Fatalf("docType=%q，期望 passport", docType)
	}
	if fields["full_name"] != "ERIKSSON ANNA MARIA" {
		t.Errorf("full_name=%q", fields["full_name"])
	}
	if fields["passport_number"] != "L898902C3" {
		t.Errorf("passport_number=%q", fields["passport_number"])
	}
	if fields["date_of_birth"] != "1974-08-12" || fields["expiry_date"] != "2012-04-15" {
		t.Errorf("dob=%q expiry=%q", fields["date_of_birth"], fields["expiry_date"])
	}
}

func TestPassportFieldsDataPageFallback(t *testing.T) {
	lines := []string{
		"REPUBLICA FEDERATIVA DO BRASIL",
		"PASSAPORTE / PASSPORT",
		"TIPO / TYPE P PAIS EMISSOR / ISSUING COUNTRY BRA",
		"SOBRENOME / SURNAME SILVA",
		"NOME(S) / GIVEN NAMES JOAO",
		"NACIONALIDADE / NATIONALITY BRASILEIRO(A)",
		"DATA DE NASCIMENTO / DATE OF BIRTH 12/08/1990",
		"SEXO / SEX M",
		"DATA DE VALIDADE / DATE OF EXPIRY 15/04/2030",
		"DATA DE EMISSAO / DATE OF ISSUE 01/01/2020",
		"AUTORIDADE / AUTHORITY DPF",
		"Nº DO PASSAPORTE / PASSPORT NO AB1234567",
	}
	fields, docType := passportFields([]*side{{fieldRows: lines}})
	if docType != "passport" {
		t.Fatalf("docType=%q，期望 passport", docType)
	}
	want := map[string]string{
		"full_name": "SILVA JOAO", "passport_number": "AB1234567",
		"date_of_birth": "1990-08-12", "expiry_date": "2030-04-15",
		"issue_date": "2020-01-01", "sex": "M", "nationality": "BRA",
		"issuing_authority": "DPF",
	}
	for k, v := range want {
		if fields[k] != v {
			t.Errorf("%s=%q，期望 %q", k, fields[k], v)
		}
	}
}

func TestPassportFieldsTD3Precedence(t *testing.T) {
	lines := []string{
		"P<UTOERIKSSON<<ANNA<MARIA<<<<<<<<<<<<<<<<<<<",
		"L898902C36UTO7408122F1204159ZE184226B<<<<<10",
		"SOBRENOME / SURNAME OTHER",
		"NOME(S) / GIVEN NAMES NAME",
		"DATA DE NASCIMENTO 01/01/2000",
		"DATA DE VALIDADE 01/01/2035",
		"PASSAPORTE NO ABC123456",
	}
	fields, _ := passportFields([]*side{{fieldRows: lines}})
	if fields["passport_number"] != "L898902C3" {
		t.Fatalf("TD3 护照号应优先: %q", fields["passport_number"])
	}
	if fields["date_of_birth"] != "1974-08-12" {
		t.Fatalf("TD3 出生日期应优先: %q", fields["date_of_birth"])
	}
	if fields["full_name"] != "ERIKSSON ANNA MARIA" {
		t.Fatalf("TD3 姓名应优先: %q", fields["full_name"])
	}
}

// TestRecognizeRealSample 需要本地模型与一张真实证件图，默认跳过：
//
//	ORT_LIB_PATH=... OCR_ENGINE_TEST_IMAGE="testdata/巴西证件/CIN/3/正面.png" \
//	  go test ./internal/core/ocr/engine -run TestRecognizeRealSample -v
func TestRecognizeRealSample(t *testing.T) {
	imagePath := os.Getenv("OCR_ENGINE_TEST_IMAGE")
	if imagePath == "" {
		t.Skip("设置 OCR_ENGINE_TEST_IMAGE 指向一张本地证件图")
	}
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	modelsDir := os.Getenv("OCR_ENGINE_TEST_MODELS")
	if modelsDir == "" {
		modelsDir = filepath.Join("..", "..", "..", "..", "models", "ppocr")
	}
	if _, err := os.Stat(filepath.Join(modelsDir, "ch_PP-OCRv4_det_mobile.onnx")); err != nil {
		t.Skipf("缺少本地 ONNX 模型目录 %s: %v", modelsDir, err)
	}
	raw, err := os.ReadFile(imagePath)
	if err != nil {
		t.Fatalf("读取样本: %v", err)
	}
	eng := New(NewModels(modelsDir))
	if err := eng.Load(); err != nil {
		t.Fatalf("加载模型: %v", err)
	}
	result, err := eng.Recognize(raw, nil, []string{"name", "cpf"})
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	if result.Unreadable {
		t.Fatal("样本不可读")
	}
	if strings.TrimSpace(result.Fields["full_name"]) == "" {
		t.Errorf("姓名未识别")
	}
}

// TestRecognizePassportRealSample 用真实护照图验证 TD3 到字段的端到端路径：
//
//	ORT_LIB_PATH=... OCR_PASSPORT_TEST_IMAGE="/path/to/passport.jpg" \
//	  go test ./internal/core/ocr/engine -run TestRecognizePassportRealSample -v
func TestRecognizePassportRealSample(t *testing.T) {
	imagePath := os.Getenv("OCR_PASSPORT_TEST_IMAGE")
	if imagePath == "" {
		t.Skip("设置 OCR_PASSPORT_TEST_IMAGE 指向一张真实护照资料页")
	}
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	raw, err := os.ReadFile(imagePath)
	if err != nil {
		t.Fatalf("读取样本: %v", err)
	}
	eng := loadTestEngine(t)
	result, err := eng.Recognize(raw, nil, []string{"full_name", "passport_number", "expiry_date"})
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	if result.DocumentType != "passport" {
		t.Fatalf("DocumentType=%q，期望 passport", result.DocumentType)
	}
	for _, key := range []string{"full_name", "passport_number", "expiry_date"} {
		if strings.TrimSpace(result.Fields[key]) == "" {
			t.Errorf("%s 未识别", key)
		}
	}
	t.Logf("passport fields OK (name=%t number=%t expiry=%t)",
		result.Fields["full_name"] != "", result.Fields["passport_number"] != "", result.Fields["expiry_date"] != "")
}

// loadTestEngine 读取本地模型目录，供真实样本测试复用。
func loadTestEngine(t *testing.T) *Engine {
	t.Helper()
	modelsDir := os.Getenv("OCR_ENGINE_TEST_MODELS")
	if modelsDir == "" {
		modelsDir = filepath.Join("..", "..", "..", "..", "models", "ppocr")
	}
	if _, err := os.Stat(filepath.Join(modelsDir, "ch_PP-OCRv4_det_mobile.onnx")); err != nil {
		t.Skipf("缺少本地 ONNX 模型目录 %s: %v", modelsDir, err)
	}
	eng := New(NewModels(modelsDir))
	if err := eng.Load(); err != nil {
		t.Fatalf("加载模型: %v", err)
	}
	return eng
}

// readMRZFile 对单张图片跑完整前置流水线并解析机读区；只返回结构化结果。
func readMRZFile(eng *Engine, path string) (pipeline.MRZFields, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return pipeline.MRZFields{}, false, err
	}
	img, err := pipeline.DecodeImage(raw)
	if err != nil {
		return pipeline.MRZFields{}, false, err
	}
	sd := &side{raw: raw, orig: img}
	if err := eng.orientOne(sd, nil); err != nil {
		return pipeline.MRZFields{}, false, err
	}
	if err := eng.readSides([]*side{sd}, "", eng.recipeFor("")); err != nil {
		return pipeline.MRZFields{}, false, err
	}
	mrz, ok := pipeline.ParseMRZ(sd.fieldRows)
	return mrz, ok, nil
}

// TestRecognizeMRZRealSample 用指定真实样本验证机读区端到端：
//
//	ORT_LIB_PATH=... OCR_MRZ_TEST_IMAGE="testdata/巴西证件/CIN/3/反面.png" \
//	  OCR_MRZ_TEST_FORMAT=TD1 go test ./internal/core/ocr/engine -run TestRecognizeMRZRealSample -v
func TestRecognizeMRZRealSample(t *testing.T) {
	imagePath := os.Getenv("OCR_MRZ_TEST_IMAGE")
	if imagePath == "" {
		t.Skip("设置 OCR_MRZ_TEST_IMAGE 指向一张含机读区的证件图")
	}
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	wantFormat := os.Getenv("OCR_MRZ_TEST_FORMAT")
	if wantFormat == "" {
		wantFormat = "TD1"
	}
	eng := loadTestEngine(t)
	mrz, ok, err := readMRZFile(eng, imagePath)
	if err != nil {
		t.Fatalf("识别机读区: %v", err)
	}
	if !ok {
		t.Fatalf("机读区校验未通过: format=%q checks=%d composite=%t",
			mrz.Format, mrz.ChecksPassed, mrz.CompositeOK)
	}
	if mrz.Format != wantFormat {
		t.Fatalf("format=%q，期望 %q", mrz.Format, wantFormat)
	}
	if mrz.ChecksPassed < 3 {
		t.Fatalf("通过校验位 %d 个，期望 ≥3", mrz.ChecksPassed)
	}
	t.Logf("MRZ OK format=%s checks=%d composite=%t nameWords=%d",
		mrz.Format, mrz.ChecksPassed, mrz.CompositeOK, len(mrz.NameWords))
}

// TestScanMRZSampleDir 扫描样本目录下的反面图，只输出格式/校验位统计，
// 不打印证件字段。用于选择可读 TD1/TD3 的本地样本。
func TestScanMRZSampleDir(t *testing.T) {
	dir := os.Getenv("OCR_MRZ_TEST_DIR")
	if dir == "" {
		t.Skip("设置 OCR_MRZ_TEST_DIR 指向本地样本目录")
	}
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("需要 ORT_LIB_PATH")
	}
	eng := loadTestEngine(t)
	prefix := os.Getenv("OCR_MRZ_TEST_PREFIX")
	if prefix == "" {
		prefix = "反面"
	}
	var total, parsed, td1, td3 int
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		base := entry.Name()
		if !strings.HasPrefix(base, prefix) {
			return nil
		}
		switch strings.ToLower(filepath.Ext(base)) {
		case ".png", ".jpg", ".jpeg":
		default:
			return nil
		}
		total++
		mrz, ok, err := readMRZFile(eng, path)
		if err != nil {
			t.Logf("%s: err=%v", path, err)
			return nil
		}
		if !ok {
			t.Logf("%s: 未通过 checks=%d", path, mrz.ChecksPassed)
			return nil
		}
		if os.Getenv("OCR_MRZ_TEST_FUTURE") != "" {
			today := time.Now().Format("2006-01-02")
			if mrz.ExpiryDate <= today {
				return nil
			}
		}
		parsed++
		switch mrz.Format {
		case "TD1":
			td1++
		case "TD3":
			td3++
		}
		t.Logf("%s: format=%s checks=%d composite=%t", path, mrz.Format, mrz.ChecksPassed, mrz.CompositeOK)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历样本目录: %v", err)
	}
	t.Logf("扫描 %d 张图片：通过 %d（TD1=%d TD3=%d）", total, parsed, td1, td3)
	if total == 0 {
		t.Skip("目录下没有反面图")
	}
}
