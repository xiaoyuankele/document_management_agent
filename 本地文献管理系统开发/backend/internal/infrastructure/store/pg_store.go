package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"paper-quest/internal/domain"
)

// PGStore 同时实现 DocumentRepository 和 VectorStore
type PGStore struct {
	pool *pgxpool.Pool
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
