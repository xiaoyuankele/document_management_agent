package application

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"paper-quest/internal/domain"
	"paper-quest/internal/infrastructure/parser"
)

// IndexingPipeline 文献索引管道
type IndexingPipeline struct {
	parser      parser.PDFParser
	docRepo     domain.DocumentRepository
	vectorStore domain.VectorStore
	embedder    domain.Embedder
	llm         domain.LLM
}

func NewIndexingPipeline(
	parser parser.PDFParser,
	docRepo domain.DocumentRepository,
	vectorStore domain.VectorStore,
	embedder domain.Embedder,
	llm domain.LLM,
) *IndexingPipeline {
	return &IndexingPipeline{
		parser:      parser,
		docRepo:     docRepo,
		vectorStore: vectorStore,
		embedder:    embedder,
		llm:         llm,
	}
}

// IndexFile 索引单个 PDF 文件
func (p *IndexingPipeline) IndexFile(ctx context.Context, filePath string) (*domain.Document, error) {
	log.Printf("[Indexer] parsing: %s", filePath)

	// 1. 解析 PDF 提取文本（parser 内部已处理 panic）
	parsed, err := p.parser.Parse(ctx, filePath)
	if err != nil {
		log.Printf("[Indexer] parse failed for %s: %v", filePath, err)
		return nil, fmt.Errorf("parse pdf failed: %w", err)
	}

	// 2. 用 LLM 提取元数据（标题、作者、摘要、分类、技术、领域）
	meta, err := p.extractMetadata(ctx, parsed)
	if err != nil {
		log.Printf("[Indexer] metadata extraction failed for %s: %v, using fallback", filePath, err)
		meta = &MetadataResult{
			Title:  fallbackTitle(filePath),
			Chunks: parsed.Chunks,
		}
	}

	// 3. 构造 Document 实体
	doc := &domain.Document{
		ID:         generateID(),
		FilePath:   filePath,
		Title:      meta.Title,
		Authors:    meta.Authors,
		Abstract:   meta.Abstract,
		Keywords:   meta.Keywords,
		Categories: meta.Categories,
		Techniques: meta.Techniques,
		Domains:    meta.Domains,
		CreatedAt:  time.Now(),
	}

	// 4. 保存文献元数据
	if err := p.docRepo.Save(ctx, doc); err != nil {
		return nil, fmt.Errorf("save document failed: %w", err)
	}

	// 5. 分块嵌入
	chunks := p.buildChunks(doc, meta.Chunks)
	if len(chunks) == 0 {
		return doc, nil
	}

	// 批量获取向量（每次最多 10 个，避免请求过大）
	for i := 0; i < len(chunks); i += 10 {
		end := i + 10
		if end > len(chunks) {
			end = len(chunks)
		}
		batch := chunks[i:end]

		var texts []string
		for _, c := range batch {
			texts = append(texts, c.Content)
		}

		vectors, embedErr := p.embedder.Embed(ctx, texts)
		if embedErr != nil {
			return nil, fmt.Errorf("embed batch failed: %w", embedErr)
		}
		for j, c := range batch {
			if j < len(vectors) {
				c.Embedding = vectors[j]
				c.EmbeddingModel = "nomic-embed-text"
			}
		}
	}

	// 6. 保存向量到数据库
	if err := p.vectorStore.SaveChunks(ctx, chunks); err != nil {
		return nil, fmt.Errorf("save chunks failed: %w", err)
	}

	log.Printf("[Indexer] indexed: %s (%d chunks)", doc.Title, len(chunks))
	return doc, nil
}

// MetadataResult LLM 提取的元数据
type MetadataResult struct {
	Title      string
	Authors    []string
	Abstract   string
	Keywords   []string
	Categories []string
	Techniques []string
	Domains    []string
	Chunks     []parser.TextChunk
}

