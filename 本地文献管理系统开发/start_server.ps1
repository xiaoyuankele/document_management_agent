# PaperQuest 启动脚本（PowerShell，自动加载 config.env）
# 正确解析环境变量，支持值中包含等号、空格

$ErrorActionPreference = "Stop"

# 1. 加载 config.env（如果存在）
$ConfigFile = Join-Path $PSScriptRoot "config.env"
if (Test-Path $ConfigFile) {
    Write-Host "[1/4] 加载配置文件: $ConfigFile" -ForegroundColor Cyan
    $envCount = 0
    foreach ($line in Get-Content $ConfigFile -Encoding UTF8) {
        # 跳过空行和注释
        if ($line -match '^\s*$' -or $line -match '^\s*#') { continue }
        # 匹配 KEY=VALUE（支持值中有多余的等号）
        if ($line -match '^\s*([^#\s][^=]*)\s*=\s*(.*)\s*$') {
            $key = $matches[1].Trim()
            $val = $matches[2].Trim()
            [Environment]::SetEnvironmentVariable($key, $val, "Process")
            $envCount++
        }
    }
    Write-Host "      已加载 $envCount 个环境变量 ✓" -ForegroundColor Green
} else {
    Write-Host "[1/4] 警告: 配置文件 config.env 不存在" -ForegroundColor Yellow
    Write-Host "      请复制 config.env.example 为 config.env，填入你的 API Key" -ForegroundColor Yellow
    Write-Host "      或运行: powershell -ExecutionPolicy Bypass -File scripts\setup_hybrid.ps1" -ForegroundColor Yellow
    Read-Host "按 Enter 退出"
    exit 1
}

# 2. 检查数据库
Write-Host "[2/4] 检查 PostgreSQL 数据库..." -ForegroundColor Cyan
$dockerCheck = docker ps --format "{{.Names}}" | Select-String -Pattern "paperquest-db" -Quiet
if (-not $dockerCheck) {
    Write-Host "      数据库未运行，正在启动..." -ForegroundColor Yellow
    docker start paperquest-db 2>$null | Out-Null
    if ($LASTEXITCODE -ne 0) {
        Write-Host "      错误: 数据库容器不存在，请先创建:" -ForegroundColor Red
        Write-Host "        docker run -d --name paperquest-db -p 5432:5432 -e POSTGRES_PASSWORD=paperquest ankane/pgvector" -ForegroundColor Red
        Read-Host "按 Enter 退出"
        exit 1
    }
    Start-Sleep -Seconds 3
} else {
    Write-Host "      数据库已运行 ✓" -ForegroundColor Green
}

# 3. 检查 AI 配置（不强制依赖 Ollama）
Write-Host "[3/4] 检查 AI 服务配置..." -ForegroundColor Cyan
$llmProvider = $env:PQ_LLM_PROVIDER
$llmKey = $env:PQ_LLM_API_KEY
$embedProvider = $env:PQ_EMBED_PROVIDER
$embedKey = $env:PQ_EMBED_API_KEY

if ($llmProvider -and $llmKey) {
    Write-Host "      LLM:  $llmProvider ✓" -ForegroundColor Green
} else {
    Write-Host "      LLM:  未配置线上 API，将回退到本地 Ollama" -ForegroundColor Yellow
}

if ($embedProvider -and $embedKey) {
    Write-Host "      Embed: $embedProvider ✓" -ForegroundColor Green
} else {
    Write-Host "      Embed: 未配置线上 API，将回退到本地 Ollama" -ForegroundColor Yellow
}

# 4. 启动 PDF 解析服务（后台）
Write-Host "[4/4] 启动 PDF 解析服务..." -ForegroundColor Cyan
$parserDir = Join-Path $PSScriptRoot "scripts"
$parserCmd = "python `"$parserDir\pdf_parser_server.py`" --server"
Start-Process powershell -ArgumentList "-NoExit", "-Command", $parserCmd -WindowStyle Normal
Start-Sleep -Seconds 2

# 5. 启动 Go 后端
Write-Host "[5/5] 启动 PaperQuest 后端..." -ForegroundColor Cyan
$exePath = Join-Path $PSScriptRoot "paper-quest-server.exe"
Start-Process powershell -ArgumentList "-NoExit", "-Command", "& `"$exePath`"" -WindowStyle Normal

Write-Host ""
Write-Host "==========================================" -ForegroundColor Green
Write-Host "  PaperQuest 已启动！" -ForegroundColor Green
Write-Host "==========================================" -ForegroundColor Green
Write-Host "  - 前端: 用浏览器打开 frontend\index.html" -ForegroundColor Cyan
Write-Host "  - 后端: http://localhost:8080" -ForegroundColor Cyan
Write-Host "  - 解析服务: http://127.0.0.1:11500" -ForegroundColor Cyan
Write-Host "==========================================" -ForegroundColor Green
Write-Host ""
Write-Host "两个新窗口已打开（PDF 解析服务 + Go 后端）" -ForegroundColor Green
Write-Host "按 Enter 关闭此窗口（服务会继续运行）" -ForegroundColor Gray
Read-Host
