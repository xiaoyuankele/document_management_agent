package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paper-quest/internal/application"
	"paper-quest/internal/config"
	"paper-quest/internal/domain"
	"paper-quest/internal/ollama"

	"github.com/gin-gonic/gin"
)

// Router 依赖注入
type Router struct { //包含了所有依赖项目
	cfg         *config.Config
	ollama      *ollama.Client
	embedder    domain.Embedder
	llm         domain.LLM
	indexer     *application.IndexingPipeline
	queryEngine *application.QueryEngine
	docRepo     domain.DocumentRepository
}

// NewRouter 创建 Gin 路由并注入所有依赖
func NewRouter(
	cfg *config.Config,
	ollamaClient *ollama.Client,
	embedder domain.Embedder,
	llm domain.LLM,
	indexer *application.IndexingPipeline,
	queryEngine *application.QueryEngine,
	docRepo domain.DocumentRepository,
) *gin.Engine {
	r := &Router{
		cfg:         cfg,
		ollama:      ollamaClient,
		embedder:    embedder,
		llm:         llm,
		indexer:     indexer,
		queryEngine: queryEngine,
		docRepo:     docRepo,
	}

	engine := gin.Default()

	// CORS
	engine.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	// 静态文件：尝试 ../frontend/（开发时）或 ./frontend/（部署时）
	frontendDir := findFrontendDir()
	engine.StaticFile("/", filepath.Join(frontendDir, "index.html"))
	engine.Static("/static", frontendDir)

	api := engine.Group("/api/v1")
	{
		api.GET("/health", r.health)
		api.POST("/ping-ollama", r.pingOllama)
		api.POST("/embed", r.testEmbed)
		api.POST("/query", r.query)
		api.POST("/index", r.indexDocuments)   // MVP2 新增：扫描并索引
		api.GET("/documents", r.listDocuments) // MVP2 新增：列出已索引
	}

	return engine
}

func findFrontendDir() string {
	candidates := []string{
		"../frontend",
		"./frontend",
		"../../frontend",
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err == nil {
			return dir
		}
	}
	return "./frontend"
}

// ========== 接口实现 ==========

func (r *Router) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":     "ok",
		"service":    "paper-quest",
		"version":    "mvp2",
		"components": gin.H{"postgres": "connected", "ollama": "check via /ping-ollama"},
	})
}

func (r *Router) pingOllama(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	prompt := "请用一句话介绍你自己，不要超过20个字。"
	reply, err := r.llm.Generate(ctx, prompt)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"ok": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":       true,
		"model":    r.cfg.LLMModel,
		"response": strings.TrimSpace(reply),
	})
}

func (r *Router) testEmbed(c *gin.Context) {
	var req struct {
		Text string `json:"text" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	embeddings, err := r.embedder.Embed(ctx, []string{req.Text})
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"ok": false, "error": err.Error()})
		return
	}

	vec := embeddings[0]
	preview := vec
	if len(preview) > 5 {
		preview = preview[:5]
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":        true,
		"model":     r.cfg.EmbedModel,
		"dimension": len(vec),
		"preview":   preview,
	})
}

// IndexRequest 索引请求
type IndexRequest struct {
	Force bool `json:"force"` // 是否强制重新索引已存在的文件
}

// IndexResponse 索引响应
type IndexResponse struct {
	TaskID     string   `json:"task_id"`
	Status     string   `json:"status"`
	Total      int      `json:"total_files"`
	Indexed    int      `json:"indexed"`
	Failed     int      `json:"failed"`
	Errors     []string `json:"errors,omitempty"`
	ElapsedSec float64  `json:"elapsed_sec"`
}

func (r *Router) indexDocuments(c *gin.Context) {
	var req IndexRequest
	c.ShouldBindJSON(&req)

	start := time.Now()

	// 扫描 papers 目录
	files, err := scanPDFDir(r.cfg.PDFDir)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if len(files) == 0 {
		c.JSON(http.StatusOK, IndexResponse{
			TaskID: "idx-" + start.Format("20060102-150405"),
			Status: "completed",
			Total:  0,
		})
		return
	}

	var (
		indexed int
		failed  int
		errors  []string
	)

	for _, filePath := range files {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)

		// 检查是否已索引（除非强制重索引）
		if !req.Force {
			existing, _ := r.docRepo.FindByPath(ctx, filePath)
			if existing != nil {
				cancel()
				indexed++
				continue
			}
		}

		// 捕获单个文件处理时的 panic，避免整个请求崩溃
		func() {
			defer func() {
				if r := recover(); r != nil {
					failed++
					errMsg := fmt.Sprintf("%s: panic: %v", filepath.Base(filePath), r)
					errors = append(errors, errMsg)
					fmt.Printf("[Index] panic recovered: %s: %v\n", filePath, r)
				}
			}()

			_, err := r.indexer.IndexFile(ctx, filePath)
			if err != nil {
				failed++
				errors = append(errors, fmt.Sprintf("%s: %v", filepath.Base(filePath), err))
				fmt.Printf("[Index] failed: %s: %v\n", filePath, err)
			} else {
				indexed++
			}
		}()

		cancel()
	}

	c.JSON(http.StatusOK, IndexResponse{
		TaskID:     "idx-" + start.Format("20060102-150405"),
		Status:     "completed",
		Total:      len(files),
		Indexed:    indexed,
		Failed:     failed,
		Errors:     errors,
		ElapsedSec: time.Since(start).Seconds(),
	})
}

func scanPDFDir(dir string) ([]string, error) {
	var files []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // 跳过不可读目录
		}
		if !info.IsDir() && strings.HasSuffix(strings.ToLower(path), ".pdf") {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

func (r *Router) listDocuments(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	docs, err := r.docRepo.ListAll(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"count":     len(docs),
		"documents": docs,
	})
}

// QueryRequest 查询请求
type QueryRequest struct {
	Description string `json:"description" binding:"required"`
}

// QueryResponse 查询响应
type QueryResponse struct {
	QueryID      string                    `json:"query_id"`
	Status       string                    `json:"status"`
	Intent       string                    `json:"intent"`  // 解析出的查询意图
	Results      []application.QueryResult `json:"results"` // 分类后的结果
	ElapsedSec   float64                   `json:"elapsed_sec"`
	IndexedCount int                       `json:"indexed_count"` // 已索引文献数
}

func (r *Router) query(c *gin.Context) {
	var req QueryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	start := time.Now()

	// 检查已索引文献数量
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	docs, _ := r.docRepo.ListAll(ctx)
	indexedCount := len(docs)
	cancel()

	if indexedCount == 0 {
		c.JSON(http.StatusOK, QueryResponse{
			QueryID:      "q-" + start.Format("20060102-150405"),
			Status:       "no_index",
			Intent:       "",
			Results:      nil,
			ElapsedSec:   time.Since(start).Seconds(),
			IndexedCount: 0,
		})
		return
	}

	// 真正的向量检索 + LLM 分类
	ctx, cancel = context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()

	results, intent, err := r.queryEngine.Query(ctx, req.Description)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, QueryResponse{
		QueryID:      "q-" + start.Format("20060102-150405"),
		Status:       "completed",
		Intent:       intent,
		Results:      results,
		ElapsedSec:   time.Since(start).Seconds(),
		IndexedCount: indexedCount,
	})
}
