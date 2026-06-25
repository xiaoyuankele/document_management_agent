package agents

import (
	"context"
	"fmt"
	"strings"

	"paper-quest/internal/domain"
)

// ValidationResult 验证结果
type ValidationResult struct {
	IsRelevant bool    // 是否真正匹配
	Score      float64 // 匹配度 0-100
	Confidence float64 // 置信度 0-1
	Reason     string  // 匹配/不匹配理由
	KeyPoints  []string // 匹配的关键点
}

// ValidationAgent 交叉验证候选文献是否真正匹配用户描述
type ValidationAgent struct {
	llm domain.LLM
}

func NewValidationAgent(llm domain.LLM) *ValidationAgent {
	return &ValidationAgent{llm: llm}
}

// Validate 验证文献与用户描述的匹配程度
func (a *ValidationAgent) Validate(ctx context.Context, queryDesc string, doc *domain.Document, chunkContent string) (*ValidationResult, error) {
	prompt := fmt.Sprintf(`你是学术文献匹配验证专家。请严格判断以下文献是否与用户描述的研究需求真正匹配。

用户研究需求：
%s

文献信息：
标题：%s
摘要：%s
技术标签：%s
领域标签：%s
匹配文本片段：
%s

请判断并输出（只输出 JSON，不要其他文字）：
{
  "is_relevant": true 或 false,
  "score": 0到100的整数（匹配度百分比，低于60视为不相关）,
  "confidence": 0到1之间的小数（判断置信度）,
  "reason": "80字以内的匹配分析，说明为什么匹配/为什么不匹配",
  "key_points": ["匹配的关键点1", "匹配的关键点2"]
}

判断标准：
1. 文献内容必须真正涉及用户描述的研究主题，而非泛泛相关
2. 如果用户要求"工程实例"，文献必须包含实际应用或案例数据
3. 如果用户要求"算法"，文献必须包含新的或改进的方法/模型
4. 如果用户要求"理论"，文献必须有数学推导或机理分析
5. 低于60分的文献应标记为不相关`,
		queryDesc,
		doc.Title,
		doc.Abstract,
		strings.Join(doc.Techniques, ","),
		strings.Join(doc.Domains, ","),
		chunkContent,
	)

	resp, err := a.llm.Generate(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	return parseValidationJSON(resp), nil
}

func parseValidationJSON(jsonStr string) *ValidationResult {
	result := &ValidationResult{
		IsRelevant: true,
		Score:      60,
		Confidence: 0.5,
		Reason:     "验证失败，使用默认通过",
		KeyPoints:  []string{},
	}

	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	// 提取 is_relevant
	if idx := strings.Index(jsonStr, `"is_relevant"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `:`) + idx + 1
		if start > idx {
			sub := strings.TrimSpace(jsonStr[start:])
			if strings.HasPrefix(sub, "true") || strings.HasPrefix(sub, "True") {
				result.IsRelevant = true
			} else if strings.HasPrefix(sub, "false") || strings.HasPrefix(sub, "False") {
				result.IsRelevant = false
			}
		}
	}

	// 提取 score
	if idx := strings.Index(jsonStr, `"score"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `:`) + idx + 1
		if start > idx {
			sub := jsonStr[start:]
			for i, ch := range sub {
				if ch >= '0' && ch <= '9' {
					end := i
					for end < len(sub) && sub[end] >= '0' && sub[end] <= '9' {
						end++
					}
					var s int
					fmt.Sscanf(sub[i:end], "%d", &s)
					result.Score = float64(s)
					break
				}
			}
		}
	}

	// 提取 confidence
	if idx := strings.Index(jsonStr, `"confidence"`); idx != -1 {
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
						result.Confidence = s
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

	// 提取 key_points 数组
	if idx := strings.Index(jsonStr, `"key_points"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `[`) + idx
		if start > idx {
			end := strings.Index(jsonStr[start:], `]`) + start
			if end > start {
				arr := jsonStr[start+1 : end]
				for _, s := range strings.Split(arr, `,`) {
					s = strings.TrimSpace(s)
					s = strings.Trim(s, `"`)
					if s != "" && s != "..." {
						result.KeyPoints = append(result.KeyPoints, s)
					}
				}
			}
		}
	}

	return result
}
