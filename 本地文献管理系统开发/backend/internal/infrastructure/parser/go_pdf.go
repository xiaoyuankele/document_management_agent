package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"rsc.io/pdf"
)

// HybridPDFParser 混合解析器：Go 优先 + Python fallback
// 对 rsc.io/pdf 无法处理的学术 PDF（如知网 CID 字体、双栏排版）自动降级到 Python 桥接
type HybridPDFParser struct {
	chunkSize    int
	chunkOverlap int
	scriptPath   string // Python 脚本路径
}

// NewGoPDFParser 返回 PDFParser 接口（实际使用 Hybrid 解析器）
func NewGoPDFParser() PDFParser {
	return NewHybridPDFParser()
}

func NewHybridPDFParser() *HybridPDFParser {
	scriptPath := findScriptPath()
	if scriptPath == "" {
		log.Printf("[PDFParser] WARNING: Python script not found, Python fallback disabled")
	} else {
		log.Printf("[PDFParser] Python script found: %s", scriptPath)
	}
	return &HybridPDFParser{
		chunkSize:    1000,
		chunkOverlap: 200,
		scriptPath:   scriptPath,
	}
}

// findScriptPath 自动查找 Python 桥接脚本路径
func findScriptPath() string {
	// 获取可执行文件所在目录
	exePath, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exePath)
		candidatesFromExe := []string{
			filepath.Join(exeDir, "scripts", "extract_pdf.py"),
			filepath.Join(exeDir, "..", "scripts", "extract_pdf.py"),
		}
		for _, p := range candidatesFromExe {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}

	// Fallback: 从当前工作目录查找
	candidates := []string{
		"./scripts/extract_pdf.py",
		"../scripts/extract_pdf.py",
		"../../scripts/extract_pdf.py",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (p *HybridPDFParser) Parse(ctx context.Context, filePath string) (*ParsedDocument, error) {
	// 1. 先用 Go 解析尝试
	doc, goErr := p.parseWithGo(filePath)
	if goErr == nil && doc != nil && len(doc.FullText) > 200 {
		log.Printf("[PDFParser] Go extraction OK: %d chars, %d chunks", len(doc.FullText), len(doc.Chunks))
		return doc, nil
	}

	if goErr != nil {
		log.Printf("[PDFParser] Go extraction failed: %v", goErr)
	} else {
		log.Printf("[PDFParser] Go extraction too short: %d chars, fallback to Python", len(doc.FullText))
	}

	// 2. Fallback 到 Python 桥接
	doc, pyErr := p.parseWithPython(ctx, filePath)
	if pyErr == nil && doc != nil && len(doc.FullText) > 50 {
		log.Printf("[PDFParser] Python fallback OK: %d chars, %d chunks", len(doc.FullText), len(doc.Chunks))
		return doc, nil
	}

	if pyErr != nil {
		log.Printf("[PDFParser] Python fallback failed: %v", pyErr)
	}

	// 3. 如果 Python 失败但 Go 至少拿到了一些文本，用 Go 的
	if doc != nil && len(doc.FullText) > 0 {
		log.Printf("[PDFParser] using degraded Go result: %d chars", len(doc.FullText))
		return doc, nil
	}

	return nil, fmt.Errorf("PDF 解析失败: Go 解析错误=%v, Python 解析错误=%v, 文件=%s", goErr, pyErr, filepath.Base(filePath))
}

// parseWithGo 使用 rsc.io/pdf 提取文本
func (p *HybridPDFParser) parseWithGo(filePath string) (doc *ParsedDocument, err error) {
	// 捕获 panic，防止损坏的 PDF 导致程序崩溃
	defer func() {
		if r := recover(); r != nil {
			doc = nil
			err = fmt.Errorf("pdf parse panic: %v", r)
		}
	}()

	r, err := pdf.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open pdf: %w", err)
	}

	nPages := r.NumPage()
	log.Printf("[PDFParser] Go: %d pages found", nPages)

	if nPages == 0 {
		return nil, fmt.Errorf("no pages found")
	}

	var buf strings.Builder
	for i := 1; i <= nPages; i++ {
		page := r.Page(i)
		content := page.Content()
		for _, text := range content.Text {
			buf.WriteString(text.S)
		}
		buf.WriteString("\n")
	}

	text := normalizeText(buf.String())
	if len(text) == 0 {
		return nil, fmt.Errorf("extracted empty text")
	}

	chunks := p.chunk(text)

	return &ParsedDocument{
		Title:    extractTitle(text),
		FullText: text,
		Chunks:   chunks,
	}, nil
}

