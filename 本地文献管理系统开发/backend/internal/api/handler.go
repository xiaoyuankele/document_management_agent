package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"paper-quest/internal/config"
	"paper-quest/internal/ollama"

	"github.com/gin-gonic/gin"
)

// Router 创建并配置 Gin 路由
func NewRouter(ollamaClient *ollama.Client) *gin.Engine {
	cfg := config.Load()
	r := gin.Default()

	// CORS 支持，允许前端跨域访问
	r.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	// 静态文件服务：前端 HTML
	r.StaticFile("/", "./frontend/index.html")
	r.Static("/static", "./frontend")

	// API 路由组
	api := r.Group("/api/v1")
	{
		// 健康检查
		api.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "paper-quest"})
		})

		// 联通测试：直接调用 Ollama 生成一句话
		api.POST("/ping-ollama", func(c *gin.Context) {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
			defer cancel()

			prompt := "请用一句话介绍你自己，不要超过20个字。"
			reply, err := ollamaClient.Generate(ctx, cfg.LLMModel, prompt, 50)
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"ok":    false,
					"error": err.Error(),
				})
				return
			}
			c.JSON(http.StatusOK, gin.H{
				"ok":       true,
				"model":    cfg.LLMModel,
				"response": strings.TrimSpace(reply),
			})
		})

		// 嵌入测试：将用户输入文本向量化
		api.POST("/embed", func(c *gin.Context) {
			var req struct {
				Text string `json:"text" binding:"required"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}

			ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
			defer cancel()

			embeddings, err := ollamaClient.Embed(ctx, cfg.EmbedModel, []string{req.Text})
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"ok":    false,
					"error": err.Error(),
				})
				return
			}

			vec := embeddings[0]
			c.JSON(http.StatusOK, gin.H{
				"ok":        true,
				"model":     cfg.EmbedModel,
				"dimension": len(vec),
				"preview":   vec[:min(5, len(vec))], // 只返回前5维作为预览
			})
		})

		// 查询接口：最简化的文献描述匹配（MVP 阶段）
		api.POST("/query", handleQuery(ollamaClient, cfg))
	}

	return r
}

// QueryRequest 查询请求
type QueryRequest struct {
	Description string `json:"description" binding:"required"` // 用户描述
}

// QueryResult 查询结果项
type QueryResult struct {
	Category string  `json:"category"` // 分类：如"工程实例"、"算法"、"理论"
	Title    string  `json:"title"`    // 文献标题
	Source   string  `json:"source"`   // 来源文件
	Score    float64 `json:"score"`    // 匹配度（MVP 阶段为模拟值）
	Reason   string  `json:"reason"`   // 匹配理由
}

// QueryResponse 查询响应
type QueryResponse struct {
	QueryID    string        `json:"query_id"`    // 查询任务ID
	Status     string        `json:"status"`      // 状态：pending/processing/completed
	Results    []QueryResult `json:"results"`     // 结果列表
	Thoughts   string        `json:"thoughts"`    // 推理过程的文本展示
	ElapsedSec float64       `json:"elapsed_sec"` // 耗时（秒）
}

func handleQuery(ollamaClient *ollama.Client, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req QueryRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		start := time.Now()

		// MVP 阶段：同步调用 Ollama 进行简单推理
		// 让 LLM 分析用户描述，输出分类和匹配理由
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
		defer cancel()

		prompt := buildQueryPrompt(req.Description)
		thoughts, err := ollamaClient.Generate(ctx, cfg.LLMModel, prompt, 500)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"ok":    false,
				"error": err.Error(),
			})
			return
		}

		// MVP：解析 LLM 输出，构造模拟结果
		results := parseResultsFromThoughts(thoughts, cfg.PDFDir)

		c.JSON(http.StatusOK, QueryResponse{
			QueryID:    "q-" + start.Format("20060102-150405"),
			Status:     "completed",
			Results:    results,
			Thoughts:   thoughts,
			ElapsedSec: time.Since(start).Seconds(),
		})
	}
}

// buildQueryPrompt 构造查询提示词
func buildQueryPrompt(description string) string {
	return `你是一个学术文献分析助手。用户正在描述一段研究内容，你需要分析这段描述，判断它涉及哪些类型的学术文献，并给出匹配理由。

用户的描述：` + description + `

请分析以下内容，并输出：
1. 这段描述涉及哪些研究主题？
2. 这段描述更可能对应哪类文献？（工程实例 / 算法方法 / 理论推导 / 技术方案）
3. 如果要在文献库中查找，应该关注哪些关键词？
4. 给出一个简要的匹配策略说明。

请用中文回答，控制在300字以内。`
}

// parseResultsFromThoughts 从推理文本中提取结果（MVP 简单实现）
func parseResultsFromThoughts(thoughts string, pdfDir string) []QueryResult {
	// MVP 阶段：简单关键词匹配构造模拟结果
	results := []QueryResult{}

	lower := strings.ToLower(thoughts)

	if strings.Contains(lower, "工程") || strings.Contains(lower, "实例") || strings.Contains(lower, "案例") {
		results = append(results, QueryResult{
			Category: "工程实例",
			Title:    "[待索引] 示例工程文献",
			Source:   pdfDir + "/example_paper.pdf",
			Score:    0.92,
			Reason:   "描述中包含工程应用相关关键词",
		})
	}
	if strings.Contains(lower, "算法") || strings.Contains(lower, "方法") || strings.Contains(lower, "模型") {
		results = append(results, QueryResult{
			Category: "算法/方法",
			Title:    "[待索引] 示例算法文献",
			Source:   pdfDir + "/example_algo.pdf",
			Score:    0.88,
			Reason:   "描述中涉及算法或方法学内容",
		})
	}
	if strings.Contains(lower, "理论") || strings.Contains(lower, "推导") || strings.Contains(lower, "证明") {
		results = append(results, QueryResult{
			Category: "理论推导",
			Title:    "[待索引] 示例理论文献",
			Source:   pdfDir + "/example_theory.pdf",
			Score:    0.85,
			Reason:   "描述中包含理论分析相关关键词",
		})
	}

	if len(results) == 0 {
		results = append(results, QueryResult{
			Category: "未分类",
			Title:    "[待索引] 需要进一步分析",
			Source:   "",
			Score:    0.0,
			Reason:   "当前为 MVP 测试阶段，尚未建立真实文献索引",
		})
	}

	return results
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
