// Package scheme 定义证件"配方"的宿主契约。
//
// 固定流水线（质量门 → 方向归一 → 整图 det → 逐行 rec → 阅读顺序）与
// 国家无关；国家/证件差异全部收敛到 Scheme 实现——形同工厂流水线更换
// 配方：换一个国家只新增一个 Scheme 实现，宿主与管线不动。
package scheme

import "veriface/internal/core/ocr/onnx/pipeline"

// Check 校验面板上的一项检查（页面逐项展示）。
type Check struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Pass   bool   `json:"pass"`
	Warn   bool   `json:"warn"`
}

// Result 双面校验结果。
type Result struct {
	Verdict string            `json:"verdict"` // "pass" 或业务错误码
	Detail  string            `json:"detail"`
	Fields  map[string]string `json:"fields"` // 校验器认定的规范字段
	Checks  []Check           `json:"checks"`
}

// Scheme 一个国家的证件配方。
type Scheme interface {
	// ID 配方标识（如 "br"）。
	ID() string
	// Types 支持的证件类型枚举（如 br_rg/br_cin/br_cnh）。
	Types() []string
	// DetectType 路由证件类型：declared 为申报类型（KYC 语义，优先），
	// 空则按卡面特征词自动判定。
	DetectType(rows []string, declared string) string
	// AnchorRows 按文本框的相对位置补齐版式行中的关键词与值。
	AnchorRows(rows [][]pipeline.Line, declared string) []string
	// Extract 从两面的版式行提取并合并规范字段，backRows 可为空。
	Extract(frontRows, backRows []string, declared string) (panel map[string]any, fields map[string]string)
	// Validate 双面校验（docType 为 DetectType/Extract 的路由结果，today
	// 为 YYYY-MM-DD；fields 为 Extract 产出的规范字段，供检查面板使用）。
	Validate(frontRows, backRows []string, docType, today string, fields map[string]string) Result
	// AnchorWords 页面高亮用的标签锚点词表。
	AnchorWords() []string
}
