package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"paper-quest/internal/domain"
)

// PGStore 同时实现 DocumentRepository 和 VectorStore
type PGStore struct {
	pool *pgxpool.Pool
}

// DB 暴露底层连接池（供 HybridRetriever 使用 BM25 检索）
func (s *PGStore) DB() *pgxpool.Pool {
	return s.pool
}

func NewPGStore(ctx context.Context, dsn string) (*PGStore, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect to postgres failed: %w", err)
	}

	// 验证连接
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("ping postgres failed: %w", err)
	}

	store := &PGStore{pool: pool}

	// 初始化 schema
	if err := store.InitSchema(ctx); err != nil {
		return nil, fmt.Errorf("init schema failed: %w", err)
	}

	return store, nil
}

func (s *PGStore) Close() {
	s.pool.Close()
}

// InitSchema 创建扩展和表
func (s *PGStore) InitSchema(ctx context.Context) error {
	// 启用 pgvector 扩展
	if _, err := s.pool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector"); err != nil {
		return fmt.Errorf("create pgvector extension: %w", err)
	}

	// 文献元数据表
	docSQL := `CREATE TABLE IF NOT EXISTS documents (
		id TEXT PRIMARY KEY,
		file_path TEXT NOT NULL UNIQUE,
		title TEXT,
		authors TEXT[],
		abstract TEXT,
		keywords TEXT[],
		publication_year INT,
		categories TEXT[],
		techniques TEXT[],
		domains TEXT[],
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`
	if _, err := s.pool.Exec(ctx, docSQL); err != nil {
		return fmt.Errorf("create documents table: %w", err)
	}

	// 文本块向量表（768 维对应 nomic-embed-text）
	chunkSQL := `CREATE TABLE IF NOT EXISTS chunks (
		id TEXT PRIMARY KEY,
		document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		content TEXT NOT NULL,
		chunk_type TEXT DEFAULT 'unknown',
		section_title TEXT,
		page_number INT DEFAULT 0,
		embedding VECTOR(768),
		embedding_model TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`
	if _, err := s.pool.Exec(ctx, chunkSQL); err != nil {
		return fmt.Errorf("create chunks table: %w", err)
	}

	// 创建向量索引（HNSW 近似最近邻，加速检索）
	indexSQL := `CREATE INDEX IF NOT EXISTS idx_chunks_embedding 
		ON chunks USING hnsw (embedding vector_cosine_ops)`
	if _, err := s.pool.Exec(ctx, indexSQL); err != nil {
		// HNSW 需要 pgvector 0.5+，如果失败可以忽略（后续用暴力搜索）
		fmt.Printf("[WARN] HNSW index creation skipped: %v\n", err)
	}

	// 创建全文检索索引（用于 BM25 关键词检索）
	ftsSQL := `CREATE INDEX IF NOT EXISTS idx_chunks_fts 
		ON chunks USING GIN (to_tsvector('simple', content))`
	if _, err := s.pool.Exec(ctx, ftsSQL); err != nil {
		fmt.Printf("[WARN] Full-text search index creation skipped: %v\n", err)
	}

	// ===== MVP4: 知识图谱表 =====

	// 引用关系表
	citeSQL := `CREATE TABLE IF NOT EXISTS citations (
		id TEXT PRIMARY KEY,
		source_doc_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		cited_doc_id TEXT REFERENCES documents(id) ON DELETE SET NULL,
		cited_title TEXT,
		cited_authors TEXT[],
		year INT,
		context TEXT,
		confidence FLOAT DEFAULT 0.7,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`
	if _, err := s.pool.Exec(ctx, citeSQL); err != nil {
		return fmt.Errorf("create citations table: %w", err)
	}

	// 实体表
	entitySQL := `CREATE TABLE IF NOT EXISTS entities (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		type TEXT DEFAULT 'concept',
		normalized_name TEXT,
		description TEXT,
		document_count INT DEFAULT 0,
		cooccurrence_count INT DEFAULT 0,
		created_at TIMESTAMPTZ DEFAULT NOW()
	)`
	if _, err := s.pool.Exec(ctx, entitySQL); err != nil {
		return fmt.Errorf("create entities table: %w", err)
	}

	// 文献-实体关联表
	deSQL := `CREATE TABLE IF NOT EXISTS document_entities (
		document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		entity_id TEXT NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
		weight FLOAT DEFAULT 0.5,
		context TEXT,
		created_at TIMESTAMPTZ DEFAULT NOW(),
		PRIMARY KEY (document_id, entity_id)
	)`
	if _, err := s.pool.Exec(ctx, deSQL); err != nil {
		return fmt.Errorf("create document_entities table: %w", err)
	}

	// 创建实体索引
	idxEntity := `CREATE INDEX IF NOT EXISTS idx_de_entity ON document_entities(entity_id)`
	s.pool.Exec(ctx, idxEntity) // ignore error

	idxEntityName := `CREATE INDEX IF NOT EXISTS idx_entities_name ON entities(name)`
	s.pool.Exec(ctx, idxEntityName) // ignore error

	return nil
}

