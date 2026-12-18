// 真实版式分层回归评测：按目录版式抽样，运行 DetectLayout、BrazilScheme 与 ONNX 引擎并汇总指标。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"veriface/internal/core/ocr"
	"veriface/internal/core/ocr/llm"
	"veriface/internal/core/ocr/onnx"
	"veriface/internal/core/ocr/onnx/brazil"
)

type sample struct {
	id           string
	dir          string
	front        string
	back         string
	expected     string // 期望版式或非目标类别
	expectedType string // 期望引擎 document_type；非目标为空
	category     string // target / non_target / foreign
}

type stat struct {
	Samples             int            `json:"samples"`
	LayoutOK            int            `json:"layout_ok"`
	EngineDocTypeOK     int            `json:"engine_doctype_ok"`
	SchemeDocTypeOK     int            `json:"scheme_doctype_ok"`
	EngineCoreOK        int            `json:"engine_core_ok"`
	SchemeCoreOK        int            `json:"scheme_core_ok"`
	EngineFieldsEmptyOK int            `json:"engine_fields_empty_ok"`
	SchemeFieldsEmptyOK int            `json:"scheme_fields_empty_ok"`
	EngineNameOnlyOK    int            `json:"engine_name_only_ok"`
	SchemeNameOnlyOK    int            `json:"scheme_name_only_ok"`
	NoTargetLayoutOK    int            `json:"no_target_layout_ok"`
	Old2018Trigger      int            `json:"old_2018_trigger"`
	New2018Route        int            `json:"new_2018_route"`
	Unreadable          int            `json:"unreadable"`
	Errors              int            `json:"errors"`
	AvgMs               float64        `json:"avg_ms"`
	DetectedLayouts     map[string]int `json:"detected_layouts"`
	EngineDocTypes      map[string]int `json:"engine_doctypes"`
	SchemeDocTypes      map[string]int `json:"scheme_doctypes"`
}

type auditInfo struct {
	Actual2018Samples     int            `json:"actual_br_rg_2018_samples"`
	OldRuleTriggerSamples int            `json:"old_rule_trigger_samples"`
	NewRoutedTo2018       int            `json:"new_routed_to_2018"`
	OldTriggerByActual    map[string]int `json:"old_rule_trigger_by_actual_layout"`
	NewRouteByActual      map[string]int `json:"new_route_to_2018_by_actual_layout"`
}

type report struct {
	TotalSamples int              `json:"total_samples"`
	Target       map[string]*stat `json:"target"`
	NonTarget    map[string]*stat `json:"non_target"`
	Foreign      map[string]*stat `json:"foreign"`
	Audit2018    auditInfo        `json:"br_rg_2018_audit"`
	Failures     []string         `json:"failures,omitempty"`
}

type sampleResult struct {
	id            string
	category      string
	expected      string
	expectedType  string
	layout        string
	engineDocType string
	schemeDocType string
	engineCoreOK  bool
	schemeCoreOK  bool
	engineEmpty   bool
	schemeEmpty   bool
	engineNameOK  bool
	schemeNameOK  bool
	unreadable    bool
	err           error
	ms            float64
	old2018       bool
}

