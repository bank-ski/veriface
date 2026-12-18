package pipeline

import (
	"fmt"
	"image"
	"sort"
	"strings"
)

// MRZ 机读区（ICAO 9303）支持：TD1（3×30，证件卡）与 TD3（2×44，护照）。
// 校验位通过时字段为权威值，可直接覆盖版面标签提取的结果。

// MRZFields 机读区解析结果。
type MRZFields struct {
	Format         string // TD1（3×30 证件卡）或 TD3（2×44 护照）
	DocumentNumber string // 证件号（TD1 第 1 行）
	DateOfBirth    string // YYYY-MM-DD
	ExpiryDate     string // YYYY-MM-DD
	Nationality    string
	Sex            string // M / F / ""
	NameWords      []string
	ChecksPassed   int  // 通过的校验位数量
	CompositeOK    bool // 复合校验位
	Valid          bool // 至少 3 个字段校验通过
}

// MRZBoxes 从检测框中挑出机读区行（见 MRZBoxIndices）。
func MRZBoxes(boxes []TextBox, imgW int) []TextBox {
	var out []TextBox
	for _, i := range MRZBoxIndices(boxes, imgW) {
		out = append(out, boxes[i])
	}
	return out
}

// MRZBoxIndices 返回机读区行在 boxes 中的下标：长宽比 >10、宽度超过图宽
// 40%，按纵向间距聚成带（相邻行 dy < 2.2 倍行高）。
func MRZBoxIndices(boxes []TextBox, imgW int) []int {
	var cand []int
	for i, b := range boxes {
		bd := b.Quad.Bounds()
		if bd.Dy() <= 0 || float64(bd.Dx())/float64(bd.Dy()) <= 10 {
			continue
		}
		if float64(bd.Dx()) < 0.40*float64(imgW) {
			continue
		}
		cand = append(cand, i)
	}
	if len(cand) < 2 {
		return nil
	}
	sort.Slice(cand, func(a, b int) bool {
		return boxes[cand[a]].Quad.Bounds().Min.Y < boxes[cand[b]].Quad.Bounds().Min.Y
	})
	first := boxes[cand[0]].Quad.Bounds()
	h := float64(first.Dy())
	band := []int{cand[0]}
	lastY := float64(first.Max.Y)
	for _, i := range cand[1:] {
		bd := boxes[i].Quad.Bounds()
		if float64(bd.Min.Y)-lastY > 2.2*h {
			break
		}
		band = append(band, i)
		lastY = float64(bd.Max.Y)
	}
	if len(band) < 2 {
		return nil
	}
	return band
}

