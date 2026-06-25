package agents

import (
	"context"
	"fmt"
	"strings"

	"paper-quest/internal/domain"
)

// EntityExtractor 从文献中提取关键知识实体
type EntityExtractor struct {
	llm domain.LLM
}

func NewEntityExtractor(llm domain.LLM) *EntityExtractor {
	return &EntityExtractor{llm: llm}
}

// ExtractEntities 从文献标题+摘要中提取实体
func (e *EntityExtractor) ExtractEntities(ctx context.Context, docID, title, abstract string, techniques, domains []string) ([]domain.DocumentEntity, error) {
	text := title
	if abstract != "" {
		text += "。" + abstract
	}
	if len(text) > 2000 {
		text = text[:2000]
	}

	// 如果已有技术标签和领域标签，直接作为实体
	var existingEntities []domain.DocumentEntity

	for _, tech := range techniques {
		existingEntities = append(existingEntities, domain.DocumentEntity{
			DocumentID: docID,
			EntityID:   normalizeEntityName(tech),
			Weight:     0.9,
			Context:    fmt.Sprintf("技术标签: %s", tech),
		})
	}

	for _, dom := range domains {
		existingEntities = append(existingEntities, domain.DocumentEntity{
			DocumentID: docID,
			EntityID:   normalizeEntityName(dom),
			Weight:     0.85,
			Context:    fmt.Sprintf("领域标签: %s", dom),
		})
	}

	// 用 LLM 提取更多实体
	prompt := fmt.Sprintf(`你是一位知识图谱构建专家。请从以下学术文献中提取关键知识实体。

文献标题：%s
文献摘要：%s

请提取以下类型的实体，输出 JSON 格式（只输出 JSON，不要其他文字）：
{
  "entities": [
    {
      "name": "实体名称",
      "type": "从[technique/domain/problem/method/concept]中选择",
      "description": "20字以内的描述"
    }
  ]
}

type 说明：
- technique: 具体技术、算法、工具（如"深度学习"、"CNN"、"LSTM"）
- domain: 应用领域、学科方向（如"桥梁健康监测"、"磁浮列车"）
- problem: 研究问题、挑战（如"轨道不平顺"、"损伤识别"）
- method: 研究方法、方法论（如"有限元分析"、"实验验证"）
- concept: 核心概念、理论（如"模态分析"、"疲劳寿命"）

注意：
1. 只输出 JSON，不要 Markdown 代码块
2. 提取 5-15 个最重要的实体
3. 实体名称尽量简短（2-6 个字）
4. 不要重复已有标签中的实体`, title, abstract)

	resp, err := e.llm.Generate(ctx, prompt)
	if err != nil {
		return existingEntities, nil // 返回已有标签，不报错
	}

	newEntities := parseEntitiesJSON(resp, docID)

	// 合并去重
	seen := make(map[string]bool)
	for _, ee := range existingEntities {
		seen[ee.EntityID] = true
	}
	for _, ne := range newEntities {
		if !seen[ne.EntityID] {
			existingEntities = append(existingEntities, ne)
			seen[ne.EntityID] = true
		}
	}

	return existingEntities, nil
}

func parseEntitiesJSON(jsonStr, docID string) []domain.DocumentEntity {
	jsonStr = strings.TrimSpace(jsonStr)
	jsonStr = strings.TrimPrefix(jsonStr, "```json")
	jsonStr = strings.TrimPrefix(jsonStr, "```")
	jsonStr = strings.TrimSuffix(jsonStr, "```")
	jsonStr = strings.TrimSpace(jsonStr)

	var result []domain.DocumentEntity

	// 提取 entities 数组
	if idx := strings.Index(jsonStr, `"entities"`); idx != -1 {
		start := strings.Index(jsonStr[idx:], `[`) + idx
		if start > idx {
			end := findMatchingBracket(jsonStr, start)
			if end > start {
				arr := jsonStr[start+1 : end]
				// 分割对象
				objects := splitJSONObjects(arr)
				for _, obj := range objects {
					entity := parseEntityObject(obj, docID)
					if entity.EntityID != "" {
						result = append(result, entity)
					}
				}
			}
		}
	}

	return result
}

func parseEntityObject(obj, docID string) domain.DocumentEntity {
	de := domain.DocumentEntity{DocumentID: docID, Weight: 0.7}

	if idx := strings.Index(obj, `"name"`); idx != -1 {
		start := strings.Index(obj[idx:], `"`) + idx + 1
		if start > idx {
			sub := obj[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				name := strings.TrimSpace(sub[:end])
				de.EntityID = normalizeEntityName(name)
			}
		}
	}

	if idx := strings.Index(obj, `"type"`); idx != -1 {
		start := strings.Index(obj[idx:], `"`) + idx + 1
		if start > idx {
			sub := obj[start:]
			end := strings.Index(sub, `"`)
			if end > 0 {
				de.Context = strings.TrimSpace(sub[:end])
			}
		}
	}

	if idx := strings.Index(obj, `"description"`); idx != -1 {
		start := strings.Index(obj[idx:], `"`) + idx + 1
		if start > idx {
			sub := obj[start:]
			end := strings.Index(sub, `"`)
			if end > 0 && len(sub[:end]) > 2 {
				de.Context = sub[:end]
			}
		}
	}

	return de
}

func normalizeEntityName(name string) string {
	// 标准化：小写、去除空格、去除特殊字符
	name = strings.ToLower(name)
	name = strings.ReplaceAll(name, " ", "")
	name = strings.ReplaceAll(name, "\t", "")
	name = strings.ReplaceAll(name, "\n", "")
	// 去除中文标点
	name = strings.ReplaceAll(name, "、", "")
	name = strings.ReplaceAll(name, "，", "")
	name = strings.ReplaceAll(name, "。", "")
	name = strings.ReplaceAll(name, "；", "")
	name = strings.ReplaceAll(name, "（", "")
	name = strings.ReplaceAll(name, "）", "")
	name = strings.ReplaceAll(name, "(", "")
	name = strings.ReplaceAll(name, ")", "")
	return name
}

func findMatchingBracket(s string, start int) int {
	depth := 1
	for i := start + 1; i < len(s); i++ {
		if s[i] == '[' || s[i] == '{' {
			depth++
		} else if s[i] == ']' || s[i] == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitJSONObjects(arr string) []string {
	var objects []string
	start := -1
	depth := 0
	for i, ch := range arr {
		if ch == '{' {
			if depth == 0 {
				start = i
			}
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 && start != -1 {
				objects = append(objects, arr[start:i+1])
				start = -1
			}
		}
	}
	return objects
}
