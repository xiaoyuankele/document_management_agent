package agents

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"paper-quest/internal/domain"
)

// QueryResult MVP3 最终查询结果
type QueryResult struct {
	QueryID      string
	Status       string
	Intent       *QueryIntent
	Stages       []StageProgress
	Results      []ResultItem
	ElapsedSec   float64
	TotalIndexed int
}

// StageProgress 阶段进度
type StageProgress struct {
	Name   string `json:"name"`   // e.g. "意图解析", "多路召回", "分类标注", "交叉验证"
	Status string `json:"status"` // "waiting", "running", "completed", "failed"
	Detail string `json:"detail"` // e.g. "检索到 42 篇候选文献"
}

// ResultItem 单个结果项
type ResultItem struct {
	DocumentID   string
	Category     string
	Title        string
	Source       string
	Score        float64
	Reason       string
	Abstract     string
	Authors      []string
	Techniques   []string
	Domains      []string
	Content      string
	IsRelevant   bool
	Confidence   float64
	KeyPoints    []string
}

// QueryCoordinator 多 Agent 查询协调器
type QueryCoordinator struct {
	parser       *QueryParserAgent
	retriever    *HybridRetriever
	classifier   *ClassificationAgent
	validator    *ValidationAgent
	docRepo      domain.DocumentRepository
	embedder     domain.Embedder
}

func NewQueryCoordinator(
	llm domain.LLM,
	vectorStore domain.VectorStore,
	db *pgxpool.Pool,
	docRepo domain.DocumentRepository,
	embedder domain.Embedder,
) *QueryCoordinator {
	return &QueryCoordinator{
		parser:     NewQueryParserAgent(llm),
		retriever:  NewHybridRetriever(vectorStore, db),
		classifier: NewClassificationAgent(llm),
		validator:  NewValidationAgent(llm),
		docRepo:    docRepo,
		embedder:   embedder,
	}
}

