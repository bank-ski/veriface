package ocr

import "testing"

func TestKIEScore(t *testing.T) {
	good := map[string]any{
		"name": "MARIA EXEMPLO TESTE", "cpf": "529.982.247-25",
		"register_number": "12345678901", "valid_until": "01/01/2035", "category": "A",
	}
	if got := KIEScore("br_cnh_2025", good); got < 10 {
		t.Fatalf("good CNH score = %d", got)
	}
	if got := KIEScore("br_cnh_2025", nil); got != -1 {
		t.Fatalf("nil fields score = %d", got)
	}
	// 截断/坏 JSON 场景：字段值无效，得分应低于合格 CPF 的结果。
	bad := map[string]any{"name": "MARIA", "cpf": "###", "register_number": "###"}
	if KIEScore("br_cnh_2025", bad) >= 5 {
		t.Fatalf("bad CNH score too high")
	}
}

func TestNeedsOrientationRetry(t *testing.T) {
	if !NeedsOrientationRetry("br_cnh_2025", map[string]any{"name": "MARIA", "cpf": "12345678901"}) {
		t.Fatal("invalid CPF must retry")
	}
	if NeedsOrientationRetry("br_cnh_2025", map[string]any{"name": "MARIA", "cpf": "52998224725"}) {
		t.Fatal("valid CPF must not retry")
	}
	// RG 正面只有姓名是正常状态；姓名+CPF 全缺才重试。
	if NeedsOrientationRetry("br_rg_sp_1983", map[string]any{"name": "MARIA"}) {
		t.Fatal("RG front with name must not retry")
	}
	if !NeedsOrientationRetry("br_rg_sp_1983", nil) {
		t.Fatal("nil fields must retry")
	}
	if !NeedsOrientationRetry("br_cnh_legacy", map[string]any{"name": "MARIA", "cpf": "12345678901"}) {
		t.Fatal("legacy CNH invalid CPF must retry")
	}
	if NeedsOrientationRetry("br_rg_legacy", map[string]any{"name": "MARIA"}) {
		t.Fatal("legacy RG front name must not retry")
	}
}
