package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"paper-quest/internal/domain"
)

// ===== OpenAI 兼容格式 LLM 客户端 =====
// 支持: DeepSeek, 智谱(Zhipu), 通义千问(DashScope), OpenAI, 以及任何 OpenAI-compatible 端点

type HTTPConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Provider   string // 用于标识日志，如 "deepseek", "zhipu", "openai"
	TimeoutSec int
}

// DefaultEndpoints 各提供商默认端点
var DefaultEndpoints = map[string]string{
	"deepseek": "https://api.deepseek.com/v1",
	"zhipu":    "https://open.bigmodel.cn/api/paas/v4",
	"tongyi":   "https://dashscope.aliyuncs.com/compatible-mode/v1",
	"openai":   "https://api.openai.com/v1",
}

// HTTPClient 通用 HTTP LLM 客户端
type HTTPClient struct {
	cfg    HTTPConfig
	client *http.Client
	baseURL string
}

// NewHTTPClient 创建线上 LLM 客户端
func NewHTTPClient(cfg HTTPConfig) (*HTTPClient, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key is required for %s provider", cfg.Provider)
	}

	// 确定 baseURL
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = DefaultEndpoints[cfg.Provider]
	}
	if baseURL == "" {
		return nil, fmt.Errorf("unknown provider %q and no base URL provided", cfg.Provider)
	}

	timeout := cfg.TimeoutSec
	if timeout <= 0 {
		timeout = 120
	}

	return &HTTPClient{
		cfg:     cfg,
		client:  &http.Client{Timeout: time.Duration(timeout) * time.Second},
		baseURL: baseURL,
	}, nil
}

// ===== domain.LLM 接口实现 =====

type chatCompletionRequest struct {
	Model       string     `json:"model"`
	Messages    []msg      `json:"messages"`
	Temperature float64    `json:"temperature,omitempty"`
	MaxTokens   int        `json:"max_tokens,omitempty"`
	Stream      bool       `json:"stream,omitempty"`
	ResponseFormat *respFmt `json:"response_format,omitempty"`
}

type msg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type respFmt struct {
	Type string `json:"type"` // "json_object" or "text"
}

type chatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

func (c *HTTPClient) Generate(ctx context.Context, prompt string) (string, error) {
	return c.chat(ctx, []msg{
		{Role: "system", Content: "你是一个专业的学术文献分析助手，擅长工程技术类论文的理解与分类。"},
		{Role: "user", Content: prompt},
	}, false, 0)
}

func (c *HTTPClient) Chat(ctx context.Context, messages []domain.ChatMessage) (string, error) {
	msgs := make([]msg, len(messages))
	for i, m := range messages {
		msgs[i] = msg{Role: m.Role, Content: m.Content}
	}
	return c.chat(ctx, msgs, false, 0)
}

// GenerateJSON 强制模型返回 JSON 格式（用于结构化输出）
func (c *HTTPClient) GenerateJSON(ctx context.Context, prompt string, maxTokens int) (string, error) {
	return c.chat(ctx, []msg{
		{Role: "system", Content: "你是一个专业的学术文献分析助手，擅长工程技术类论文的理解与分类。请严格按 JSON 格式输出，不要包含任何其他文本。"},
		{Role: "user", Content: prompt},
	}, true, maxTokens)
}

func (c *HTTPClient) chat(ctx context.Context, messages []msg, forceJSON bool, maxTokens int) (string, error) {
	reqBody := chatCompletionRequest{
		Model:       c.cfg.Model,
		Messages:    messages,
		Temperature: 0.3,
		Stream:      false,
	}
	if maxTokens > 0 {
		reqBody.MaxTokens = maxTokens
	}
	if forceJSON {
		reqBody.ResponseFormat = &respFmt{Type: "json_object"}
	}

	data, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	url := c.baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("http %d: %s", resp.StatusCode, string(body))
	}

	var result chatCompletionResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if result.Error != nil {
		return "", fmt.Errorf("api error: %s", result.Error.Message)
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}
	return result.Choices[0].Message.Content, nil
}

// ===== HealthCheck =====

func (c *HTTPClient) HealthCheck(ctx context.Context) error {
	// 简单测试：发送一个极短的请求
	_, err := c.Generate(ctx, "hello")
	if err != nil {
		return fmt.Errorf("health check failed: %w", err)
	}
	return nil
}
