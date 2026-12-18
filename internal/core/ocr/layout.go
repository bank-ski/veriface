// Package ocr 存放两种 OCR 实现共享的版式文本标识与检测工具；
// 大模型实现见 internal/core/ocr/llm，ONNX 实现见 internal/core/ocr/onnx。
package ocr

import (
	"regexp"
	"strings"
)

// layoutVersionKeys 版式版本 key；需与 layoutPromptFiles 保持一致。
const (
	LayoutCIN2022   = "br_cin_2022"
	LayoutRGSP1983  = "br_rg_sp_1983"
	LayoutRG2018    = "br_rg_2018"
	LayoutRGLegacy  = "br_rg_legacy"
	LayoutCNH2025   = "br_cnh_2025"
	LayoutCNHLegacy = "br_cnh_legacy"
)

var (
	reCNHNumbered     = regexp.MustCompile(`(?:^|[^A-Z0-9])4\s*[A-D](?:[^A-Z0-9]|$)`)
	reCNHNumberedBtoD = regexp.MustCompile(`(?:^|[^A-Z0-9])4\s*[B-D](?:[^A-Z0-9]|$)`)
	reCPFText         = regexp.MustCompile(`\b\d{3}\.?\d{3}\.?\d{3}-?\d{2}\b`)
	reRGText          = regexp.MustCompile(`\b\d[\d.\-\s]{6,16}\d\b`)
	reRGLegal         = regexp.MustCompile(`\b(?:LEI\s*(?:NO|N\.?|N[º°])?\s*7[.,]?116|VALIDA\s+EM\s+TODO\s+O\s+TERRITORIO)\b`)
)

// DetectLayout 按 OCR 文本保守识别版式版本；未知或歧义返回空串。
func DetectLayout(rawText string) string {
	text := foldUpper(rawText)
	if isNonTargetText(text) {
		return ""
	}
	if isCNHText(text) {
		if isNumberedCNH(text) {
			return LayoutCNH2025
		}
		return LayoutCNHLegacy
	}
	if isCIN2022Text(text) {
		return LayoutCIN2022
	}
	if isRGSP1983Text(text) {
		return LayoutRGSP1983
	}
	if isRG2018Text(text) {
		return LayoutRG2018
	}
	if isLegacyRGText(text) {
		return LayoutRGLegacy
	}
	return ""
}

// isNonTargetText 判断文本是否属于不应按巴西目标版式路由的证件。
func isNonTargetText(text string) bool {
	compact := compactLetters(text)
	hasMinistry := strings.Contains(compact, "MINISTERIODOTRABALHO")
	for _, line := range strings.Split(text, "\n") {
		lc := compactLetters(line)
		if strings.HasPrefix(lc, "CARTEIRADETRABALHO") || strings.HasPrefix(lc, "CARTTIRADETRABALHO") ||
			strings.HasPrefix(lc, "CARTERADETRABALHO") || strings.HasPrefix(lc, "CARTIRADETRABALHO") {
			if strings.Contains(lc, "PREVID") || hasMinistry {
				return true
			}
		}
	}
	if strings.Contains(compact, "TRABALHO") && strings.Contains(compact, "PREVID") {
		return true
	}
	if strings.Contains(text, "CARTEIRA DE REGISTRO NACIONAL MIGRATORIO") ||
		strings.Contains(compact, "MIGRATORIO") && strings.Contains(compact, "CARTEIRA") &&
			(strings.Contains(compact, "REGISTRONACIONAL") || strings.Contains(compact, "REGISTRO")) ||
		strings.Contains(text, "REGISTRO NACIONAL MIGRATORIO") && containsText(text, "RNM", "CGMIG", "POLICIA FEDERAL") {
		return true
	}
	if containsText(text, "CONSELHO FEDERAL DE ENFERMAGEM", "CONSELHO REGIONAL DE ENFERMAGEM", "INSCRICAO - COREN", "INSCRICAO COREN", "ORDEM DOS ADVOGADOS DO BRASIL") ||
		strings.Contains(compact, "CONSELHOFEDERALDEENFERMAGEM") || strings.Contains(compact, "CONSELHOREGIONALDEENFERMAGEM") {
		return true
	}
	if containsText(text, "CONSELHO FEDERAL", "CONSELHO REGIONAL") && containsText(text, "COREN", "CRM", "CRO", "CREA", "OAB", "CRF", "CRN", "CRP", "CREF", "CRC", "CRA", "CAU") {
		return true
	}
	if strings.Contains(text, "LEI MUNICIPAL") && containsText(text, "GUARDA MUNICIPAL", "COMANDANTE DA GUARDA", "PREFEITO MUNICIPAL") {
		return true
	}
	if containsText(text, "PASSAPORTE", "PASSPORT", "PASAPORTE", "PASSEPORT", "PASSAPORTD") &&
		containsText(text, "SOBRENOME", "SURNAME", "P<", "PASSAPORTE N", "PASSPORT NO", "REPUBLICA ITALIANA") {
		return true
	}
	return false
}

