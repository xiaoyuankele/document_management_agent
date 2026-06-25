package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"paper-quest/internal/application"
	"paper-quest/internal/application/agents"
	"paper-quest/internal/config"
	"paper-quest/internal/domain"
	"paper-quest/internal/ollama"
)

// Router 依赖注入
type Router struct {
	cfg             *config.Config
	ollama          *ollama.Client
	embedder        domain.Embedder
	llm             domain.LLM
	indexer         *application.IndexingPipeline
	queryEngine     *application.QueryEngine         // MVP2 兼容
	coordinator     *agents.QueryCoordinator         // MVP3
	taskManager     *application.TaskManager          // MVP3
	docRepo         domain.DocumentRepository
	vectorStore     domain.VectorStore
	graphService    *application.GraphService          // MVP4
}

// NewRouter 创建 Gin 路由并注入所有依赖
func NewRouter(
	cfg *config.Config,
	ollamaClient *ollama.Client,
	embedder domain.Embedder,
	llm domain.LLM,
	indexer *application.IndexingPipeline,
	queryEngine *application.QueryEngine,
	coordinator *agents.QueryCoordinator,
	taskManager *application.TaskManager,
	docRepo domain.DocumentRepository,
	vectorStore domain.VectorStore,
	graphService *application.GraphService,
) *gin.Engine {
	r := &Router{
		cfg:          cfg,
		ollama:       ollamaClient,
		embedder:     embedder,
		llm:          llm,
		indexer:      indexer,
		queryEngine:  queryEngine,
		coordinator:  coordinator,
		taskManager:  taskManager,
		docRepo:      docRepo,
		vectorStore:  vectorStore,
		graphService: graphService,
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

	// 静态文件
	frontendDir := findFrontendDir()
	engine.StaticFile("/", filepath.Join(frontendDir, "index.html"))
	engine.Static("/static", frontendDir)

	api := engine.Group("/api/v1")
	{
		// 基础接口
		api.GET("/health", r.health)
		api.POST("/ping-llm", r.pingLLM)
		api.POST("/embed", r.testEmbed)

		// 索引接口
		api.POST("/index", r.indexDocuments)
		api.GET("/documents", r.listDocuments)

		// MVP2 兼容查询（同步，简单）
		api.POST("/query-simple", r.querySimple)

		// MVP3 深度查询（异步 + 多 Agent）
		api.POST("/query", r.queryAsync)       // 提交异步查询
		api.GET("/tasks/:id", r.getTaskStatus) // 获取任务状态
		api.GET("/tasks", r.listTasks)         // 列出所有任务

		// MVP4: 知识图谱
		api.GET("/graph/:doc_id", r.getGraphData)       // 获取单篇文献的图谱
		api.GET("/related/:doc_id", r.getRelatedDocs)   // 获取相关文献
		api.GET("/entities", r.listEntities)            // 列出所有实体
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

// ========== 基础接口 ==========

func (r *Router) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":     "ok",
		"service":    "paper-quest",
		"version":    "mvp3",
		"components": gin.H{"postgres": "connected", "llm": "check via /ping-llm"},
	})
}

func (r *Router) pingLLM(c *gin.Context) {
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
		"model":    r.cfg.LLMModelAPI,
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

// ========== 索引接口 ==========

// IndexRequest 索引请求
type IndexRequest struct {
	Force bool `json:"force"`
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

	var indexed, failed int
	var errors []string

	for _, filePath := range files {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)

		if !req.Force {
			existing, _ := r.docRepo.FindByPath(ctx, filePath)
			if existing != nil {
				cancel()
				indexed++
				continue
			}
		}

		_, err := r.indexer.IndexFile(ctx, filePath)
		if err != nil {
			failed++
			errors = append(errors, fmt.Sprintf("%s: %v", filepath.Base(filePath), err))
			fmt.Printf("[Index] failed: %s: %v\n", filePath, err)
		} else {
			indexed++
		}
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
			return nil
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
		"count": len(docs),
		"documents": docs,
	})
}

// ========== MVP2 兼容查询（同步） ==========

// QueryRequest 查询请求
type QueryRequest struct {
	Description string `json:"description" binding:"required"`
}

// QueryResponse MVP2 响应
type QueryResponse struct {
	QueryID      string                    `json:"query_id"`
	Status       string                    `json:"status"`
	Intent       string                    `json:"intent"`
	Results      []application.QueryResult `json:"results"`
	ElapsedSec   float64                   `json:"elapsed_sec"`
	IndexedCount int                       `json:"indexed_count"`
}

