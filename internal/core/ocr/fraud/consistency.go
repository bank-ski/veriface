package fraud

import (
	"sort"
	"strings"
	"time"

	"veriface/internal/core/ocr/onnx/pipeline"
)

// AnalyzeConsistency 检查字段日期逻辑及字段与机读区的一致性。
func AnalyzeConsistency(fields map[string]string, lineTexts []string) Check {
	if len(fields) == 0 {
		return Check{Key: "field_consistency", Label: "字段与机读区一致性", Status: StatusNotEvaluated, Detail: "缺少字段"}
	}
	var issues []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			issues = append(issues, s)
		}
	}
	parseDate := func(name string) (time.Time, bool) {
		v := strings.TrimSpace(fields[name])
		if v == "" {
			return time.Time{}, false
		}
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}
	birth, hasBirth := parseDate("date_of_birth")
	issueD, hasIssue := parseDate("issue_date")
	expiry, hasExpiry := parseDate("expiry_date")
	if hasBirth && hasIssue && !birth.Before(issueD) {
		add("出生日期不早于签发日期")
	}
	if hasIssue && hasExpiry && issueD.After(expiry) {
		add("签发日期晚于有效期")
	}
	if hasBirth && hasExpiry && !birth.Before(expiry) {
		add("出生日期不早于有效期")
	}
	if hasBirth && (birth.Year() < 1900 || birth.After(time.Now())) {
		add("出生日期超出合理范围")
	}

	if mrz, ok := pipeline.ParseMRZ(lineTexts); ok {
		norm := func(s string) string {
			var b strings.Builder
			for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
				if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
					b.WriteRune(r)
				}
			}
			return b.String()
		}
		compare := func(label, fieldName, ref string) {
			v := strings.TrimSpace(fields[fieldName])
			if v == "" || ref == "" {
				return
			}
			if norm(v) != norm(ref) {
				add(label + "(与MRZ不一致)")
			}
		}
		if mrz.Format == "TD3" {
			compare("passport_number", "passport_number", mrz.DocumentNumber)
		}
		compare("date_of_birth", "date_of_birth", mrz.DateOfBirth)
		compare("expiry_date", "expiry_date", mrz.ExpiryDate)
		compare("sex", "sex", mrz.Sex)
	}
	if len(issues) > 0 {
		sort.Strings(issues)
		return Check{Key: "field_consistency", Label: "字段与机读区一致性", Status: StatusWarn,
			Detail: "发现异常: " + strings.Join(issues, "; "), Score: 0.5}
	}
	detail := "日期逻辑与机读区校验通过"
	if _, ok := pipeline.ParseMRZ(lineTexts); !ok {
		detail = "日期逻辑校验通过（未发现可解析机读区）"
	}
	return Check{Key: "field_consistency", Label: "字段与机读区一致性", Status: StatusPass, Detail: detail}
}
