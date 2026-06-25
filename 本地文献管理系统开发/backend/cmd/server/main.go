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
	"paper-quest/internal/application/agents"
	"paper-quest/internal/config"
	"paper-quest/internal/infrastructure/ai"
	"paper-quest/internal/infrastructure/parser"
	"paper-quest/internal/infrastructure/store"
	"paper-quest/internal/ollama"
)

func main() {
	cfg := config.Load()
	log.Printf("[PaperQuest] starting server on %s", cfg.ServerAddr)
	log.Printf("[PaperQuest] Ollama endpoint: %s", cfg.OllamaURL)
	log.Printf("[PaperQuest] DB DSN: %s", maskDSN(cfg.DBDSN))

	// 1. 可选：初始化 Ollama 客户端（仅在配置了本地兜底时）
	var ollamaClient *ollama.Client
	if cfg.OllamaURL != "" {
		ollamaClient = ollama.NewClient(cfg.OllamaURL)
		log.Printf("[PaperQuest] Ollama 兜底已配置: %s", cfg.OllamaURL)
	} else {
		log.Println("[PaperQuest] Ollama 未配置，完全使用线上 API")
	}

	// 2. 初始化 PostgreSQL 存储 (MVP2)
	pgStore, err := store.NewPGStore(context.Background(), cfg.DBDSN)
	if err != nil {
		log.Fatalf("[FATAL] PostgreSQL init failed: %v\n请确保 PostgreSQL 已运行且 pgvector 扩展已安装。", err)
	}
	defer pgStore.Close()
	log.Println("[PaperQuest] PostgreSQL + pgvector connected")

	// 3. ===== 混合架构：AI 适配器（线上优先，本地兜底）=====
	ai.PrintProviderStatus(cfg)

	llm, err := ai.BuildLLM(cfg, ollamaClient)
	if err != nil {
		log.Fatalf("[FATAL] 无法初始化 LLM: %v", err)
	}

	embedder, err := ai.BuildEmbedder(cfg, ollamaClient)
	if err != nil {
		log.Fatalf("[FATAL] 无法初始化 Embedder: %v", err)
	}

	// 4. 创建 PDF 解析器（新版 MinerU HTTP 服务）
	pdfParser := parser.NewMinerUClient(cfg.ParserURL)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := pdfParser.HealthCheck(ctx); err != nil {
		log.Printf("[WARN] PDF 解析服务未运行: %v", err)
		log.Printf("[WARN] 请启动解析服务: cd scripts && python pdf_parser_server.py --server")
		log.Printf("[WARN] 必须先启动解析服务，否则扫描 PDF 会失败。")
	} else {
		log.Println("[PaperQuest] PDF parser service connected")
	}
	cancel()

	// 5. MVP4: 创建知识图谱 Agent 和服务
	citationExtractor := agents.NewCitationExtractor(llm)
	entityExtractor := agents.NewEntityExtractor(llm)
	graphService := application.NewGraphService(pgStore, pgStore, citationExtractor, entityExtractor)
	log.Println("[PaperQuest] Graph service initialized")

	// 6. 创建应用服务 (MVP2 兼容)
	indexer := application.NewIndexingPipeline(pdfParser, pgStore, pgStore, embedder, llm, graphService)
	queryEngine := application.NewQueryEngine(pgStore, pgStore, embedder, llm)

	// 7. MVP3: 多 Agent 协调器 + 任务管理器
	taskManager := application.NewTaskManager()
	coordinator := agents.NewQueryCoordinator(llm, pgStore, pgStore.DB(), pgStore, embedder)

	// 8. 设置 HTTP 路由
	router := api.NewRouter(cfg, ollamaClient, embedder, llm, indexer, queryEngine, coordinator, taskManager, pgStore, pgStore, graphService)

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
