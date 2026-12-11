package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"veriface/internal/core/ocr/brazil"
	"veriface/internal/core/ocr/pipeline"
)

// batchEval 用真实样本目录 + 记录清单真值批量评测流水线。
// 终端只输出命中统计（不打证件值），明细 JSONL 写 outDir（本地，含字段值）。
func batchEval(dir, outDir string, limit int, types string, reportPath, cpuProfilePath string, rounds int, order string) error {
	truth, err := loadTruth(filepath.Join(dir, "记录清单.tsv"))
	if err != nil {
		return fmt.Errorf("读取真值清单: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return err
	}
	if cpuProfilePath != "" {
		models.cpuProfile = true
		if err := models.load(); err != nil {
			return err
		}
		stop, err := startBatchCPUProfile(cpuProfilePath)
		if err != nil {
			return err
		}
		defer stop()
	}
	reportMode = reportPath != ""
	reportStats := map[string]*reportStat{}
	f, err := os.Create(filepath.Join(outDir, "results.jsonl"))
	if err != nil {
		return err
	}
	defer f.Close()

	want := map[string]bool{}
	for _, t := range strings.Split(types, ",") {
		want[strings.TrimSpace(t)] = true
	}
	type sample struct {
		typ string
		id  string
		t   truthRow
	}
	var samples []sample
	for _, typ := range []string{"CIN", "RG", "CNH"} {
		if !want[typ] {
			continue
		}
		ids, err := listSampleIDs(filepath.Join(dir, typ))
		if err != nil {
			return err
		}
		count := 0
		for _, id := range ids {
			t, ok := truth[typ+"\x00"+id]
			if !ok || t.Name == "" || strings.Contains(t.Name, "人工") {
				continue // 人工样本无真值（清单姓名列标注"人工"的行同样跳过）
			}
			if limit > 0 && count >= limit {
				break
			}
			count++
			samples = append(samples, sample{typ: typ, id: id, t: t})
		}
	}

	start := time.Now()
	allStats := make([]map[string]*batchStat, rounds)
	for round := range rounds {
		items := slices.Clone(samples)
		if order == "reverse" || (order == "alternate" && round%2 == 1) {
			slices.Reverse(items)
		}
		stats := map[string]*batchStat{}
		allStats[round] = stats
		if rounds > 1 {
			fmt.Printf("第 %d/%d 轮（%d 份）\n", round+1, rounds, len(items))
		}
		for position, item := range items {
			res := evalOne(filepath.Join(dir, item.typ, item.id), item.typ, item.t)
			if rounds > 1 {
				res.Round = round + 1
				res.Position = position + 1
			}
			recordBatchResult(stats, res, item.t)
			b, _ := json.Marshal(res)
			if _, err := f.Write(append(b, '\n')); err != nil {
				return fmt.Errorf("写评测结果: %w", err)
			}
		}
		if rounds > 1 {
			printBatchStats(stats)
		}
	}
	// 报告（单文件 HTML，本地查看）。
	if reportMode {
		if err := writeReport(reportPath, reportStats); err != nil {
			return fmt.Errorf("写报告: %w", err)
		}
		fmt.Printf("报告已写入 %s（%d 条，本地 PII，勿外传）\n", reportPath, len(reportItems))
	}
	// 汇总（终端只出数字）。
	if rounds == 1 {
		fmt.Printf("样本评测 %s（%v）：\n", dir, time.Since(start).Round(time.Second))
		printBatchStats(allStats[0])
	} else {
		fmt.Printf("样本评测 %s（%d 轮，%s，%v）\n", dir, rounds, order, time.Since(start).Round(time.Second))
	}
	return nil
}

type batchStat struct {
	total, typeOK, nameOK, numOK, cpfExtracted, cpfValid, verdictOK, uncertain, mrz, dob, dobTruth int
}

func recordBatchResult(stats map[string]*batchStat, res evalResult, truth truthRow) {
	st := stats[res.Type]
	if st == nil {
		st = &batchStat{}
		stats[res.Type] = st
	}
	st.total++
	if res.TypeOK {
		st.typeOK++
	}
	if res.NameOK {
		st.nameOK++
	}
	if res.NumberOK {
		st.numOK++
	}
	if res.CPF != "" {
		st.cpfExtracted++
		if brazil.ValidCPF(res.CPF) {
			st.cpfValid++
		}
	}
	if res.Verdict == "pass" {
		st.verdictOK++
	}
	if res.Uncertain {
		st.uncertain++
	}
	if res.MRZValid {
		st.mrz++
	}
	if res.DOBOK {
		st.dob++
	}
	if truth.DOB != "" {
		st.dobTruth++
	}
}

func printBatchStats(stats map[string]*batchStat) {
	for _, typ := range []string{"CIN", "RG", "CNH"} {
		st := stats[typ]
		if st == nil || st.total == 0 {
			continue
		}
		fmt.Printf("  %s n=%-3d 类型路由 %d | 姓名 %d | 证件号 %d | CPF提取 %d(校验过 %d) | 校验通过 %d | 方向不确定 %d | MRZ校验通过 %d | 出生日期 %d(有真值 %d)\n",
			typ, st.total, st.typeOK, st.nameOK, st.numOK, st.cpfExtracted, st.cpfValid, st.verdictOK, st.uncertain, st.mrz, st.dob, st.dobTruth)
	}
}

func startBatchCPUProfile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("创建 CPU 采样文件: %w", err)
	}
	if err := pprof.StartCPUProfile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("启动 CPU 采样: %w", err)
	}
	return func() {
		pprof.StopCPUProfile()
		_ = file.Close()
	}, nil
}

