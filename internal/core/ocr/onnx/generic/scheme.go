// Package generic 为非巴西证件（national_id / cn_resident_id）提供兜底配方。
//
// 它不是版式模型：优先使用 MRZ 与标签，标签缺失时用保守启发式；目标是在没有
// 专用 Scheme 时仍能回填姓名、证件号和有效期，缺失字段保持空串而不是猜值。
package generic

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"veriface/internal/core/ocr/onnx/pipeline"
	"veriface/internal/core/ocr/onnx/scheme"
)

// Scheme 通用证件配方。
type Scheme struct{}

var _ scheme.Scheme = Scheme{}

// NewScheme 返回通用证件配方。
func NewScheme() Scheme { return Scheme{} }

func (Scheme) ID() string { return "generic" }

func (Scheme) Types() []string { return []string{"national_id", "cn_resident_id"} }

// DetectType 申报类型优先；无法区分时按 national_id 处理。
func (Scheme) DetectType(_ []string, declared string) string {
	d := strings.ToLower(strings.TrimSpace(declared))
	if d == "cn_resident_id" {
		return d
	}
	return "national_id"
}

func (Scheme) AnchorRows(rows [][]pipeline.Line, _ string) []string {
	return pipeline.RowTexts(rows)
}

func (Scheme) AnchorWords() []string {
	return []string{"NAME", "FULL NAME", "SURNAME", "NOME", "姓名", "DOCUMENT",
		"ID", "身份证", "证件号", "号码", "EXPIRY", "VALID", "有效期"}
}

// Extract 先取 MRZ，再用标签与保守启发式补缺；缺失字段保持空串。
func (s Scheme) Extract(frontRows, backRows []string, declared string) (map[string]any, map[string]string) {
	kind := s.DetectType(nil, declared)
	rows := append(append([]string{}, frontRows...), backRows...)
	fields := map[string]string{
		"document_type": kind, "full_name": "", "document_number": "",
		"expiry_date": "", "date_of_birth": "", "issue_date": "",
		"cpf": "", "rg": "", "issuing_state": "", "issuing_authority": "",
		"issuing_place": "", "sex": "", "nationality": "",
	}
	if mrz, ok := pipeline.ParseMRZ(rows); ok {
		fields["full_name"] = mrz.MRZName()
		fields["document_number"] = mrz.DocumentNumber
		fields["expiry_date"] = mrz.ExpiryDate
		fields["date_of_birth"] = mrz.DateOfBirth
		fields["nationality"] = mrz.Nationality
		fields["sex"] = mrz.Sex
	}
	if fields["full_name"] == "" {
		fields["full_name"] = labelName(rows)
	}
	if fields["document_number"] == "" {
		fields["document_number"] = labelNumber(rows)
	}
	if fields["expiry_date"] == "" {
		fields["expiry_date"] = labelExpiry(rows)
	}
	panel := map[string]any{
		"documentType": kind,
		"merged": map[string]any{
			"full_name": fields["full_name"], "document_number": fields["document_number"],
			"expiry_date": fields["expiry_date"], "date_of_birth": fields["date_of_birth"],
			"nationality": fields["nationality"], "sex": fields["sex"],
		},
	}
	return panel, fields
}

// Validate 只做完整性、日期格式与过期检查；未识别字段不伪造。
func (s Scheme) Validate(_ []string, _ []string, docType, today string, fields map[string]string) scheme.Result {
	kind := s.DetectType(nil, docType)
	res := scheme.Result{Verdict: "pass", Detail: "通用证件字段可用", Fields: fields}
	expiry := strings.TrimSpace(fields["expiry_date"])
	switch {
	case strings.TrimSpace(fields["full_name"]) == "" || strings.TrimSpace(fields["document_number"]) == "":
		res.Verdict, res.Detail = "incomplete", "姓名或证件号缺失"
	case expiry != "" && today != "" && expiry < today:
		res.Verdict, res.Detail = "expired", "证件已过期"
	case expiry != "" && !validISODate(expiry):
		res.Verdict, res.Detail = "invalid_date", "有效期格式非法"
	}
	res.Checks = []scheme.Check{
		{Key: "name", Label: "姓名", Pass: fields["full_name"] != "", Detail: "姓名回填"},
		{Key: "number", Label: "证件号", Pass: fields["document_number"] != "", Detail: "证件号回填"},
		{Key: "expiry", Label: "有效期", Pass: expiry != "" && validISODate(expiry), Warn: expiry == "", Detail: expiry},
		{Key: "type", Label: "证件类型", Pass: kind != "", Detail: kind},
	}
	return res
}

