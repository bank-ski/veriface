package brazil

import (
	"strings"

	"veriface/internal/core/ocr/onnx/pipeline"
	"veriface/internal/core/ocr/onnx/scheme"
)

// BrazilScheme 巴西证件配方（RG / CIN / CNH）：类型路由、字段提取、
// 几何锚点与校验规则都在本包，宿主只依赖 scheme.Scheme 接口。
type BrazilScheme struct{}

// 编译期契约：巴西配方实现 scheme.Scheme。
var _ scheme.Scheme = BrazilScheme{}

// NewScheme 返回巴西配方实例。
func NewScheme() BrazilScheme { return BrazilScheme{} }

func (BrazilScheme) ID() string { return "br" }

func (BrazilScheme) Types() []string {
	return []string{string(TypeRG), string(TypeCIN), string(TypeCNH)}
}

// DetectType 卡头分类优先，申报只做家族内消歧（对齐商业 KYC 的
// 「先分类、后提取」分层：分类证据可以推翻申报，申报不能推翻卡头）。
func (BrazilScheme) DetectType(rows []string, declared string) string {
	return resolveKind(classifyCardHead(rows), declared)
}

// cardClass 卡头正向分类结果。kind 为卡面主身份；strong 表示命中了
// 独占性卡头标题（可推翻申报）。
type cardClass struct {
	kind   string // br_cnh / br_cin / identity（RG-CIN 家族）/ non_target_* / foreign_document / unknown
	strong bool
	note   string
}

// classifyCardHead 按卡头标题做正向分类。判据只取一张卡的主身份标题
// （顶部部委/卡名行）；RG/CIN 合并卡上的他证号栏（CTPS 12345、
// TITULO ELEITOR …）是角落内容，不是卡头，不影响主判定。
func classifyCardHead(rows []string) cardClass {
	joined := Normalize(strings.Join(rows, "\n"))
	compact := compactLetters(joined)
	switch {
	case strings.Contains(joined, "CARTEIRA NACIONAL DE HABILITACAO"):
		return cardClass{kind: string(TypeCNH), strong: true, note: "卡头 CARTEIRA NACIONAL DE HABILITACAO"}
	case isCTPSCard(joined, compact):
		return cardClass{kind: "non_target_ctps", strong: true, note: "卡头 CARTEIRA DE TRABALHO（CTPS）"}
	case isRNMCard(joined, compact):
		return cardClass{kind: "non_target_rnm", strong: true, note: "卡头 CARTEIRA DE REGISTRO NACIONAL MIGRATORIO（RNM）"}
	case isProfessionalCouncilCard(joined):
		return cardClass{kind: "non_target_professional", strong: true, note: "卡头为职业委员会证件"}
	case isMunicipalFunctionalCard(joined):
		return cardClass{kind: "non_target_functional", strong: true, note: "卡头为市政职能证件"}
	case isForeignPassportCard(joined):
		return cardClass{kind: "foreign_document", strong: true, note: "卡头为非巴西证件"}
	case strings.Contains(joined, "IDENTIDADE NACIONAL"),
		strings.Contains(joined, "REGISTRO GERAL - CPF"),
		strings.Contains(joined, "REGISTRO GERAL-CPF"):
		return cardClass{kind: string(TypeCIN), strong: true, note: "卡头为联邦 CIN 版式"}
	case strings.Contains(joined, "CARTEIRA DE IDENTIDADE"),
		strings.Contains(joined, "REGISTRO GERAL"):
		return cardClass{kind: "identity", strong: false, note: "卡头 CARTEIRA DE IDENTIDADE / REGISTRO GERAL（RG-CIN 家族）"}
	}
	return cardClass{kind: "unknown", strong: false, note: "卡头证据不足"}
}