type truthRow struct {
	Name         string
	Number       string // CIN=CPF、RG=RG 号、CNH=登记号
	CPF          string
	DOB          string
	State        string
	DocumentType string
}

func loadTruth(path string) (map[string]truthRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("清单为空")
	}
	out := map[string]truthRow{}
	for _, row := range rows[1:] {
		if len(row) < 9 || row[0] == "" || row[1] == "" {
			continue
		}
		get := func(i int) string {
			if i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		out[row[0]+"\x00"+row[1]] = truthRow{
			Name:         get(5),
			Number:       get(6),
			CPF:          get(7),
			DOB:          get(8),
			DocumentType: get(9),
			State:        get(10),
		}
	}
	return out, nil
}

func listSampleIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(e.Name()); err == nil {
			ids = append(ids, e.Name())
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, _ := strconv.Atoi(ids[i])
		b, _ := strconv.Atoi(ids[j])
		return a < b
	})
	return ids, nil
}

type evalResult struct {
	Type     string `json:"type"` // CIN/RG/CNH（目录）
	ID       string `json:"id"`
	Round    int    `json:"round,omitempty"`
	Position int    `json:"position,omitempty"`
	GotType  string `json:"gotType"`
	TypeOK   bool   `json:"typeOk"`
	NameOK   bool   `json:"nameOk"`
	NumberOK bool   `json:"numberOk"`
	Name     string `json:"name,omitempty"` // 明细 JSONL 用（本地）
	CPF      string `json:"cpf,omitempty"`
	Number   string `json:"number,omitempty"`
	Verdict  string `json:"verdict"`
	Detail   string `json:"detail,omitempty"`
	Rows     int    `json:"rows"`
	// Missing verdict 必填链缺失的字段名（失败归因统计）。
	Missing []string `json:"missing,omitempty"`
	// Uncertain 方向判向不可靠（fail-closed 按 0° 继续）。
	Uncertain bool `json:"uncertain,omitempty"`
	// MRZValid 机读区解析且校验通过（字段为权威值）。
	MRZValid bool `json:"mrzValid,omitempty"`
	// DOBOK 出生日期与真值一致（MRZ 收益的主要体现）。
	DOBOK bool `json:"dobOk,omitempty"`
}

