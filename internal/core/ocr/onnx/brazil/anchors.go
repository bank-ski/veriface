package brazil

import (
	"math"
	"regexp"
	"strings"

	"veriface/internal/core/ocr/onnx/pipeline"
)

type anchorField int

const (
	anchorName anchorField = iota
	anchorCPF
	anchorNumber
	anchorBirth
	anchorIssue
	anchorExpiry
)

type keyword struct {
	field anchorField
	label *regexp.Regexp
	line  string
}

var keywords = []keyword{
	{anchorName, regexp.MustCompile(`^NOME(?:\s+E\s+SOBRENOME)?\b`), "NOME"},
	{anchorCPF, regexp.MustCompile(`^CPF\b`), "CPF"},
	{anchorNumber, reRgLabel, "REGISTRO GERAL"},
	// 兼容旧州 RG 的 DATA NASC. / DATA NASC 缩写与 NASCIMENTO 全称。
	{anchorBirth, regexp.MustCompile(`^(?:DATA\s+(?:D[EO]\s+)?)?NASC(?:IMENTO)?(?:\.|\b)`), "DATA DE NASCIMENTO"},
	// 兼容 DATA DE EXPEDIÇÃO/EMISSÃO 与省略 DE 的 DATA EXPEDIÇÃO 变体。
	{anchorIssue, regexp.MustCompile(`^(?:DATA\s+(?:D[AE]\s+)?)?(?:EXPEDICAO|EMISSAO)\b`), "DATA DE EMISSAO"},
	{anchorExpiry, regexp.MustCompile(`^(?:DATA\s+(?:D[AE]\s+)?)?VALIDADE\b`), "VALIDADE"},
}

// CNH 的 4D 标签可能被 OCR 读成两位数字。值仍由位置和 CPF 校验位确认。
var reCnhCPFAnchor = regexp.MustCompile(`^(?:(?:4[DO]|[0-9]{1,2})[.:-]?[ \t]*)?CPF\b`)

type anchorCandidate struct {
	value string
	cost  float64
}

// AnchorRows 使用关键词和文字框几何补齐现有解析缺失的字段。
func (s BrazilScheme) AnchorRows(rows [][]pipeline.Line, declared string) []string {
	text := pipeline.RowTexts(rows)
	kind := Type(s.DetectType(text, declared))
	var present [anchorExpiry + 1]string
	if kind == TypeCNH {
		side, _ := ExtractCnhSide(text)
		present = [...]string{side.FullName, side.CPF, side.DocumentNo, side.DateOfBirth, side.IssueDate, side.ExpiryDate}
	} else {
		side, _ := ExtractIdentitySide(text, kind)
		present = [...]string{side.FullName, side.CPF, side.RG, side.DateOfBirth, side.IssueDate, side.ExpiryDate}
	}
	var lines []pipeline.Line
	var normalized []string
	for _, row := range rows {
		for _, line := range row {
			lines = append(lines, line)
			normalized = append(normalized, strings.TrimSpace(Normalize(line.Text)))
		}
	}

	for _, key := range keywords {
		if present[key.field] != "" || (key.field == anchorNumber && kind == TypeCIN) {
			continue
		}
		label, output := key.label, key.line
		if kind == TypeCNH {
			switch key.field {
			case anchorCPF:
				label = reCnhCPFAnchor
			case anchorNumber:
				label, output = reCnhRegLabel, "REGISTRO"
			}
		}
		var best, alternate anchorCandidate
		for i, value := range normalized {
			labelText := value
			if kind == TypeCNH {
				labelText = stripRowNumber(labelText)
			}
			match := label.FindStringIndex(labelText)
			if match == nil || stripBilingualLabelSuffix(labelText[match[1]:]) != "" {
				continue
			}
			for j, value := range normalized {
				if i == j {
					continue
				}
				cost, ok := anchorDistance(lines[i].Quad, lines[j].Quad)
				if !ok {
					continue
				}
				value = anchorValue(key.field, kind, value)
				if value == "" {
					continue
				}
				candidate := anchorCandidate{value: value, cost: cost}
				if best.value == "" || candidate.cost < best.cost {
					if candidate.value != best.value {
						alternate = best
					}
					best = candidate
				} else if value != best.value && (alternate.value == "" || cost < alternate.cost) {
					alternate = candidate
				}
			}
		}
		// 两个不同的值几乎一样近时，保留缺失，交由现有校验处理。
		const ambiguityMargin = 0.5
		if best.value != "" && (alternate.value == "" || alternate.cost-best.cost >= ambiguityMargin) {
			text = append(text, output+" "+best.value)
		}
	}
	return text
}

// anchorDistance 在关键词行的局部坐标系中，以标签高度计量距离。
func anchorDistance(label, value pipeline.Quad) (float64, bool) {
	dx, dy := label[1].X-label[0].X, label[1].Y-label[0].Y
	width := math.Hypot(dx, dy)
	if width < 1 {
		return 0, false
	}
	cos, sin := dx/width, dy/width
	height := (label[3].Y-label[0].Y)*cos - (label[3].X-label[0].X)*sin
	if height < 1 {
		return 0, false
	}
	left, centerY := math.Inf(1), 0.0
	for _, p := range value {
		x, y := p.X-label[0].X, p.Y-label[0].Y
		left = math.Min(left, (x*cos+y*sin)/height)
		centerY += (y*cos - x*sin) / (4 * height)
	}
	dy = centerY - 0.5
	gap := left - width/height
	if math.Abs(dy) <= 0.65 && gap >= -0.25 && gap <= 4 {
		return math.Abs(dy) + math.Max(gap, 0)*0.6, true
	}
	if dy >= 0.8 && dy <= 3.5 && math.Abs(left) <= 2 {
		return dy + math.Abs(left)*0.6, true
	}
	return 0, false
}

func anchorValue(field anchorField, kind Type, value string) string {
	switch field {
	case anchorName:
		name := RepairOcrNameDigits(value)
		if isNameShape(name) && !isNameFragment(name) && !IsNextLabel(name) &&
			!isEnglishLabelLine(name) && !strings.Contains(name, "REPUBLICA") && !strings.Contains(name, "HABILITACAO") {
			return name
		}
	case anchorCPF:
		if reCPFShape.FindString(value) == value && ValidCPF(value) {
			return onlyDigits(value)
		}
	case anchorNumber:
		if kind == TypeCNH {
			if len(value) == 11 && onlyDigits(value) == value && !allSame(value) {
				return value
			}
		} else if !reCPFShape.MatchString(value) && ParseDate(value) == "" {
			candidates := parseRgNumber(value)
			if len(candidates) == 1 {
				return candidates[0]
			}
		}
	case anchorBirth, anchorIssue, anchorExpiry:
		if match := reDate.FindString(value); match == value && ParseDate(value) != "" {
			return value
		}
	}
	return ""
}
