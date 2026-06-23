# PaperQuest 架构设计文档

## 1. 设计哲学

PaperQuest 的核心设计原则是：**延迟换精度**。

传统 RAG 系统追求秒级响应，但学术文献检索的准确性和全面性更重要。我们接受分钟级的延迟，通过多 Agent 深度思考来换取：
- 对用户描述意图的准确理解
- 对文献内容的深度语义匹配
- 对检索结果的多维度交叉验证

---

## 2. 系统架构图

```
┌─────────────────────────────────────────────────────────────┐
│                      前端层（Browser）                         │
│  ┌──────────┐  ┌──────────┐  ┌────────────────────────────┐  │
│  │ 描述输入  │  │ 分类筛选  │  │ 结果卡片（论文 + 匹配度） │  │
│  └──────────┘  └──────────┘  └────────────────────────────┘  │
└────────────────────┬────────────────────────────────────────┘
                     │ HTTP/REST (:8080)
┌────────────────────┴────────────────────────────────────────┐
│                  Go 后端（Gin 框架）                            │
│  ┌────────────┐  ┌────────────┐  ┌────────────────────────┐  │
│  │ API 路由   │  │ 异步任务   │  │ 配置管理               │  │
│  │ (handler)  │  │ (MVP3+)   │  │ (config)              │  │
│  └────────────┘  └────────────┘  └────────────────────────┘  │
│                              │                                │
│  ┌───────────────────────────┴────────────────────────────┐  │
│  │                   核心检索引擎                           │  │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────────────────┐  │  │
│  │  │ 语义检索  │  │ 关键词检索│  │ 结构化检索（MVP2+）  │  │  │
│  │  │(向量相似)│  │  (BM25)  │  │  (章节/图表级别)     │  │  │
│  │  └──────────┘  └──────────┘  └──────────────────────┘  │  │
│  └───────────────────────────┬──────────────────────────────┘  │
│                              │                                │
│  ┌───────────────────────────┴────────────────────────────┐  │
│  │                  深度思考层（多 Agent）                     │  │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌────────┐  │  │
│  │  │Query解析 │  │ 检索召回  │  │ 分类标注  │  │ 交叉验证│  │  │
│  │  │  Agent   │  │  Agent   │  │  Agent   │  │  Agent  │  │  │
│  │  └──────────┘  └──────────┘  └──────────┘  └────────┘  │  │
│  └────────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────┘
                     │ 本地 HTTP 调用
┌────────────────────┴────────────────────────────────────────┐
│                    本地 AI 基础设施                           │
│  ┌────────────┐  ┌────────────┐  ┌────────────────────────┐  │
│  │   Ollama   │  │   Ollama   │  │   Python 解析桥接     │  │
│  │(嵌入模型)  │  │(推理模型)  │  │  (MinerU / PyPDF)    │  │
│  │nomic-embed │  │deepseek-r1│  │                        │  │
│  └────────────┘  └────────────┘  └────────────────────────┘  │
└─────────────────────────────────────────────────────────────┘
```

---

## 3. 模块设计

### 3.1 Ollama HTTP 桥接层（`internal/ollama/client.go`）

这是整个系统的 AI 调用核心。由于 domain 层要求零外部依赖，所有 AI 能力通过 HTTP 接口封装，不引入任何 SDK 依赖。

| 方法 | 对应 API | 用途 |
|------|----------|------|
| `HealthCheck()` | GET /api/tags | 验证 Ollama 服务状态 |
| `Embed()` | POST /api/embed | 文本向量化（建立索引用） |
| `Generate()` | POST /api/generate | 单轮文本生成（简单推理） |
| `Chat()` | POST /api/chat | 多轮对话（复杂 Agent 协作） |

**设计要点：**
- 纯标准库 `net/http` + `encoding/json` 实现，无外部依赖
- 所有调用带 `context.Context`，支持超时控制
- 统一错误处理：HTTP 状态码 + 响应体解析

### 3.2 API 路由层（`internal/api/handler.go`）

MVP 阶段提供 4 个核心接口：

| 接口 | 方法 | 功能 | 响应时间 |
|------|------|------|----------|
| `/api/v1/health` | GET | 后端健康检查 | < 10ms |
| `/api/v1/ping-ollama` | POST | Ollama 联通测试 | 5-30s |
| `/api/v1/embed` | POST | 文本嵌入测试 | 2-10s |
| `/api/v1/query` | POST | 描述式检索（MVP 简化版） | 30-120s |

