package onnx

import (
	"regexp"
	"strings"
	"time"

	"veriface/internal/core/ocr/onnx/brazil"
	"veriface/internal/core/ocr/onnx/pipeline"
)

var (
	rePassportSurname = regexp.MustCompile(`\b(?:SOBRENOME(?:S)?(?:\s*/\s*SURNAME)?|SURNAME)\b`)
	rePassportGiven   = regexp.MustCompile(`\b(?:NOME\s*\(S\)?(?:\s*/\s*GIVEN\s+NAMES?)?|GIVEN\s+NAMES?|NOME)\b`)
	rePassportNumber  = regexp.MustCompile(`\b(?:(?:PASSAPORTE|PASAPORTE|PASSEPORT)(?:\s*/\s*PASSPORT)?|PASSPORT)\s*(?:N[O0º°.]*|NO\.?|NUMBER|NUM)?`)
	rePassportDOB     = regexp.MustCompile(`\b(?:DATA\s+(?:DE\s+)?NASCIMENTO|DATA\s+NASC\.?|DATE\s+OF\s+BIRTH|NASCIMENTO)(?:\s*/\s*(?:DATE\s+OF\s+BIRTH|DATA\s+(?:DE\s+)?NASCIMENTO))?\b`)
	rePassportExpiry  = regexp.MustCompile(`\b(?:DATA\s+(?:DE\s+)?VALIDADE|DATA\s+(?:DE\s+)?EXPIRACAO|DATE\s+OF\s+EXPIRY|EXPIRY(?:\s+DATE)?|VALIDADE)(?:\s*/\s*(?:DATE\s+OF\s+EXPIRY|EXPIRY(?:\s+DATE)?|DATA\s+(?:DE\s+)?VALIDADE|DATA\s+(?:DE\s+)?EXPIRACAO))?\b`)
	rePassportIssue   = regexp.MustCompile(`\b(?:DATA\s+(?:DE\s+)?EMISSAO|DATA\s+(?:DE\s+)?EXPEDICAO|DATE\s+OF\s+ISSUE|ISSUE\s+DATE|EMISSAO)(?:\s*/\s*(?:DATE\s+OF\s+ISSUE|ISSUE\s+DATE|DATA\s+(?:DE\s+)?EMISSAO|DATA\s+(?:DE\s+)?EXPEDICAO))?\b`)
	rePassportSex     = regexp.MustCompile(`\b(?:SEXO(?:\s*/\s*SEX)?|SEX)\b`)
	rePassportNat     = regexp.MustCompile(`\b(?:NACIONALIDADE(?:\s*/\s*NATIONALITY)?|NATIONALITY)\b`)
	rePassportAuth    = regexp.MustCompile(`\b(?:AUTORIDADE(?:\s*/\s*AUTHORITY)?|AUTHORITY)\b`)
	rePassportNextLbl = regexp.MustCompile(`\b(?:SOBRENOME|SURNAME|NOME\s*\(S\)?|GIVEN\s+NAMES?|NACIONALIDADE|NATIONALITY|DATA\s+(?:DE\s+)?(?:NASCIMENTO|NASC|EMISSAO|EXPEDICAO|VALIDADE|EXPIRACAO)|DATE\s+OF\s+(?:BIRTH|ISSUE|EXPIRY)|VALIDADE|EMISSAO|SEXO|SEX|AUTORIDADE|AUTHORITY|PASSAPORTE|PASSPORT|PASAPORTE|PASSEPORT|TIPO|TYPE|PAIS|ISSUING|LOCAL|FILIACAO|FILIATION|NATURALIDADE|ASSINATURA|SIGNATURE)\b`)
	rePassportISO     = regexp.MustCompile(`\b(\d{4})[/.-](\d{1,2})[/.-](\d{1,2})\b`)
	rePassportDMY     = regexp.MustCompile(`\b(\d{1,2})[\s./-]+([A-Z]{3,9})[\s./-]+(\d{4})\b`)
	rePassportSexVal  = regexp.MustCompile(`\b(MASCULINO|FEMININO|M|F)\b`)
	rePassportToken   = regexp.MustCompile(`\b[A-Z0-9]{6,12}\b`)
)