// Execute 执行完整的多 Agent 查询流水线
func (c *QueryCoordinator) Execute(ctx context.Context, description string, onStage func(StageProgress)) (*QueryResult, error) {
	start := time.Now()

	result := &QueryResult{
		QueryID:    "q-" + start.Format("20060102-150405"),
		Status:     "processing",
		Stages:     make([]StageProgress, 4),
		Results:    []ResultItem{},
		ElapsedSec: 0,
	}

	// Stage 1: 意图解析
	result.Stages[0] = StageProgress{Name: "意图解析", Status: "running"}
	if onStage != nil {
		onStage(result.Stages[0])
	}

	intent, err := c.parser.Parse(ctx, description)
	if err != nil {
		log.Printf("[Coordinator] intent parsing failed: %v, using fallback", err)
		intent = &QueryIntent{
			RawDescription: description,
			Keywords:       []string{description},
		}
	}
	result.Intent = intent
	result.Stages[0] = StageProgress{Name: "意图解析", Status: "completed", Detail: fmt.Sprintf("主题: %v, 技术: %v, 目标: %v", intent.Themes, intent.Techniques, intent.TargetCategories)}
	if onStage != nil {
		onStage(result.Stages[0])
	}
	log.Printf("[Coordinator] intent parsed: themes=%v, techniques=%v, categories=%v", intent.Themes, intent.Techniques, intent.TargetCategories)

	// Stage 2: 多路召回
	result.Stages[1] = StageProgress{Name: "多路召回", Status: "running"}
	if onStage != nil {
		onStage(result.Stages[1])
	}

	candidates, err := c.retriever.Retrieve(ctx, intent, c.embedder)
	if err != nil {
		log.Printf("[Coordinator] retrieval failed: %v", err)
		result.Stages[1] = StageProgress{Name: "多路召回", Status: "failed", Detail: err.Error()}
		if onStage != nil {
			onStage(result.Stages[1])
		}
		result.Status = "failed"
		result.ElapsedSec = time.Since(start).Seconds()
		return result, err
	}

	result.Stages[1] = StageProgress{Name: "多路召回", Status: "completed", Detail: fmt.Sprintf("向量检索 + BM25 检索，合并后 %d 篇候选文献", len(candidates))}
	if onStage != nil {
		onStage(result.Stages[1])
	}
	log.Printf("[Coordinator] retrieved %d candidates", len(candidates))

	if len(candidates) == 0 {
		result.Status = "completed"
		result.ElapsedSec = time.Since(start).Seconds()
		return result, nil
	}

	// Stage 3: 分类标注
	result.Stages[2] = StageProgress{Name: "分类标注", Status: "running"}
	if onStage != nil {
		onStage(result.Stages[2])
	}

	classified := make(map[string]*ResultItem)
	for i, cand := range candidates {
		doc, err := c.docRepo.FindByID(ctx, cand.DocumentID)
		if err != nil || doc == nil {
			log.Printf("[Coordinator] find doc %s failed: %v", cand.DocumentID, err)
			continue
		}

		// 使用 LLM 分类
		classResult, err := c.classifier.Classify(ctx, description, doc)
		if err != nil {
			log.Printf("[Coordinator] classify failed for %s: %v", doc.Title, err)
			// 降级到规则匹配
			classResult = ClassifyByRule(doc.Abstract + " " + doc.Title + " " + strings.Join(doc.Techniques, " "))
		}

		item := &ResultItem{
			DocumentID: doc.ID,
			Category:   classResult.Category,
			Title:      doc.Title,
			Source:     doc.FilePath,
			Score:      cand.CombinedScore * 100,
			Abstract:   doc.Abstract,
			Authors:    doc.Authors,
			Techniques: doc.Techniques,
			Domains:    doc.Domains,
			Content:    cand.Content,
			Confidence: classResult.Score,
			Reason:     classResult.Reason,
		}

		classified[cand.DocumentID] = item
		log.Printf("[Coordinator] classified %d/%d: %s -> %s", i+1, len(candidates), doc.Title, classResult.Category)
	}

	result.Stages[2] = StageProgress{Name: "分类标注", Status: "completed", Detail: fmt.Sprintf("对 %d 篇文献完成分类", len(classified))}
	if onStage != nil {
		onStage(result.Stages[2])
	}

	// Stage 4: 交叉验证
	result.Stages[3] = StageProgress{Name: "交叉验证", Status: "running"}
	if onStage != nil {
		onStage(result.Stages[3])
	}

	var finalResults []ResultItem
	for docID, item := range classified {
		doc, _ := c.docRepo.FindByID(ctx, docID)
		if doc == nil {
			continue
		}

		valResult, err := c.validator.Validate(ctx, description, doc, item.Content)
		if err != nil {
			log.Printf("[Coordinator] validation failed for %s: %v", doc.Title, err)
			// 使用默认通过
			valResult = &ValidationResult{IsRelevant: true, Score: item.Score, Confidence: 0.5, Reason: "验证失败，使用召回得分"}
		}

		item.IsRelevant = valResult.IsRelevant
		item.Score = valResult.Score
		item.Confidence = valResult.Confidence * item.Confidence
		item.Reason = valResult.Reason
		item.KeyPoints = valResult.KeyPoints

		// 只保留相关度 >= 60 的
		if item.IsRelevant && item.Score >= 60 {
			finalResults = append(finalResults, *item)
		}
	}

	result.Stages[3] = StageProgress{Name: "交叉验证", Status: "completed", Detail: fmt.Sprintf("筛选后 %d 篇相关文献", len(finalResults))}
	if onStage != nil {
		onStage(result.Stages[3])
	}

	// 按得分降序排列
	sort.Slice(finalResults, func(i, j int) bool {
		return finalResults[i].Score > finalResults[j].Score
	})

	result.Results = finalResults
	result.Status = "completed"
	result.ElapsedSec = time.Since(start).Seconds()

	log.Printf("[Coordinator] query completed in %.1fs, %d results", result.ElapsedSec, len(finalResults))
	return result, nil
}