// mrzChars 规整机读区字符：只保留 A-Z0-9<。
func mrzChars(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '<':
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mrzPad 规整并按固定长度补齐/截断。
func mrzPad(s string, n int) string {
	s = mrzChars(s)
	if len(s) >= n {
		return s[:n]
	}
	return s + strings.Repeat("<", n-len(s))
}

// mrzCheckDigit ICAO 9303 校验位：权重 7/3/1 循环，'<'=0，字母 A=10。
func mrzCheckDigit(s string) int {
	sum, w := 0, [3]int{7, 3, 1}
	for i, r := range []byte(s) {
		v := 0
		switch {
		case r == '<':
			v = 0
		case r >= '0' && r <= '9':
			v = int(r - '0')
		case r >= 'A' && r <= 'Z':
			v = int(r-'A') + 10
		}
		sum += v * w[i%3]
	}
	return sum % 10
}

func mrzDigitOK(s string, cd byte) bool {
	if cd == '<' {
		return false
	}
	return byte('0'+mrzCheckDigit(s)) == cd
}

// mrzDate YYMMDD → YYYY-MM-DD；birth=true 时按"未来年份视为 19xx"修正。
func mrzDate(s string, birth bool) string {
	if len(s) != 6 {
		return ""
	}
	yy := int(s[0]-'0')*10 + int(s[1]-'0')
	mm := s[2:4]
	dd := s[4:6]
	if yy < 0 || mm < "01" || mm > "12" || dd < "01" || dd > "31" {
		return ""
	}
	year := 2000 + yy
	if birth && yy > 40 {
		year = 1900 + yy
	}
	return fmt.Sprintf("%04d-%s-%s", year, mm, dd)
}

// ParseMRZ 解析机读区行（自动识别 TD1 3×30 / TD3 2×44）。lines 为
// OCR 原始行文本；同一行可能既有碎段又有完整行，故对候选行做滑动窗口，
// 取校验通过最多的窗口（碎段组合必然校验失败）。
func ParseMRZ(lines []string) (MRZFields, bool) {
	var raw []string
	for _, l := range lines {
		c := mrzChars(l)
		// 第 1 行可能只有 1-2 个 '<'（"IDBRA3544490283...<<8"），不能按
		// '<' 密度过滤；凡含 '<' 且长度像机读行即收。
		if len(c) >= 20 && strings.Contains(c, "<") {
			// 行分组偶尔把上下两/三条机读行并成一行（空格连接），mrzChars
			// 去空格后长度恰为 44/30 的整数倍：按行宽拆回多行再参与滑窗。
			switch {
			case len(c) > 44 && len(c)%44 == 0:
				for p := 0; p < len(c); p += 44 {
					raw = append(raw, c[p:p+44])
				}
			case len(c) > 30 && len(c)%30 == 0:
				for p := 0; p < len(c); p += 30 {
					raw = append(raw, c[p:p+30])
				}
			default:
				raw = append(raw, c)
			}
		}
	}
	if len(raw) < 2 {
		return MRZFields{}, false
	}
	best := MRZFields{}
	for i := 0; i+2 < len(raw); i++ {
		if f := parseTD1(raw[i], raw[i+1], raw[i+2]); f.ChecksPassed > best.ChecksPassed {
			best = f
		}
	}
	for i := 0; i+1 < len(raw); i++ {
		if f := parseTD3(raw[i], raw[i+1]); f.ChecksPassed > best.ChecksPassed {
			best = f
		}
	}
	return best, best.Valid
}

// parseTD1 解析 TD1（3×30，证件卡）。
func parseTD1(r1, r2, r3 string) MRZFields {
	var f MRZFields
	f.Format = "TD1"
	l1 := mrzPad(r1, 30)
	l2 := mrzPad(r2, 30)
	l3 := mrzPad(r3, 30)
	f.DocumentNumber = strings.Trim(l1[5:14], "<")
	if mrzDigitOK(l1[5:14], l1[14]) {
		f.ChecksPassed++
	}
	if mrzDigitOK(l2[0:6], l2[6]) {
		f.ChecksPassed++
	}
	if mrzDigitOK(l2[8:14], l2[14]) {
		f.ChecksPassed++
	}
	f.DateOfBirth = mrzDate(l2[0:6], true)
	f.ExpiryDate = mrzDate(l2[8:14], false)
	f.Sex = strings.ReplaceAll(l2[7:8], "<", "")
	f.Nationality = strings.ReplaceAll(l2[15:18], "<", "")
	composite := l1[5:30] + l2[0:7] + l2[8:15] + l2[18:29]
	if mrzDigitOK(composite, l2[29]) {
		f.CompositeOK = true
		f.ChecksPassed++
	}
	f.NameWords = splitMRZName(l3)
	f.Valid = f.ChecksPassed >= 3 && f.DateOfBirth != "" && f.ExpiryDate != ""
	return f
}

// parseTD3 解析 TD3（2×44，护照）。
func parseTD3(r1, r2 string) MRZFields {
	var f MRZFields
	f.Format = "TD3"
	l1 := mrzPad(r1, 44)
	l2 := mrzPad(r2, 44)
	// 第 1 行：1-2 文档码、3-5 签发国、6-44 姓名。
	// 第 2 行：1-9 护照号、10 校验位、11-13 国籍、14-19 出生、
	// 20 校验位、21 性别、22-27 有效期、28 校验位、29-42 个人号、
	// 43 个人号校验位、44 复合校验位（0-indexed 见下方切片）。
	f.DocumentNumber = strings.Trim(l2[0:9], "<")
	if mrzDigitOK(l2[0:9], l2[9]) {
		f.ChecksPassed++
	}
	if mrzDigitOK(l2[13:19], l2[19]) {
		f.ChecksPassed++
	}
	if mrzDigitOK(l2[21:27], l2[27]) {
		f.ChecksPassed++
	}
	f.DateOfBirth = mrzDate(l2[13:19], true)
	f.ExpiryDate = mrzDate(l2[21:27], false)
	f.Sex = strings.ReplaceAll(l2[20:21], "<", "")
	f.Nationality = strings.ReplaceAll(l2[10:13], "<", "")
	composite := l2[0:10] + l2[13:20] + l2[21:28] + l2[28:43]
	if mrzDigitOK(composite, l2[43]) {
		f.CompositeOK = true
		f.ChecksPassed++
	}
	f.NameWords = splitMRZName(l1[5:44])
	f.Valid = f.ChecksPassed >= 3 && f.DateOfBirth != "" && f.ExpiryDate != ""
	return f
}

// splitMRZName 拆 "<" 分隔的姓名字段（"PRISC<RIBEIRO<SIQUEIRA<ARIANE"）。
func splitMRZName(s string) []string {
	var out []string
	for _, w := range strings.Split(s, "<") {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// MRZName 姓名候选（各词按 MRZ 顺序拼接）。
func (f MRZFields) MRZName() string { return strings.Join(f.NameWords, " ") }

// RecognizeMRZ 机读区重识别：det 框（常被切段）→ 找长行聚成的带 →
// 整带裁出放大 2 倍 → det+rec（宽输入）→ 按 y 排序的干净行文本。
// 返回空表示未发现机读区。宿主用它替换带内的碎行。
func RecognizeMRZ(det OnnxRunner, m *RecModel, img *image.NRGBA, boxes []TextBox) ([]Line, bool) {
	imgW := img.Rect.Dx()
	var cand []int
	for i, b := range boxes {
		bd := b.Quad.Bounds()
		if bd.Dy() > 0 && float64(bd.Dx())/float64(bd.Dy()) > 8 && float64(bd.Dx()) > 0.20*float64(imgW) {
			cand = append(cand, i)
		}
	}
	if len(cand) < 2 {
		return nil, false
	}
	sort.Slice(cand, func(a, b int) bool {
		return boxes[cand[a]].Quad.Bounds().Min.Y < boxes[cand[b]].Quad.Bounds().Min.Y
	})
	// 按纵向间隔聚类，取成员最多的簇（机读区 3 行相邻；上方可能有
	// 其他长行干扰，不能从第一条开始截断）。
	var clusters [][]int
	cur := []int{cand[0]}
	for _, i := range cand[1:] {
		prev := boxes[cur[len(cur)-1]].Quad.Bounds()
		bd := boxes[i].Quad.Bounds()
		if float64(bd.Min.Y)-float64(prev.Max.Y) <= 2.2*float64(prev.Dy()) {
			cur = append(cur, i)
		} else {
			clusters = append(clusters, cur)
			cur = []int{i}
		}
	}
	clusters = append(clusters, cur)
	band := clusters[0]
	for _, c := range clusters[1:] {
		if len(c) > len(band) {
			band = c
		}
	}
	if len(band) < 2 {
		return nil, false
	}
	r := boxes[band[0]].Quad.Bounds()
	for _, i := range band[1:] {
		r = r.Union(boxes[i].Quad.Bounds())
	}
	pad := int(float64(r.Dy()) * 0.25)
	r = r.Inset(-pad).Intersect(img.Rect)
	if r.Dx() < 100 || r.Dy() < 20 {
		return nil, false
	}
	crop := CropRect(img, r)
	up := ResizeExact(crop, crop.Rect.Dx()*2, crop.Rect.Dy()*2)
	upBoxes, err := Detect(det, up, DefaultDetOptions())
	if err != nil || len(upBoxes) == 0 {
		return nil, false
	}
	lines, err := RecognizeQuadsMax(m, up, upBoxes, 1200)
	if err != nil || len(lines) == 0 {
		return nil, false
	}
	// 只保留真机读行（含 '<'）；带上方的签发说明等长行是 padding 带进来的。
	kept := lines[:0]
	for _, l := range lines {
		if strings.Contains(l.Text, "<") && len(l.Text) >= 20 {
			kept = append(kept, l)
		}
	}
	lines = kept
	if len(lines) < 2 {
		return nil, false
	}
	// 按 y 排序并映射回原图坐标（行分组/展示用）。
	sort.Slice(lines, func(i, j int) bool {
		return lines[i].Quad.Bounds().Min.Y < lines[j].Quad.Bounds().Min.Y
	})
	for i := range lines {
		var q Quad
		for k, p := range lines[i].Quad {
			q[k] = Pt{X: p.X/2 + float64(r.Min.X), Y: p.Y/2 + float64(r.Min.Y)}
		}
		lines[i].Quad = q
	}
	return lines, true
}