func evalOne(sampleDir, typ string, t truthRow) evalResult {
	res := evalResult{Type: typ, ID: filepath.Base(sampleDir)}
	wantType := map[string]string{"CIN": "br_cin", "RG": "br_rg", "CNH": "br_cnh"}[typ]

	frontPath := findSide(sampleDir, "正面")
	backPath := findSide(sampleDir, "反面")
	front, err := loadSide(frontPath, "front")
	if err != nil || front == nil {
		res.Detail = "正面缺失/解码失败"
		return res
	}
	back, _ := loadSide(backPath, "back")
	wantKind := map[string]string{"CIN": "br_cin", "RG": "br_rg", "CNH": "br_cnh"}[typ]
	s, err := newSession(front, back, wantKind, recipe)
	if err != nil {
		res.Detail = "会话失败"
		return res
	}
	for i := 0; i < len(stepDefs); i++ {
		if _, err := s.runNext(models); err != nil {
			res.Detail = fmt.Sprintf("步骤 %s 失败: %v", stepDefs[i].Key, err)
			return res
		}
	}
	res.GotType = s.kind
	res.TypeOK = s.kind == wantType
	// 规范字段一律取配方产出的 docFields（document_number 已按类型口径）。
	res.Name = s.docFields["full_name"]
	res.CPF = s.docFields["cpf"]
	res.Number = s.docFields["document_number"]
	if back != nil && s.back != nil {
		res.Rows = len(s.front.rows) + len(s.back.rows)
	} else {
		res.Rows = len(s.front.rows)
	}
	res.Uncertain = s.front.orientInfo.Uncertain || (s.back != nil && s.back.orientInfo.Uncertain)
	if mrz, ok := s.fields["mrz"].(map[string]any); ok {
		res.MRZValid, _ = mrz["valid"].(bool)
	}
	res.Verdict = lastVerdict(s)
	if res.Verdict != "pass" {
		res.Missing = missingCore(s)
	}
	res.DOBOK = t.DOB != "" && s.docFields["date_of_birth"] == t.DOB
	if reportMode {
		collectReport(typ, res.ID, s, res, t)
	}
	res.NameOK = nameMatch(res.Name, t.Name)
	res.NumberOK = numberMatch(res.Number, t.Number)
	if !res.NumberOK && typ == "RG" {
		// 清单里 RG 号对 2ª via 位的口径不一致（有的含尾部 2、有的不含），
		// 评测允许尾部一位差；CPF/CNH 不做此类放宽。
		res.NumberOK = rgViaTolerant(res.Number, t.Number)
	}
	return res
}

// missingCore verdict 必填链上缺失的字段名（失败归因统计用）。
func missingCore(s *session) []string {
	side := s.mergedSnapshot()
	var miss []string
	for _, k := range []string{"full_name", "cpf", "dob", "issue", "expiry", "rg"} {
		if side[k] == "" {
			miss = append(miss, k)
		}
	}
	return miss
}

func findSide(dir, prefix string) string {
	matches, _ := filepath.Glob(filepath.Join(dir, prefix+".*"))
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}

func loadSide(path, label string) (*sideState, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, err := pipeline.DecodeImage(raw)
	if err != nil {
		return nil, err
	}
	return &sideState{label: label, raw: raw, orig: img}, nil
}

func lastVerdict(s *session) string {
	frontRows := s.rowsOf(s.front)
	var backRows []string
	if s.back != nil {
		backRows = s.rowsOf(s.back)
	}
	today := time.Now().Format("2006-01-02")
	return s.recipe.Validate(frontRows, backRows, s.kind, today, s.docFields).Verdict
}

var reNonAlnum = regexp.MustCompile(`[^A-Z0-9]`)

// nameMatch 姓名比对：去变音符、大写、压缩空白后全等/互含（OCR 丢空格、
// 连字符常见）；首词可能是标签残片（NOME 读成 MO），丢弃后再试；
// 单字母误读（HERRIQUE→HENRIQUE）按编辑距离 ≤ 长度 1/5 容错。
func nameMatch(got, want string) bool {
	g, w := normName(got), normName(want)
	if g == "" || w == "" {
		return false
	}
	if g == w || strings.Contains(g, w) || strings.Contains(w, g) {
		return true
	}
	if g2 := normName(strings.TrimSpace(firstWordCut(got))); g2 != "" &&
		(g2 == w || strings.Contains(g2, w) || strings.Contains(w, g2)) {
		return true
	}
	maxDist := len(w) / 5
	if maxDist < 2 {
		maxDist = 2
	}
	if levenshtein(g, w) <= maxDist || levenshtein(normName(strings.TrimSpace(firstWordCut(got))), w) <= maxDist {
		return true
	}
	return false
}