// compactLetters 仅保留大写字母，容忍 OCR 空格或标点丢失。
func compactLetters(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isCTPSCard 识别 CTPS 卡头及常见 OCR 变体，避免 RG/CIN 的 Carteira de Trabalho 栏目误拒。
func isCTPSCard(joined, compact string) bool {
	hasMinistry := strings.Contains(compact, "MINISTERIODOTRABALHO")
	for _, line := range strings.Split(joined, "\n") {
		lc := compactLetters(line)
		if !strings.HasPrefix(lc, "CARTEIRADETRABALHO") && !strings.HasPrefix(lc, "CARTTIRADETRABALHO") &&
			!strings.HasPrefix(lc, "CARTERADETRABALHO") && !strings.HasPrefix(lc, "CARTIRADETRABALHO") {
			continue
		}
		if strings.Contains(lc, "PREVID") || hasMinistry {
			return true
		}
	}
	if strings.Contains(compact, "TRABALHO") && strings.Contains(compact, "PREVID") {
		return true
	}
	return false
}

// isRNMCard 识别 RNM 外籍居民登记卡卡头及常见 OCR 变体。
func isRNMCard(joined, compact string) bool {
	if strings.Contains(joined, "CARTEIRA DE REGISTRO NACIONAL MIGRATORIO") {
		return true
	}
	if strings.Contains(compact, "MIGRATORIO") &&
		(strings.Contains(compact, "REGISTRONACIONAL") || strings.Contains(compact, "CARTEIRADEREGISTRO") ||
			(strings.Contains(compact, "CARTEIRA") && strings.Contains(compact, "REGISTRO"))) {
		return true
	}
	if strings.Contains(joined, "REGISTRO NACIONAL MIGRATORIO") &&
		(containsAny(joined, "REPUBLICA FEDERATIVA", "RNM", "POLICIA FEDERAL", "CGMIG")) {
		return true
	}
	return false
}

// isProfessionalCouncilCard 识别职业委员会证件卡头。
func isProfessionalCouncilCard(joined string) bool {
	compact := compactLetters(joined)
	councils := []string{"COREN", "CRM", "CRO", "CREA", "OAB", "CRF", "CRN", "CRP", "CREF", "CRC", "CRA", "CAU"}
	if strings.Contains(joined, "CONSELHO FEDERAL DE ENFERMAGEM") ||
		strings.Contains(joined, "CONSELHO REGIONAL DE ENFERMAGEM") ||
		strings.Contains(joined, "ORDEM DOS ADVOGADOS DO BRASIL") ||
		strings.Contains(joined, "INSCRICAO - COREN") || strings.Contains(joined, "INSCRICAO COREN") ||
		strings.Contains(compact, "CONSELHOFEDERALDEENFERMAGEM") || strings.Contains(compact, "CONSELHOREGIONALDEENFERMAGEM") {
		return true
	}
	hasCouncil := strings.Contains(joined, "CONSELHO FEDERAL") || strings.Contains(joined, "CONSELHO REGIONAL")
	if !hasCouncil {
		return false
	}
	for _, c := range councils {
		if strings.Contains(joined, c) {
			return true
		}
	}
	return false
}

// isMunicipalFunctionalCard 识别市政/职能证件卡头。
func isMunicipalFunctionalCard(joined string) bool {
	if !strings.Contains(joined, "GUARDA MUNICIPAL") && !strings.Contains(joined, "LEI MUNICIPAL") {
		return false
	}
	return strings.Contains(joined, "LEI MUNICIPAL") &&
		(strings.Contains(joined, "GUARDA MUNICIPAL") || strings.Contains(joined, "COMANDANTE DA GUARDA") ||
			strings.Contains(joined, "PREFEITO MUNICIPAL"))
}

// isForeignPassportCard 识别非巴西护照卡头。
func isForeignPassportCard(joined string) bool {
	if !containsAny(joined, "PASSAPORTE", "PASSPORT", "PASAPORTE", "PASSEPORT", "PASSAPORTD") {
		return false
	}
	if containsAny(joined, "REPUBLICA FEDERATIVA DO BRASIL", "P<BRA", "P BRA", "BRASILEIRO", "BRASILEIRA") {
		return false
	}
	return true
}

// containsAny 判断文本是否包含任一子串。
func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// isUnsupportedBrazilCard 判断是否为无巴西字段定义的非目标版式。
func isUnsupportedBrazilCard(kind string) bool {
	switch kind {
	case "non_target_ctps", "non_target_rnm", "non_target_professional", "non_target_functional":
		return true
	}
	return false
}

// resolveKind 分类结果与申报合成最终类型：强卡头推翻申报（申报 CNH
// 但卡头是驾照/CIN 时以卡为准）；家族内（RG/CIN）与证据不足时用申报；
// 申报无效默认 RG（旧行为）。
func resolveKind(cc cardClass, declared string) string {
	if cc.strong {
		switch cc.kind {
		case string(TypeCNH), string(TypeCIN):
			return cc.kind
		}
		// 非目标版式在 Extract 层只返回空字段；DetectType 保持接口兼容，
		// 落到申报/默认。
	}
	switch Type(declared) {
	case TypeCIN, TypeRG, TypeCNH:
		return declared
	}
	if cc.strong {
		return cc.kind
	}
	return string(TypeRG)
}

// Extract 逐面提取并合并版式行与机读区字段。
func (BrazilScheme) Extract(frontRows, backRows []string, declared string) (map[string]any, map[string]string) {
	// 身份证件按双面同时检查：卡头分类/类型路由合并正反面文本，
	// 避免正面为肖像面或背面才有标题时误路由。
	allRows := make([]string, 0, len(frontRows)+len(backRows))
	allRows = append(allRows, frontRows...)
	allRows = append(allRows, backRows...)
	kind := Type(BrazilScheme{}.DetectType(allRows, declared))
	panel := map[string]any{
		"documentType":  string(kind),
		"typeDetection": typeDetectionNote(kind),
	}

	// 卡头分类（先分类后提取）。无巴西字段定义的版式不报错，
	// 只返回空字段；非巴西证件仅保留可识别姓名。
	cc := classifyCardHead(allRows)
	if cc.kind == "foreign_document" {
		panel["documentType"] = ""
		panel["typeDetection"] = "非巴西证件，仅识别姓名"
		fields := emptyBrazilFields()
		if name := extractForeignName(allRows); name != "" {
			fields["full_name"] = name
		}
		return panel, fields
	}
	if isUnsupportedBrazilCard(cc.kind) {
		panel["documentType"] = ""
		panel["typeDetection"] = cc.note + "，未匹配巴西目标版式，字段留空"
		return panel, emptyBrazilFields()
	}
	if cc.strong {
		panel["typeDetection"] = cc.note + "（以卡头为准，申报 " + declared + "）"
	}

	if kind == TypeCNH {
		cnh, _ := ExtractCnhSide(frontRows)
		if backRows != nil {
			// 正面缺的字段由背面补齐（一致性由 Validate 把关）。
			backCnh, _ := ExtractCnhSide(backRows)
			cnh = MergeCnhSide(cnh, backCnh)
		}
		panel["cnh"] = cnhData(cnh)
		return panel, map[string]string{
			"document_type": string(kind), "full_name": cnh.FullName, "cpf": cnh.CPF,
			"document_number": cnh.DocumentNo, "rg": "", "sex": cnh.Sex,
			"date_of_birth": cnh.DateOfBirth, "issue_date": cnh.IssueDate,
			"expiry_date": cnh.ExpiryDate, "issuing_state": "", "issuing_authority": "",
			"issuing_place": "",
		}
	}

	frontSide, _ := ExtractIdentitySide(frontRows, kind)
	merged := frontSide
	var backSide IdentitySide
	if backRows != nil {
		backSide, _ = ExtractIdentitySide(backRows, kind)
		merged = frontSide
		mergeSide(&merged, backSide)
	}

	// MRZ 机读区（ICAO 9303）：校验位通过时出生/有效期/证件号为权威值，
	// 覆写版面标签提取结果（标签小字行常读失败，MRZ 自带校验位）。
	if mrz, ok := pipeline.ParseMRZ(backRows); ok {
		applyMRZ(&merged, kind, mrz)
		panel["mrz"] = mrzData(mrz)
	} else if mrz, ok := pipeline.ParseMRZ(frontRows); ok {
		applyMRZ(&merged, kind, mrz)
		panel["mrz"] = mrzData(mrz)
	}

	panel["front"] = sideData(frontSide)
	if backRows != nil {
		panel["back"] = sideData(backSide)
	}
	panel["merged"] = sideData(merged)

	docNumber := merged.RG
	if kind == TypeCIN {
		docNumber = merged.CPF // CIN 的对外证件号即 CPF
	}
	return panel, map[string]string{
		"document_type": string(kind), "full_name": merged.FullName, "cpf": merged.CPF,
		"rg": merged.RG, "document_number": docNumber,
		"date_of_birth": merged.DateOfBirth, "issue_date": merged.IssueDate,
		"expiry_date": merged.ExpiryDate, "issuing_state": merged.IssuingState,
		"issuing_authority": merged.IssuingAuthority,
		"issuing_place":     merged.IssuingPlace,
		"sex":               merged.Sex,
	}
}

// Validate 双面校验 + 逐项检查面板。
func (BrazilScheme) Validate(frontRows, backRows []string, docType, today string,
	fields map[string]string) scheme.Result {
	res := scheme.Result{Verdict: "pass", Detail: "双面校验通过"}
	var err error
	if Type(docType) == TypeCNH {
		_, err = ValidateCNH(frontRows, backRows, today)
	} else {
		_, err = ValidateIdentity(frontRows, backRows, Type(docType), today)
	}
	if err != nil {
		res.Verdict = err.Error()
		switch res.Verdict {
		case "mismatch":
			res.Detail = "正反面同字段值冲突"
		case "expired":
			res.Detail = "证件已过期"
		default:
			res.Detail = "必填字段缺失或形状非法"
		}
	}
	res.Fields = fields

	// 字段级检查（独立于整体 verdict，用于面板展示）。
	check := func(key, label string, pass, warn bool, detail string) {
		res.Checks = append(res.Checks, scheme.Check{Key: key, Label: label, Pass: pass, Warn: warn, Detail: detail})
	}
	cpf := fields["cpf"]
	check("cpf_checksum", "CPF 校验位", cpf == "" || ValidCPF(cpf), false, fmtField(cpf, "校验位"))
	dob := fields["date_of_birth"]
	check("dob_sane", "出生日期合理",
		dob != "" && dob <= today && dob >= "1850-01-01", false, fmtField(dob, ""))
	issue, expiry := fields["issue_date"], fields["expiry_date"]
	check("dates_order", "签发晚于出生、有效期晚于签发",
		issue == "" || dob == "" || issue >= dob, false,
		"出生 "+orDash(dob)+" / 签发 "+orDash(issue)+" / 有效期 "+orDash(expiry))
	core := 0
	for _, k := range []string{"full_name", "cpf", "date_of_birth"} {
		if fields[k] != "" {
			core++
		}
	}
	check("core_fields", "核心字段完整度", core == 3, core < 3,
		"姓名/CPF/出生 命中 "+itoa(core)+"/3")
	check("final", "双面合并校验", res.Verdict == "pass", res.Verdict == "mismatch", res.Detail)
	return res
}

// AnchorWords 页面高亮用标签锚点词表。
func (BrazilScheme) AnchorWords() []string {
	return []string{"NOME", "CPF", "REGISTRO", "GERAL", "NASCIMENTO", "VALIDADE",
		"EXPEDICAO", "EMISSAO", "ORGAO", "FILIACAO", "NATURALIDADE", "IDENTIDADE",
		"HABILITACAO", "REPUBLICA", "GOVERNO", "ESTADO", "SECRETARIA"}
}

// —— 面板与展示辅助（原宿主逻辑下沉到配方）——

func typeDetectionNote(kind Type) string {
	switch kind {
	case TypeCNH:
		return "卡头词 CARTEIRA NACIONAL DE HABILITACAO → br_cnh"
	case TypeCIN:
		return "IDENTIDADE NACIONAL / REGISTRO GERAL - CPF → br_cin"
	default:
		return "未命中 CIN/CNH 特征 → 按 br_rg 规则（CARTEIRA DE IDENTIDADE）"
	}
}

func sideData(side IdentitySide) map[string]any {
	return map[string]any{
		"full_name": side.FullName, "cpf": side.CPF, "rg": side.RG,
		"date_of_birth": side.DateOfBirth, "issue_date": side.IssueDate,
		"expiry_date": side.ExpiryDate, "issuing_state": side.IssuingState,
		"issuing_authority": side.IssuingAuthority, "issuing_place": side.IssuingPlace,
		"sex": side.Sex, "indefinite": side.Indefinite,
	}
}

func cnhData(side CnhSide) map[string]any {
	return map[string]any{
		"full_name": side.FullName, "cpf": side.CPF,
		"document_number": side.DocumentNo, "date_of_birth": side.DateOfBirth,
		"issue_date": side.IssueDate, "expiry_date": side.ExpiryDate,
		"sex": side.Sex,
	}
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func fmtField(v, suffix string) string {
	if v == "" {
		return "未提取"
	}
	if suffix != "" {
		return v + " " + suffix
	}
	return v
}

func orDash(v string) string {
	if v == "" {
		return "—"
	}
	return v
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// applyMRZ 用机读区字段覆盖（MRZ 校验位通过，权威性高于版面标签）。
func applyMRZ(side *IdentitySide, kind Type, m pipeline.MRZFields) {
	if m.DateOfBirth != "" {
		side.DateOfBirth = m.DateOfBirth
	}
	if m.ExpiryDate != "" {
		side.ExpiryDate = m.ExpiryDate
	}
	if kind == TypeRG && m.DocumentNumber != "" {
		side.RG = m.DocumentNumber
	}
	if m.Sex != "" {
		side.Sex = m.Sex
	}
	if side.FullName == "" && len(m.NameWords) > 0 {
		side.FullName = m.MRZName()
	}
}

func mrzData(m pipeline.MRZFields) map[string]any {
	return map[string]any{
		"valid": m.Valid, "checksPassed": m.ChecksPassed, "compositeOk": m.CompositeOK,
		"documentNumber": m.DocumentNumber, "dateOfBirth": m.DateOfBirth,
		"expiryDate": m.ExpiryDate, "sex": m.Sex, "nationality": m.Nationality,
		"name": m.MRZName(),
	}
}

// emptyBrazilFields 返回与 Extract 各分支键集一致的空字段。
func emptyBrazilFields() map[string]string {
	return map[string]string{
		"document_type": "", "full_name": "", "cpf": "", "rg": "",
		"document_number": "", "date_of_birth": "", "issue_date": "",
		"expiry_date": "", "issuing_state": "", "issuing_authority": "",
		"issuing_place": "", "sex": "",
	}
}
