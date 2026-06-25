package ai

import (
	"context"
	"fmt"
	"log"
	"time"

	"paper-quest/internal/application"
	"paper-quest/internal/config"
	"paper-quest/internal/domain"
	"paper-quest/internal/ollama"
)

// BuildLLM 根据配置创建 LLM 适配器
// 优先级：线上 API > 本地 Ollama（兜底）
func BuildLLM(cfg *config.Config, ollamaClient *ollama.Client) (domain.LLM, error) {
	// 1. 尝试线上 LLM
	if cfg.LLMProvider != "" && cfg.LLMProvider != "ollama" {
		if cfg.LLMAPIKey != "" {
			log.Printf("[AI] 使用线上 LLM: %s (模型: %s)", cfg.LLMProvider, cfg.LLMModelAPI)
			llm, err := NewHTTPClient(HTTPConfig{
				BaseURL:    cfg.LLMBaseURL,
				APIKey:     cfg.LLMAPIKey,
				Model:      cfg.LLMModelAPI,
				Provider:   cfg.LLMProvider,
				TimeoutSec: 120,
			})
			if err != nil {
				log.Printf("[WARN] 线上 LLM 初始化失败: %v", err)
			} else {
				// 健康检查（增加超时到 30 秒，国内 API 可能较慢）
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := llm.HealthCheck(ctx); err != nil {
					log.Printf("[WARN] 线上 LLM 健康检查失败: %v", err)
					// 健康检查失败但仍返回该客户端，让实际请求时再次尝试
					// 这样避免网络波动导致完全无法启动
					log.Printf("[AI] 线上 LLM 已配置，健康检查失败但将继续使用（可能在请求时恢复）")
					return llm, nil
				} else {
					log.Printf("[AI] 线上 LLM 连接成功 ✓")
					return llm, nil
				}
			}
		} else {
			log.Printf("[WARN] 配置了 %s 提供商但缺少 API key", cfg.LLMProvider)
		}
	}

	// 2. 回退到本地 Ollama
	if ollamaClient == nil {
		return nil, fmt.Errorf("no LLM provider available: please configure either an online API (PQ_LLM_PROVIDER + PQ_LLM_API_KEY) or local Ollama (PQ_OLLAMA_URL)")
	}
	log.Printf("[AI] 使用本地 Ollama LLM: %s", cfg.LLMModel)
	return application.NewOllamaLLM(ollamaClient, cfg.LLMModel, 800), nil
}

// BuildEmbedder 根据配置创建嵌入适配器
// 优先级：线上 API > 本地 Ollama（兜底）
func BuildEmbedder(cfg *config.Config, ollamaClient *ollama.Client) (domain.Embedder, error) {
	// 1. 尝试线上嵌入
	if cfg.EmbedProvider != "" && cfg.EmbedProvider != "ollama" {
		if cfg.EmbedAPIKey != "" {
			log.Printf("[AI] 使用线上嵌入: %s (模型: %s)", cfg.EmbedProvider, cfg.EmbedModelAPI)
			embedder, err := NewHTTPEmbedder(EmbedConfig{
				BaseURL:    cfg.EmbedBaseURL,
				APIKey:     cfg.EmbedAPIKey,
				Model:      cfg.EmbedModelAPI,
				Provider:   cfg.EmbedProvider,
				TimeoutSec: 60,
			})
			if err != nil {
				log.Printf("[WARN] 线上嵌入初始化失败: %v", err)
			} else {
				// 健康检查（增加超时到 30 秒）
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := embedder.HealthCheck(ctx); err != nil {
					log.Printf("[WARN] 线上嵌入健康检查失败: %v", err)
					// 健康检查失败但仍返回该客户端
					log.Printf("[AI] 线上嵌入已配置，健康检查失败但将继续使用")
					return embedder, nil
				} else {
					log.Printf("[AI] 线上嵌入连接成功 ✓")
					return embedder, nil
				}
			}
		} else {
			log.Printf("[WARN] 配置了 %s 嵌入提供商但缺少 API key", cfg.EmbedProvider)
		}
	}

	// 2. 回退到本地 Ollama
	if ollamaClient == nil {
		return nil, fmt.Errorf("no embed provider available: please configure either an online API (PQ_EMBED_PROVIDER + PQ_EMBED_API_KEY) or local Ollama (PQ_OLLAMA_URL)")
	}
	log.Printf("[AI] 使用本地 Ollama 嵌入: %s", cfg.EmbedModel)
	return application.NewOllamaEmbedder(ollamaClient, cfg.EmbedModel), nil
}

// PrintProviderStatus 打印当前 AI 提供商状态
func PrintProviderStatus(cfg *config.Config) {
	log.Println("[AI] ===== 混合架构配置 =====")
	log.Printf("[AI] LLM 提供商:  %s (模型: %s)", cfg.LLMProvider, func() string {
		if cfg.LLMProvider != "ollama" && cfg.LLMModelAPI != "" {
			return cfg.LLMModelAPI
		}
		return cfg.LLMModel
	}())
	log.Printf("[AI] 嵌入提供商:  %s (模型: %s)", cfg.EmbedProvider, func() string {
		if cfg.EmbedProvider != "ollama" && cfg.EmbedModelAPI != "" {
			return cfg.EmbedModelAPI
		}
		return cfg.EmbedModel
	}())
	log.Println("[AI] =========================")
}