// DocumentRepository 实现

func (s *PGStore) Save(ctx context.Context, doc *domain.Document) error {
	sql := `INSERT INTO documents 
		(id, file_path, title, authors, abstract, keywords, publication_year, categories, techniques, domains, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (file_path) DO UPDATE SET
			title = EXCLUDED.title,
			authors = EXCLUDED.authors,
			abstract = EXCLUDED.abstract,
			keywords = EXCLUDED.keywords,
			publication_year = EXCLUDED.publication_year,
			categories = EXCLUDED.categories,
			techniques = EXCLUDED.techniques,
			domains = EXCLUDED.domains,
			created_at = NOW()`

	_, err := s.pool.Exec(ctx, sql,
		doc.ID, doc.FilePath, doc.Title, doc.Authors, doc.Abstract,
		doc.Keywords, doc.Year, doc.Categories, doc.Techniques, doc.Domains, doc.CreatedAt,
	)
	return err
}

func (s *PGStore) FindByID(ctx context.Context, id string) (*domain.Document, error) {
	sql := `SELECT id, file_path, title, authors, abstract, keywords, publication_year, 
		categories, techniques, domains, created_at FROM documents WHERE id = $1`

	row := s.pool.QueryRow(ctx, sql, id)
	return scanDocument(row)
}

func (s *PGStore) FindByPath(ctx context.Context, path string) (*domain.Document, error) {
	sql := `SELECT id, file_path, title, authors, abstract, keywords, publication_year, 
		categories, techniques, domains, created_at FROM documents WHERE file_path = $1`

	row := s.pool.QueryRow(ctx, sql, path)
	return scanDocument(row)
}

func (s *PGStore) ListAll(ctx context.Context) ([]*domain.Document, error) {
	sql := `SELECT id, file_path, title, authors, abstract, keywords, publication_year, 
		categories, techniques, domains, created_at FROM documents ORDER BY created_at DESC`

	rows, err := s.pool.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []*domain.Document
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	return docs, rows.Err()
}

func scanDocument(row pgx.Row) (*domain.Document, error) {
	var doc domain.Document
	err := row.Scan(
		&doc.ID, &doc.FilePath, &doc.Title, &doc.Authors, &doc.Abstract,
		&doc.Keywords, &doc.Year, &doc.Categories, &doc.Techniques, &doc.Domains, &doc.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

// VectorStore 实现

func (s *PGStore) SaveChunks(ctx context.Context, chunks []*domain.Chunk) error {
	if len(chunks) == 0 {
		return nil
	}

	// 使用批量 COPY 或事务批量插入
	batch := &pgx.Batch{}
	for _, c := range chunks {
		batch.Queue(`INSERT INTO chunks 
			(id, document_id, content, chunk_type, section_title, page_number, embedding, embedding_model, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (id) DO UPDATE SET
				content = EXCLUDED.content,
				embedding = EXCLUDED.embedding,
				embedding_model = EXCLUDED.embedding_model`,
			c.ID, c.DocumentID, c.Content, c.ChunkType, c.SectionTitle,
			c.PageNumber, pgvector.NewVector(c.Embedding), c.EmbeddingModel, c.CreatedAt,
		)
	}

	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()

	for i := 0; i < len(chunks); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch insert chunk %d failed: %w", i, err)
		}
	}
	return br.Close()
}

