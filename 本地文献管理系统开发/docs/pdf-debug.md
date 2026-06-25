# PDF 解析问题诊断与解决方案（新架构）

## 新架构概述

从 MVP4 重构后，PDF 解析层完全替换为**独立的 Python HTTP 解析服务**，Go 后端不再直接解析 PDF，只通过 HTTP 调用解析服务。

### 架构变化

```
旧架构（已废弃）                      新架构
┌─────────────┐                      ┌──────────────────┐
│ Go 后端     │                      │ Go 后端          │
│ rsc.io/pdf  │ ──CID字体乱码──→    │ HTTP 客户端      │
│ 解析失败   │                      │ (mineru_client)  │
└─────────────┘                      └────────┬─────────┘
     ↓ fallback                          ↓ HTTP
┌─────────────┐                      ┌──────────────────┐
│ Python      │                      │ Python 解析服务    │
│ pdfplumber  │ ──效果不佳──→       │ PyMuPDF 高级提取  │
│  fallback  │                      │ 位置感知重排      │
└─────────────┘                      └────────┬─────────┘
                                          ↓ 质量差
                                     ┌──────────────────┐
                                     │ PaddleOCR 兜底   │
                                     │ 扫描件识别       │
                                     └──────────────────┘
```

## 核心改进

| 问题 | 旧方案 | 新方案 |
|------|--------|--------|
| CID 字体乱码 | rsc.io/pdf 完全失败 | PyMuPDF dict 模式带字形信息提取 |
| 双栏排版乱序 | 文本流交错 | 按 y/x 坐标重排阅读顺序 |
| 扫描件/图片 | 完全丢失 | OCR (PaddleOCR) 识别 |
| 文本质量检查 | 无 | 自动评估乱码比例，触发 OCR 兜底 |
| 分块策略 | 固定长度切分 | 按章节结构、段落边界语义分块 |

## 安装步骤

### 1. 安装 Python 依赖

```bash
# 必需：PyMuPDF（PDF 解析核心）
pip install pymupdf

# 可选：FastAPI + Uvicorn（解析服务 HTTP 接口）
pip install fastapi uvicorn

# 可选：PaddleOCR（扫描件 OCR 兜底，约 500MB 模型）
pip install paddlepaddle paddleocr
```

> **注意**：如果你不需要 OCR 兜底（PDF 都是文字版），只安装 `pymupdf` 即可。OCR 模型首次使用会自动下载，约 500MB。

### 2. 启动 PDF 解析服务

```bash
# 在项目根目录
python scripts/pdf_parser_server.py --server

# 预期输出：
# [PDF Parser Server] Starting on http://localhost:11500
```

服务默认监听 `http://localhost:11500`，可通过环境变量修改：
```bash
set PQ_PARSER_URL=http://localhost:11500
```

### 3. 启动 Go 后端

```bash
# 另一个终端窗口
./paper-quest-server.exe

# 预期输出：
# [PaperQuest] PDF parser service connected
# 或如果服务未启动：
# [WARN] PDF 解析服务未运行: ...
# [WARN] 请启动解析服务: cd scripts && python pdf_parser_server.py --server
```

## 测试解析服务

### 测试 1：服务连通性

```bash
# 测试解析服务健康
curl http://localhost:11500/health

# 预期：{"status":"ok","pymupdf":true,"fastapi":true}
```

### 测试 2：单文件解析

```bash
# 直接解析一个 PDF 文件测试
python scripts/pdf_parser_server.py "papers/你的论文.pdf"

# 输出 JSON 包含：title, abstract, sections, text, quality
```

### 测试 3：通过后端扫描

1. 启动解析服务：`python scripts/pdf_parser_server.py --server`
2. 启动后端：`./paper-quest-server.exe`
3. 浏览器打开前端，点击"扫描文献库"
4. 查看后端日志，确认解析质量：`[Parser] PyMuPDF quality: good` 或 `trying OCR fallback`

## 常见问题

### Q: 解析服务启动报错 `ModuleNotFoundError: No module named 'fitz'`

A: `fitz` 是 PyMuPDF 的导入名，安装命令是：
```bash
pip install pymupdf
```
不是 `pip install fitz`。

### Q: 解析服务启动报错 `ModuleNotFoundError: No module named 'fastapi'`

