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
	Prompt    string // 无 response_format 时用于解析 KIE 字段清单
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
		Name:        serviceName,
		Model:       stubLLM{},
		Description: "证件 OCR 协议面：BeforeModelCallback 直接返回识别结果，不经过后排模型。",
		BeforeModelCallbacks: []llmagent.BeforeModelCallback{
			func(ctx agent.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
				// OpenAI 面由 handler 通过 context 传入本次请求的字段契约与图片。
				meta, _ := ctx.Value(chatMetaKey{}).(*chatMeta)
				if meta == nil {
					return nil, errors.New("chat 请求缺少上下文元数据")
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
