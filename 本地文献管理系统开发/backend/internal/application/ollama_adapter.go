package application

import (
	"context"

	"paper-quest/internal/domain"
	"paper-quest/internal/ollama"
)

// OllamaEmbedder 适配 ollama.Client 到 domain.Embedder
type OllamaEmbedder struct {
	client *ollama.Client
	model  string
}

func NewOllamaEmbedder(client *ollama.Client, model string) domain.Embedder {
	return &OllamaEmbedder{client: client, model: model}
}

func (e *OllamaEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return e.client.Embed(ctx, e.model, texts)
}

// OllamaLLM 适配 ollama.Client 到 domain.LLM
type OllamaLLM struct {
	client    *ollama.Client
	model     string
	maxTokens int
}

func NewOllamaLLM(client *ollama.Client, model string, maxTokens int) domain.LLM {
	if maxTokens <= 0 {
		maxTokens = 500
	}
	return &OllamaLLM{client: client, model: model, maxTokens: maxTokens}
}

func (l *OllamaLLM) Generate(ctx context.Context, prompt string) (string, error) {
	return l.client.Generate(ctx, l.model, prompt, l.maxTokens)
}

func (l *OllamaLLM) Chat(ctx context.Context, messages []domain.ChatMessage) (string, error) {
	// 转换 domain.ChatMessage 到 ollama.ChatMessage
	var ollamaMsgs []ollama.ChatMessage
	for _, m := range messages {
		ollamaMsgs = append(ollamaMsgs, ollama.ChatMessage{
			Role:    m.Role,
			Content: m.Content,
		})
	}
	return l.client.Chat(ctx, l.model, ollamaMsgs, l.maxTokens)
}
