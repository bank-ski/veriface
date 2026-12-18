package main

import "strings"

// parsePromptFields 从 KIE 提示词首段解析字段清单，支持：
//   - 官方英文：Extract the "name", "cpf". Format the output as a JSON object ...
//   - 中文模板：提取字段："name", "cpf"。
//
// 只看前几个非空行（多图请求首行可能是角色说明），避免规则正文中的引号误判。
func parsePromptFields(prompt string) []string {
	if strings.TrimSpace(prompt) == "" {
		return nil
	}
	nonEmpty := 0
	for _, raw := range strings.Split(prompt, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		nonEmpty++
		if nonEmpty > 6 {
			break
		}
		var rest string
		switch {
		case strings.HasPrefix(line, "Extract the "):
			rest = strings.TrimPrefix(line, "Extract the ")
			if idx := strings.Index(rest, ". Format"); idx >= 0 {
				rest = rest[:idx]
			}
		case strings.HasPrefix(line, "提取字段："):
			rest = strings.TrimPrefix(line, "提取字段：")
			if idx := strings.IndexAny(rest, "。."); idx >= 0 {
				rest = rest[:idx]
			}
		case strings.HasPrefix(line, "提取字段:"):
			rest = strings.TrimPrefix(line, "提取字段:")
			if idx := strings.IndexAny(rest, "。."); idx >= 0 {
				rest = rest[:idx]
			}
		default:
			continue
		}
		if fields := quotedFields(rest); len(fields) > 0 {
			return fields
		}
	}
	return nil
}

// quotedFields 提取一段文本中双引号内的字段名，跳过空值/占位符并去重。
func quotedFields(segment string) []string {
	parts := strings.Split(segment, `"`)
	if len(parts) < 3 {
		return nil
	}
	seen := make(map[string]bool)
	fields := make([]string, 0, len(parts)/2)
	for i := 1; i < len(parts); i += 2 {
		field := strings.TrimSpace(parts[i])
		if field == "" || field == "###" || len(field) > 64 || seen[field] {
			continue
		}
		seen[field] = true
		fields = append(fields, field)
		if len(fields) >= 64 {
			break
		}
	}
	return fields
}