// isCNHText 判断文本是否具有 CNH 标题或核心栏位。
func isCNHText(text string) bool {
	if strings.Contains(text, "CARTEIRA NACIONAL DE HABILITACAO") ||
		strings.Contains(text, "DRIVER LICENSE") && containsText(text, "HABILITACAO", "CARTEIRA NACIONAL", "CNH") {
		return true
	}
	if strings.Contains(text, "HABILITACAO") && containsText(text, "CARTEIRA NACIONAL", "MINISTERIO DOS TRANSPORTES", "MINISTERIO DA INFRAESTRUTURA", "SENATRAN", "DENATRAN", "DEPARTAMENTO NACIONAL DE TRANSITO") {
		return true
	}
	if reCNHNumbered.MatchString(text) && containsText(text, "HABILITACAO", "CAT. HAB", "CAT HAB", "PERMISSAO", "DRIVER LICENSE") {
		return true
	}
	if reCNHNumberedBtoD.MatchString(text) && containsText(text, "CPF", "NASCIMENTO", "REGISTRO", "DOC. IDENTIDADE", "NOME") {
		return true
	}
	if strings.Contains(text, "PERMISSAO") && containsText(text, "CAT. HAB", "CAT HAB", "DOC. IDENTIDADE", "HABILITACAO", "CNH") {
		return true
	}
	return false
}

// isNumberedCNH 判断是否为带 4a/4b/4c/4d/9 栏位的 CNH 编号版。
func isNumberedCNH(text string) bool {
	if reCNHNumbered.MatchString(text) {
		return true
	}
	if strings.Contains(text, "9 CAT. HAB") || strings.Contains(text, "9 CAT HAB") || strings.Contains(text, "9 CAT.HAB") {
		return true
	}
	return false
}

// isCIN2022Text 判断是否为联邦 CIN 2022 版式。
func isCIN2022Text(text string) bool {
	if containsText(text, "REGISTRO GERAL - CPF", "REGISTRO GERAL- CPF", "REGISTRO GERAL -CPF", "REGISTRO GERAL-CPF", "REGISTROGERALCPF", "CARTEIRA NACIONAL DE IDENTIDADE", "IDENTIDADE NACIONAL") {
		return true
	}
	if bilingualLabelCount(text) >= 2 {
		return true
	}
	if hasGovFederalFuzzy(text) && (bilingualLabelCount(text) >= 1 || containsText(text, "NOME / NAME", "NOME/NAME", "CARTEIRA DE IDENTIDADE")) {
		return true
	}
	if hasValidity2030s(text) && containsText(text, "CPF", "REPUBLICA", "CARTEIRA") {
		return true
	}
	if strings.Contains(text, "FILIACAO / FILIATION") &&
		strings.Contains(text, "ORGAO EXPEDIDOR / CARD ISSUER") &&
		strings.Contains(text, "EMISSAO / ISSUE") {
		return true
	}
	return false
}

// bilingualLabelCount 统计双语标签命中数。
func bilingualLabelCount(text string) int {
	compact := compactLetters(text)
	pairs := []string{
		"NOMENAME", "NOMESOCIALSOCIALNAME", "REGISTROGERALCPFPERSONALNUMBER",
		"DATADENASCIMENTODATEOFBIRTH", "NACIONALIDADENATIONALITY",
		"NATURALIDADEPLACEOFBIRTH", "VALIDADE", "FILIACAOFILIATION",
		"ORGAOEXPEDIDORCARDISSUER", "LOCALPLACEOFISSUE", "EMISSAOISSUE",
		"ASSINATURADOTITULARCARDHOLDER", "SEXOSEX",
	}
	n := 0
	for _, p := range pairs {
		if p == "VALIDADE" {
			if containsText(text, "VALIDADE / EXPIRY", "VALIDADE/EXPIRY", "EXPIRY") {
				n++
			}
			continue
		}
		if strings.Contains(compact, p) {
			n++
		}
	}
	return n
}