func (s *PGStore) Search(ctx context.Context, queryVector []float32, topK int) ([]domain.SearchResult, error) {
	if topK <= 0 {
		topK = 10
	}

	// 使用余弦相似度（1 - cosine_distance）作为得分
	// pgvector 的 <=> 操作符返回的是 cosine_distance，范围 [0, 2]
	// 相似度 = 1 - distance/2
	sql := `SELECT 
			c.id, c.document_id, c.content, c.chunk_type,
			1 - (c.embedding <=> $1::vector) / 2 AS score
		FROM chunks c
		ORDER BY c.embedding <=> $1::vector
		LIMIT $2`

	rows, err := s.pool.Query(ctx, sql, pgvector.NewVector(queryVector), topK)
	if err != nil {
		return nil, fmt.Errorf("vector search failed: %w", err)
	}
	defer rows.Close()

	var results []domain.SearchResult
	for rows.Next() {
		var r domain.SearchResult
		var score float64
		if err := rows.Scan(&r.ChunkID, &r.DocumentID, &r.Content, &r.ChunkType, &score); err != nil {
			continue
		}
		r.Score = score
		results = append(results, r)
	}

	return results, rows.Err()
}

func (s *PGStore) DeleteByDocumentID(ctx context.Context, docID string) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM chunks WHERE document_id = $1", docID)
	return err
}

// ===== GraphStore 实现 (MVP4) =====

func (s *PGStore) SaveCitations(ctx context.Context, citations []*domain.Citation) error {
	if len(citations) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, c := range citations {
		batch.Queue(`INSERT INTO citations 
			(id, source_doc_id, cited_doc_id, cited_title, cited_authors, year, context, confidence, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (id) DO UPDATE SET
				cited_title = EXCLUDED.cited_title,
				cited_authors = EXCLUDED.cited_authors,
				year = EXCLUDED.year,
				context = EXCLUDED.context,
				confidence = EXCLUDED.confidence`,
			c.ID, c.SourceDocID, c.CitedDocID, c.CitedTitle, c.CitedAuthors, c.Year, c.Context, c.Confidence, time.Now(),
		)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for i := 0; i < len(citations); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch insert citation %d failed: %w", i, err)
		}
	}
	return br.Close()
}

func (s *PGStore) FindCitationsBySource(ctx context.Context, docID string) ([]*domain.Citation, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, source_doc_id, cited_doc_id, cited_title, cited_authors, year, context, confidence FROM citations WHERE source_doc_id = $1`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []*domain.Citation
	for rows.Next() {
		var c domain.Citation
		if err := rows.Scan(&c.ID, &c.SourceDocID, &c.CitedDocID, &c.CitedTitle, &c.CitedAuthors, &c.Year, &c.Context, &c.Confidence); err != nil {
			continue
		}
		results = append(results, &c)
	}
	return results, rows.Err()
}

func (s *PGStore) FindCitationsByTarget(ctx context.Context, docID string) ([]*domain.Citation, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, source_doc_id, cited_doc_id, cited_title, cited_authors, year, context, confidence FROM citations WHERE cited_doc_id = $1`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []*domain.Citation
	for rows.Next() {
		var c domain.Citation
		if err := rows.Scan(&c.ID, &c.SourceDocID, &c.CitedDocID, &c.CitedTitle, &c.CitedAuthors, &c.Year, &c.Context, &c.Confidence); err != nil {
			continue
		}
		results = append(results, &c)
	}
	return results, rows.Err()
}

func (s *PGStore) SaveEntities(ctx context.Context, entities []*domain.Entity) error {
	if len(entities) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, e := range entities {
		batch.Queue(`INSERT INTO entities 
			(id, name, type, normalized_name, description, document_count, cooccurrence_count, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (id) DO UPDATE SET
				name = EXCLUDED.name,
				type = EXCLUDED.type,
				normalized_name = EXCLUDED.normalized_name,
				description = EXCLUDED.description,
				document_count = entities.document_count + 1`,
			e.ID, e.Name, e.Type, e.NormalizedName, e.Description, e.DocumentCount, e.CooccurrenceCount, time.Now(),
		)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for i := 0; i < len(entities); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch insert entity %d failed: %w", i, err)
		}
	}
	return br.Close()
}

