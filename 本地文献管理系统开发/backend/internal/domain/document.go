package domain

import (
	"time"
)

// Document 学术文献实体
type Document struct {
	ID         string
	FilePath   string
	Title      string
	Authors    []string
	Abstract   string
	Keywords   []string
	Year       int
	Categories []string // LLM 自动分类: ["工程实例", "算法", "理论"]
	Techniques []string // 技术标签: ["深度学习", "CNN"]
	Domains    []string // 领域标签: ["桥梁健康监测"]
	CreatedAt  time.Time
}

// Chunk 文本块实体（向量化单元）
type Chunk struct {
	ID             string
	DocumentID     string
	Content        string
	ChunkType      string // "abstract", "introduction", "method", "result", "unknown"
	SectionTitle   string
	PageNumber     int
	Embedding      []float32
	EmbeddingModel string
	CreatedAt      time.Time
}

// SearchResult 向量检索结果
type SearchResult struct {
	ChunkID     string
	DocumentID  string
	Content     string
	Score       float64
	ChunkType   string
	Document    *Document // 关联的文献元数据（可选）
}

// IndexTask 索引任务状态（用于追踪后台索引进度）
type IndexTask struct {
	ID          string
	Status      string // "pending", "running", "completed", "failed"
	TotalFiles  int
	Processed   int
	Failed      int
	Errors      []string
	StartedAt   time.Time
	CompletedAt *time.Time
}
