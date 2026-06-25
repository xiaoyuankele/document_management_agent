package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config 配置结构
type Config struct {
	ServerAddr string // 监听地址
	OllamaURL  string // Ollama API 地址（本地兜底）
	EmbedModel string // 嵌入模型（本地 Ollama 用）
	LLMModel   string // 推理模型（本地 Ollama 用）
	PDFDir     string // 文献库目录
	ParserURL  string // PDF 解析服务地址

	// 数据库配置 (MVP2 新增)
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBDSN      string // 完整的 PostgreSQL DSN，优先级高于分项配置

	// ===== 混合架构：线上 AI 服务配置 =====
	// LLM 提供商: "ollama"(本地) | "deepseek" | "zhipu" | "tongyi" | "openai"
	LLMProvider string
	LLMAPIKey   string
	LLMBaseURL  string // 可选，用于代理或兼容端点
	LLMModelAPI string // 线上模型名，如 "deepseek-chat", "glm-4-flash"

	// 嵌入提供商: "ollama"(本地) | "jina" | "openai"
	EmbedProvider string
	EmbedAPIKey   string
	EmbedBaseURL  string
	EmbedModelAPI string // 线上模型名，如 "jina-embeddings-v2-base-zh"
}

func loadEnvFile(path string) {
	file, err := os.Open(path)
	if err != nil {
		return // 文件不存在，跳过
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		// 配置文件无条件覆盖环境变量（配置文件优先）
		os.Setenv(key, value)
	}
}

func findConfigEnv() string {
	// 1. 尝试当前工作目录
	if _, err := os.Stat("config.env"); err == nil {
		return "config.env"
	}
	// 2. 尝试可执行文件所在目录（用户可能把 exe 移到别处）
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidate := filepath.Join(exeDir, "config.env")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	// 3. 尝试可执行文件所在目录的父目录（backend/../config.env）
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		parentDir := filepath.Dir(exeDir)
		candidate := filepath.Join(parentDir, "config.env")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func resolvePath(baseDir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(baseDir, path)
}

func Load() *Config {
	// 优先从 config.env 加载（如果环境变量未设置）
	if configPath := findConfigEnv(); configPath != "" {
		loadEnvFile(configPath)
	}

	// 记录基础目录（用于解析相对路径）
	baseDir := "."
	if configPath := findConfigEnv(); configPath != "" {
		baseDir = filepath.Dir(configPath)
	} else if exePath, err := os.Executable(); err == nil {
		baseDir = filepath.Dir(exePath)
	}

	cfg := &Config{
		ServerAddr: getEnv("PQ_SERVER_ADDR", ":8080"),
		OllamaURL:  getEnv("PQ_OLLAMA_URL", ""), // 默认空，不强制 Ollama
		EmbedModel: getEnv("PQ_EMBED_MODEL", "nomic-embed-text"),
		LLMModel:   getEnv("PQ_LLM_MODEL", "qwen2.5:7b"),
		PDFDir:     resolvePath(baseDir, getEnv("PQ_PDF_DIR", "./papers")),
		ParserURL:  getEnv("PQ_PARSER_URL", "http://127.0.0.1:11500"),
		// 混合架构：线上 AI 服务配置（默认空，不强制本地，使用 config.env 配置文件）
		LLMProvider:   getEnv("PQ_LLM_PROVIDER", ""),
		LLMAPIKey:     getEnv("PQ_LLM_API_KEY", ""),
		LLMBaseURL:    getEnv("PQ_LLM_BASE_URL", ""),
		LLMModelAPI:   getEnv("PQ_LLM_MODEL_API", ""),

		EmbedProvider: getEnv("PQ_EMBED_PROVIDER", ""),
		EmbedAPIKey:   getEnv("PQ_EMBED_API_KEY", ""),
		EmbedBaseURL:  getEnv("PQ_EMBED_BASE_URL", ""),
		EmbedModelAPI: getEnv("PQ_EMBED_MODEL_API", ""),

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