func (s *PGStore) FindEntitiesByDocument(ctx context.Context, docID string) ([]*domain.Entity, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.name, e.type, e.normalized_name, e.description, e.document_count, e.cooccurrence_count 
		FROM entities e
		JOIN document_entities de ON e.id = de.entity_id
		WHERE de.document_id = $1`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []*domain.Entity
	for rows.Next() {
		var e domain.Entity
		if err := rows.Scan(&e.ID, &e.Name, &e.Type, &e.NormalizedName, &e.Description, &e.DocumentCount, &e.CooccurrenceCount); err != nil {
			continue
		}
		results = append(results, &e)
	}
	return results, rows.Err()
}

func (s *PGStore) FindDocumentsByEntity(ctx context.Context, entityID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT document_id FROM document_entities WHERE entity_id = $1`, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			continue
		}
		results = append(results, id)
	}
	return results, rows.Err()
}

func (s *PGStore) SaveDocumentEntities(ctx context.Context, des []*domain.DocumentEntity) error {
	if len(des) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, de := range des {
		batch.Queue(`INSERT INTO document_entities 
			(document_id, entity_id, weight, context, created_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (document_id, entity_id) DO UPDATE SET
				weight = EXCLUDED.weight,
				context = EXCLUDED.context`,
			de.DocumentID, de.EntityID, de.Weight, de.Context, time.Now(),
		)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for i := 0; i < len(des); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch insert document_entity %d failed: %w", i, err)
		}
	}
	return br.Close()
}

func (s *PGStore) GetGraphData(ctx context.Context, centerDocID string, depth int, maxNodes int) (*domain.GraphData, error) {
	if maxNodes <= 0 {
		maxNodes = 100
	}
	if depth <= 0 {
		depth = 1
	}
	if depth > 2 {
		depth = 2 // 限制深度避免爆炸
	}

	// 获取中心文献
	centerDoc, err := s.FindByID(ctx, centerDocID)
	if err != nil || centerDoc == nil {
		return nil, fmt.Errorf("center document not found: %s", centerDocID)
	}

	data := &domain.GraphData{}
	nodeMap := make(map[string]bool)

	// 中心节点
	data.Nodes = append(data.Nodes, domain.GraphNode{
		ID:      centerDocID,
		Label:   centerDoc.Title,
		Type:    "document",
		SubType: strings.Join(centerDoc.Categories, ","),
		Size:    20,
		Color:   "#3498db",
	})
	nodeMap[centerDocID] = true

	// 获取引用的文献
	outCites, _ := s.FindCitationsBySource(ctx, centerDocID)
	for _, c := range outCites {
		if !nodeMap[c.CitedDocID] && c.CitedDocID != "" {
			citedDoc, _ := s.FindByID(ctx, c.CitedDocID)
			label := c.CitedTitle
			if citedDoc != nil && citedDoc.Title != "" {
				label = citedDoc.Title
			}
			data.Nodes = append(data.Nodes, domain.GraphNode{
				ID:      c.CitedDocID,
				Label:   label,
				Type:    "document",
				SubType: "cited",
				Size:    12,
				Color:   "#e74c3c",
			})
			nodeMap[c.CitedDocID] = true
		}
		data.Edges = append(data.Edges, domain.GraphEdge{
			Source: centerDocID,
			Target: c.CitedDocID,
			Type:   "cites",
			Weight: c.Confidence,
			Label:  "引用",
		})
	}

	// 获取被引用的文献
	inCites, _ := s.FindCitationsByTarget(ctx, centerDocID)
	for _, c := range inCites {
		if !nodeMap[c.SourceDocID] && c.SourceDocID != "" {
			sourceDoc, _ := s.FindByID(ctx, c.SourceDocID)
			label := c.CitedTitle
			if sourceDoc != nil && sourceDoc.Title != "" {
				label = sourceDoc.Title
			}
			data.Nodes = append(data.Nodes, domain.GraphNode{
				ID:      c.SourceDocID,
				Label:   label,
				Type:    "document",
				SubType: "citing",
				Size:    12,
				Color:   "#27ae60",
			})
			nodeMap[c.SourceDocID] = true
		}
		data.Edges = append(data.Edges, domain.GraphEdge{
			Source: c.SourceDocID,
			Target: centerDocID,
			Type:   "cites",
			Weight: c.Confidence,
			Label:  "引用",
		})
	}

	// 获取实体节点
	entities, _ := s.FindEntitiesByDocument(ctx, centerDocID)
	for _, ent := range entities {
		if !nodeMap[ent.ID] {
			data.Nodes = append(data.Nodes, domain.GraphNode{
				ID:      ent.ID,
				Label:   ent.Name,
				Type:    "entity",
				SubType: ent.Type,
				Size:    8,
				Color:   "#f39c12",
			})
			nodeMap[ent.ID] = true
		}
		data.Edges = append(data.Edges, domain.GraphEdge{
			Source: centerDocID,
			Target: ent.ID,
			Type:   "has_entity",
			Weight: 0.5,
			Label:  ent.Type,
		})
	}

	// 如果还有容量，添加共享实体的文献
	if len(data.Nodes) < maxNodes {
		for _, ent := range entities {
			docIDs, _ := s.FindDocumentsByEntity(ctx, ent.ID)
			for _, docID := range docIDs {
				if docID == centerDocID || nodeMap[docID] {
					continue
				}
				if len(data.Nodes) >= maxNodes {
					break
				}
				doc, _ := s.FindByID(ctx, docID)
				if doc == nil {
					continue
				}
				data.Nodes = append(data.Nodes, domain.GraphNode{
					ID:      docID,
					Label:   doc.Title,
					Type:    "document",
					SubType: "shared_entity",
					Size:    10,
					Color:   "#9b59b6",
				})
				nodeMap[docID] = true
				data.Edges = append(data.Edges, domain.GraphEdge{
					Source: docID,
					Target: ent.ID,
					Type:   "has_entity",
					Weight: 0.3,
					Label:  "共享实体",
				})
			}
		}
	}

	return data, nil
}