// hasGovFederalFuzzy 容错识别 GOVERNO FEDERAL 的 OCR 变体。
func hasGovFederalFuzzy(text string) bool {
	gov := containsText(text, "GOVERNO", "POVERNO", "SUVERNO", "GOTERNO")
	fed := containsText(text, "FEDERAL", "FEDEILL", "REDERAL", "FEDE")
	return gov && fed
}

// hasValidity2030s 判断是否含 2030-2039 年有效期。
func hasValidity2030s(text string) bool {
	for i := 0; i+4 <= len(text); i++ {
		if strings.HasPrefix(text[i:], "203") && text[i+3] >= '0' && text[i+3] <= '9' {
			if strings.Contains(text[max(0, i-40):i], "VALIDADE") || strings.Contains(text[max(0, i-40):i], "EXPIRY") || strings.Contains(text[max(0, i-40):i], "DATE OF EXPIRY") {
				return true
			}
		}
	}
	return false
}

// isRGSP1983Text 判断是否为 SP 1983 旧版 RG。
func isRGSP1983Text(text string) bool {
	if containsText(text, "CAT. HAB", "CAT HAB", "PERMISSAO", "HABILITACAO") || reCNHNumberedBtoD.MatchString(text) {
		return false
	}
	compact := compactLetters(text)
	spHeader := strings.Contains(text, "ESTADO DE SAO PAULO") || strings.Contains(text, "SAO PAULO") || strings.Contains(compact, "ESTADODESAOPAULO")
	spInstitute := strings.Contains(text, "INSTITUTO DE IDENTIFICACAO") || strings.Contains(compact, "INSTITUTODEIDENTIFICACAO")
	spStrong := containsText(text, "IIRGD", "RICARDO GUMBLETON", "SSP-SP", "SSP/SP") ||
		strings.Contains(compact, "RICARDOGUMBLETON") || strings.Contains(compact, "IIRGD") || strings.Contains(compact, "SSPSP")
	if spHeader && (spInstitute || spStrong) {
		return true
	}
	if spStrong && containsText(text, "LEI 7.116", "LEI NO 7.116", "LEI N.7.116", "LEI Nº 7.116") && strings.Contains(text, "REGISTRO GERAL") {
		return true
	}
	return false
}

// isRG2018Text 判断是否为 2018 纸质 RG（REGISTRO GERAL 与 CPF 同值）。
func isRG2018Text(text string) bool {
	if !strings.Contains(text, "FATOR RH") || !strings.Contains(text, "CPF") || strings.Contains(text, "INSTITUTO DE IDENTIFICACAO") {
		return false
	}
	return rgEqualsCPF(text)
}

// rgEqualsCPF 判断文本中 REGISTRO GERAL 的值是否与 CPF 同值。
func rgEqualsCPF(text string) bool {
	cpfs := reCPFText.FindAllString(text, -1)
	norm := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	var cpfsNorm []string
	for _, c := range cpfs {
		cpfsNorm = append(cpfsNorm, norm(c))
	}
	if len(cpfsNorm) == 0 {
		return false
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if !strings.Contains(line, "REGISTRO GERAL") && !strings.Contains(line, "REGISTROGERAL") {
			continue
		}
		for j := i; j < len(lines) && j <= i+2; j++ {
			for _, m := range reRGText.FindAllString(lines[j], -1) {
				cand := norm(m)
				if len(cand) == 11 {
					for _, c := range cpfsNorm {
						if cand == c {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// isLegacyRGText 判断是否为各州旧版 RG。
func isLegacyRGText(text string) bool {
	if reRGLegal.MatchString(text) {
		if strings.Contains(text, "REGISTRO GERAL") || strings.Contains(text, "NOME") || strings.Contains(text, "FILIACAO") || strings.Contains(text, "NATURALIDADE") {
			return true
		}
	}
	if strings.Contains(text, "CARTEIRA DE IDENTIDADE") || strings.Contains(text, "REGISTRO GERAL") {
		if containsText(text, "NOME", "FILIACAO", "NATURALIDADE", "DATA NASCIMENTO", "DATA NASC.", "NASCIMENTO", "CPF") {
			return true
		}
	}
	if containsText(text, "ESTADO DE ", "ESTADO DO ", "GOVERNO DO ESTADO") &&
		containsText(text, "SECRETARIA", "POLICIA CIVIL", "INSTITUTO DE IDENTIFICACAO", "DETRAN", "DPT") {
		return true
	}
	return false
}

// containsText 判断文本是否包含任一子串。
func containsText(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// compactLetters 仅保留字母，用于双语标签匹配。
func compactLetters(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// foldUpper 转大写并去重音，便于版式匹配。
func foldUpper(s string) string {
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
