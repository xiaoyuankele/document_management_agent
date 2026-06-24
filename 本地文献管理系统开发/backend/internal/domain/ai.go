package domain

import "context"

// Embedder 文本嵌入接口（domain 层零依赖，由 infrastructure 实现）
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// LLM 大语言模型接口（domain 层零依赖，由 infrastructure 实现）
type LLM interface {
	Generate(ctx context.Context, prompt string) (string, error)
	Chat(ctx context.Context, messages []ChatMessage) (string, error)
}

// ChatMessage 对话消息结构
type ChatMessage struct {
	Role    string // "system", "user", "assistant"
	Content string
}