// firstWordCut 去掉首词（标签残片）。
func firstWordCut(s string) string {
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return ""
	}
	return s[i+1:]
}

// levenshtein 经典 DP 编辑距离（评测比对用，长度 < 40）。
func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func normName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return reNonAlnum.ReplaceAllString(b.String(), "")
}

// numberMatch 证件号比对：仅字母数字，大小写不敏感。
func numberMatch(got, want string) bool {
	g, w := reNonAlnum.ReplaceAllString(strings.ToUpper(got), ""), reNonAlnum.ReplaceAllString(strings.ToUpper(want), "")
	return g != "" && w != "" && g == w
}

var (
	reMaskCpf = regexp.MustCompile(`\d{3}\.?\d{3}\.?\d{3}-?\d{2}`)
	reMaskRg  = regexp.MustCompile(`\b\d{1,2}\.\d{3}\.\d{3}(?:-[\dXx])?\b`)
)

// maskID 证件号打码（CPF 11 位 / RG 点分形状）；姓名与日期保留用于归因。
func maskID(s string) string {
	s = reMaskCpf.ReplaceAllString(s, "CPF***")
	return reMaskRg.ReplaceAllString(s, "RG***")
}

// dumpSample 单样本诊断：跑完整流水线，打印双面行文本与提取字段，
// 用于失败归因（配合 -batch 指定样本根目录，如 -batch <dir> -dump CIN/5）。
func dumpSample(dir, ref string) error {
	parts := strings.SplitN(ref, "/", 2)
	if len(parts) != 2 {
		return fmt.Errorf("-dump 格式：CIN/5")
	}
	typ, id := parts[0], parts[1]
	truth, err := loadTruth(filepath.Join(dir, "记录清单.tsv"))
	if err != nil {
		return err
	}
	t, ok := truth[typ+"\x00"+id]
	if !ok {
		return fmt.Errorf("清单无 %s 真值", ref)
	}
	sampleDir := filepath.Join(dir, typ, id)
	front, err := loadSide(findSide(sampleDir, "正面"), "front")
	if err != nil || front == nil {
		return fmt.Errorf("正面缺失/解码失败")
	}
	back, _ := loadSide(findSide(sampleDir, "反面"), "back")
	wantKind := map[string]string{"CIN": "br_cin", "RG": "br_rg", "CNH": "br_cnh"}[typ]
	s, err := newSession(front, back, wantKind, recipe)
	if err != nil {
		return err
	}
	for i := 0; i < len(stepDefs); i++ {
		if _, err := s.runNext(models); err != nil {
			return fmt.Errorf("步骤 %s 失败: %w", stepDefs[i].Key, err)
		}
	}
	fmt.Printf("== %s ==\n", ref)
	if out := os.Getenv("OCR_LAB_SAVE_ORIENTED"); out != "" {
		if s.front.oriented != nil {
			if f, err := os.Create(out + "-front.jpg"); err == nil {
				_ = jpeg.Encode(f, s.front.oriented, nil)
				f.Close()
			}
		}
		if s.back != nil && s.back.oriented != nil {
			if f, err := os.Create(out + "-back.jpg"); err == nil {
				_ = jpeg.Encode(f, s.back.oriented, nil)
				f.Close()
			}
		}
	}
	printOrient := func(label string, oi pipeline.OrientationResult) {
		fmt.Printf("orient%s: %s 判 %d° rot=%v p 0/90/180/270 = %.2f/%.2f/%.2f/%.2f (EXIF=%v uncertain=%v)\n",
			label, oi.DecidedBy, oi.Label, oi.Rotated, oi.Conf0, oi.Conf90, oi.Conf180, oi.Conf270,
			oi.EXIFApplied, oi.Uncertain)
	}
	printOrient("", s.front.orientInfo)
	if s.back != nil {
		printOrient("(back)", s.back.orientInfo)
	}
	fmt.Printf("路由 %s | 真值 name=%q num=%s cpf=%s dob=%q\n",
		s.kind, t.Name, maskID(t.Number), maskID(t.CPF), t.DOB)
	fmt.Println("-- 四向诊断（det 重跑 + rec 抽样，仅诊断）--")
	dumpOrientProbe(front.orig)
	fmt.Println("-- 正面行 --")
	rowIdx := 0
	for _, row := range s.front.rows {
		for _, l := range row {
			bd := l.Quad.Bounds()
			fmt.Printf("  %02d| w=%d h=%d %s\n", rowIdx, bd.Dx(), bd.Dy(), maskID(l.Text))
		}
		rowIdx++
	}
	if s.back != nil {
		fmt.Println("-- 背面行 --")
		for i, r := range pipeline.RowTexts(s.back.rows) {
			fmt.Printf("  %02d| %s\n", i, maskID(r))
		}
	}
	fieldsJSON, _ := json.MarshalIndent(s.fields, "", "  ")
	fmt.Printf("-- 字段 --\n%s\n", maskID(string(fieldsJSON)))
	return nil
}