// parseWithPython 调用 Python 脚本提取文本
func (p *HybridPDFParser) parseWithPython(ctx context.Context, filePath string) (doc *ParsedDocument, err error) {
	// 捕获 panic
	defer func() {
		if r := recover(); r != nil {
			doc = nil
			err = fmt.Errorf("python parse panic: %v", r)
		}
	}()

	if p.scriptPath == "" {
		return nil, fmt.Errorf("python script not found")
	}

	// 优先使用 python3，fallback 到 python，最后使用完整路径
	pythonCmds := []string{"python3", "python", "py"}
	var python string
	for _, cmd := range pythonCmds {
		if _, err := exec.LookPath(cmd); err == nil {
			python = cmd
			break
		}
	}
	// 如果 PATH 中找不到，使用用户指定的完整路径
	if python == "" {
		customPython := `E:\dev\python\python3.11.1\python.exe`
		if _, err := os.Stat(customPython); err == nil {
			python = customPython
		} else {
			return nil, fmt.Errorf("python not found in PATH or at %s", customPython)
		}
	}

	// 调用 Python 脚本
	cmd := exec.CommandContext(ctx, python, p.scriptPath, filePath)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("python script error: %s, stderr: %s", err, string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("python script failed: %w", err)
	}

	// 解析 JSON 输出
	var result struct {
		Error    string   `json:"error"`
		Details  []string `json:"details"`
		FullText string   `json:"full_text"`
		Title    string   `json:"title"`
		Chunks   []struct {
			Content    string `json:"content"`
			ChunkType  string `json:"chunk_type"`
			PageNumber int    `json:"page_number"`
		} `json:"chunks"`
	}

	if err := json.Unmarshal(out, &result); err != nil {
		return nil, fmt.Errorf("parse python output: %w", err)
	}

	if result.Error != "" && len(result.FullText) < 50 {
		return nil, fmt.Errorf("python: %s, details: %v", result.Error, result.Details)
	}

	// 构建分块
	var chunks []TextChunk
	for _, c := range result.Chunks {
		if len(c.Content) > 50 {
			chunks = append(chunks, TextChunk{
				Content:    c.Content,
				ChunkType:  c.ChunkType,
				PageNumber: c.PageNumber,
			})
		}
	}

	// 如果 Python 没有返回分块，用 Go 方式分块
	if len(chunks) == 0 && len(result.FullText) > 0 {
		chunks = p.chunk(result.FullText)
	}

	return &ParsedDocument{
		Title:    result.Title,
		FullText: result.FullText,
		Chunks:   chunks,
	}, nil
}

func (p *HybridPDFParser) chunk(text string) []TextChunk {
	if len(text) == 0 {
		return nil
	}

	var chunks []TextChunk
	start := 0

	for start < len(text) {
		end := start + p.chunkSize
		if end > len(text) {
			end = len(text)
		}

		// 尽量在段落边界处切分（查找换行符或英文句号）
		if end < len(text) {
			for i := end; i > start && i > end-100; i-- {
				if text[i] == '\n' || text[i] == '.' {
					end = i + 1
					break
				}
			}
		}

		content := strings.TrimSpace(text[start:end])
		if len(content) > 50 {
			chunks = append(chunks, TextChunk{
				Content:    content,
				ChunkType:  "unknown",
				PageNumber: 0,
			})
		}

		start += p.chunkSize - p.chunkOverlap
		if start >= end {
			break
		}
	}

	return chunks
}

func normalizeText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	for strings.Contains(text, "  ") {
		text = strings.ReplaceAll(text, "  ", " ")
	}
	return strings.TrimSpace(text)
}

func extractTitle(text string) string {
	if len(text) > 200 {
		return text[:200]
	}
	return text
}
