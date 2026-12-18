package ocr

import "testing"

func TestDetectLayout(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "CIN 2022 front",
			text: "REPÚBLICA FEDERATIVA DO BRASIL\nGOVERNO FEDERAL\nNome / Name\nMARIA EXEMPLO TESTE\nRegistro Geral - CPF / Personal Number\n529.982.247-25",
			want: LayoutCIN2022,
		},
		{
			name: "CIN 2022 back",
			text: "Filiação / Filiation\nMARIA EXEMPLO TESTE\nÓrgão Expedidor / Card Issuer\nIRGD -SP\nEmissão / Issue\n12/08/1990",
			want: LayoutCIN2022,
		},
		{
			name: "SP 1983 front",
			text: "REPÚBLICA FEDERATIVA DO BRASIL\nESTADO DE SÃO PAULO\nSECRETARIA DA SEGURANÇA PÚBLICA\nINSTITUTO DE IDENTIFICAÇÃO\nNOME MARIA EXEMPLO TESTE",
			want: LayoutRGSP1983,
		},
		{
			name: "SP 1983 back",
			text: "ESTADO DE SÃO PAULO\nSSP-SP\nLEI Nº 7.116, DE 29 DE AGOSTO DE 1983\nCPF 529982247/25\nREGISTRO GERAL 12.345.678-9\nDATA DE EXPEDIÇÃO 12/08/1990",
			want: LayoutRGSP1983,
		},
		{
			name: "legacy RG back without state",
			text: "LEI Nº 7.116, DE 29 DE AGOSTO DE 1983\nCPF 529982247/25\nREGISTRO GERAL 12.345.678-9\nDATA DE EXPEDIÇÃO 12/08/1990",
			want: LayoutRGLegacy,
		},
		{
			name: "2018 paper",
			text: "REPÚBLICA FEDERATIVA DO BRASIL\nCARTEIRA DE IDENTIDADE\nNOME MARIA TESTE\nFATOR RH\nREGISTRO GERAL 529.982.247-25\nCPF 529.982.247-25",
			want: LayoutRG2018,
		},
		{
			name: "CNH 2025",
			text: "MINISTÉRIO DOS TRANSPORTES\nSECRETARIA NACIONAL DE TRÂNSITO\nCARTEIRA NACIONAL DE HABILITAÇÃO\n4d CPF\n529.982.247-25",
			want: LayoutCNH2025,
		},
		{
			name: "CNH 2025 infraestrutura numbered",
			text: "MINISTÉRIO DA INFRAESTRUTURA\nSECRETARIA NACIONAL DE TRÂNSITO\nCARTEIRA NACIONAL DE HABILITAÇÃO\n4a DATA EMISSÃO 01/01/2020\n4b VALIDADE 01/01/2030\n4d CPF 529.982.247-25\n5 Nº REGISTRO 12345678901",
			want: LayoutCNH2025,
		},
		{
			name: "CNH legacy",
			text: "MINISTÉRIO DAS CIDADES\nDEPARTAMENTO NACIONAL DE TRÂNSITO\nCARTEIRA NACIONAL DE HABILITAÇÃO\nNOME MARIA TESTE\nCPF 529.982.247-25\nDATA NASCIMENTO 12/08/1990\nPERMISSÃO ACC CAT. HAB. AB\nNº REGISTRO 12345678901\nVALIDADE 01/01/2030",
			want: LayoutCNHLegacy,
		},
		{
			name: "CNH legacy denatran alias",
			text: "MINISTÉRIO DA INFRAESTRUTURA\nDEPARTAMENTO NACIONAL DE TRÂNSITO\nCARTEIRA NACIONAL DE HABILITAÇÃO\nDOC. IDENTIDADE / ÓRG. EMISSOR / UF\nPERMISSÃO CAT. HAB. B\nREGISTRO 12345678901",
			want: LayoutCNHLegacy,
		},
		{
			name: "legacy state RG with fator rh and cpf",
			text: "ESTADO DE MINAS GERAIS\nINSTITUTO DE IDENTIFICAÇÃO\nCARTEIRA DE IDENTIDADE\nNOME MARIA TESTE\nFILIAÇÃO JOSE TESTE\nDATA NASCIMENTO 12/08/1990\nNATURALIDADE BELO HORIZONTE - MG\nFATOR RH O+\nLEI Nº 7.116\nCPF 529.982.247-25\nREGISTRO GERAL 12.345.678-9\nDATA DE EXPEDIÇÃO 01/01/2020",
			want: LayoutRGLegacy,
		},
		{
			name: "legacy RG with carteira de trabalho column and 4A VIA",
			text: "ESTADO DO AMAZONAS\nINSTITUTO DE IDENTIFICAÇÃO\nCARTEIRA DE IDENTIDADE\nNIS NIT Carteira de trabalho\nREGISTRO GERAL 18.019.008-9\nCPF 529.982.247-25\nLEI Nº 7.116 DE 29/08/83\n4A. VIA",
			want: LayoutRGLegacy,
		},
		{
			name: "CIN fuzzy government",
			text: "POVERNO FEDERAL\nNOME / NAME MARIA TESTE\nDATA DE NASCIMENTO / DATE OF BIRTH 12/08/1990\nVALIDADE 01/01/2035",
			want: LayoutCIN2022,
		},
		{
			name: "CIN bilingual labels",
			text: "Nome / Name MARIA TESTE\nData de Nascimento / Date of Birth 12/08/1990\nFiliação / Filiation JOSE TESTE",
			want: LayoutCIN2022,
		},
		{
			name: "CIN validity 203x fallback",
			text: "REPÚBLICA FEDERATIVA DO BRASIL\nCARTEIRA DE IDENTIDADE\nCPF 529.982.247-25\nVALIDADE 12/08/2034",
			want: LayoutCIN2022,
		},
		{
			name: "RNM non-target",
			text: "REPÚBLICA FEDERATIVA DO BRASIL\nCARTEIRA DE REGISTRO NACIONAL MIGRATÓRIO\nSOBRENOME SILVA\nNOME JOAO",
			want: "",
		},
		{
			name: "CTPS non-target",
			text: "MINISTÉRIO DO TRABALHO E EMPREGO\nCARTEIRA DE TRABALHO E PREVIDÊNCIA SOCIAL\nNOME JOAO",
			want: "",
		},
		{
			name: "unknown",
			text: "the image is too blurry to recognize any text content",
			want: "",
		},
	}
	for _, tc := range cases {
		if got := DetectLayout(tc.text); got != tc.want {
			t.Fatalf("%s: DetectLayout = %q want %q", tc.name, got, tc.want)
		}
	}
}
