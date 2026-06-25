package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MinerUClient 调用本地 PDF 解析服务的 HTTP 客户端
// 替代旧的 Go PDF 解析器 + Python 桥接脚本
type MinerUClient struct {
	baseURL string
	client  *http.Client
}

// NewMinerUClient 创建解析服务客户端
// baseURL: 解析服务地址，如 http://localhost:11500
func NewMinerUClient(baseURL string) *MinerUClient {
	if baseURL == "" {
		baseURL = "http://127.0.0.1:11500"
	}
	return &MinerUClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 120 * time.Second},
	}
}

// ParseResult 解析服务返回的结构化结果
type ParseResult struct {
	Title    string    `json:"title"`
	Abstract string    `json:"abstract"`
	Sections []Section `json:"sections"`
	Text     string    `json:"text"`
	Quality  string    `json:"quality"`
}

// Section 章节结构
type Section struct {
	Heading string `json:"heading"`
	Text    string `json:"text"`
}

// Parse 调用解析服务解析 PDF
func (c *MinerUClient) Parse(ctx context.Context, filePath string) (*ParsedDocument, error) {
	reqBody, _ := json.Marshal(map[string]string{"pdf_path": filePath})

	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/parse", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("parser service unreachable: %w\n\n请确保 PDF 解析服务已启动:\n  cd scripts && python pdf_parser_server.py --server", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("parser service returned %d: %s", resp.StatusCode, string(body))
	}

	var result ParseResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	// 转换为内部 ParsedDocument 格式
	doc := &ParsedDocument{
		Title:    result.Title,
		Abstract: result.Abstract,
		FullText: result.Text,
	}

	// 基于章节结构进行语义分块
	for i, sec := range result.Sections {
		chunks := c.chunkSection(sec, i)
		doc.Chunks = append(doc.Chunks, chunks...)
	}

	return doc, nil
}

// chunkSection 按章节语义分块
func (c *MinerUClient) chunkSection(sec Section, secIndex int) []TextChunk {
	if strings.TrimSpace(sec.Text) == "" {
		return nil
	}

	var chunks []TextChunk

	// 章节标题本身作为一块（高权重）
	if sec.Heading != "" {
		chunks = append(chunks, TextChunk{
			Content:      sec.Heading,
			ChunkType:    "heading",
			SectionTitle: sec.Heading,
			PageNumber:   0,
		})
	}

	// 按段落分块（而非固定长度）
	paragraphs := splitParagraphs(sec.Text)

	const maxChunkSize = 1500
	const overlap = 200

	var currentBuf strings.Builder
	for _, para := range paragraphs {
		if currentBuf.Len()+len(para) > maxChunkSize && currentBuf.Len() > 300 {
			// 保存当前块
			chunks = append(chunks, TextChunk{
				Content:      strings.TrimSpace(currentBuf.String()),
				ChunkType:    inferChunkType(sec.Heading),
				SectionTitle: sec.Heading,
				PageNumber:   0,
			})
			// 重叠保留
			buf := currentBuf.String()
			if len(buf) > overlap {
				currentBuf.Reset()
				currentBuf.WriteString(buf[len(buf)-overlap:])
			} else {
				currentBuf.Reset()
			}
		}
		currentBuf.WriteString(para)
		currentBuf.WriteString("\n")
	}

	// 保存最后一块
	if currentBuf.Len() > 50 {
		chunks = append(chunks, TextChunk{
			Content:      strings.TrimSpace(currentBuf.String()),
			ChunkType:    inferChunkType(sec.Heading),
			SectionTitle: sec.Heading,
			PageNumber:   0,
		})
	}

	return chunks
}

// splitParagraphs 按段落分割文本
func splitParagraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	// 合并多个换行
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}

	var paragraphs []string
	for _, p := range strings.Split(text, "\n\n") {
		p = strings.TrimSpace(p)
		if len(p) > 10 {
			paragraphs = append(paragraphs, p)
		}
	}
	return paragraphs
}

// inferChunkType 根据章节标题推断块类型
func inferChunkType(heading string) string {
	h := strings.ToLower(heading)
	
	if containsAny(h, []string{"摘要", "abstract"}) {
		return "abstract"
	}
	if containsAny(h, []string{"引言", "绪论", "intro", "背景", "overview"}) {
		return "introduction"
	}
	if containsAny(h, []string{"方法", "method", "算法", "approach", "methodology", "methodology", "method"}) {
		return "method"
	}
	if containsAny(h, []string{"实验", "experiment", "结果", "result", "验证", "evaluation", "performance"}) {
		return "result"
	}
	if containsAny(h, []string{"结论", "总结", "conclusion", "future", "展望"}) {
		return "conclusion"
	}
	if containsAny(h, []string{"参考", "文献", "reference", "bibliography"}) {
		return "reference"
	}
	if containsAny(h, []string{"图", "表", "figure", "table", "chart"}) {
		return "figure_caption"
	}
	
	return "unknown"
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// HealthCheck 检查解析服务是否可用
func (c *MinerUClient) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.baseURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("health check failed: %d, %s", resp.StatusCode, string(body))
	}
	return nil
}