package ocr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testPNG() []byte {
	return []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0x0D,
		'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0}
}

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

func TestChatJSONSendsSchema(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "minicpm-ocr",
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"role": "assistant", "content": `{"name":"MARIA","cpf":"###"}`},
			}},
		})
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL})
	result, err := client.ChatJSON(context.Background(), [][]byte{testPNG()}, "extract", 64, []string{"name", "cpf"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != `{"name":"MARIA","cpf":"###"}` {
		t.Fatalf("text: %q", result.Text)
	}
	if captured["model"] != "minicpm-ocr" || captured["temperature"] != float64(0) {
		t.Fatalf("payload: %v", captured)
	}
	format, _ := captured["response_format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatalf("response_format: %v", captured["response_format"])
	}
	schema := format["json_schema"].(map[string]any)["schema"].(map[string]any)
	if schema["type"] != "object" {
		t.Fatalf("schema: %v", schema)
	}
	if _, has := schema["properties"].(map[string]any)["cpf"]; !has {
		t.Fatalf("schema missing cpf: %v", schema)
	}
}

func TestChatSendsMultipleImages(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"content": `{"name":"MARIA"}`},
			}},
		})
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL})
	second := append([]byte(nil), testPNG()...)
	second[len(second)-1] = 7
	if _, err := client.Chat(context.Background(), [][]byte{testPNG(), second}, "two images", 16); err != nil {
		t.Fatal(err)
	}
	messages := captured["messages"].([]any)
	content := messages[0].(map[string]any)["content"].([]any)
	if len(content) != 3 {
		t.Fatalf("expected 2 images + text, got %d items", len(content))
	}
	for i := 0; i < 2; i++ {
		item := content[i].(map[string]any)
		if item["type"] != "image_url" {
			t.Fatalf("item %d type: %v", i, item)
		}
	}
	text := content[2].(map[string]any)
	if text["type"] != "text" || text["text"] != "two images" {
		t.Fatalf("text item: %v", text)
	}
}

func TestChatDoesNotForceJSON(t *testing.T) {
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &captured)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"finish_reason": "stop",
				"message":       map[string]any{"content": "plain text"},
			}},
		})
	}))
	defer server.Close()

	client := New(Config{BaseURL: server.URL})
	if _, err := client.Chat(context.Background(), [][]byte{testPNG()}, "Text Recognition:", 64); err != nil {
		t.Fatal(err)
	}
	if _, has := captured["response_format"]; has {
		t.Fatalf("普通文本识别不应约束 JSON: %v", captured)
	}
}
