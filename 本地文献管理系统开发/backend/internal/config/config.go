package config

import (
	"os"
)

// Config 最简化的配置结构
type Config struct {
	ServerAddr string // 监听地址，如 :8080
	OllamaURL  string // Ollama API 地址
	EmbedModel string // 嵌入模型名称
	LLMModel   string // 大语言模型名称
	PDFDir     string // PDF 文献库目录
}

func Load() *Config {
	return &Config{
		ServerAddr: getEnv("PQ_SERVER_ADDR", ":8080"),
		OllamaURL:  getEnv("PQ_OLLAMA_URL", "http://localhost:11434"),
		EmbedModel: getEnv("PQ_EMBED_MODEL", "nomic-embed-text"),
		LLMModel:   getEnv("PQ_LLM_MODEL", "qwen2.5:7b"),
		PDFDir:     getEnv("PQ_PDF_DIR", "./papers"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
