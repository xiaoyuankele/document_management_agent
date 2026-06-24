package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"paper-quest/internal/api"
	"paper-quest/internal/application"
	"paper-quest/internal/config"
	"paper-quest/internal/infrastructure/parser"
	"paper-quest/internal/infrastructure/store"
	"paper-quest/internal/ollama"
)

func main() {
	cfg := config.Load()
	log.Printf("[PaperQuest] starting server on %s", cfg.ServerAddr)
	log.Printf("[PaperQuest] Ollama endpoint: %s", cfg.OllamaURL)
	log.Printf("[PaperQuest] DB DSN: %s", maskDSN(cfg.DBDSN))

	// 1. 初始化 Ollama 客户端
	ollamaClient := ollama.NewClient(cfg.OllamaURL)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := ollamaClient.HealthCheck(ctx); err != nil {
		log.Printf("[WARN] Ollama health check failed: %v", err)
		log.Printf("[WARN] 请确保 Ollama 已运行并加载模型: %s, %s", cfg.EmbedModel, cfg.LLMModel)
	}
	cancel()

	// 2. 初始化 PostgreSQL 存储 (MVP2)
	pgStore, err := store.NewPGStore(context.Background(), cfg.DBDSN)
	if err != nil {
		log.Fatalf("[FATAL] PostgreSQL init failed: %v\n请确保 PostgreSQL 已运行且 pgvector 扩展已安装。详见 docs/setup.md", err)
	}
	defer pgStore.Close()
	log.Println("[PaperQuest] PostgreSQL + pgvector connected")

	// 3. 创建 AI 适配器（domain 接口）
	embedder := application.NewOllamaEmbedder(ollamaClient, cfg.EmbedModel)
	llm := application.NewOllamaLLM(ollamaClient, cfg.LLMModel, 800)

	// 4. 创建 PDF 解析器
	pdfParser := parser.NewGoPDFParser()

	// 5. 创建应用服务
	indexer := application.NewIndexingPipeline(pdfParser, pgStore, pgStore, embedder, llm)
	queryEngine := application.NewQueryEngine(pgStore, pgStore, embedder, llm)

	// 6. 设置 HTTP 路由
	router := api.NewRouter(cfg, ollamaClient, embedder, llm, indexer, queryEngine, pgStore)

	srv := &http.Server{
		Addr:    cfg.ServerAddr,
		Handler: router,
	}

	// 7. 优雅关闭
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server failed: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("[PaperQuest] shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
	log.Println("[PaperQuest] stopped")
}

func maskDSN(dsn string) string {
	// 简单隐藏密码，用于日志输出
	if idx := os.Getenv("PQ_DB_PASSWORD"); idx != "" && len(idx) > 0 {
		// 替换密码为 ***
		return "postgres://...:***@..."
	}
	return dsn
}
