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
			text: "LEI Nº 7.116, DE 29 DE AGOSTO DE 1983\nCPF 529982247/25\nREGISTRO GERAL 12.345.678-9\nDATA DE EXPEDIÇÃO 12/08/1990",
			want: LayoutRGSP1983,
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