var (
	reNameLabel   = regexp.MustCompile(`(?i)\b(?:FULL\s+NAME|SURNAME|NAME|NOME|NOMBRE)\b`)
	reDocLabel    = regexp.MustCompile(`(?i)\b(?:DOCUMENT\s*(?:NO|NUMBER)?|CARD\s*(?:NO|NUMBER)?|ID\s*(?:NO|NUMBER)?|PASSPORT\s*(?:NO|NUMBER)?)\b`)
	reExpiryLabel = regexp.MustCompile(`(?i)\b(?:EXPIRY|EXPIRATION|VALID\s+(?:UNTIL|TO)|VALIDADE)\b`)
	reToken       = regexp.MustCompile(`[A-Z0-9][A-Z0-9<\-]{5,}`)
	reYearFirst   = regexp.MustCompile(`\b(?:19|20)\d{2}[-/.]\d{1,2}[-/.]\d{1,2}\b`)
	reDayFirst    = regexp.MustCompile(`\b\d{1,2}[-/.]\d{1,2}[-/.](?:19|20)\d{2}\b`)
	reCN          = regexp.MustCompile(`\d{4}\s*年\s*\d{1,2}\s*月\s*\d{1,2}\s*日?`)
)

var headerWords = []string{
	"REPUBLIC", "GOVERNMENT", "IDENTITY", "CARD", "DOCUMENT", "NATIONAL",
	"BIRTH", "DATE", "EXPIRY", "VALID", "ADDRESS", "SEX", "FILIATION",
	"NAME", "HEADER", "中华人民共和国", "居民身份证", "身份证", "姓名", "名字",
	"签发", "有效", "地址", "性别", "出生",
}

// labelName 优先取姓名标签后的值，其次取最长的姓名形状行。
func labelName(rows []string) string {
	for i, row := range rows {
		value := labelAfter(row, reNameLabel)
		if value == "" {
			value = afterAny(row, "姓名", "名字")
		}
		if isName(value) {
			return value
		}
		for j := i + 1; j < len(rows) && j <= i+3; j++ {
			if v := cleanValue(rows[j]); isName(v) {
				return v
			}
		}
	}
	best := ""
	for _, row := range rows {
		v := cleanValue(row)
		if isName(v) && len([]rune(v)) > len([]rune(best)) {
			best = v
		}
	}
	return best
}

// labelNumber 优先取证件号标签后的值，其次取最长的带数字令牌。
func labelNumber(rows []string) string {
	for _, row := range rows {
		value := labelAfter(row, reDocLabel)
		if value == "" {
			value = afterAny(row, "证件号", "身份证号", "公民身份号码", "号码", "编号")
		}
		if token := firstToken(value); token != "" && !looksLikeDateToken(token) {
			return token
		}
	}
	best := ""
	for _, row := range rows {
		for _, token := range reToken.FindAllString(strings.ToUpper(row), -1) {
			if len(token) < 6 || looksLikeDateToken(token) || isHeaderWord(token) || countDigits(token) == 0 {
				continue
			}
			if len(token) > len(best) {
				best = token
			}
		}
	}
	return best
}

// labelExpiry 优先取有效期标签附近的最新日期；无标签时取全文最新日期。
func labelExpiry(rows []string) string {
	for i, row := range rows {
		if !reExpiryLabel.MatchString(row) && !strings.Contains(row, "有效期") &&
			!strings.Contains(row, "有效期限") && !strings.Contains(row, "有效期至") {
			continue
		}
		var candidates []string
		candidates = append(candidates, parseDates(row)...)
		for j := i + 1; j < len(rows) && j <= i+2; j++ {
			candidates = append(candidates, parseDates(rows[j])...)
		}
		if len(candidates) > 0 {
			sort.Strings(candidates)
			return candidates[len(candidates)-1]
		}
	}
	var all []string
	for _, row := range rows {
		all = append(all, parseDates(row)...)
	}
	if len(all) == 0 {
		return ""
	}
	sort.Strings(all)
	return all[len(all)-1]
}

