package ocr

import (
	"encoding/json"
	"strings"
	"unicode"
)

// NormalizeRG removes the printed separators from a Brazilian RG number.
func NormalizeRG(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "###" {
		return trimmed
	}
	return strings.NewReplacer(".", "", "-", "", "/", "", " ", "").Replace(trimmed)
}

// ValidateRG checks the visible shape of a state RG number: 8 or 9 digits plus
// one check digit (0-9 or X). The official 1983 SP model defines no public
// checksum algorithm, so this is a shape guard, not an authenticity check.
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

// NormalizeCPF removes the printed separators ".", "-", "/" and whitespace
// from a CPF. Different Brazilian layouts print the same number as
// 529982247/25, 529.982.247-25 or 52998224725; callers store only the 11 digits.
// Empty input and the KIE sentinel "###" are returned unchanged.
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

// ParseJSONObject extracts the first JSON object from model output, tolerating
// markdown fences or leading prose.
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

// repairUnicodeEscapes keeps valid \uXXXX escapes and turns malformed ones
// (for example the model's "\u CA" for "ÇA") into literal text. Without this,
// one bad escape in a name discards every other field in the object.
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

// RecoverCNHCPF handles a rotated CNH where the model swaps 4d CPF with
// 5 Nº REGISTRO: when cpf is missing or invalid and register_number carries a
// CPF-shaped, checksum-valid value, move it to cpf and clear register_number.
// Only dotted/dashed or slash forms are accepted; a bare 11-digit registration
// number is left untouched to avoid false positives.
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

// ValidateCPF checks the two mod-11 check digits of a Brazilian CPF.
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
