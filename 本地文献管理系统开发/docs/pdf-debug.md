# 知网 PDF 解析失败诊断与修复

## 问题现象

扫描 `papers/` 目录中的知网 PDF 文件时，所有文件都索引失败。

## 根因分析

知网下载的学术 PDF 使用以下技术特性，导致基础解析库失效：

| 特性 | 影响 | 说明 |
|------|------|------|
| **CID 字体编码** | Go 提取为空 | 中文字体使用 CID 映射，rsc.io/pdf 无法解码 |
| **双栏排版** | 文本乱序 | 左右栏文本在 PDF 内部流中交错存储 |
| **图片公式** | 内容丢失 | MathType 公式或扫描图片无法提取 |
| **字体子集** | 字符缺失 | 嵌入字体只包含使用的字符子集 |

## 修复方案：Python 桥接

后端已内置 **Hybrid 混合解析器**（Go 优先 + Python fallback），当 Go 提取文本过少时自动降级到 Python 解析。需要安装 Python 依赖：

### 第一步：确认 Python 已安装

```bash
# Windows PowerShell 或 CMD
python --version
# 或
python3 --version
```

如果未安装，下载安装：https://www.python.org/downloads/windows/

### 第二步：安装 Python PDF 解析库

```bash
# 推荐：pdfplumber（对中文PDF支持较好）
pip install pdfplumber

# 备选：PyMuPDF（更快速，支持更多格式）
pip install pymupdf
```

### 第三步：验证 Python 脚本可用

```bash
# 在项目根目录下执行
python scripts/extract_pdf.py papers/你的某个PDF.pdf
```

如果输出类似以下内容，说明 Python 解析正常：
```json
{"title":"基于深度学习的桥梁健康监测","full_text":"...大量中文文本...","chunks":[...]}
```

如果输出 `"pdfplumber not installed"`，说明依赖未安装成功。

### 第四步：重启后端并重新扫描

```bash
# 关闭已运行的后端（Ctrl+C）
# 重新启动
./paper-quest-server.exe
```

打开浏览器 `http://localhost:8080`，点击**"扫描文献库"**重新索引。

## 后端日志诊断

启动后端时，控制台会输出详细的 PDF 解析日志：

```
[PDFParser] Go: 8 pages found
[PDFParser] Go extraction too short: 12 chars, fallback to Python
[PDFParser] Python fallback OK: 15432 chars, 8 chunks
```

或如果 Python 也失败：

```
[PDFParser] Go: 8 pages found
[PDFParser] Go extraction too short: 12 chars, fallback to Python
[PDFParser] Python fallback failed: python not found in PATH
```

**日志关键词说明：**

| 日志 | 含义 | 行动 |
|------|------|------|
| `Go: N pages found` | Go 解析器发现 N 页 | 正常 |
| `Go extraction too short` | Go 提取文本太少，触发 fallback | 正常，等 Python 处理 |
| `Python fallback OK` | Python 成功解析 | 正常 |
| `python not found` | 系统未安装 Python 或不在 PATH | 安装 Python |
| `pdfplumber not installed` | pdfplumber 库未安装 | `pip install pdfplumber` |
| `pymupdf not installed` | PyMuPDF 库未安装 | `pip install pymupdf` |
| `all extractors failed` | 两种解析器都失败 | 检查 PDF 是否为扫描图片（需要 OCR） |

## 前端错误信息

点击"扫描文献库"后，如果失败，前端会显示：

```
✅ 索引完成 | 共 12 篇 | 成功 0 篇 | 失败 12 篇
```

点击下方的**"失败详情"**可以看到每个文件的具体失败原因。

## 如果 Python 仍然失败

### 情况 A：PDF 是扫描图片（无文字层）

知网部分老旧 PDF 是扫描图片，文本无法提取。需要 OCR 工具：

```bash
pip install pdfplumber paddleocr
```

然后修改 `scripts/extract_pdf.py` 在提取前增加 OCR 步骤（需额外配置）。

### 情况 B：PDF 有密码保护

知网部分下载的 PDF 有轻微 DRM 保护，可用 qpdf 去除：

```bash
# 安装 qpdf（Windows 可用 chocolatey 或 scoop）
qpdf --decrypt input.pdf output.pdf
```

### 情况 C：PDF 文件损坏

用 PDF 阅读器打开确认文件是否正常。

## 临时手动方案

如果自动解析持续失败，可以手动提取文本放入索引：

1. 用 PDF 阅读器（如 Adobe Acrobat、福昕阅读器）打开 PDF
2. 复制全部文本，保存为 `.txt` 文件
3. 将 `.txt` 文件放入 `papers/` 目录
4. 修改后端代码，让解析器也支持 `.txt` 文件直接读取

（后续版本会原生支持 `.txt` 和 `.md` 文件作为文献输入）

## 检查清单

在提交 Issue 前，请确认：

- [ ] Python 已安装 (`python --version` 有输出)
- [ ] pdfplumber 已安装 (`pip list | findstr pdfplumber` 有输出)
- [ ] `scripts/extract_pdf.py` 文件存在
- [ ] 手动运行 Python 脚本能提取出文本
- [ ] 后端日志中有 `[PDFParser]` 相关输出
- [ ] PostgreSQL 数据库已运行且可连接
- [ ] Ollama 已运行且模型已加载

## 快速验证命令

```bash
# 验证 Python
python --version

# 验证 pdfplumber
python -c "import pdfplumber; print('pdfplumber OK')"

# 验证 PyMuPDF
python -c "import fitz; print('pymupdf OK')"

# 验证脚本
python scripts/extract_pdf.py papers/你的论文.pdf

# 验证后端日志
# 启动后端后，查看控制台输出的 [PDFParser] 日志行
```
