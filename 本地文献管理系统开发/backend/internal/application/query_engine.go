package application

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"paper-quest/internal/domain"
)

// QueryEngine 向量查询引擎
type QueryEngine struct {
	vectorStore domain.VectorStore
	docRepo     domain.DocumentRepository
	embedder    domain.Embedder
	llm         domain.LLM
}

func NewQueryEngine(
	vectorStore domain.VectorStore,
	docRepo domain.DocumentRepository,
	embedder domain.Embedder,
	llm domain.LLM,
) *QueryEngine {
	return &QueryEngine{
		vectorStore: vectorStore,
		docRepo:     docRepo,
		embedder:    embedder,
		llm:         llm,
	}
}

// QueryResult 分类后的检索结果项
type QueryResult struct {
	Category   string
	Title      string
	Source     string
	Score      float64
	Reason     string
	Abstract   string
	Authors    []string
	Techniques []string
	Domains    []string
	Content    string // 匹配的文本片段
}

// Query 执行描述式检索
func (e *QueryEngine) Query(ctx context.Context, description string) ([]QueryResult, string, error) {
	start := time.Now()

	// 1. 查询意图解析（让 LLM 理解用户描述，提取核心关键词）
	intentPrompt := fmt.Sprintf(`你是一位学术检索专家。请分析以下用户描述，提取核心研究主题、技术方法和目标类型，只输出一行逗号分隔的关键词列表。

用户描述：%s

输出格式（只输出一行，不要其他文字）：
主题1, 主题2, 技术方法, 目标类型`, description)

	intent, err := e.llm.Generate(ctx, intentPrompt)
	if err != nil {
		log.Printf("[QueryEngine] intent extraction failed: %v, using fallback", err)
		intent = description
	}
	intent = strings.TrimSpace(intent)

	// 2. 将查询描述嵌入为向量
	queryVectors, err := e.embedder.Embed(ctx, []string{description, intent})
	if err != nil {
		return nil, "", fmt.Errorf("embed query failed: %w", err)
	}
	queryVector := queryVectors[0]

	// 3. 向量相似度检索（Top 30）
	results, err := e.vectorStore.Search(ctx, queryVector, 30)
	if err != nil {
		return nil, "", fmt.Errorf("vector search failed: %w", err)
	}

	if len(results) == 0 {
		return nil, intent, nil
	}

	// 4. 获取文献元数据（补充标题、作者等）
	docMap := make(map[string]*domain.Document)
	for _, r := range results {
		if _, ok := docMap[r.DocumentID]; !ok {
			doc, err := e.docRepo.FindByID(ctx, r.DocumentID)
			if err != nil {
				log.Printf("[QueryEngine] find doc %s failed: %v", r.DocumentID, err)
				continue
			}
			docMap[r.DocumentID] = doc
		}
	}

	// 5. 按文献分组，取最高分的 chunk 作为代表
	bestChunkByDoc := make(map[string]*domain.SearchResult)
	for _, r := range results {
		if existing, ok := bestChunkByDoc[r.DocumentID]; !ok || r.Score > existing.Score {
			bestChunkByDoc[r.DocumentID] = &r
		}
	}

	// 6. 对每个候选文献，用 LLM 判断分类和匹配理由
	var candidates []QueryResult
	for docID, best := range bestChunkByDoc {
		doc := docMap[docID]
		if doc == nil {
			continue
		}

		classifyPrompt := fmt.Sprintf(`你是学术文献分类专家。请判断以下文献与用户描述的匹配程度。

用户描述：%s
文献标题：%s
文献摘要：%s
文献分类标签：%s
技术标签：%s
领域标签：%s
匹配文本片段：%s

请只输出 JSON 格式（不要 Markdown 代码块）：
{
  "category": "从[工程实例/算法/理论/技术方案]中选择一个最匹配的分类",
  "score": 0到100的整数（匹配度百分比）,
  "reason": "50字以内的匹配理由"
}`, description, doc.Title, doc.Abstract, strings.Join(doc.Categories, ","), strings.Join(doc.Techniques, ","), strings.Join(doc.Domains, ","), best.Content)

		resp, err := e.llm.Generate(ctx, classifyPrompt)
		if err != nil {
			log.Printf("[QueryEngine] classify failed for %s: %v", doc.Title, err)
			continue
		}

		qr := parseQueryResultJSON(resp, doc, best)
		candidates = append(candidates, qr)
	}

	// 7. 按分类分组，按匹配度排序
	candidates = sortByScore(candidates)

	log.Printf("[QueryEngine] query completed in %.1fs, found %d candidates", time.Since(start).Seconds(), len(candidates))
	return candidates, intent, nil
}

func parseQueryResultJSON(jsonStr string, doc *domain.Document, best *domain.SearchResult) QueryResult {
	qr := QueryResult{
		Category:   "未分类",
		Title:      doc.Title,
		Source:     doc.FilePath,
		Score:      float64(best.Score) * 100, // 向量距离转为百分比
		Reason:     "向量语义匹配",
		Abstract:   doc.Abstract,
		Authors:    doc.Authors,
		Techniques: doc.Techniques,
		Domains:    doc.Domains,
		Content:    best.Content,
	}

	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	// 提取 category
	if idx := strings.Index(jsonStr, `"category"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `"`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				qr.Category = strings.TrimSpace(sub[:end])
			}
		}
	}

	// 提取 score
	if idx := strings.Index(jsonStr, `"score"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `:`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			// 找到数字
			for i, ch := range sub {
				if ch >= '0' && ch <= '9' {
					end := i
					for end < len(sub) && ((sub[end] >= '0' && sub[end] <= '9') || sub[end] == '.') {
						end++
					}
					var s float64
					fmt.Sscanf(sub[i:end], "%f", &s)
					if s > 0 && s <= 100 {
						qr.Score = s
					}
					break
				}
			}
		}
	}

	// 提取 reason
	if idx := strings.Index(jsonStr, `"reason"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `"`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				qr.Reason = strings.TrimSpace(sub[:end])
			}
		}
	}

	return qr
}

func sortByScore(results []QueryResult) []QueryResult {
	// 简单冒泡排序（MVP 阶段数据量小）
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if results[j].Score > results[i].Score {
				results[i], results[j] = results[j], results[i]
			}
		}
	}
	return results
}
