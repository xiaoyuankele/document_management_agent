package agents

import (
	"context"
	"fmt"
	"strings"

	"paper-quest/internal/domain"
)

// CitationExtractor 从文献文本中提取参考文献列表
type CitationExtractor struct {
	llm domain.LLM
}

func NewCitationExtractor(llm domain.LLM) *CitationExtractor {
	return &CitationExtractor{llm: llm}
}

// ExtractCitations 从文献的参考文献列表文本中提取结构化引用
func (e *CitationExtractor) ExtractCitations(ctx context.Context, docID, fullText string) ([]domain.Citation, error) {
	// 截断文本，只保留末尾的参考文献部分（通常是文本的后 30%）
	textLen := len(fullText)
	start := textLen * 7 / 10
	if start > textLen-2000 {
		start = textLen - 2000
	}
	if start < 0 {
		start = 0
	}
	refSection := fullText[start:]

	// 如果参考文献部分太短，用全文前 8000 字符
	if len(refSection) < 500 {
		if textLen > 8000 {
			refSection = fullText[:8000]
		} else {
			refSection = fullText
		}
	}

	prompt := fmt.Sprintf(`你是一位学术文献引用分析专家。请从以下参考文献列表中提取结构化引用信息。

参考文献列表：
%s

请提取每条参考文献，输出 JSON 数组格式（只输出 JSON，不要其他文字）：
[
  {
    "title": "文献标题",
    "authors": ["作者1", "作者2"],
    "year": 2023
  }
]

注意：
1. 只输出 JSON 数组，不要 Markdown 代码块
2. 尽量提取完整的标题
3. 如果信息不完整，返回空字符串或 0
4. 最多提取 20 条最重要的参考文献`, refSection)

	resp, err := e.llm.Generate(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("citation extraction failed: %w", err)
	}

	return parseCitationsJSON(resp, docID), nil
}

func parseCitationsJSON(jsonStr, sourceDocID string) []domain.Citation {
	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	// 简单解析 JSON 数组中的对象
	var citations []domain.Citation
	idx := 0
	for {
		start := strings.Index(jsonStr[idx:], "{")
		if start == -1 {
			break
		}
		start += idx

		end := strings.Index(jsonStr[start:], "}")
		if end == -1 {
			break
		}
		end += start + 1

		obj := jsonStr[start:end]
		citation := parseCitationObject(obj, sourceDocID)
		if citation.CitedTitle != "" {
			citations = append(citations, citation)
		}

		idx = end
		if idx >= len(jsonStr) {
			break
		}
	}

	return citations
}

func parseCitationObject(obj, sourceDocID string) domain.Citation {
	c := domain.Citation{
		ID:          fmt.Sprintf("cite-%s-%d", sourceDocID, len(obj)%10000),
		SourceDocID: sourceDocID,
	}

	// 提取 title
	if idx := strings.Index(obj, `"title"`); idx != -1 {
		start := strings.Index(obj[idx:], `"`) + idx + 1
		if start > idx {
			sub := obj[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				c.CitedTitle = strings.TrimSpace(sub[:end])
			}
		}
	}

	// 提取 year
	if idx := strings.Index(obj, `"year"`); idx != -1 {
		start := strings.Index(obj[idx:], `:`) + idx + 1
		if start > idx {
			sub := strings.TrimSpace(obj[start:])
			var year int
			fmt.Sscanf(sub, "%d", &year)
			c.Year = year
		}
	}

	// 提取 authors 数组
	if idx := strings.Index(obj, `"authors"`); idx != -1 {
		start := strings.Index(obj[idx:], `[`) + idx
		if start > idx {
			end := strings.Index(obj[start:], `]`) + start
			if end > start {
				arr := obj[start+1 : end]
				for _, s := range strings.Split(arr, `,`) {
					s = strings.TrimSpace(s)
					s = strings.Trim(s, `"`)
					if s != "" && s != "..." {
						c.CitedAuthors = append(c.CitedAuthors, s)
					}
				}
			}
		}
	}

	c.Confidence = 0.7
	return c
}