**`query` 接口流程（MVP 简化）：**
```
用户描述 → Prompt 构造 → Ollama Generate → LLM 推理分析
                                            ↓
                                    解析关键词 + 分类判断
                                            ↓
                                    构造模拟结果（真实索引在MVP2建立）
```

### 3.3 配置层（`internal/config/config.go`）

极简环境变量配置，支持：
- 开发环境（默认本地 Ollama）
- 生产环境（通过环境变量覆盖）

---

## 4. 数据模型（演进式）

### MVP 1：无持久化
- 所有状态在内存中
- 结果实时返回，不存储

### MVP 2：PostgreSQL + pgvector

```sql
-- 文献表
CREATE TABLE documents (
    id UUID PRIMARY KEY,
    file_path TEXT NOT NULL,
    title TEXT,
    authors TEXT[],
    abstract TEXT,
    keywords TEXT[],
    publication_year INT,
    -- LLM 自动分类标签
    categories TEXT[],      -- ["工程实例", "算法", "理论"]
    techniques TEXT[],      -- ["深度学习", "CNN", "LSTM"]
    domains TEXT[],         -- ["桥梁健康监测", "结构工程"]
    created_at TIMESTAMPTZ
);

-- 文本块表（向量化）
CREATE TABLE chunks (
    id UUID PRIMARY KEY,
    document_id UUID REFERENCES documents(id),
    content TEXT NOT NULL,
    chunk_type TEXT,        -- "abstract", "method", "result", "figure_caption"
    section_title TEXT,
    page_number INT,
    embedding VECTOR(768),   -- nomic-embed-text 输出维度
    embedding_model TEXT
);

-- 查询任务表（异步追踪）
CREATE TABLE query_tasks (
    id UUID PRIMARY KEY,
    user_query TEXT NOT NULL,
    parsed_intent JSONB,
    status TEXT,            -- "pending", "processing", "completed", "failed"
    results JSONB,
    created_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);
```

---

## 5. 多 Agent 深度思考架构（MVP3）

这是 PaperQuest 与现有 RAG 系统的本质区别。

### 5.1 Agent 设计

```go
// 解析 Agent：理解用户描述的意图
type QueryParserAgent struct {
    LLM *ollama.Client
}
// 输入："基于深度学习的桥梁健康监测工程实例，使用CNN和LSTM"
// 输出：QueryIntent{
//   Themes: ["桥梁健康监测", "结构损伤识别"],
//   Techniques: ["深度学习", "CNN", "LSTM"],
//   Categories: ["工程实例"],
//   Keywords: ["深度学习", "桥梁", "CNN", "LSTM"]
// }

// 检索 Agent：多路召回
type RetrievalAgent struct {
    VectorDB VectorStore
    BM25     BM25Searcher
    LLM      *ollama.Client
}
// 输出：CandidateList（语义相似 + 关键词匹配 + 结构化匹配）

// 分类 Agent：判断文献类型
type ClassificationAgent struct {
    LLM *ollama.Client
}
// 输出：CategoryMap{"工程实例": [...], "算法": [...], "理论": [...]}

// 验证 Agent：交叉验证
type ValidationAgent struct {
    LLM *ollama.Client
}
// 输出：ValidatedResults（去重、排除误匹配、匹配理由）
```

### 5.2 执行流程

```
用户描述
    ↓
[QueryParserAgent] → QueryIntent（JSON 结构化）
    ↓
并行执行 3 路检索：
  ├─ [VectorRetriever] → 语义相似 Top-20
  ├─ [BM25Retriever]  → 关键词匹配 Top-20
  └─ [StructureRetriever] → 章节/图表匹配 Top-10
    ↓
[Merge & Rerank] → 合并去重，按相关性排序 Top-30
    ↓
[ClassificationAgent] → 逐篇判断类别：
  这篇文献是「工程实例」还是「算法」还是「理论」？
    ↓
[ValidationAgent] → 交叉验证：
  这篇文献真的匹配用户描述吗？给出理由和置信度。
    ↓
输出：按分类分组的结果列表，附匹配理由
```

### 5.3 为什么接受分钟级延迟？

| 步骤 | 预估耗时 | 说明 |
|------|----------|------|
| Query 解析 | 10-30s | LLM 理解复杂描述 |
| 向量检索 | 1-5s | 本地向量库查询 |
| BM25 检索 | 1-3s | 倒排索引查询 |
| 分类标注（30篇） | 60-120s | 逐篇 LLM 判断 |
| 验证推理 | 30-60s | 交叉验证 |
| **总计** | **2-5分钟** | 一次深度检索 |

