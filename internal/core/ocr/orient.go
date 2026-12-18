package ocr

import "strings"

// KIEScore 给一份 KIE 字段结果打分，用于竖拍证件的方向重试：谁的字段证据
// 更强就采用谁。CPF 校验通过权重最高（5），姓名次之（3），登记号/证件号（2），
// 版式专属字段各 +1。返回 -1 表示结果不是合法 JSON（如输出被截断）。
func KIEScore(mode string, fields map[string]any) int {
	if fields == nil {
		return -1
	}
	score := 0
	if name := fieldString(fields["name"]); name != "" && name != "###" {
		score += 3
	}
	if ValidateCPF(NormalizeCPF(fieldString(fields["cpf"]))) {
		score += 5
	}
	if ValidateCPF(NormalizeCPF(fieldString(fields["register_number"]))) {
		score += 2
	}
	if rg := fieldString(fields["rg_number"]); rg != "" && rg != "###" {
		score += 2
	}
	switch mode {
	case "br_cnh", "br_cnh_2025", "br_cnh_legacy", "br_cnh_legacy_denatran", "br_cnh_legacy_denatran_infra":
		if v := fieldString(fields["valid_until"]); v != "" && v != "###" {
			score++
		}
		if v := fieldString(fields["category"]); v != "" && v != "###" {
			score++
		}
	case "br_rg", "br_rg_sp_1983", "br_rg_2018", "br_rg_legacy", "br_rg_legacy_state":
		if v := fieldString(fields["issue_date"]); v != "" && v != "###" {
			score++
		}
	case "br_cin", "br_cin_2022":
		if v := fieldString(fields["valid_until"]); v != "" && v != "###" {
			score++
		}
	}
	return score
}

// NeedsOrientationRetry 判断一份 KIE 结果是否差到值得换方向重试：
// CNH/CIN 必须有姓名且 CPF 校验通过；RG 只在姓名和 CPF 全缺时重试
// （正面本来就没有 CPF，背面本来就没有姓名）。
func NeedsOrientationRetry(mode string, fields map[string]any) bool {
	if fields == nil {
		return true
	}
	name := fieldString(fields["name"])
	cpf := NormalizeCPF(fieldString(fields["cpf"]))
	switch mode {
	case "br_cnh", "br_cnh_2025", "br_cnh_legacy", "br_cnh_legacy_denatran", "br_cnh_legacy_denatran_infra", "br_cin", "br_cin_2022":
		return name == "" || name == "###" || !ValidateCPF(cpf)
	case "br_rg", "br_rg_sp_1983", "br_rg_2018", "br_rg_legacy", "br_rg_legacy_state":
		return (name == "" || name == "###") && (cpf == "" || cpf == "###")
	}
	return false
}

func fieldString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}
