# PaperQuest 混合架构配置向导
# 帮助你选择线上 AI 服务，解决本地内存不足问题

Write-Host "=========================================="
Write-Host "  PaperQuest 混合架构配置向导"
Write-Host "=========================================="
Write-Host ""
Write-Host "当前问题：本地 Ollama 模型占用 ~10GB 内存，导致系统卡死。"
Write-Host "解决方案：LLM 推理和文本嵌入搬到线上 API，本地只保留存储。"
Write-Host ""

$choices = @(
    "1. 推荐方案：DeepSeek (LLM) + Jina AI (嵌入) — 免费额度多，中文好，国内直连"
    "2. 智谱 AI (LLM + 嵌入) — GLM-4-Flash 免费，embedding 免费额度多"
    "3. 阿里通义千问 (LLM + 嵌入) — DashScope 免费额度多"
    "4. 继续使用本地 Ollama（不配置线上 API）"
)

foreach ($c in $choices) {
    Write-Host $c -ForegroundColor Cyan
}
Write-Host ""

$choice = Read-Host "选择方案 (1/2/3/4)"

$envVars = @()

switch ($choice) {
    "1" {
        Write-Host ""
        Write-Host "--- DeepSeek + Jina AI 方案 ---"
        Write-Host ""
        Write-Host "获取 DeepSeek API Key:"
        Write-Host "  1. 访问 https://platform.deepseek.com"
        Write-Host "  2. 注册/登录 → API Keys → 创建新密钥"
        Write-Host ""
        Write-Host "获取 Jina AI API Key:"
        Write-Host "  1. 访问 https://jina.ai/embeddings"
        Write-Host "  2. 点击 'Get API Token' → 复制 token"
        Write-Host ""
        
        $dsKey = Read-Host "输入 DeepSeek API Key (sk-...)"
        $jinaKey = Read-Host "输入 Jina AI API Key (jina_...)"
        
        if ($dsKey -and $jinaKey) {
            $envVars = @(
                "PQ_LLM_PROVIDER=deepseek",
                "PQ_LLM_API_KEY=$dsKey",
                "PQ_LLM_MODEL_API=deepseek-chat",
                "PQ_EMBED_PROVIDER=jina",
                "PQ_EMBED_API_KEY=$jinaKey",
                "PQ_EMBED_MODEL_API=jina-embeddings-v2-base-zh"
            )
        } else {
            Write-Host "API Key 不能为空，跳过配置。" -ForegroundColor Yellow
        }
    }
    "2" {
        Write-Host ""
        Write-Host "--- 智谱 AI 方案 ---"
        Write-Host ""
        Write-Host "获取智谱 API Key:"
        Write-Host "  1. 访问 https://open.bigmodel.cn"
        Write-Host "  2. 注册/登录 → 个人中心 → API Keys"
        Write-Host ""
        
        $zgKey = Read-Host "输入 智谱 API Key"
        
        if ($zgKey) {
            $envVars = @(
                "PQ_LLM_PROVIDER=zhipu",
                "PQ_LLM_API_KEY=$zgKey",
                "PQ_LLM_MODEL_API=glm-4-flash",
                "PQ_EMBED_PROVIDER=zhipu",
                "PQ_EMBED_API_KEY=$zgKey",
                "PQ_EMBED_MODEL_API=embedding-3"
            )
        } else {
            Write-Host "API Key 不能为空，跳过配置。" -ForegroundColor Yellow
        }
    }
    "3" {
        Write-Host ""
        Write-Host "--- 阿里通义千问方案 ---"
        Write-Host ""
        Write-Host "获取 DashScope API Key:"
        Write-Host "  1. 访问 https://dashscope.aliyun.com"
        Write-Host "  2. 注册/登录 → 总览 → API-KEY"
        Write-Host ""
        
        $tyKey = Read-Host "输入 DashScope API Key"
        
        if ($tyKey) {
            $envVars = @(
                "PQ_LLM_PROVIDER=tongyi",
                "PQ_LLM_API_KEY=$tyKey",
                "PQ_LLM_MODEL_API=qwen-turbo",
                "PQ_EMBED_PROVIDER=tongyi",
                "PQ_EMBED_API_KEY=$tyKey",
                "PQ_EMBED_MODEL_API=text-embedding-v3"
            )
        } else {
            Write-Host "API Key 不能为空，跳过配置。" -ForegroundColor Yellow
        }
    }
    "4" {
        Write-Host ""
        Write-Host "继续使用本地 Ollama。"
        Write-Host "注意：请确保内存足够，或只保留 qwen2.5:7b 模型。"
        Write-Host ""
        Write-Host "删除冗余模型：ollama rm deepseek-r1:8b"
    }
    default {
        Write-Host "无效选择，退出。" -ForegroundColor Red
        exit 1
    }
}

if ($envVars.Count -gt 0) {
    Write-Host ""
    Write-Host "配置完成！以下是环境变量：" -ForegroundColor Green
    Write-Host ""
    foreach ($v in $envVars) {
        Write-Host "  $v"
    }
    Write-Host ""
    Write-Host "使用方式（二选一）：" -ForegroundColor Cyan
    Write-Host ""
    Write-Host "  方式 A: 当前会话临时生效"
    Write-Host "    复制上面变量，在 PowerShell 中执行："
    foreach ($v in $envVars) {
        Write-Host "    `$env:$v"
    }
    Write-Host ""
    Write-Host "  方式 B: 永久写入系统环境变量（推荐）"
    Write-Host "    运行 sysdm.cpl → 高级 → 环境变量 → 新建变量"
    Write-Host ""
    Write-Host "  方式 C: 创建 .env 文件（仅限本项目）"
    $envPath = Join-Path $PSScriptRoot ".env"
    $envVars | Out-File -FilePath $envPath -Encoding UTF8
    Write-Host "    已保存到: $envPath"
    Write-Host "    启动时加载: Get-Content .env | ForEach-Object { Invoke-Expression `"`$env:`$_`" }"
    Write-Host ""
}

Write-Host "启动命令："
Write-Host "  1. 启动数据库: docker start paperquest-db"
Write-Host "  2. 启动解析服务: python scripts/pdf_parser_server.py --server"
Write-Host "  3. 启动后端: .\paper-quest-server.exe"
Write-Host ""
Write-Host "或双击 start_all.bat 一键启动"
Write-Host ""
Write-Host "=========================================="
Write-Host ""
Read-Host "按 Enter 退出"