func (s *PGStore) GetGraphDataByEntity(ctx context.Context, entityName string, maxNodes int) (*domain.GraphData, error) {
	if maxNodes <= 0 {
		maxNodes = 100
	}

	// 查找实体
	row := s.pool.QueryRow(ctx, `SELECT id, name, type FROM entities WHERE normalized_name = $1 OR name = $1 LIMIT 1`, entityName)
	var entID, entName, entType string
	if err := row.Scan(&entID, &entName, &entType); err != nil {
		return nil, fmt.Errorf("entity not found: %s", entityName)
	}

	data := &domain.GraphData{}
	nodeMap := make(map[string]bool)

	// 中心实体节点
	data.Nodes = append(data.Nodes, domain.GraphNode{
		ID:      entID,
		Label:   entName,
		Type:    "entity",
		SubType: entType,
		Size:    20,
		Color:   "#f39c12",
	})
	nodeMap[entID] = true

	// 关联文献
	docIDs, _ := s.FindDocumentsByEntity(ctx, entID)
	for _, docID := range docIDs {
		doc, _ := s.FindByID(ctx, docID)
		if doc == nil {
			continue
		}
		if !nodeMap[docID] {
			data.Nodes = append(data.Nodes, domain.GraphNode{
				ID:      docID,
				Label:   doc.Title,
				Type:    "document",
				SubType: strings.Join(doc.Categories, ","),
				Size:    12,
				Color:   "#3498db",
			})
			nodeMap[docID] = true
		}
		data.Edges = append(data.Edges, domain.GraphEdge{
			Source: docID,
			Target: entID,
			Type:   "has_entity",
			Weight: 0.6,
			Label:  "包含",
		})
	}

	return data, nil
}

func (s *PGStore) InitGraphSchema(ctx context.Context) error {
	return nil // schema already created in InitSchema
}

// Helper: 字符串数组转换
func textArray(items []string) string {
	if len(items) == 0 {
		return "{}"
	}
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("'%s'", strings.ReplaceAll(s, "'", "''"))
	}
	return fmt.Sprintf("{%s}", strings.Join(quoted, ","))
}
