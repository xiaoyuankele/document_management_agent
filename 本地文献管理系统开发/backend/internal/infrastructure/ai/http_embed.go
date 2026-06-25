package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ===== HTTP 嵌入客户端 =====
// 支持: Jina AI (768维, 免费 tier, 中文好, 与现有 schema 兼容)
//        OpenAI (1536维, 需改表结构)

// EmbedConfig HTTP 嵌入配置
type EmbedConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Provider   string // "jina" | "openai"
	TimeoutSec int
}

var embedDefaultEndpoints = map[string]string{
	"jina":   "https://api.jina.ai/v1",
	"openai": "https://api.openai.com/v1",
	"zhipu":  "https://open.bigmodel.cn/api/paas/v4",
	"tongyi": "https://dashscope.aliyuncs.com/api/v1", // 嵌入专用端点，非 compatible-mode
}

// HTTPEmbedder HTTP 嵌入客户端 — 实现 domain.Embedder 接口
type HTTPEmbedder struct {
	cfg     EmbedConfig
	client  *http.Client
	baseURL string
}

// NewHTTPEmbedder 创建线上嵌入客户端
func NewHTTPEmbedder(cfg EmbedConfig) (*HTTPEmbedder, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key is required for %s embed provider", cfg.Provider)
	}

	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = embedDefaultEndpoints[cfg.Provider]
	}
	if baseURL == "" {
		return nil, fmt.Errorf("unknown embed provider %q and no base URL provided", cfg.Provider)
	}

	timeout := cfg.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}

	return &HTTPEmbedder{
		cfg:     cfg,
		client:  &http.Client{Timeout: time.Duration(timeout) * time.Second},
		baseURL: baseURL,
	}, nil
}

// ===== domain.Embedder 接口实现 =====

// Embed 批量嵌入 — 实现 domain.Embedder 接口
func (e *HTTPEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	return e.embedBatch(ctx, texts)
}

// embedBatch 内部批量嵌入逻辑
func (e *HTTPEmbedder) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	var url string
	var data []byte
	var err error

	switch e.cfg.Provider {
	case "jina":
		reqBody := jinaEmbedRequest{
			Model: e.cfg.Model,
			Input: texts,
		}
		data, err = json.Marshal(reqBody)
		url = e.baseURL + "/embeddings"
	case "openai", "zhipu", "tongyi":
		// 智谱和通义千问都兼容 OpenAI 格式
		reqBody := openaiEmbedRequest{
			Model: e.cfg.Model,
			Input: texts,
		}
		data, err = json.Marshal(reqBody)
		url = e.baseURL + "/embeddings"
	default:
		return nil, fmt.Errorf("unsupported embed provider: %s", e.cfg.Provider)
	}
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.cfg.APIKey)

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http %d: %s", resp.StatusCode, string(body))
	}

	var result jinaEmbedResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if result.Error != nil {
		return nil, fmt.Errorf("api error: %s", result.Error.Message)
	}

	// 按 index 排序
	embeddings := make([][]float32, len(texts))
	for _, d := range result.Data {
		if d.Index >= 0 && d.Index < len(texts) {
			embeddings[d.Index] = d.Embedding
		}
	}
	return embeddings, nil
}

type jinaEmbedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type jinaEmbedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

type openaiEmbedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type openaiEmbedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ===== HealthCheck =====

func (e *HTTPEmbedder) HealthCheck(ctx context.Context) error {
	_, err := e.Embed(ctx, []string{"test"})
	if err != nil {
		return fmt.Errorf("health check failed: %w", err)
	}
	return nil
}
