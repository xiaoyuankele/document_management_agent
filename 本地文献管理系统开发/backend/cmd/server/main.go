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
	"paper-quest/internal/config"
	"paper-quest/internal/ollama"
)

func main() {
	cfg := config.Load()
	log.Printf("[PaperQuest] starting server on %s", cfg.ServerAddr)
	log.Printf("[PaperQuest] Ollama endpoint: %s", cfg.OllamaURL)

	// 初始化 Ollama 客户端
	ollamaClient := ollama.NewClient(cfg.OllamaURL)

	// 验证 Ollama 连通性（最简化的联通测试）
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := ollamaClient.HealthCheck(ctx); err != nil {
		log.Printf("[WARN] Ollama health check failed: %v", err)
		log.Printf("[WARN] 请确保 Ollama 已运行并加载了模型: %s", cfg.EmbedModel)
	}
	cancel()

	// 设置 HTTP 路由
	router := api.NewRouter(ollamaClient)

	srv := &http.Server{
		Addr:    cfg.ServerAddr,
		Handler: router,
	}

	// 优雅关闭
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
