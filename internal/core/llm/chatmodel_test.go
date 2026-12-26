package llm

import "testing"

func TestFieldSchema(t *testing.T) {
	schema := FieldSchema([]string{"name", "cpf"})
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("unexpected schema: %v", schema)
	}
	required, _ := schema["required"].([]string)
	if len(required) != 2 || required[0] != "name" || required[1] != "cpf" {
		t.Fatalf("required: %v", required)
	}
	properties, _ := schema["properties"].(map[string]any)
	if properties["name"].(map[string]any)["type"] != "string" {
		t.Fatalf("properties: %v", properties)
	}
}

func TestResultTruncated(t *testing.T) {
	if !(Result{FinishReason: "length"}).Truncated() {
		t.Fatal("finish_reason=length 应判定为截断")
	}
	if (Result{FinishReason: "stop"}).Truncated() {
		t.Fatal("finish_reason=stop 不应判定为截断")
	}
}
