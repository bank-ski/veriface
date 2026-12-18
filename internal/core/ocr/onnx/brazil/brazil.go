// Package brazil 迁移 idswyft 的巴西证件（RG/CIN/CNH）版式规则：
// 关键词锚定字段提取、CPF 校验位兜底、CNH 数字版式、
// 类型互斥与双面校验。规则来源 team-idswyft fork（MIT）的
// shared/src/verification/models/brazilIdentity.ts，行为按其测试口径保持。
// 仅做本地文本校验：CPF 校验位不代表 Receita Federal 在册。
package brazil

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Type 巴西证件类型。
type Type string

const (
	TypeCIN Type = "br_cin"
	TypeRG  Type = "br_rg"
	TypeCNH Type = "br_cnh"
)

// Error 是校验失败（invalid/expired/mismatch）。
type Error struct{ Reason string }

func (e *Error) Error() string { return e.Reason }

func errReason(reason string) error { return &Error{Reason: reason} }

// Normalize NFD 去变音符 + 大写（与 idswyft normalized 一致）。
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return strings.ToUpper(strings.ReplaceAll(b.String(), "\r", ""))
}

var statesByFullName = map[string]string{
	"ACRE": "AC", "ALAGOAS": "AL", "AMAPA": "AP", "AMAZONAS": "AM", "BAHIA": "BA",
	"CEARA": "CE", "DISTRITO FEDERAL": "DF", "ESPIRITO SANTO": "ES", "GOIAS": "GO",
	"MARANHAO": "MA", "MATO GROSSO DO SUL": "MS", "MATO GROSSO": "MT",
	"MINAS GERAIS": "MG", "PARA": "PA", "PARAIBA": "PB", "PARANA": "PR",
	"PERNAMBUCO": "PE", "PIAUI": "PI", "RIO DE JANEIRO": "RJ",
	"RIO GRANDE DO NORTE": "RN", "RIO GRANDE DO SUL": "RS", "RONDONIA": "RO",
	"RORAIMA": "RR", "SANTA CATARINA": "SC", "SAO PAULO": "SP", "SERGIPE": "SE",
	"TOCANTINS": "TO",
}

var stateCodes = []string{"AC", "AL", "AP", "AM", "BA", "CE", "DF", "ES", "GO", "MA",
	"MT", "MS", "MG", "PA", "PB", "PR", "PE", "PI", "RJ", "RN", "RS", "RO", "RR",
	"SC", "SP", "SE", "TO"}

var reNextLabel = regexp.MustCompile(`^(?:NOME|FILIACAO|FIJACAO|PIJACAO|PILIACAO|FILACAO|FILJACAO|FILUACAO|ILUACAO|ILIACAO|ILUACAO|CPF|REGISTRO|DATA|NASCIMENTO|NATURALIDADE|VALIDADE|SEXO|NACIONALIDADE|ORGAO|ASSINATURA|DOC\.?\s*ORIGEM)\b`)

// IsNextLabel 判断行是否以字段标签开头（值行收集的停止条件）。
func IsNextLabel(line string) bool { return reNextLabel.MatchString(line) }

// candidates 收集 label 命中行的值候选：同行 label 后剩余文本，以及后续
// 1–3 行（遇字段标签停、跳过纯英文标签行与无字母数字的噪声行，如 "***年*"）。
// lines 为 Normalize 后的行序列。
func candidates(lines []string, label *regexp.Regexp, reject func(rest string) bool) []string {
	merged := joinRegistroGeral(lines)
	var out []string
	for i, line := range merged {
		end := -1
		if label == reCPFLabel {
			// Go RE2 不支持 (?=\d|\b) lookahead；用等价扫描器兼容
			// 「CPF111444777/35」这类标签与数字粘连的写法。
			end = cpfLabelEnd(line)
		} else if loc := label.FindStringIndex(line); loc != nil {
			end = loc[1]
		}
		if end < 0 {
			continue
		}
		rest := stripBilingualLabelSuffix(strings.TrimSpace(line[end:]))
		if reject != nil && reject(rest) {
			// 标签变体行（Nome Social 等）：其邻行也是标签而非值，整行跳过。
			continue
		}
		if rest != "" {
			out = append(out, rest)
		}

		for offset := 1; offset <= 3 && i+offset < len(merged); offset++ {
			value := merged[i+offset]
			if reNextLabel.MatchString(value) {
				break
			}
			if isEnglishLabelLine(value) || isNoiseLine(value) {
				continue
			}
			out = append(out, value)
			break
		}
	}
	return out
}

