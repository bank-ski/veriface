package main

import (
	"context"
	"errors"
	"iter"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// chatMetaKey 把单次 Chat Completions 请求的字段契约与解码后的图片传给
// BeforeModelCallback。ADK 的 agent.Context 内嵌 context.Context，回调里
// 可直接读取请求作用域的值。
type chatMetaKey struct{}

type decodedImage struct {
	MIMEType string
	Data     []byte
}

type chatMeta struct {
	HasSchema bool
	Fields    []string
	Images    []decodedImage
}

// stubLLM 是“后排模型”占位：正常路径不应被调用。若 BeforeModelCallback
// 未按预期跳过模型，这里会显式报错而不是误连外部服务。
type stubLLM struct{}

func (stubLLM) Name() string { return "chat-record" }

func (stubLLM) Capabilities() model.Capabilities { return model.Capabilities{} }

func (stubLLM) GenerateContent(context.Context, *model.LLMRequest, bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		yield(nil, errors.New("chat 后排模型被调用：BeforeModelCallback 未生效"))
	}
}

// newChatAgent 构建 OpenAI Chat Completions 协议面的 ADK 宿主：
// recognizer 在 BeforeModelCallback 里同步完成识别，直接返回 LLMResponse。
func newChatAgent(rec chatRecognizer) (agent.Agent, error) {
	return llmagent.New(llmagent.Config{
		Name:        agentName,
		Model:       stubLLM{},
		Description: "证件 OCR 协议面：BeforeModelCallback 直接返回识别结果，不经过后排模型。",
		BeforeModelCallbacks: []llmagent.BeforeModelCallback{
			func(ctx agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
				// OpenAI 面由 handler 通过 context 传入 meta；A2A 面没有 schema，
				// 从请求内容提取图片后只走全文识别。
				meta, _ := ctx.Value(chatMetaKey{}).(*chatMeta)
				if meta == nil {
					meta = chatMetaFromRequest(req)
				}
				text, err := rec.Respond(ctx, meta)
				if err != nil {
					return nil, err
				}
				return &model.LLMResponse{
					Content:      genai.NewContentFromText(text, genai.RoleModel),
					FinishReason: genai.FinishReasonStop,
					TurnComplete: true,
				}, nil
			},
		},
	})
}

// chatMetaFromRequest 从 A2A/ADK 请求的最后一条消息提取图片。
// 文本提示词由 ONNX 管线忽略；A2A 卡片当前只声明全文识别。
func chatMetaFromRequest(req *model.LLMRequest) *chatMeta {
	if req == nil || len(req.Contents) == 0 {
		return nil
	}
	last := req.Contents[len(req.Contents)-1]
	if last == nil {
		return nil
	}
	meta := &chatMeta{}
	for _, part := range last.Parts {
		if part == nil || part.InlineData == nil {
			continue
		}
		meta.Images = append(meta.Images, decodedImage{
			MIMEType: part.InlineData.MIMEType,
			Data:     part.InlineData.Data,
		})
	}
	if len(meta.Images) == 0 {
		return nil
	}
	return meta
}
