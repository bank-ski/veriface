package document

import (
	"encoding/json"
	"strings"
	"unicode"
)

// NormalizeRG 去除巴西 RG 号码中的印刷分隔符。
func NormalizeRG(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "###" {
		return trimmed
	}
	return strings.NewReplacer(".", "", "-", "", "/", "", " ", "").Replace(trimmed)
}

// ValidateRG 校验证件表面可见的州 RG 号码形态：8 或 9 位数字加一位校验位（0-9 或 X）。
// 1983 年圣保罗官方模型未定义公开校验算法，因此这里只校验形态，不验证真伪。
func ValidateRG(raw string) bool {
	normalized := NormalizeRG(raw)
	if len(normalized) < 9 || len(normalized) > 10 {
		return false
	}
	body := normalized[:len(normalized)-1]
	check := normalized[len(normalized)-1]
	for _, r := range body {
		if r < '0' || r > '9' {
			return false
		}
	}
	return (check >= '0' && check <= '9') || check == 'X'
}

// NormalizeCPF 去除 CPF 中的印刷分隔符 ".", "-", "/" 与空白字符。
// 不同巴西证件版式会将同一号码印为 529982247/25、529.982.247-25 或 52998224725；调用方只保存 11 位数字。
// 空输入和字段抽取占位符 "###" 原样返回。
func NormalizeCPF(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "###" {
		return trimmed
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r == '.' || r == '-' || r == '/':
			continue
		case unicode.IsSpace(r):
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ParseJSONObject 从模型输出中提取第一个 JSON 对象，兼容 markdown 代码围栏或前置说明文字。
func ParseJSONObject(text string) map[string]any {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(repairUnicodeEscapes(text[start:end+1])), &out); err != nil {
		return nil
	}
	return out
}

// repairUnicodeEscapes 保留合法的 \uXXXX 转义，并将格式错误的转义（例如模型把 "ÇA" 输出成 "\u CA"）改为字面文本。
// 否则姓名中的一个坏转义会导致整个对象的所有字段被丢弃。
func repairUnicodeEscapes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == 'u' {
			if i+5 < len(s) && isHex4(s[i+2:i+6]) {
				b.WriteString(s[i : i+6])
				i += 6
				continue
			}
			b.WriteString(`\\u`)
			i += 2
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// RecoverCNHCPF 处理旋转后的 CNH：当 cpf 缺失或无效而 register_number 携带 CPF 形态且校验位有效时，
// 将其移至 cpf 并清空 register_number。仅接受带点/横杠或斜杠的形态；
// 裸 11 位登记号保持不变，避免误判。
func RecoverCNHCPF(cpf, register string) (string, string) {
	normalized := NormalizeCPF(cpf)
	if normalized != "" && normalized != "###" && ValidateCPF(normalized) {
		return normalized, register
	}
	trimmed := strings.TrimSpace(register)
	cpfShaped := (strings.Contains(trimmed, ".") && strings.Contains(trimmed, "-")) || strings.Contains(trimmed, "/")
	candidate := NormalizeCPF(trimmed)
	if cpfShaped && ValidateCPF(candidate) {
		return candidate, "###"
	}
	return normalized, register
}

// ValidateCPF 校验巴西 CPF 的两位 mod-11 校验位。
func ValidateCPF(raw string) bool {
	digits := make([]int, 0, 11)
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) != 11 {
		return false
	}
	allSame := true
	for _, d := range digits[1:] {
		if d != digits[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	for _, pos := range []int{9, 10} {
		sum := 0
		for i := 0; i < pos; i++ {
			sum += digits[i] * (pos + 1 - i)
		}
		check := (sum * 10) % 11
		if check == 10 {
			check = 0
		}
		if digits[pos] != check {
			return false
		}
	}
	return true
}