// passportFields 优先解析 TD3，缺字段时用资料页标签兜底。
func passportFields(sides []*side) (map[string]string, string) {
	fields := map[string]string{
		"full_name": "", "passport_number": "", "date_of_birth": "",
		"expiry_date": "", "issue_date": "", "nationality": "", "sex": "",
		"issuing_authority": "",
	}
	for _, sd := range sides {
		if mrz, ok := pipeline.ParseMRZ(sd.fieldRows); ok && mrz.Format == "TD3" {
			fields["full_name"] = mrz.MRZName()
			fields["passport_number"] = mrz.DocumentNumber
			fields["date_of_birth"] = mrz.DateOfBirth
			fields["expiry_date"] = mrz.ExpiryDate
			fields["nationality"] = mrz.Nationality
			fields["sex"] = mrz.Sex
			break
		}
	}
	for k, v := range passportDataPageFields(sides) {
		if v != "" && fields[k] == "" {
			fields[k] = v
		}
	}
	return fields, "passport"
}

// passportDataPageFields 从护照资料页标签行提取兜底字段。
func passportDataPageFields(sides []*side) map[string]string {
	var lines []string
	for _, sd := range sides {
		var rows []string
		if len(sd.rows) > 0 {
			rows = pipeline.RowTexts(sd.rows)
		} else {
			rows = sd.fieldRows
		}
		for _, row := range rows {
			for _, part := range strings.Split(row, "\n") {
				if n := strings.TrimSpace(brazil.Normalize(part)); n != "" {
					lines = append(lines, n)
				}
			}
		}
	}
	out := map[string]string{}
	surname := passportLabelValue(lines, rePassportSurname, cleanPassportName)
	given := passportLabelValue(lines, rePassportGiven, cleanPassportName)
	if surname != "" || given != "" {
		out["full_name"] = strings.TrimSpace(surname + " " + given)
	}
	out["passport_number"] = passportLabelValue(lines, rePassportNumber, cleanPassportNumber)
	out["date_of_birth"] = passportLabelValue(lines, rePassportDOB, passportDate)
	out["expiry_date"] = passportLabelValue(lines, rePassportExpiry, passportDate)
	out["issue_date"] = passportLabelValue(lines, rePassportIssue, passportDate)
	out["sex"] = passportLabelValue(lines, rePassportSex, cleanPassportSex)
	out["nationality"] = passportLabelValue(lines, rePassportNat, cleanPassportNationality)
	out["issuing_authority"] = passportLabelValue(lines, rePassportAuth, cleanPassportAuthority)
	return out
}

// passportLabelValue 在标签后同行或向下两行查找字段值。
func passportLabelValue(lines []string, label *regexp.Regexp, clean func(string) string) string {
	for i, line := range lines {
		loc := label.FindStringIndex(line)
		if loc == nil {
			continue
		}
		rest := trimPassportValue(line[loc[1]:])
		if v := clean(rest); v != "" {
			return v
		}
		for j := i + 1; j < len(lines) && j <= i+2; j++ {
			if rePassportNextLbl.MatchString(lines[j]) {
				break
			}
			if v := clean(lines[j]); v != "" {
				return v
			}
		}
	}
	return ""
}

// trimPassportValue 去掉标签后的分隔符并在下一标签前截断。
func trimPassportValue(s string) string {
	s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), ":/.-|"))
	if loc := rePassportNextLbl.FindStringIndex(s); loc != nil {
		s = s[:loc[0]]
	}
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), ":/.-|"))
}

// cleanPassportName 清理姓名候选并拒绝标签残留。
func cleanPassportName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
			lastSpace = false
		case r == ' ' || r == '\t':
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
		case r == '\'' || r == '-' || r == '.':
			b.WriteRune(r)
		}
	}
	name := strings.TrimSpace(b.String())
	name = brazil.RepairOcrNameDigits(name)
	if len(name) < 2 || strings.ContainsAny(name, "0123456789") {
		return ""
	}
	upper := strings.ToUpper(name)
	for _, bad := range []string{"PASSAPORTE", "PASSPORT", "PASAPORTE", "PASSEPORT", "SOBRENOME", "SURNAME", "GIVEN", "NOME", "DATA", "DATE", "SEXO", "SEX", "NACIONALIDADE", "NATIONALITY", "AUTORIDADE", "AUTHORITY", "REPUBLICA", "BRASIL", "TIPO", "TYPE", "PAIS", "ISSUING", "VALIDADE"} {
		if strings.Contains(upper, bad) {
			return ""
		}
	}
	return name
}