func main() {
	root := flag.String("root", "", "重新分类数据根目录（含 巴西证件/巴西非目标证件/非巴西证件）")
	models := flag.String("models", "models/ppocr", "ONNX OCR 模型目录")
	perLayout := flag.Int("per-layout", 10, "目标版式每类抽样数")
	perNonTarget := flag.Int("per-non-target", 25, "非目标类别每类抽样数")
	rgStates := flag.Int("rg-states", 1, "旧州 RG 每个州抽样数")
	include := flag.String("include", "", "逗号分隔的样本目录名，强制纳入评测")
	threads := flag.Int("threads", 4, "并发数")
	outPath := flag.String("out", "", "结果 JSON 输出路径；空则只打印")
	showFailures := flag.Bool("show-failures", false, "在报告中记录未命中样本标识与结果摘要")
	flag.Parse()
	if strings.TrimSpace(*root) == "" {
		fmt.Fprintln(os.Stderr, "缺少 -root")
		os.Exit(2)
	}
	if *threads < 1 {
		*threads = 1
	}
	includeSet := map[string]bool{}
	for _, v := range strings.Split(*include, ",") {
		if v = strings.TrimSpace(v); v != "" {
			includeSet[v] = true
		}
	}
	targetSamples, nonTargetSamples, foreignSamples := collect(*root, *perLayout, *perNonTarget, *rgStates, includeSet)
	samples := append(append(targetSamples, nonTargetSamples...), foreignSamples...)
	if len(samples) == 0 {
		fmt.Fprintln(os.Stderr, "未找到可评测样本")
		os.Exit(1)
	}

	eng := onnx.New(onnx.NewModels(*models))
	if err := eng.Load(); err != nil {
		fmt.Fprintf(os.Stderr, "加载 ONNX OCR 模型失败: %v\n", err)
		os.Exit(1)
	}

	rep := report{
		TotalSamples: len(samples),
		Target:       map[string]*stat{},
		NonTarget:    map[string]*stat{},
		Foreign:      map[string]*stat{},
		Audit2018: auditInfo{
			OldTriggerByActual: map[string]int{},
			NewRouteByActual:   map[string]int{},
		},
	}
	for _, s := range samples {
		switch s.category {
		case "non_target":
			if _, ok := rep.NonTarget[s.expected]; !ok {
				rep.NonTarget[s.expected] = newStat()
			}
		case "foreign":
			if _, ok := rep.Foreign[s.expected]; !ok {
				rep.Foreign[s.expected] = newStat()
			}
		default:
			if _, ok := rep.Target[s.expected]; !ok {
				rep.Target[s.expected] = newStat()
			}
		}
	}
	// 目标版式即使样本为 0 也在报告中保留键。
	for _, k := range []string{"br_cin_2022", "br_rg_sp_1983", "br_rg_2018", "br_rg_legacy", "br_cnh_2025", "br_cnh_legacy"} {
		if _, ok := rep.Target[k]; !ok {
			rep.Target[k] = newStat()
		}
	}

	jobs := make(chan sample)
	results := make(chan sampleResult, len(samples))
	var wg sync.WaitGroup
	for i := 0; i < *threads; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range jobs {
				results <- runOne(eng, s)
			}
		}()
	}
	go func() {
		for _, s := range samples {
			jobs <- s
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	var totalMs float64
	for r := range results {
		totalMs += r.ms
		m := rep.Target
		if r.category == "non_target" {
			m = rep.NonTarget
		} else if r.category == "foreign" {
			m = rep.Foreign
		}
		st := m[r.expected]
		st.Samples++
		if r.err != nil {
			st.Errors++
		}
		if r.unreadable {
			st.Unreadable++
		}
		st.AvgMs += r.ms
		if r.layout == "" {
			st.DetectedLayouts["<empty>"]++
		} else {
			st.DetectedLayouts[r.layout]++
		}
		if r.engineDocType == "" {
			st.EngineDocTypes["<empty>"]++
		} else {
			st.EngineDocTypes[r.engineDocType]++
		}
		if r.schemeDocType == "" {
			st.SchemeDocTypes["<empty>"]++
		} else {
			st.SchemeDocTypes[r.schemeDocType]++
		}
		if r.expectedType == "" {
			if r.engineDocType == "" {
				st.EngineDocTypeOK++
			}
			if r.schemeDocType == "" {
				st.SchemeDocTypeOK++
			}
			if r.engineEmpty {
				st.EngineFieldsEmptyOK++
			}
			if r.schemeEmpty {
				st.SchemeFieldsEmptyOK++
			}
			if !isTargetLayout(r.layout) {
				st.NoTargetLayoutOK++
			}
			if r.category == "foreign" {
				if r.engineNameOK {
					st.EngineNameOnlyOK++
				}
				if r.schemeNameOK {
					st.SchemeNameOnlyOK++
				}
			}
		} else {
			if r.layout == r.expected {
				st.LayoutOK++
			}
			if r.engineDocType == r.expectedType {
				st.EngineDocTypeOK++
			}
			if r.schemeDocType == r.expectedType {
				st.SchemeDocTypeOK++
			}
			if r.engineCoreOK {
				st.EngineCoreOK++
			}
			if r.schemeCoreOK {
				st.SchemeCoreOK++
			}
		}
		if r.old2018 {
			st.Old2018Trigger++
			rep.Audit2018.OldRuleTriggerSamples++
			rep.Audit2018.OldTriggerByActual[r.expected]++
		}
		if r.layout == ocr.LayoutRG2018 {
			st.New2018Route++
			if r.expected != ocr.LayoutRG2018 {
				rep.Audit2018.NewRoutedTo2018++
				rep.Audit2018.NewRouteByActual[r.expected]++
			}
		}
		if r.expected == ocr.LayoutRG2018 {
			rep.Audit2018.Actual2018Samples++
		}
		targetBad := r.expectedType != "" && (r.layout != r.expected || r.engineDocType != r.expectedType ||
			r.schemeDocType != r.expectedType || !r.engineCoreOK || !r.schemeCoreOK)
		otherBad := r.expectedType == "" && (r.engineDocType != "" || r.schemeDocType != "" ||
			isTargetLayout(r.layout) || (r.category == "non_target" && (!r.engineEmpty || !r.schemeEmpty)) ||
			(r.category == "foreign" && (!r.engineNameOK || !r.schemeNameOK)))
		if *showFailures && (r.err != nil || r.unreadable || targetBad || otherBad) {
			line := fmt.Sprintf("%s [%s] layout=%q engine=%q scheme=%q core=%v/%v",
				r.id, r.expected, r.layout, r.engineDocType, r.schemeDocType, r.engineCoreOK, r.schemeCoreOK)
			rep.Failures = append(rep.Failures, line)
		}
	}
	sort.Strings(rep.Failures)
	for _, m := range []map[string]*stat{rep.Target, rep.NonTarget, rep.Foreign} {
		for _, st := range m {
			if st.Samples > 0 {
				st.AvgMs = round1(st.AvgMs / float64(st.Samples))
			}
			if st.DetectedLayouts == nil {
				st.DetectedLayouts = map[string]int{}
			}
			if st.EngineDocTypes == nil {
				st.EngineDocTypes = map[string]int{}
			}
			if st.SchemeDocTypes == nil {
				st.SchemeDocTypes = map[string]int{}
			}
		}
	}
	_ = totalMs
	raw, _ := json.MarshalIndent(rep, "", "  ")
	if *outPath != "" {
		if err := os.WriteFile(*outPath, append(raw, '\n'), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "写结果失败: %v\n", err)
			os.Exit(1)
		}
	}
	fmt.Println(string(raw))
}

