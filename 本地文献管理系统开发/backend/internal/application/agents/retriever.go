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

// Candidate 召回候选
type Candidate struct {
	ChunkID       string
	DocumentID    string
	Content       string
	ChunkType     string
	VectorScore   float64
	BM25Score     float64
	CombinedScore float64
	Document      *domain.Document // 延迟加载
}

// HybridRetriever 多路召回引擎（向量 + BM25）
type HybridRetriever struct {
	vectorStore domain.VectorStore
	db          *pgxpool.Pool
	topK        int
	vectorWeight float64
	bm25Weight   float64
}

func NewHybridRetriever(vectorStore domain.VectorStore, db *pgxpool.Pool) *HybridRetriever {
	return &HybridRetriever{
		vectorStore:  vectorStore,
		db:           db,
		topK:         50,
		vectorWeight: 0.6,
		bm25Weight:   0.4,
	}
}

// Retrieve 执行多路召回：向量语义检索 + 全文关键词检索
func (r *HybridRetriever) Retrieve(ctx context.Context, intent *QueryIntent, embedder domain.Embedder) ([]*Candidate, error) {
	start := time.Now()

	// 1. 向量检索：将查询描述 + 主题 + 技术嵌入，获取语义相似结果
	queryTexts := []string{intent.RawDescription}
	if len(intent.Themes) > 0 {
		queryTexts = append(queryTexts, strings.Join(intent.Themes, "，"))
	}
	if len(intent.Techniques) > 0 {
		queryTexts = append(queryTexts, strings.Join(intent.Techniques, "，"))
	}

	var allVectors [][]float32
	for _, text := range queryTexts {
		vecs, err := embedder.Embed(ctx, []string{text})
		if err != nil {
			log.Printf("[Retriever] embed failed for '%s': %v", text[:min(30, len(text))], err)
			continue
		}
		allVectors = append(allVectors, vecs[0])
	}

	// 合并多个查询向量，取平均
	queryVector := averageVectors(allVectors)

	vectorResults := make(map[string]*Candidate)
	if queryVector != nil {
		results, err := r.vectorStore.Search(ctx, queryVector, r.topK)
		if err != nil {
			log.Printf("[Retriever] vector search failed: %v", err)
		} else {
			for _, vr := range results {
				id := vr.ChunkID
				vectorResults[id] = &Candidate{
					ChunkID:     id,
					DocumentID:  vr.DocumentID,
					Content:     vr.Content,
					ChunkType:   vr.ChunkType,
					VectorScore: vr.Score,
				}
			}
			log.Printf("[Retriever] vector search: %d results", len(results))
		}
	}

	// 2. BM25 全文检索：使用 PostgreSQL 全文搜索
	bm25Results := make(map[string]*Candidate)
	if len(intent.Keywords) > 0 && r.db != nil {
		results, err := r.bm25Search(ctx, intent.Keywords, r.topK)
		if err != nil {
			log.Printf("[Retriever] BM25 search failed: %v", err)
		} else {
			for _, br := range results {
				id := br.ChunkID
				bm25Results[id] = br
			}
			log.Printf("[Retriever] BM25 search: %d results", len(results))
		}
	}

	// 3. 合并与去重
	merged := r.mergeCandidates(vectorResults, bm25Results)

	// 4. 按综合得分排序
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].CombinedScore > merged[j].CombinedScore
	})

	// 5. 取 Top N 去重后的文档
	docSeen := make(map[string]bool)
	var uniqueDocs []*Candidate
	for _, c := range merged {
		if !docSeen[c.DocumentID] {
			docSeen[c.DocumentID] = true
			uniqueDocs = append(uniqueDocs, c)
		}
		if len(uniqueDocs) >= 30 {
			break
		}
	}

	log.Printf("[Retriever] total candidates: %d unique docs, %.2fs", len(uniqueDocs), time.Since(start).Seconds())
	return uniqueDocs, nil
}

// bm25Search 使用 PostgreSQL 全文搜索
func (r *HybridRetriever) bm25Search(ctx context.Context, keywords []string, topK int) ([]*Candidate, error) {
	// 构建 tsquery 表达式
	queryTerms := make([]string, 0, len(keywords))
	for _, kw := range keywords {
		kw = strings.TrimSpace(kw)
		if len(kw) >= 2 {
			// 转义特殊字符
			kw = strings.ReplaceAll(kw, `\`, `\\`)
			kw = strings.ReplaceAll(kw, `'`, `''`)
			queryTerms = append(queryTerms, kw)
		}
	}

	if len(queryTerms) == 0 {
		return nil, nil
	}

	tsquery := strings.Join(queryTerms, " | ")

	sql := fmt.Sprintf(`
		SELECT 
			c.id, c.document_id, c.content, c.chunk_type,
			ts_rank_cd(to_tsvector('chinese', c.content), plainto_tsquery('chinese', $1), 32) as rank
		FROM chunks c
		WHERE to_tsvector('chinese', c.content) @@ plainto_tsquery('chinese', $1)
		ORDER BY rank DESC
		LIMIT $2
	`)

	rows, err := r.db.Query(ctx, sql, tsquery, topK)
	if err != nil {
		return nil, fmt.Errorf("bm25 query failed: %w", err)
	}
	defer rows.Close()

	var results []*Candidate
	for rows.Next() {
		var c Candidate
		var rank float64
		if err := rows.Scan(&c.ChunkID, &c.DocumentID, &c.Content, &c.ChunkType, &rank); err != nil {
			continue
		}
		c.BM25Score = rank
		results = append(results, &c)
	}

	return results, rows.Err()
}

func (r *HybridRetriever) mergeCandidates(vector, bm25 map[string]*Candidate) []*Candidate {
	merged := make(map[string]*Candidate)

	// 先加入向量结果
	for id, c := range vector {
		merged[id] = &Candidate{
			ChunkID:     id,
			DocumentID:  c.DocumentID,
			Content:     c.Content,
			ChunkType:   c.ChunkType,
			VectorScore: c.VectorScore,
			BM25Score:   0,
		}
	}

	// 合并 BM25 结果
	for id, c := range bm25 {
		if existing, ok := merged[id]; ok {
			existing.BM25Score = c.BM25Score
		} else {
			merged[id] = &Candidate{
				ChunkID:     id,
				DocumentID:  c.DocumentID,
				Content:     c.Content,
				ChunkType:   c.ChunkType,
				VectorScore: 0,
				BM25Score:   c.BM25Score,
			}
		}
	}

	// 计算综合得分并归一化
	var maxVec, maxBM25 float64
	for _, c := range merged {
		if c.VectorScore > maxVec {
			maxVec = c.VectorScore
		}
		if c.BM25Score > maxBM25 {
			maxBM25 = c.BM25Score
		}
	}

	var result []*Candidate
	for _, c := range merged {
		vecNorm := 0.0
		if maxVec > 0 {
			vecNorm = c.VectorScore / maxVec
		}
		bm25Norm := 0.0
		if maxBM25 > 0 {
			bm25Norm = c.BM25Score / maxBM25
		}
		c.CombinedScore = r.vectorWeight*vecNorm + r.bm25Weight*bm25Norm
		result = append(result, c)
	}

	return result
}

func averageVectors(vectors [][]float32) []float32 {
	if len(vectors) == 0 {
		return nil
	}
	if len(vectors) == 1 {
		return vectors[0]
	}

	dim := len(vectors[0])
	result := make([]float32, dim)
	for _, vec := range vectors {
		if len(vec) != dim {
			continue
		}
		for i, v := range vec {
			result[i] += v
		}
	}
	for i := range result {
		result[i] /= float32(len(vectors))
	}
	return result
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
