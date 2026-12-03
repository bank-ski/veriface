package ocr

import "strings"

// layoutVersionKeys are the versioned prompt keys. Keep in sync with
// layoutPromptFiles.
const (
	LayoutCIN2022  = "br_cin_2022"
	LayoutRGSP1983 = "br_rg_sp_1983"
	LayoutRG2018   = "br_rg_2018"
	LayoutCNH2025  = "br_cnh_2025"
)

// DetectLayout identifies the Brazilian layout version from OCR text. It is a
// conservative keyword rule, not an authenticity check: unknown or ambiguous
// text returns "". 2018 paper and older non-SP state RGs are visually similar;
// callers that know the issuing state should pass the version explicitly.
func DetectLayout(rawText string) string {
	text := foldUpper(rawText)

	// CNH has its own title and is checked before the identity-card rules.
	if strings.Contains(text, "CARTEIRA NACIONAL DE HABILITACAO") ||
		strings.Contains(text, "MINISTERIO DOS TRANSPORTES") && strings.Contains(text, "HABILITACAO") {
		return LayoutCNH2025
	}

	// CIN 2022 front: federal header plus CPF as Registro Geral.
	if strings.Contains(text, "REGISTRO GERAL - CPF") ||
		strings.Contains(text, "REGISTRO GERAL- CPF") ||
		strings.Contains(text, "CARTEIRA NACIONAL DE IDENTIDADE") ||
		strings.Contains(text, "GOVERNO FEDERAL") && strings.Contains(text, "NOME / NAME") {
		return LayoutCIN2022
	}
	// CIN 2022 back: filiation + card issuer, no Registro Geral field.
	if strings.Contains(text, "FILIACAO / FILIATION") &&
		strings.Contains(text, "ORGAO EXPEDIDOR / CARD ISSUER") &&
		strings.Contains(text, "EMISSAO / ISSUE") {
		return LayoutCIN2022
	}

	// SP 1983 paper front/back: SP institute or the 1983 law plus Registro Geral.
	if strings.Contains(text, "ESTADO DE SAO PAULO") && strings.Contains(text, "INSTITUTO DE IDENTIFICACAO") {
		return LayoutRGSP1983
	}
	if strings.Contains(text, "LEI NO 7.116") || strings.Contains(text, "LEI N.7.116") || strings.Contains(text, "LEI 7.116") {
		if strings.Contains(text, "REGISTRO GERAL") && strings.Contains(text, "DATA DE EXPEDICAO") {
			return LayoutRGSP1983
		}
	}

	// 2018 paper: FATOR RH and CPF on the card, without the SP institute header.
	if strings.Contains(text, "FATOR RH") && strings.Contains(text, "CPF") &&
		!strings.Contains(text, "INSTITUTO DE IDENTIFICACAO") {
		return LayoutRG2018
	}
	return ""
}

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