func newStat() *stat {
	return &stat{
		DetectedLayouts: map[string]int{},
		EngineDocTypes:  map[string]int{},
		SchemeDocTypes:  map[string]int{},
	}
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

func runOne(eng *onnx.Engine, s sample) sampleResult {
	res := sampleResult{id: s.id, category: s.category, expected: s.expected, expectedType: s.expectedType}
	front, err := os.ReadFile(s.front)
	if err != nil {
		res.err = err
		return res
	}
	var back []byte
	if s.back != "" {
		back, _ = os.ReadFile(s.back)
	}
	schema := schemaFor(s.expectedType)
	start := time.Now()
	r, err := eng.Recognize(front, back, schema)
	res.ms = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		res.err = err
		return res
	}
	res.unreadable = r.Unreadable
	res.layout = ocr.DetectLayout(r.Text)
	res.engineDocType = r.DocumentType
	res.engineEmpty = fieldsEmpty(r.Fields)
	res.engineNameOK = nameOnly(r.Fields)
	res.engineCoreOK = coreComplete(s.expectedType, r.Fields)
	res.old2018 = old2018Rule(r.Text)

	lines := strings.Split(r.Text, "\n")
	declared := declaredFor(s.expectedType)
	panel, sf := brazil.BrazilScheme{}.Extract(lines, nil, declared)
	if v, ok := panel["documentType"].(string); ok {
		res.schemeDocType = v
	}
	res.schemeEmpty = fieldsEmpty(sf)
	res.schemeNameOK = nameOnly(sf)
	res.schemeCoreOK = coreComplete(s.expectedType, sf)
	return res
}

