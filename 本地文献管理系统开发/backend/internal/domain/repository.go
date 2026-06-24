package domain

import "context"

// DocumentRepository 文献元数据存储接口
type DocumentRepository interface {
	Save(ctx context.Context, doc *Document) error
	FindByID(ctx context.Context, id string) (*Document, error)
	FindByPath(ctx context.Context, path string) (*Document, error)
	ListAll(ctx context.Context) ([]*Document, error)
}

// VectorStore 向量存储与检索接口
type VectorStore interface {
	// SaveChunks 批量保存文本块及其向量
	SaveChunks(ctx context.Context, chunks []*Chunk) error

	// Search 向量相似度检索，返回 topK 结果
	Search(ctx context.Context, queryVector []float32, topK int) ([]SearchResult, error)

	// DeleteByDocumentID 删除某文献的所有分块
	DeleteByDocumentID(ctx context.Context, docID string) error

	// InitSchema 初始化数据库表结构（扩展、建表）
	InitSchema(ctx context.Context) error
}

// IndexTaskStore 索引进度追踪接口
type IndexTaskStore interface {
	SaveTask(ctx context.Context, task *IndexTask) error
	GetTask(ctx context.Context, id string) (*IndexTask, error)
}
