package parser

import "context"

// ParsedDocument PDF 解析结果
type ParsedDocument struct {
	Title    string
	Authors  []string
	Abstract string
	FullText string
	Chunks   []TextChunk
}

// TextChunk 文本分块
type TextChunk struct {
	Content      string
	ChunkType    string // "abstract", "introduction", "method", "result", "unknown"
	SectionTitle string
	PageNumber   int
}

// PDFParser PDF 解析器接口
type PDFParser interface {
	Parse(ctx context.Context, filePath string) (*ParsedDocument, error)
}