// cleanPassportNumber 清理护照号候选。
func cleanPassportNumber(s string) string {
	for _, tok := range rePassportToken.FindAllString(strings.ToUpper(s), -1) {
		if !strings.ContainsAny(tok, "0123456789") {
			continue
		}
		if looksLikePassportDateDigits(tok) {
			continue
		}
		return tok
	}
	return ""
}

// looksLikePassportDateDigits 判断纯数字令牌是否像紧凑日期。
func looksLikePassportDateDigits(tok string) bool {
	if len(tok) != 8 {
		return false
	}
	_, err := time.Parse("20060102", tok)
	return err == nil
}

// passportDate 从文本中提取并规范化日期。
func passportDate(s string) string {
	if m := rePassportISO.FindStringSubmatch(s); m != nil {
		if t, err := time.Parse("2006-1-2", m[1]+"-"+m[2]+"-"+m[3]); err == nil {
			return t.Format("2006-01-02")
		}
	}
	if v := brazil.ParseDate(s); v != "" {
		return v
	}
	if m := rePassportDMY.FindStringSubmatch(s); m != nil {
		month := passportMonth(m[2])
		if month > 0 {
			y, d := atoiEngine(m[3]), atoiEngine(m[1])
			t := time.Date(y, time.Month(month), d, 0, 0, 0, 0, time.UTC)
			if t.Year() == y && int(t.Month()) == month && t.Day() == d {
				return t.Format("2006-01-02")
			}
		}
	}
	return ""
}

// passportMonth 将英文/葡文月份缩写转为月份号。
func passportMonth(s string) int {
	if len(s) > 3 {
		s = s[:3]
	}
	switch s {
	case "JAN":
		return 1
	case "FEV", "FEB":
		return 2
	case "MAR":
		return 3
	case "ABR", "APR":
		return 4
	case "MAI", "MAY":
		return 5
	case "JUN":
		return 6
	case "JUL":
		return 7
	case "AGO", "AUG":
		return 8
	case "SET", "SEP":
		return 9
	case "OUT", "OCT":
		return 10
	case "NOV":
		return 11
	case "DEZ", "DEC":
		return 12
	}
	return 0
}

// atoiEngine 解析非负整数。
func atoiEngine(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// cleanPassportSex 清理性别候选。
func cleanPassportSex(s string) string {
	m := rePassportSexVal.FindString(strings.ToUpper(s))
	switch m {
	case "M", "MASCULINO":
		return "M"
	case "F", "FEMININO":
		return "F"
	}
	return ""
}

// cleanPassportNationality 清理国籍候选并统一国家码。
func cleanPassportNationality(s string) string {
	upper := strings.ToUpper(strings.TrimSpace(s))
	if upper == "" {
		return ""
	}
	switch {
	case strings.Contains(upper, "BRASILEIR"), upper == "BRA", strings.Contains(upper, "BRAZIL"):
		return "BRA"
	case strings.Contains(upper, "ITALIAN"):
		return "ITA"
	case strings.Contains(upper, "VENEZUEL"):
		return "VEN"
	case strings.Contains(upper, "HAIT"):
		return "HTI"
	case strings.Contains(upper, "PARAGUAI"), strings.Contains(upper, "PARAGUAY"):
		return "PRY"
	case strings.Contains(upper, "BOLIVIAN"):
		return "BOL"
	case strings.Contains(upper, "ARGENTIN"):
		return "ARG"
	case strings.Contains(upper, "URUGUAI"), strings.Contains(upper, "URUGUAY"):
		return "URY"
	}
	fields := strings.FieldsFunc(upper, func(r rune) bool { return !(r >= 'A' && r <= 'Z') })
	for _, f := range fields {
		if len(f) == 3 && f != "SEX" && f != "THE" {
			return f
		}
	}
	return ""
}

// cleanPassportAuthority 清理签发机关候选。
func cleanPassportAuthority(s string) string {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" {
		return ""
	}
	if rePassportNextLbl.MatchString(s) {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '/' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