func (p *IndexingPipeline) extractMetadata(ctx context.Context, parsed *parser.ParsedDocument) (*MetadataResult, error) {
	// 截取文本前 8000 字符作为 LLM 输入（避免 token 超限）
	text := parsed.FullText
	if len(text) > 8000 {
		text = text[:8000]
	}

	prompt := fmt.Sprintf(`你是一位学术文献分析专家。请从以下 PDF 文本中提取结构化信息，只输出 JSON 格式，不要其他文字。

PDF 文本：
%s

请提取以下字段（JSON 格式）：
{
  "title": "文献标题",
  "authors": ["作者1", "作者2"],
  "abstract": "摘要（200字以内）",
  "keywords": ["关键词1", "关键词2"],
  "categories": ["工程实例" 或 "算法" 或 "理论" 或 "技术方案"],
  "techniques": ["使用的技术/方法/算法"],
  "domains": ["研究领域/应用场景"]
}

注意：
1. 如果某字段无法提取，返回空字符串或空数组
2. categories 只能包含：工程实例、算法、理论、技术方案
3. 必须只返回 JSON，不要 Markdown 代码块标记`, text)

	resp, err := p.llm.Generate(ctx, prompt)
	if err != nil {
		return nil, err
	}

	return parseMetadataJSON(resp, parsed.Chunks)
}

func (p *IndexingPipeline) buildChunks(doc *domain.Document, textChunks []parser.TextChunk) []*domain.Chunk {
	var chunks []*domain.Chunk
	for i, tc := range textChunks {
		chunks = append(chunks, &domain.Chunk{
			ID:           fmt.Sprintf("%s-c%d", doc.ID, i),
			DocumentID:   doc.ID,
			Content:      tc.Content,
			ChunkType:    tc.ChunkType,
			SectionTitle: tc.SectionTitle,
			PageNumber:   tc.PageNumber,
			CreatedAt:    time.Now(),
		})
	}
	return chunks
}

func fallbackTitle(filePath string) string {
	parts := strings.Split(filePath, "/")
	name := parts[len(parts)-1]
	name = strings.TrimSuffix(name, ".pdf")
	name = strings.ReplaceAll(name, "_", " ")
	return name
}

func generateID() string {
	return fmt.Sprintf("doc-%d", time.Now().UnixNano())
}

// parseMetadataJSON 解析 LLM 返回的 JSON 字符串（简化版）
func parseMetadataJSON(jsonStr string, chunks []parser.TextChunk) (*MetadataResult, error) {
	result := &MetadataResult{
		Title:    fallbackTitle(""),
		Chunks:   chunks,
		Authors:  []string{},
		Keywords: []string{},
	}

	// 简单字符串提取（MVP 阶段，不引入 JSON 库依赖）
	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	// 提取 title
	if idx := strings.Index(jsonStr, `"title"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `"`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				result.Title = strings.TrimSpace(sub[:end])
			}
		}
	}

	// 提取 abstract
	if idx := strings.Index(jsonStr, `"abstract"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `"`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				result.Abstract = strings.TrimSpace(sub[:end])
			}
		}
	}

	// 提取数组字段（简化：从 ["..."] 中提取引号内容）
	extractArray := func(key string) []string {
		var items []string
		if idx := strings.Index(jsonStr, fmt.Sprintf(`"%s"`, key)); idx != -1 {
			start := strings.Index(jsonStr[idx:], `[`) + idx
			if start > idx {
				end := strings.Index(jsonStr[start:], `]`) + start
				if end > start {
					arr := jsonStr[start+1 : end]
					for _, s := range strings.Split(arr, `,`) {
						s = strings.TrimSpace(s)
						s = strings.Trim(s, `"`)
						if s != "" && s != "..." {
							items = append(items, s)
						}
					}
				}
			}
		}
		return items
	}

	result.Authors = extractArray("authors")
	result.Keywords = extractArray("keywords")
	result.Categories = extractArray("categories")
	result.Techniques = extractArray("techniques")
	result.Domains = extractArray("domains")

	return result, nil
}