func labelAfter(row string, re *regexp.Regexp) string {
	loc := re.FindStringIndex(row)
	if loc == nil {
		return ""
	}
	return cleanValue(row[loc[1]:])
}

func afterAny(row string, labels ...string) string {
	for _, label := range labels {
		if idx := strings.Index(row, label); idx >= 0 {
			return cleanValue(row[idx+len(label):])
		}
	}
	return ""
}

func cleanValue(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSpace(strings.TrimLeft(s, ":：-|/"))
}

func isName(v string) bool {
	runes := []rune(strings.TrimSpace(v))
	if len(runes) < 2 || len(runes) > 64 {
		return false
	}
	upper := strings.ToUpper(v)
	for _, word := range headerWords {
		if strings.Contains(upper, word) {
			return false
		}
	}
	var letters, digits, cjk int
	for _, r := range runes {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
			letters++
		case r >= 0x4E00 && r <= 0x9FFF:
			cjk++
		}
	}
	if digits > 0 || letters+cjk < 2 {
		return false
	}
	if float64(letters+cjk)/float64(len(runes)) < 0.7 {
		return false
	}
	if cjk > 0 && len(runes) > 6 {
		return false
	}
	if cjk == 0 && (len(strings.Fields(v)) < 1 || len(strings.Fields(v)) > 5) {
		return false
	}
	return true
}

func firstToken(s string) string {
	return reToken.FindString(strings.ToUpper(s))
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

func isHeaderWord(token string) bool {
	upper := strings.ToUpper(token)
	for _, word := range headerWords {
		if upper == word || strings.Contains(upper, word) {
			return true
		}
	}
	switch upper {
	case "NAME", "DOCUMENT", "EXPIRY", "VALID", "NUMBER":
		return true
	}
	return false
}

// looksDate 判断 8 位纯数字是否为 YYYYMMDD，避免把日期当证件号。
func looksDate(token string) bool {
	if len(token) != 8 || countDigits(token) != 8 {
		return false
	}
	_, ok := parseISODate(token[0:4], token[4:6], token[6:8])
	return ok
}

// looksLikeDateToken 判断令牌是否为日期形状（含分隔符），避免把有效期当证件号。
func looksLikeDateToken(token string) bool {
	if looksDate(token) {
		return true
	}
	if countLetters(token) > 0 {
		return false
	}
	return len(parseDates(token)) > 0
}

func countLetters(s string) int {
	n := 0
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= 0x4E00 && r <= 0x9FFF) {
			n++
		}
	}
	return n
}

// parseDates 提取中文日期与带分隔符日期，返回 ISO 字符串（去重）。
func parseDates(s string) []string {
	var out []string
	for _, m := range reCN.FindAllString(strings.TrimSpace(s), -1) {
		parts := regexp.MustCompile(`\d+`).FindAllString(m, -1)
		if len(parts) == 3 {
			if iso, ok := parseISODate(parts[0], parts[1], parts[2]); ok {
				out = append(out, iso)
			}
		}
	}
	for _, m := range reYearFirst.FindAllString(s, -1) {
		parts := regexp.MustCompile(`\d+`).FindAllString(m, -1)
		if len(parts) == 3 {
			if iso, ok := parseISODate(parts[0], parts[1], parts[2]); ok {
				out = append(out, iso)
			}
		}
	}
	for _, m := range reDayFirst.FindAllString(s, -1) {
		parts := regexp.MustCompile(`\d+`).FindAllString(m, -1)
		if len(parts) != 3 {
			continue
		}
		a, b, year := atoi(parts[0]), atoi(parts[1]), parts[2]
		day, month := a, b
		if b > 12 && a <= 12 {
			day, month = b, a
		}
		if iso, ok := parseISODate(year, itoa(month), itoa(day)); ok {
			out = append(out, iso)
		}
	}
	sort.Strings(out)
	return uniqueStrings(out)
}

func parseISODate(year, month, day string) (string, bool) {
	y, m, d := atoi(year), atoi(month), atoi(day)
	if y < 1900 || y > 2100 || m < 1 || m > 12 || d < 1 || d > 31 {
		return "", false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func validISODate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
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

func uniqueStrings(in []string) []string {
	if len(in) < 2 {
		return in
	}
	out := in[:1]
	for _, v := range in[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}
