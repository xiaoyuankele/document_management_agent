package domain

// Citation 引用关系
type Citation struct {
	ID           string
	SourceDocID  string // 引用源文献
	CitedDocID   string // 被引用文献（可能是外部文献，不一定在本地库中）
	CitedTitle   string // 被引用文献标题
	CitedAuthors []string
	Year         int
	Context      string // 引用上下文（在原文中的位置描述）
	Confidence   float64
}

// Entity 知识实体（技术、方法、领域、问题等）
type Entity struct {
	ID               string
	Name             string
	Type             string // "technique", "domain", "problem", "method", "material", "concept"
	NormalizedName   string // 标准化名称（用于去重和匹配）
	Description      string
	DocumentCount    int    // 关联文献数
	CooccurrenceCount int   // 共现次数
}

// DocumentEntity 文献与实体的关联
type DocumentEntity struct {
	DocumentID string
	EntityID   string
	Weight     float64 // 关联强度（TF-IDF 或出现频率）
	Context    string  // 出现上下文
}

// GraphNode 图谱节点（用于前端可视化）
type GraphNode struct {
	ID       string            `json:"id"`
	Label    string            `json:"label"`
	Type     string            `json:"type"`     // "document" / "entity"
	SubType  string            `json:"subType"`  // 文献分类或实体类型
	Size     float64           `json:"size"`
	Color    string            `json:"color"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// GraphEdge 图谱边
type GraphEdge struct {
	Source   string  `json:"source"`
	Target   string  `json:"target"`
	Type     string  `json:"type"`     // "cites" / "cooccurrence" / "similarity"
	Weight   float64 `json:"weight"`
	Label    string  `json:"label,omitempty"`
}

// GraphData 完整图数据
type GraphData struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// RelatedDocument 相关文献推荐
type RelatedDocument struct {
	Document     *Document
	RelationType string  // "citation", "co_citation", "shared_entity", "semantic_similar"
	Score        float64
	Reason       string
}
