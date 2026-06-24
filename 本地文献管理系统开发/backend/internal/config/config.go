package config

import (
	"fmt"
	"os"
)

// Config 配置结构
type Config struct {
	ServerAddr string // 监听地址
	OllamaURL  string // Ollama API 地址
	EmbedModel string // 嵌入模型
	LLMModel   string // 推理模型
	PDFDir     string // 文献库目录

	// 数据库配置 (MVP2 新增)
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBDSN      string // 完整的 PostgreSQL DSN，优先级高于分项配置
}

func Load() *Config {
	cfg := &Config{
		ServerAddr: getEnv("PQ_SERVER_ADDR", ":8080"),
		OllamaURL:  getEnv("PQ_OLLAMA_URL", "http://localhost:11434"),
		EmbedModel: getEnv("PQ_EMBED_MODEL", "nomic-embed-text"),
		LLMModel:   getEnv("PQ_LLM_MODEL", "qwen2.5:7b"),
		PDFDir:     getEnv("PQ_PDF_DIR", "./papers"),
		DBHost:     getEnv("PQ_DB_HOST", "localhost"),
		DBPort:     getEnv("PQ_DB_PORT", "5433"),
		DBUser:     getEnv("PQ_DB_USER", "paperquest"),
		DBPassword: getEnv("PQ_DB_PASSWORD", "paperquest"),
		DBName:     getEnv("PQ_DB_NAME", "paperquest"),
		DBDSN:      getEnv("PQ_DB_DSN", ""),
	}

	// 如果没有提供完整 DSN，自动构建
	if cfg.DBDSN == "" {
		cfg.DBDSN = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable",
			cfg.DBUser, cfg.DBPassword, cfg.DBHost, cfg.DBPort, cfg.DBName)
	}

	return cfg
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
