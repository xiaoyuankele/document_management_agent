# Ollama 安装与模型配置指南

## 1. 安装 Ollama

### Windows（推荐方式）

1. 打开浏览器，访问 https://ollama.com/download
2. 下载 `OllamaSetup.exe`（约 1.3GB）
3. 双击运行安装程序，按向导完成安装
4. 安装完成后，打开一个新的终端窗口，验证：
   ```bash
   ollama --version
   ```
   应输出类似 `ollama version 0.5.1` 的版本信息

### macOS

```bash
brew install ollama
```

### Linux

```bash
curl -fsSL https://ollama.com/install.sh | sh
```

---

## 2. 启动 Ollama 服务

安装后 Ollama 通常会自动启动。验证服务状态：

```bash
# 检查 Ollama 服务是否在运行
curl http://localhost:11434/api/tags
```

如果返回 JSON 列表（包含已下载的模型），说明服务正常。

---

## 3. 拉取模型

PaperQuest 需要两种模型：

### 3.1 嵌入模型（必需）

用于将文本转换为向量，供语义检索使用。

```bash
ollama pull nomic-embed-text
```

- 大小：约 300MB
- 维度：768 维
- 用途：PDF 文本向量化、查询意图向量化

### 3.2 推理模型（必需，根据显卡选择）

用于深度推理、分类标注、匹配验证。

**推荐选项：**

| 模型 | 大小 | 显存需求 | 特点 | 适用场景 |
|------|------|----------|------|----------|
| `deepseek-r1:14b` | ~9GB | 10GB+ | 推理能力强，有思考过程 | 推荐，通用场景 |
| `qwen2.5:14b` | ~9GB | 10GB+ | 中文理解更好 | 中文文献为主 |
| `qwen2.5:7b` | ~5GB | 6GB+ | 轻量快速 | 显卡内存不足时 |
| `llama3.1:8b` | ~5GB | 6GB+ | 英文能力强 | 英文文献为主 |

**拉取命令示例：**

```bash
# 推荐：DeepSeek-R1 14B（推理能力强）
ollama pull deepseek-r1:14b

# 中文文献为主：Qwen 2.5 14B
ollama pull qwen2.5:14b

# 显卡内存不足（6-8GB）：Qwen 2.5 7B
ollama pull qwen2.5:7b
```

> 注意：如果显存不足，Ollama 会自动使用 CPU 推理，但速度会显著变慢（分钟级变成小时级）。

---

## 4. 验证模型

拉取完成后，测试模型是否正常工作：

```bash
# 测试嵌入模型
curl http://localhost:11434/api/embed -d '{
  "model": "nomic-embed-text",
  "input": ["深度学习在桥梁健康监测中的应用"]
}'

# 测试推理模型（简单问答）
curl http://localhost:11434/api/generate -d '{
  "model": "deepseek-r1:14b",
  "prompt": "请用一句话介绍你自己。",
  "stream": false
}'
```

---

## 5. 配置 PaperQuest 使用指定模型

如果拉取的模型名称与默认值不同，通过环境变量配置：

### Windows（PowerShell）

```powershell
$env:PQ_LLM_MODEL = "qwen2.5:14b"
$env:PQ_EMBED_MODEL = "nomic-embed-text"
$env:PQ_OLLAMA_URL = "http://localhost:11434"
```

### Windows（CMD）

```cmd
set PQ_LLM_MODEL=qwen2.5:14b
set PQ_EMBED_MODEL=nomic-embed-text
set PQ_OLLAMA_URL=http://localhost:11434
```

### 持久化设置（Windows 系统环境变量）

```powershell
setx PQ_LLM_MODEL "qwen2.5:14b"
setx PQ_EMBED_MODEL "nomic-embed-text"
```

设置后需要重新打开终端或重启电脑生效。

---

## 6. 常见问题

### Q: 拉取模型时速度很慢？
A: Ollama 模型默认从官方源下载。国内用户可以使用镜像：
```bash
# 设置环境变量后重试
setx OLLAMA_HOST "0.0.0.0"
# 或使用代理
```

### Q: 运行时报错 "model not found"？
A: 确认模型名称拼写正确，且已拉取完成：
```bash
ollama list
```

### Q: 推理速度非常慢（CPU 模式）？
A: 检查显存是否足够。Ollama 在 CPU 模式下推理速度约为 GPU 的 1/10-1/20。建议：
- 使用更小的模型（7B 代替 14B）
- 关闭其他占用显存的程序
- 考虑使用云端 API 作为备选（需修改代码）

### Q: Ollama 服务无法启动？
A: 检查端口 11434 是否被占用：
```bash
netstat -an | findstr 11434
```
如果被占用，修改 Ollama 监听端口：
```bash
setx OLLAMA_HOST "0.0.0.0:11435"
# 然后同步修改 PaperQuest 的 PQ_OLLAMA_URL
```

---

## 7. 模型切换指南

PaperQuest 支持随时切换推理模型，无需重新编译：

1. 拉取新模型：`ollama pull qwen2.5:7b`
2. 设置环境变量：`setx PQ_LLM_MODEL "qwen2.5:7b"`
3. 重启 PaperQuest 后端服务

系统会自动使用新模型进行推理。
