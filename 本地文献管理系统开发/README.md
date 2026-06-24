# PaperQuest - 本地文献智能检索系统

## 项目概述

PaperQuest 是一个**面向本地文献库的深度学习型检索系统**。不同于传统的关键词搜索，它允许你**用自然语言描述一段研究内容**（如"一个基于深度学习的桥梁健康监测工程实例，使用了CNN和LSTM模型"），系统经过数分钟的深度推理后，从文献库中**分门别类地精确检索**出对应的文献出处。

核心特点：
- **描述式检索**：不需要知道论文标题或关键词，用研究内容描述即可
- **分类归档**：结果按「工程实例 / 算法方法 / 理论推导 / 技术方案」分类展示
- **深度思考**：接受分钟级延迟，换取更高的检索精度
- **完全本地**：所有数据、模型、推理均在本地完成，零 API 费用，零隐私泄露

---

## 技术栈

| 层级 | 技术 | 说明 |
|------|------|------|
| 后端 | Go 1.23 + Gin | 高性能 HTTP 服务 |
| 前端 | 原生 HTML/JS | 零依赖，浏览器直接打开 |
| 嵌入模型 | Ollama + nomic-embed-text | 文本向量化（本地运行） |
| 推理模型 | Ollama + deepseek-r1:14b / qwen2.5:14b | 深度推理与分类（本地运行） |
| 向量数据库 | PostgreSQL + pgvector (MVP2) | 语义检索存储 |
| PDF 解析 | Python + MinerU (MVP2) | 学术 PDF 结构化提取 |

---

## 目录结构

```
.
├── backend/              # Go 后端
│   ├── cmd/server/       # 入口 main.go
│   ├── internal/
│   │   ├── api/          # HTTP 路由与处理器
│   │   ├── config/       # 环境配置
│   │   └── ollama/       # Ollama HTTP 桥接客户端
│   └── go.mod
├── frontend/
│   └── index.html        # 前端界面
├── papers/               # 文献库目录（放置 PDF 文件）
├── scripts/
│   └── extract_pdf.py    # Python PDF 解析桥接脚本
├── docs/
│   ├── architecture.md   # 架构设计文档
│   ├── setup.md          # 环境搭建指南
│   └── pdf-debug.md      # 知网 PDF 诊断修复指南
├── tools/                # 开发工具（Go 便携版等）
└── paper-quest-server.exe # 编译后的后端可执行文件
```

---

## 快速开始（MVP 联通测试版）

### 第一步：安装 Ollama（必需）

Ollama 是本地运行 AI 模型的基础设施。**由于安装包较大（~1.3GB），请手动下载安装：**

1. 下载 Ollama Windows 安装程序：https://ollama.com/download
2. 双击安装，按向导完成
3. 打开终端，验证安装：
   ```bash
   ollama --version
   ```

### 第二步：安装 Python 依赖（必需 - 中文 PDF 解析）

知网下载的学术 PDF 使用 CID 字体和双栏排版，Go 原生解析器无法提取文本。需要安装 Python 桥接：

```bash
# 1. 确认 Python 已安装（3.8+）
python --version

# 2. 安装 pdfplumber（对中文 PDF 支持较好）
pip install pdfplumber

# 3. 验证（可选：也安装 PyMuPDF 作为备选）
pip install pymupdf
```

**为什么必需？** 详见 `docs/pdf-debug.md`。

### 第三步：拉取基础模型（必需）

```bash
# 嵌入模型（~300MB，用于文本向量化）
ollama pull nomic-embed-text

# 推理模型（~9GB，用于深度思考与分类，根据显卡选择）
# 选项 A：DeepSeek-R1 14B（推荐，推理能力强）
ollama pull deepseek-r1:14b

# 选项 B：Qwen 2.5 14B（中文表现更好）
ollama pull qwen2.5:14b
```

> 如果显卡内存不足（< 8GB），可以先用轻量模型测试：
> ```bash
> ollama pull qwen2.5:7b
> ```
> 然后在配置中修改模型名称。

### 第四步：启动后端服务

```bash
# 直接运行已编译的可执行文件
./paper-quest-server.exe

# 或重新编译（需要 Go 环境）
cd backend
go build -o ../paper-quest-server.exe ./cmd/server
```

服务默认监听 `:8080`，输出如下即表示成功：
```
[PaperQuest] starting server on :8080
[PaperQuest] Ollama endpoint: http://localhost:11434
```

### 第五步：打开前端

直接用浏览器打开 `frontend/index.html` 文件，或访问 http://localhost:8080

---

## 配置（环境变量）

| 变量名 | 默认值 | 说明 |
|--------|--------|------|
| `PQ_SERVER_ADDR` | `:8080` | 后端监听地址 |
| `PQ_OLLAMA_URL` | `http://localhost:11434` | Ollama API 地址 |
| `PQ_EMBED_MODEL` | `nomic-embed-text` | 嵌入模型名称 |
| `PQ_LLM_MODEL` | `deepseek-r1:14b` | 推理模型名称 |
| `PQ_PDF_DIR` | `./papers` | 文献库目录 |

**Windows 设置示例：**
```powershell
setx PQ_LLM_MODEL "qwen2.5:14b"
setx PQ_PDF_DIR "E:\\我的文献库"
```

---

## MVP 阶段功能

当前版本为 **最小可行产品（MVP）**，已实现以下端到端联通能力：

| 功能 | 状态 | 说明 |
|------|------|------|
| 后端 HTTP 服务 | ✅ | Gin 框架，REST API |
| Ollama 健康检查 | ✅ | 启动时自动检测 |
| 嵌入模型调用 | ✅ | 文本 → 向量（768维） |
| 推理模型调用 | ✅ | 描述 → 分类推理 |
| 前端查询界面 | ✅ | 输入描述，展示结果 |
| 文献索引 | ⏳ | MVP2：PDF 解析 + 向量存储 |
| 语义检索 | ⏳ | MVP2：向量相似度搜索 |
| 多 Agent 分类 | ⏳ | MVP3：深度推理 + 交叉验证 |

---

## 开发路线图

### MVP 1（当前）：联通测试 ✅
- 目标：证明「Go 后端 ↔ Ollama 本地模型 ↔ 前端」链路通畅
- 技术：HTTP 桥接、简单 Prompt 推理、模拟结果

### MVP 2：批量索引 + 语义检索
- 目标：支持批量 PDF 上传，建立向量索引
- 技术：Python MinerU 解析、PostgreSQL pgvector、语义相似度搜索

### MVP 3：深度查询 + 多 Agent 分类
- 目标：描述式查询，多路召回，分类归档
- 技术：Query 解析 Agent、检索 Agent、分类 Agent、验证 Agent

### MVP 4：知识图谱 + 引用网络
- 目标：文献关联分析、引用网络可视化
- 技术：实体抽取、图数据库、关系推理

---

## 许可证

MIT