---

## 6. PDF 解析策略（MVP2）

### 挑战
学术 PDF 格式各异：
- 单栏/双栏排版
- 图表跨页
- 公式嵌入
- 参考文献格式不统一

### 方案：MinerU + 自适应分块

```python
# Python 桥接服务（独立进程，Go 通过 HTTP 调用）
from mineru import MinerU

def parse_pdf(file_path):
    doc = MinerU.parse(file_path)
    
    chunks = []
    for page in doc.pages:
        # 按语义边界切分，而非固定长度
        for block in page.semantic_blocks:
            chunk = {
                "type": block.type,        # "text", "figure", "table", "formula"
                "content": block.text,
                "section_title": block.section_title,
                "page_number": page.number,
                "bbox": block.bbox
            }
            chunks.append(chunk)
    
    return {
        "title": doc.title,
        "authors": doc.authors,
        "abstract": doc.abstract,
        "chunks": chunks
    }
```

### 分块策略

| 块类型 | 处理方式 | 嵌入策略 |
|--------|----------|----------|
| 摘要 | 完整保留 | 直接嵌入 |
| 引言 | 按段落切分 | 段落嵌入 |
| 方法 | 按小节切分 | 方法描述 + 公式摘要嵌入 |
| 结果 | 按图表组切分 | 图表标题 + 说明文字嵌入 |
| 图表 | OCR + 标题 | 标题 + 描述嵌入 |

---

## 7. 与现有项目的本质区别

| 维度 | GitHub 现有 RAG 项目 | PaperQuest |
|------|---------------------|------------|
| 查询模式 | 问答式（"这篇论文讲了什么？"） | 描述式匹配（"找工程实例"） |
| 输出形态 | 生成一段摘要/回答 | 分类列表 + 匹配理由 |
| 时间容忍 | 秒级（像 ChatGPT） | 分钟级（像研究员做综述） |
| 文档假设 | 标准格式（有 Abstract） | 格式各异，自适应解析 |
| 核心价值 | 检索 → 回答 | 检索 → 归类 |
| 技术栈 | 99% Python（LangChain） | Go 后端 + 本地 Ollama |

---

## 8. 扩展性设计

### 8.1 可替换的 AI 后端

当前使用 Ollama 作为本地模型服务，但接口层完全抽象：

```go
type Embedder interface {
    Embed(ctx context.Context, texts []string) ([][]float32, error)
}

type LLM interface {
    Generate(ctx context.Context, prompt string, maxTokens int) (string, error)
    Chat(ctx context.Context, messages []Message, maxTokens int) (string, error)
}
```

未来可替换为：
- vLLM（更高性能的本地推理）
- OpenAI API（云端备份）
- 自托管开源模型（Llama、Qwen 等）

### 8.2 可配置的分类体系

分类标准不是硬编码的，而是通过 Prompt 模板配置：

```json
{
  "categories": [
    {"name": "工程实例", "description": "包含实际工程应用、案例研究、现场数据"},
    {"name": "算法/方法", "description": "提出新算法、改进方法、实验对比"},
    {"name": "理论推导", "description": "数学证明、理论分析、公式推导"},
    {"name": "技术方案", "description": "系统设计、架构方案、实现细节"}
  ]
}
```

用户可以根据自己领域的特点自定义分类体系。

---

## 9. 风险与应对

| 风险 | 影响 | 应对策略 |
|------|------|----------|
| PDF 解析质量差 | 高 | 用 MinerU 专业解析，保留原始文本作为 fallback |
| 本地 LLM 速度慢 | 中 | 接受分钟级延迟；支持模型切换（7B/14B/32B） |
| 分类标准主观 | 中 | 分类体系可配置，Prompt 可迭代调优 |
| 向量维度不一致 | 低 | 记录 embedding_model 版本，重建索引时兼容 |
| 文献库膨胀 | 中 | 增量索引、异步重建、分层存储 |

---

## 10. 文件清单

| 文件 | 用途 | 行数 |
|------|------|------|
| `backend/cmd/server/main.go` | 程序入口 | ~50 |
| `backend/internal/config/config.go` | 配置管理 | ~30 |
| `backend/internal/ollama/client.go` | AI 桥接层 | ~180 |
| `backend/internal/api/handler.go` | HTTP API | ~250 |
| `frontend/index.html` | 前端界面 | ~280 |
| `README.md` | 项目说明 | ~150 |
| `docs/architecture.md` | 架构文档 | ~350 |
