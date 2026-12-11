package main

import (
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestAgentCardAdvertisesOnlyONNXSkills(t *testing.T) {
	card := buildAgentCard("http://127.0.0.1:8090")
	if card.Name != agentName {
		t.Fatalf("Name=%q，期望 %q", card.Name, agentName)
	}
	if len(card.Skills) != 1 || card.Skills[0].ID != "text-recognition" {
		t.Fatalf("skills=%+v，期望仅 text-recognition", card.Skills)
	}
	if len(card.SupportedInterfaces) != 2 {
		t.Fatalf("supportedInterfaces=%d，期望 JSON-RPC + HTTP+JSON", len(card.SupportedInterfaces))
	}
	if !card.Capabilities.Streaming {
		t.Fatal("A2A streaming 应声明为 true")
	}
	if len(card.DefaultOutputModes) != 1 || card.DefaultOutputModes[0] != "text/plain" {
		t.Fatalf("defaultOutputModes=%v，期望仅 text/plain", card.DefaultOutputModes)
	}
	caps := workbenchCapabilities()
	if len(caps) != 1 || caps[0] != "text" {
		t.Fatalf("workbenchCapabilities=%v，期望 [text]", caps)
	}
}

func TestChatMetaFromRequestExtractsInlineImages(t *testing.T) {
	req := &model.LLMRequest{
		Contents: []*genai.Content{{
			Role: genai.RoleUser,
			Parts: []*genai.Part{
				{InlineData: &genai.Blob{MIMEType: "image/png", Data: []byte{1, 2, 3}}},
				{Text: "识别这张证件"},
			},
		}},
	}
	meta := chatMetaFromRequest(req)
	if meta == nil || len(meta.Images) != 1 {
		t.Fatalf("meta=%+v，期望提取 1 张图片", meta)
	}
	if meta.Images[0].MIMEType != "image/png" || len(meta.Images[0].Data) != 3 {
		t.Fatalf("image=%+v", meta.Images[0])
	}
	if meta.HasSchema {
		t.Fatal("A2A 请求不应带 schema")
	}
	if meta := chatMetaFromRequest(&model.LLMRequest{}); meta != nil {
		t.Fatalf("空请求应返回 nil，实际 %+v", meta)
	}
}
