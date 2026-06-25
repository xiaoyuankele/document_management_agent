package agents

import (
	"context"
	"fmt"
	"strings"

	"paper-quest/internal/domain"
)

// QueryIntent 解析后的查询意图
type QueryIntent struct {
	RawDescription   string   // 原始用户描述
	Themes           []string // 研究主题
	Techniques       []string // 技术/方法/算法
	TargetCategories []string // 目标文献类型 ["工程实例", "算法", "理论", "技术方案"]
	Keywords         []string // 检索关键词
	Domain           string   // 应用领域
	TimeExpectation  string   // 是否有时间范围要求
}

// QueryParserAgent 解析用户描述，提取结构化检索意图
type QueryParserAgent struct {
	llm domain.LLM
}

func NewQueryParserAgent(llm domain.LLM) *QueryParserAgent {
	return &QueryParserAgent{llm: llm}
}

// Parse 将用户自然语言描述解析为结构化意图
func (a *QueryParserAgent) Parse(ctx context.Context, description string) (*QueryIntent, error) {
	prompt := fmt.Sprintf(`你是一位学术检索意图分析专家。请从以下用户描述中提取结构化检索意图。

用户描述：
%s

请分析并输出以下字段（JSON格式，不要任何其他文字）：
{
  "themes": ["研究主题1", "研究主题2"],
  "techniques": ["使用的技术/方法/算法1", "方法2"],
  "target_categories": ["目标文献类型"],
  "keywords": ["核心关键词1", "关键词2", "关键词3"],
  "domain": "应用领域（如：桥梁健康监测、磁浮列车、结构工程）",
  "time_expectation": "是否有时间范围要求（如：近5年、无特定要求）"
}

target_categories 只能从以下分类中选择："工程实例"、"算法"、"理论"、"技术方案"。如果用户描述涉及多种类型，可以选多个。

注意：
1. 只输出 JSON，不要 Markdown 代码块标记
2. 提取的 keywords 应该覆盖用户描述的核心概念，用于全文检索
3. 如果某字段不确定，使用空数组或空字符串`, description)

	resp, err := a.llm.Generate(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("intent parsing failed: %w", err)
	}

	intent := a.parseIntentJSON(resp, description)
	return intent, nil
}

func (a *QueryParserAgent) parseIntentJSON(jsonStr, rawDesc string) *QueryIntent {
	intent := &QueryIntent{
		RawDescription: rawDesc,
	}

	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	// 提取数组字段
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

	// 提取字符串字段
	extractString := func(key string) string {
		if idx := strings.Index(jsonStr, fmt.Sprintf(`"%s"`, key)); idx != -1 {
			start := strings.Index(jsonStr[idx:], `"`) + idx + 1
			if start > idx {
				sub := jsonStr[start:]
				end := strings.Index(sub, `"`)
				if end > 0 {
					return strings.TrimSpace(sub[:end])
				}
			}
		}
		return ""
	}

	intent.Themes = extractArray("themes")
	intent.Techniques = extractArray("techniques")
	intent.TargetCategories = extractArray("target_categories")
	intent.Keywords = extractArray("keywords")
	intent.Domain = extractString("domain")
	intent.TimeExpectation = extractString("time_expectation")

	// 如果 keywords 为空，从原始描述提取
	if len(intent.Keywords) == 0 {
		intent.Keywords = extractFallbackKeywords(rawDesc)
	}

	return intent
}

func extractFallbackKeywords(text string) []string {
	// 简单提取：去掉常见虚词，取前 8 个实词
	stopWords := map[string]bool{
		"的": true, "了": true, "和": true, "与": true, "在": true, "是": true,
		"对": true, "为": true, "及": true, "等": true, "中": true, "上": true,
		"基于": true, "使用": true, "采用": true, "进行": true, "研究": true,
		"一种": true, "一个": true, "方法": true, "技术": true, "方案": true,
	}

	var keywords []string
	seen := make(map[string]bool)
	for _, word := range strings.Split(text, "") {
		word = strings.TrimSpace(word)
		if len(word) >= 2 && !stopWords[word] && !seen[word] {
			keywords = append(keywords, word)
			seen[word] = true
		}
		if len(keywords) >= 8 {
			break
		}
	}
	return keywords
}
