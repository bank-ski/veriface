package main

import (
	"testing"

	"veriface/internal/core/ocr/onnx/brazil"
)

func TestSessionEndsWithForgeryPlaceholder(t *testing.T) {
	s := &session{
		front:  &sideState{label: "front"},
		kind:   "br_cin",
		recipe: brazil.NewScheme(),
		idx:    len(stepDefs) - 2,
	}
	validation, err := s.runNext(nil)
	if err != nil {
		t.Fatal(err)
	}
	if validation.Step != "validate" || validation.Done {
		t.Fatalf("校验后应等待伪造检测步骤，step=%q done=%t", validation.Step, validation.Done)
	}
	validationData, ok := validation.Data.(map[string]any)
	if !ok {
		t.Fatalf("预期结构化校验结果，实际 %T", validation.Data)
	}
	verdict := validationData["verdict"]
	if verdict != "invalid" {
		t.Fatalf("缺失证件字段的校验结果 = %v，预期 invalid", verdict)
	}

	forgery, err := s.runNext(nil)
	if err != nil {
		t.Fatal(err)
	}
	data, ok := forgery.Data.(map[string]any)
	if !ok {
		t.Fatalf("预期结构化伪造检测状态，实际 %T", forgery.Data)
	}
	_, hasVerdict := data["verdict"]
	if forgery.Step != "forgery" || !forgery.Done || data["status"] != "not_run" || hasVerdict {
		t.Fatalf("预期流水线结束且伪造检测未执行，step=%q done=%t data=%v", forgery.Step, forgery.Done, data)
	}
	if got := lastVerdict(s); got != verdict {
		t.Fatalf("批量评测校验结果 = %q，预期 %v", got, verdict)
	}
}