func (r *Router) querySimple(c *gin.Context) {
	var req QueryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	start := time.Now()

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

// ========== MVP3 异步深度查询（多 Agent） ==========

// AsyncQueryResponse 异步查询提交响应
type AsyncQueryResponse struct {
	TaskID    string `json:"task_id"`
	Status    string `json:"status"`
	Message   string `json:"message"`
	PollURL   string `json:"poll_url"`
}

func (r *Router) queryAsync(c *gin.Context) {
	var req QueryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// 检查是否有索引
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	docs, _ := r.docRepo.ListAll(ctx)
	indexedCount := len(docs)
	cancel()

	if indexedCount == 0 {
		c.JSON(http.StatusOK, AsyncQueryResponse{
			TaskID:  "",
			Status:  "no_index",
			Message: "尚未建立文献索引。请先将 PDF 放入 papers/ 目录，然后点击【扫描文献库】。",
		})
		return
	}

	// 创建任务
	taskID := "q-" + time.Now().Format("20060102-150405")
	r.taskManager.Create(taskID, "query")

	// 在后台 goroutine 中执行多 Agent 流水线
	go func() {
		bgCtx := context.Background()
		result, err := r.coordinator.Execute(bgCtx, req.Description, func(stage agents.StageProgress) {
			r.taskManager.UpdateStage(taskID, stage)
		})

		if err != nil {
			r.taskManager.Fail(taskID, err.Error())
			return
		}

		// 转换结果格式
		var results []ResultItem
		for _, item := range result.Results {
			results = append(results, ResultItem{
				DocumentID: item.DocumentID,
				Category:   item.Category,
				Title:      item.Title,
				Source:     item.Source,
				Score:      item.Score,
				Reason:     item.Reason,
				Abstract:   item.Abstract,
				Authors:    item.Authors,
				Techniques: item.Techniques,
				Domains:    item.Domains,
				Content:    item.Content,
				IsRelevant: item.IsRelevant,
				Confidence: item.Confidence,
				KeyPoints:  item.KeyPoints,
			})
		}

		finalResult := struct {
			QueryID    string        `json:"query_id"`
			Status     string        `json:"status"`
			Intent     *agents.QueryIntent `json:"intent"`
			Stages     []agents.StageProgress `json:"stages"`
			Results    []ResultItem  `json:"results"`
			ElapsedSec float64       `json:"elapsed_sec"`
		}{
			QueryID:    result.QueryID,
			Status:     result.Status,
			Intent:     result.Intent,
			Stages:     result.Stages,
			Results:    results,
			ElapsedSec: result.ElapsedSec,
		}

		r.taskManager.Complete(taskID, finalResult)
	}()

	c.JSON(http.StatusAccepted, AsyncQueryResponse{
		TaskID:  taskID,
		Status:  "pending",
		Message: "深度查询已提交，正在多 Agent 协作处理中...",
		PollURL: "/api/v1/tasks/" + taskID,
	})
}

// ResultItem 前端结果格式
type ResultItem struct {
	DocumentID string   `json:"document_id"`
	Category   string   `json:"category"`
	Title      string   `json:"title"`
	Source     string   `json:"source"`
	Score      float64  `json:"score"`
	Reason     string   `json:"reason"`
	Abstract   string   `json:"abstract"`
	Authors    []string `json:"authors"`
	Techniques []string `json:"techniques"`
	Domains    []string `json:"domains"`
	Content    string   `json:"content"`
	IsRelevant bool     `json:"is_relevant"`
	Confidence float64  `json:"confidence"`
	KeyPoints  []string `json:"key_points"`
}

func (r *Router) getTaskStatus(c *gin.Context) {
	id := c.Param("id")
	task := r.taskManager.Get(id)
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	c.JSON(http.StatusOK, task)
}

func (r *Router) listTasks(c *gin.Context) {
	tasks := r.taskManager.List()
	c.JSON(http.StatusOK, gin.H{"tasks": tasks, "count": len(tasks)})
}

// ===== MVP4: 知识图谱 API =====

func (r *Router) getGraphData(c *gin.Context) {
	docID := c.Param("doc_id")
	if docID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "doc_id is required"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	data, err := r.graphService.GetVisualizationData(ctx, docID, 1)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, data)
}

func (r *Router) getRelatedDocs(c *gin.Context) {
	docID := c.Param("doc_id")
	if docID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "doc_id is required"})
		return
	}

	topK := 10
	if k := c.Query("limit"); k != "" {
		fmt.Sscanf(k, "%d", &topK)
		if topK <= 0 || topK > 50 {
			topK = 10
		}
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	results, err := r.graphService.FindRelatedDocuments(ctx, docID, topK)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"doc_id": docID, "count": len(results), "results": results})
}

func (r *Router) listEntities(c *gin.Context) {
	// 通过查询 documents 间接获取实体（暂时简单实现）
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	docs, err := r.docRepo.ListAll(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// 收集所有技术标签和领域标签作为实体展示
	entityMap := make(map[string]gin.H)
	for _, doc := range docs {
		for _, tech := range doc.Techniques {
			if tech == "" {
				continue
			}
			entityMap[tech] = gin.H{"name": tech, "type": "technique", "count": 0}
		}
		for _, dom := range doc.Domains {
			if dom == "" {
				continue
			}
			entityMap[dom] = gin.H{"name": dom, "type": "domain", "count": 0}
		}
	}

	var entities []gin.H
	for _, e := range entityMap {
		entities = append(entities, e)
	}

	c.JSON(http.StatusOK, gin.H{"count": len(entities), "entities": entities})
}