func schemaFor(expType string) []string {
	switch expType {
	case "br_cin":
		return llm.DocumentPreset("br_cin")
	case "br_rg":
		return llm.DocumentPreset("br_rg")
	case "br_cnh":
		return llm.DocumentPreset("br_cnh")
	default:
		return llm.DocumentPreset("br_rg")
	}
}

func declaredFor(expType string) string {
	switch expType {
	case "br_cin":
		return "br_cin"
	case "br_cnh":
		return "br_cnh"
	default:
		return "br_rg"
	}
}

func coreKeys(expType string) []string {
	switch expType {
	case "br_cin":
		return []string{"full_name", "cpf", "date_of_birth"}
	case "br_rg":
		return []string{"full_name", "rg", "date_of_birth"}
	case "br_cnh":
		return []string{"full_name", "cpf", "document_number", "date_of_birth", "expiry_date"}
	}
	return nil
}

func coreComplete(expType string, fields map[string]string) bool {
	keys := coreKeys(expType)
	if len(keys) == 0 {
		return false
	}
	for _, k := range keys {
		if strings.TrimSpace(fields[k]) == "" {
			return false
		}
	}
	return true
}

func fieldsEmpty(fields map[string]string) bool {
	for _, v := range fields {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func nameOnly(fields map[string]string) bool {
	if strings.TrimSpace(fields["full_name"]) == "" {
		return false
	}
	for k, v := range fields {
		if k != "full_name" && strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func isTargetLayout(layout string) bool {
	switch layout {
	case ocr.LayoutCIN2022, ocr.LayoutRG2018, ocr.LayoutCNH2025, ocr.LayoutCNHLegacy:
		return true
	case ocr.LayoutRGSP1983, ocr.LayoutRGLegacy:
		return true
	}
	return false
}

func old2018Rule(raw string) bool {
	t := fold(raw)
	return strings.Contains(t, "FATOR RH") && strings.Contains(t, "CPF") && !strings.Contains(t, "INSTITUTO DE IDENTIFICACAO")
}

func fold(s string) string {
	s = strings.ToUpper(s)
	return strings.NewReplacer(
		"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A",
		"É", "E", "È", "E", "Ê", "E", "Ë", "E",
		"Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
		"Ó", "O", "Ò", "O", "Ô", "O", "Õ", "O", "Ö", "O",
		"Ú", "U", "Ù", "U", "Û", "U", "Ü", "U",
		"Ç", "C", "Ñ", "N", "º", "O", "ª", "A",
	).Replace(s)
}

func collect(root string, perLayout, perNonTarget, rgStates int, include map[string]bool) (target, nonTarget, foreign []sample) {
	if perLayout < 1 {
		perLayout = 1
	}
	if perNonTarget < 1 {
		perNonTarget = 1
	}
	if rgStates < 1 {
		rgStates = 1
	}
	// 先扫描所有候选，再按规则抽样。
	groups := map[string][]sample{}
	rgsByState := map[string][]sample{}
	if entries, err := os.ReadDir(filepath.Join(root, "巴西证件")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dirName := e.Name()
			layout, docType, ok := mapTargetDir(dirName)
			if !ok {
				continue
			}
			base := filepath.Join(root, "巴西证件", dirName)
			ss := scanSampleDir(base, layout, docType, "target")
			if layout == ocr.LayoutRGLegacy {
				rgsByState[dirName] = ss
			} else {
				groups[layout] = append(groups[layout], ss...)
			}
		}
	}
	// 旧州 RG 按州各取样本，覆盖全部州变体。
	stateNames := make([]string, 0, len(rgsByState))
	for k := range rgsByState {
		stateNames = append(stateNames, k)
	}
	sort.Strings(stateNames)
	for _, stateDir := range stateNames {
		ss := rgsByState[stateDir]
		groups[ocr.LayoutRGLegacy] = append(groups[ocr.LayoutRGLegacy], pickEven(ss, rgStates)...)
	}
	for _, ss := range groups {
		chosen := pickEven(ss, perLayout)
		// 保证每个子目录至少有一份样本，便于覆盖子型。
		seenDir := map[string]bool{}
		for _, s := range chosen {
			seenDir[filepath.Dir(s.dir)] = true
		}
		for _, s := range ss {
			if !seenDir[filepath.Dir(s.dir)] {
				chosen = append(chosen, s)
				seenDir[filepath.Dir(s.dir)] = true
			}
		}
		byID := map[string]bool{}
		for _, s := range chosen {
			byID[s.id] = true
		}
		for _, s := range ss {
			if include[s.id] && !byID[s.id] {
				chosen = append(chosen, s)
				byID[s.id] = true
			}
		}
		sort.Slice(chosen, func(i, j int) bool { return chosen[i].dir < chosen[j].dir })
		target = append(target, chosen...)
	}

	// 巴西非目标版式：字段留空。
	if entries, err := os.ReadDir(filepath.Join(root, "巴西非目标证件")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			ss := scanSampleDir(filepath.Join(root, "巴西非目标证件", e.Name()), e.Name(), "", "non_target")
			picked := pickEven(ss, perNonTarget)
			byID := map[string]bool{}
			for _, s := range picked {
				byID[s.id] = true
			}
			for _, s := range ss {
				if include[s.id] && !byID[s.id] {
					picked = append(picked, s)
					byID[s.id] = true
				}
			}
			nonTarget = append(nonTarget, picked...)
		}
	}
	// 非巴西证件：仅识别姓名。
	if entries, err := os.ReadDir(filepath.Join(root, "非巴西证件")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			countryDir := filepath.Join(root, "非巴西证件", e.Name())
			sub, err := os.ReadDir(countryDir)
			if err != nil {
				continue
			}
			for _, se := range sub {
				if !se.IsDir() {
					continue
				}
				ss := scanSampleDir(filepath.Join(countryDir, se.Name()), se.Name(), "", "foreign")
				picked := pickEven(ss, perNonTarget)
				byID := map[string]bool{}
				for _, s := range picked {
					byID[s.id] = true
				}
				for _, s := range ss {
					if include[s.id] && !byID[s.id] {
						picked = append(picked, s)
						byID[s.id] = true
					}
				}
				foreign = append(foreign, picked...)
			}
		}
	}
	sort.Slice(nonTarget, func(i, j int) bool { return nonTarget[i].dir < nonTarget[j].dir })
	sort.Slice(foreign, func(i, j int) bool { return foreign[i].dir < foreign[j].dir })
	return target, nonTarget, foreign
}

func mapTargetDir(name string) (layout, docType string, ok bool) {
	switch {
	case name == ocr.LayoutCIN2022:
		return ocr.LayoutCIN2022, "br_cin", true
	case name == ocr.LayoutRGSP1983:
		return ocr.LayoutRGSP1983, "br_rg", true
	case name == ocr.LayoutRG2018:
		return ocr.LayoutRG2018, "br_rg", true
	case strings.HasPrefix(name, "br_rg_legacy_"):
		return ocr.LayoutRGLegacy, "br_rg", true
	case name == "br_cnh_numbered" || name == ocr.LayoutCNH2025:
		return ocr.LayoutCNH2025, "br_cnh", true
	case strings.HasPrefix(name, "br_cnh_legacy"):
		return ocr.LayoutCNHLegacy, "br_cnh", true
	}
	return "", "", false
}

func scanSampleDir(base, expected, docType, category string) []sample {
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []sample
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(base, e.Name())
		front, back := findSides(dir)
		if front == "" {
			continue
		}
		out = append(out, sample{
			id: e.Name(), dir: dir, front: front, back: back,
			expected: expected, expectedType: docType, category: category,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].dir < out[j].dir })
	return out
}

func findSides(dir string) (front, back string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
			continue
		}
		path := filepath.Join(dir, name)
		switch {
		case strings.HasPrefix(name, "正面"):
			if front == "" {
				front = path
			}
		case strings.HasPrefix(name, "反面"):
			if back == "" {
				back = path
			}
		}
	}
	return front, back
}

func pickEven(ss []sample, n int) []sample {
	if n >= len(ss) {
		return append([]sample(nil), ss...)
	}
	out := make([]sample, 0, n)
	for i := 0; i < n; i++ {
		idx := i * len(ss) / n
		out = append(out, ss[idx])
	}
	return out
}