// dumpOrientProbe 四向诊断：每个旋转角下重跑 det，统计框数、框中位长宽比
// （正立文本行应 w/h > 1；竖排时 < 1）与面积前 3 行 rec 平均置信度。
func dumpOrientProbe(img *image.NRGBA) {
	if models.DocOri != nil {
		if a, c, err := pipeline.DocOriAngle(models.DocOri, img); err == nil {
			fmt.Printf("  doc-ori 模型：%d° conf=%.3f\n", a, c)
		} else {
			fmt.Printf("  doc-ori 模型失败：%v\n", err)
		}
	}
	angles := map[int]*image.NRGBA{0: img, 90: pipeline.Rotate90CW(img), 180: pipeline.Rotate180(img), 270: pipeline.Rotate270CW(img)}
	for _, a := range []int{0, 90, 180, 270} {
		boxes, err := pipeline.Detect(models.Det, angles[a], pipeline.DefaultDetOptions())
		if err != nil {
			fmt.Printf("  %3d°: det 失败 %v\n", a, err)
			continue
		}
		var aspects []float64
		for _, b := range boxes {
			bd := b.Quad.Bounds()
			if bd.Dy() > 0 {
				aspects = append(aspects, float64(bd.Dx())/float64(bd.Dy()))
			}
		}
		med := 0.0
		if len(aspects) > 0 {
			sort.Float64s(aspects)
			med = aspects[len(aspects)/2]
		}
		lines, _ := pipeline.RecognizeQuads(models.Rec, angles[a], pipeline.TopNByArea(boxes, 3))
		sum, n := 0.0, 0
		var sample string
		for _, l := range lines {
			sum += l.Conf
			n++
			if sample == "" && len(l.Text) > 4 {
				sample = l.Text
			}
		}
		mean := 0.0
		if n > 0 {
			mean = sum / float64(n)
		}
		fmt.Printf("  %3d°: det=%2d 框中位w/h=%.2f rec均值=%.2f 样例=%q\n", a, len(boxes), med, mean, maskID(sample))
	}
}

// rgViaTolerant RG 号尾部一位口径容差（got/want 互为 +1 位数字）。
func rgViaTolerant(got, want string) bool {
	g := reNonAlnum.ReplaceAllString(strings.ToUpper(got), "")
	w := reNonAlnum.ReplaceAllString(strings.ToUpper(want), "")
	if g == "" || w == "" {
		return false
	}
	trim := func(s string) string {
		if len(s) > 1 {
			return s[:len(s)-1]
		}
		return s
	}
	return trim(g) == w || g == trim(w)
}
