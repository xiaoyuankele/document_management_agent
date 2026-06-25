package agents

import (
	"context"
	"fmt"
	"strings"

	"paper-quest/internal/domain"
)

// ClassificationResult 分类结果
type ClassificationResult struct {
	Category string  // 分类："工程实例" / "算法" / "理论" / "技术方案"
	Score    float64 // 分类置信度 0-1
	Reason   string  // 分类理由
}

// ClassificationAgent 对文献进行类别判断
type ClassificationAgent struct {
	llm domain.LLM
}

func NewClassificationAgent(llm domain.LLM) *ClassificationAgent {
	return &ClassificationAgent{llm: llm}
}

// Classify 判断单篇文献属于哪个分类
func (a *ClassificationAgent) Classify(ctx context.Context, queryDesc string, doc *domain.Document) (*ClassificationResult, error) {
	prompt := fmt.Sprintf(`你是学术文献分类专家。请根据用户的研究描述和文献信息，判断这篇文献最可能属于哪个分类。

用户描述的研究需求：
%s

文献信息：
标题：%s
摘要：%s
分类标签：%s
技术标签：%s
领域标签：%s

请判断并输出（只输出 JSON，不要其他文字）：
{
  "category": "从[工程实例/算法/理论/技术方案]中选择一个最匹配的分类",
  "score": 0到1之间的小数（置信度）,
  "reason": "50字以内的分类理由，说明为什么属于这个分类"
}`,
		queryDesc,
		doc.Title,
		doc.Abstract,
		strings.Join(doc.Categories, ","),
		strings.Join(doc.Techniques, ","),
		strings.Join(doc.Domains, ","),
	)

	resp, err := a.llm.Generate(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("classification failed: %w", err)
	}

	return parseClassificationJSON(resp), nil
}

func parseClassificationJSON(jsonStr string) *ClassificationResult {
	result := &ClassificationResult{
		Category: "未分类",
		Score:    0.5,
		Reason:   "LLM分类失败，使用默认分类",
	}

	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	// 提取 category
	if idx := strings.Index(jsonStr, `"category"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `"`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				result.Category = strings.TrimSpace(sub[:end])
			}
		}
	}

	// 提取 score
	if idx := strings.Index(jsonStr, `"score"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `:`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			for i, ch := range sub {
				if ch == '.' || (ch >= '0' && ch <= '9') {
					end := i
					for end < len(sub) && ((sub[end] >= '0' && sub[end] <= '9') || sub[end] == '.') {
						end++
					}
					var s float64
					fmt.Sscanf(sub[i:end], "%f", &s)
					if s >= 0 && s <= 1 {
						result.Score = s
					}
					break
				}
			}
		}
	}

	// 提取 reason
	if idx := strings.Index(jsonStr, `"reason"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `"`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				result.Reason = strings.TrimSpace(sub[:end])
			}
		}
	}

	return result
}

// FallbackCategory 如果 LLM 失败，使用规则匹配
type FallbackCategory struct {
	Keywords  []string
	Category  string
	ScoreBase float64
}

var fallbackRules = []FallbackCategory{
	{
		Keywords:  []string{"工程", "实例", "案例", "现场", "实测", "应用", "设计", "施工", "监测", "运维"},
		Category:  "工程实例",
		ScoreBase: 0.7,
	},
	{
		Keywords:  []string{"算法", "方法", "模型", "预测", "识别", "分类", "优化", "深度学习", "神经网络", "CNN", "LSTM", "Transformer"},
		Category:  "算法",
		ScoreBase: 0.7,
	},
	{
		Keywords:  []string{"理论", "推导", "证明", "公式", "分析", "机理", "原理", "建模", "数学"},
		Category:  "理论",
		ScoreBase: 0.7,
	},
	{
		Keywords:  []string{"方案", "系统", "架构", "平台", "实现", "开发", "集成", "部署"},
		Category:  "技术方案",
		ScoreBase: 0.7,
	},
}

// ClassifyByRule 基于规则的兜底分类
func ClassifyByRule(text string) *ClassificationResult {
	lower := strings.ToLower(text)
	for _, rule := range fallbackRules {
		for _, kw := range rule.Keywords {
			if strings.Contains(lower, strings.ToLower(kw)) {
				return &ClassificationResult{
					Category: rule.Category,
					Score:    rule.ScoreBase,
					Reason:   fmt.Sprintf("关键词匹配：%s", kw),
				}
			}
		}
	}
	return &ClassificationResult{
		Category: "未分类",
		Score:    0.3,
		Reason:   "无法匹配任何分类规则",
	}
}