A: 如果没有安装 FastAPI，解析服务会退化为 CLI 模式。可以：
```bash
# 方案 A：安装 FastAPI 启动 HTTP 服务
pip install fastapi uvicorn

# 方案 B：不使用 HTTP 服务，每次解析用 CLI 模式（不推荐，因为后端需要 HTTP 接口）
python scripts/pdf_parser_server.py "papers/论文.pdf"
```

### Q: 后端日志显示 `PDF 解析服务未运行`

A: 检查：
1. 解析服务是否已启动：`python scripts/pdf_parser_server.py --server`
2. 端口是否被占用：`netstat -an | findstr 11500`
3. 防火墙是否阻止了 localhost 访问

### Q: 扫描后仍然乱码

A: 查看解析服务日志的 `quality` 字段：
- `good`：PyMuPDF 提取成功，文本质量正常
- `fair`：有一定乱码，但可用
- `ocr`：触发了 OCR 兜底，文本来自图像识别

如果 `quality` 是 `good` 但前端仍然乱码，可能是**前端编码问题**（确保前端 HTML 有 `<meta charset="UTF-8">`）。

如果 `quality` 是 `poor` 且没有触发 OCR，说明：
1. 该 PDF 可能是**加密/DRM 保护**的（知网某些下载文件）
2. 或者**PDF 结构严重损坏**

解决方案：用 PDF 阅读器打开后"打印为 PDF"重新保存，再尝试。

### Q: 解析服务占用内存/CPU 过高

A: OCR 模式会占用较多资源。如果文献都是文字版 PDF，可以：
1. 不安装 PaddleOCR（不装则不触发 OCR 兜底）
2. 或者只 OCR 前 10 页（已在代码中限制）

### Q: 如何验证解析质量是否提升？

A: 对比旧版和新版的同一篇 PDF：

```bash
# 旧版（已废弃）
python scripts/extract_pdf.py "论文.pdf" | head -c 500

# 新版
python scripts/pdf_parser_server.py "论文.pdf" | python -m json.tool | head -50
```

新版应能看到：
- 标题正确提取
- 中文字符正常显示（无 `\ufffd` 替换字符）
- 章节结构清晰（引言、方法、实验等）
- 双栏文本阅读顺序正确

## 分层解析策略（内部实现）

解析服务内部自动执行以下策略，无需用户干预：

```
输入 PDF
    ↓
[Layer 1] PyMuPDF 高级提取
  - 使用 dict 模式获取文本块位置
  - 按 (页码, y坐标, x坐标) 重排阅读顺序
  - 双栏排版自动处理
  - 检测标题层级（字号、加粗）
    ↓
质量评估：good / fair / poor
    ↓
  ├─ good → 直接输出
  ├─ fair → 输出（带警告）
  └─ poor → [Layer 2] OCR 兜底
              - 每页转为高分辨率图片
              - PaddleOCR 识别文字
              - 最多处理前 10 页
                ↓
              比较 PyMuPDF 和 OCR 结果
              取文本量更多的方案
                ↓
              输出（quality: ocr）
```

## 技术细节

### 双栏排版重排原理

PyMuPDF 的 `get_text("dict")` 返回每个文本块的边界框 `(x0, y0, x1, y1)`。排序策略：

```python
# 按阅读顺序排序：先页码，再 y 坐标（行），再 x 坐标（列）
blocks.sort(key=lambda b: (page_num, round(y0 / 20) * 20, x0))
```

- `round(y0 / 20) * 20`：将 y 坐标按 20 像素分组，同一行（即使微小偏差）归为一组
- `x0`：同一行内按 x 坐标排序，先左栏后右栏

### 章节结构识别

通过检测文本块的字号判断标题：
- 字号 > 12pt 或加粗 → 标记为 heading
- 连续 heading 之间的段落归为一个 section

### 质量评估标准

| 指标 | 阈值 | 说明 |
|------|------|------|
| 替换字符 (`\ufffd`) 比例 | > 5% = poor | 字体解码失败 |
| 控制字符比例 | > 1% = fair | 文本编码异常 |
| 中文字符比例 | < 5% + 文本 > 1000 = fair | 可能全英文或乱码 |
| 文本总长度 | < 200 = poor | 提取严重不足 |

## 联系与反馈

如果解析服务仍然无法正确处理你的 PDF，请提供：
1. PDF 文件（或前 3 页截图）
2. 解析服务日志：`python scripts/pdf_parser_server.py "论文.pdf" > output.json`
3. 后端错误日志