// isNoiseLine 噪声行：不含任何 ASCII 字母或数字（星号/CJK 乱码占位等），
// 不能当作标签值。
func isNoiseLine(line string) bool {
	for i := 0; i < len(line); i++ {
		c := line[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// joinRegistroGeral 把跨行的 REGISTRO / GERAL 合并为一行。
func joinRegistroGeral(lines []string) []string {
	re := regexp.MustCompile(`^REGISTRO\s*$`)
	var out []string
	for i := 0; i < len(lines); i++ {
		// GERAL 在下一行行首即合并（idswyft 的 replace 语义，行内剩余保留）。
		if re.MatchString(lines[i]) && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "GERAL") {
			out = append(out, "REGISTRO GERAL"+strings.TrimPrefix(lines[i+1], "GERAL"))
			i++
			continue
		}
		out = append(out, lines[i])
	}
	return out
}

var reBilingualLabel = regexp.MustCompile(`^\s*(?:/\s*(?:DATE OF BIRTH|DATE OF ISSUE|EXPIRY DATE|PERSONAL NUMBER|NAME))?\s*[:.\-]?\s*`)

func stripBilingualLabelSuffix(s string) string {
	// 形如 "NOME/Name: MARIA ..." 的 label 剩余部分，去掉行首的
	// "/ English label" 与标点。
	return strings.TrimSpace(reBilingualLabel.ReplaceAllString(strings.TrimSpace(s), ""))
}

func isEnglishLabelLine(line string) bool {
	switch strings.TrimSpace(line) {
	case "NAME", "DATE OF BIRTH", "DATE OF ISSUE", "PERSONAL NUMBER", "GERAL":
		return true
	}
	return false
}

// unique 多个不同非空候选视为 mismatch（idswyft unique 语义）。
func unique(values []string) (string, error) {
	seen := map[string]bool{}
	var distinct []string
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		distinct = append(distinct, v)
	}
	if len(distinct) > 1 {
		return "", errReason("mismatch")
	}
	if len(distinct) == 0 {
		return "", nil
	}
	return distinct[0], nil
}

// ValidCPF 巴西 CPF 校验位（mod 11 两次，idswyft 口径）。
func ValidCPF(value string) bool {
	digits := onlyDigits(value)
	if len(digits) != 11 || allSame(digits) {
		return false
	}
	d := make([]int, 11)
	for i, c := range digits {
		d[i] = int(c - '0')
	}
	for length := 9; length <= 10; length++ {
		sum := 0
		for i := 0; i < length; i++ {
			sum += d[i] * (length + 1 - i)
		}
		rem := (sum * 10) % 11
		if rem == 10 {
			rem = 0
		}
		if rem != d[length] {
			return false
		}
	}
	return true
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func allSame(s string) bool {
	for i := 1; i < len(s); i++ {
		if s[i] != s[0] {
			return false
		}
	}
	return len(s) > 0
}

// 日期前不加 \b：OCR 常把 CPF 校验位与日期粘连（"...9605/05/1998"），
// 从 "05/05/2000" 开始仍应命中；月份额外兼容 OCR 把 OUT 读成 00T。
var reDate = regexp.MustCompile(`(\d{1,2})[/.\-\s]+(00T|\d{1,2}|JAN|FEV|MAR|ABR|MAI|JUN|JUL|AGO|SET|OUT|NOV|DEZ)[/.\-\s]+(\d{4})\b`)

// reDateLoose 容忍 OCR 把日期数字读成相近字母（如 2Q24、IS/08/2024）。
var reDateLoose = regexp.MustCompile(`([0-9OQDILSBZ]{1,2})[/.\-\s]+([0-9OQDILSBZ]{1,2})[/.\-\s]+([0-9OQDILSBZ]{4})\b`)

var monthNames = map[string]int{"JAN": 1, "FEV": 2, "MAR": 3, "ABR": 4, "MAI": 5,
	"JUN": 6, "JUL": 7, "AGO": 8, "SET": 9, "OUT": 10, "NOV": 11, "DEZ": 12, "00T": 10}

// ocrDateDigits 仅用于日期数字 token：修复常见 OCR 字母数字混淆。
func ocrDateDigits(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch c {
		case 'O', 'Q', 'D':
			c = '0'
		case 'I', 'L':
			c = '1'
		case 'Z':
			c = '2'
		case 'S':
			c = '5'
		case 'B':
			c = '8'
		case 'G':
			c = '6'
		}
		b.WriteRune(c)
	}
	return b.String()
}

func parseDateMatch(dayRaw, monthRaw, yearRaw string) string {
	month := 0
	if v, ok := monthNames[monthRaw]; ok {
		month = v
	} else if d := onlyDigits(monthRaw); d != "" {
		month, _ = strconv.Atoi(d)
	}
	day, _ := strconv.Atoi(dayRaw)
	year, _ := strconv.Atoi(yearRaw)
	if month < 1 || month > 12 || day < 1 || day > 31 || year < 1850 {
		return ""
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != month || t.Year() != year {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

// ParseDate 支持 dd/mm/yyyy、月份缩写（JAN..DEZ）与多分隔符，返回 ISO 日期；
// OCR 把数字误读成相近字母时按日期位修复；非法日期（如 31/02）返回空。
func ParseDate(value string) string {
	if m := reDate.FindStringSubmatch(value); m != nil {
		if d := parseDateMatch(m[1], m[2], m[3]); d != "" {
			return d
		}
	}
	if m := reDateLoose.FindStringSubmatch(value); m != nil {
		return parseDateMatch(ocrDateDigits(m[1]), ocrDateDigits(m[2]), ocrDateDigits(m[3]))
	}
	return ""
}

// RepairOcrNameDigits OCR 常把圆形大写字母读成数字（JOÃO→J0AO、SILVA→S5LVA）：
// 仅修“字母+数字混排”的词；纯数字词不动（继续按姓名形状失败处理）。
func RepairOcrNameDigits(value string) string {
	words := strings.Fields(value)
	for i, w := range words {
		hasLetter, hasDigit := false, false
		for _, c := range w {
			switch {
			case c >= 'A' && c <= 'Z':
				hasLetter = true
			case c >= '0' && c <= '9':
				hasDigit = true
			}
		}
		if !hasLetter || !hasDigit {
			continue
		}
		r := strings.NewReplacer("0", "O", "1", "I", "5", "S")
		words[i] = r.Replace(w)
	}
	return strings.Join(words, " ")
}

var nonNameHeaderWords = map[string]bool{
	"REPUBLICA": true, "FEDERATIVA": true, "GOVERNO": true, "ESTADO": true,
	"SECRETARIA": true, "SEGURANCA": true, "PUBLICA": true, "POLICIA": true,
	"CIVIL": true, "CARTEIRA": true, "IDENTIDADE": true, "NACIONAL": true,
	"ORGAO": true, "EXPEDIDOR": true,
}

// nameBeforeLabel 两栏合并行里姓名印在 NOME 标签之前：从行尾向前收集
// 连接词（DE/DA/...）与不在卡头词表的长词，收集到的后缀即姓名候选。
func nameBeforeLabel(lines []string) string {
	for _, line := range lines {
		idx := strings.Index(line, "NOME")
		if idx <= 0 {
			continue
		}
		// 排除 NOME SOCIAL。
		if strings.HasPrefix(line[idx:], "NOME SOCIAL") {
			continue
		}
		words := strings.Fields(strings.TrimSpace(line[:idx]))
		var run []string
		for i := len(words) - 1; i >= 0; i-- {
			w := words[i]
			if isConnective(w) && len(run) > 0 {
				run = append([]string{w}, run...)
				continue
			}
			if len(w) >= 3 && !nonNameHeaderWords[w] && isAllUpperAlpha(w) {
				run = append([]string{w}, run...)
				continue
			}
			break
		}
		candidate := strings.Join(run, " ")
		if len(candidate) >= 4 && isNameShape(candidate) {
			return candidate
		}
	}
	return ""
}

func isConnective(w string) bool {
	switch w {
	case "DE", "DA", "DO", "DOS", "DAS", "E":
		return true
	}
	return false
}

func isAllUpperAlpha(w string) bool {
	for _, c := range w {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return len(w) > 0
}

// isUpperWords 允许空格分隔的大写词组（"SAO PAULO"）。
func isUpperWords(s string) bool {
	hasLetter := false
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z':
			hasLetter = true
		case c == ' ':
		default:
			return false
		}
	}
	return hasLetter
}

// isNameShape 姓名形状：字母开头、大写字母/空格/连字符/撇号、≥2 词。
func isNameShape(s string) bool {
	if len(s) < 4 || len(s) > 120 {
		return false
	}
	if s[0] < 'A' || s[0] > 'Z' {
		return false
	}
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z', c == ' ', c == '\'', c == '-':
		default:
			return false
		}
	}
	// 多语种 rec 模型（PP-OCRv5 / ch server）对 Latin 大写行不吐词间空格，
	// 姓名会粘成单 token（RODRIGOSALESDONASCIMENTO）：≥15 字符的长单 token
	// 也视为合法姓名（巴西姓名最短远短于此，其余字段值如 BRASILEIRO 长度不足）。
	return len(strings.Fields(s)) >= 2 || len(s) >= 15
}

// stripLabelNoise 剥掉值候选行首的标签噪声（OCR 把「/」读成数字、
// 以及冒号点号等分隔符），如 "7 NAME" → "NAME"、"3OCIAL7 OOAL NAME" → "OCIAL7 OOAL NAME"。
var reLabelNoise = regexp.MustCompile(`^[\d/:.\-\s]+`)

func stripLabelNoise(s string) string {
	return strings.TrimSpace(reLabelNoise.ReplaceAllString(strings.TrimSpace(s), ""))
}
