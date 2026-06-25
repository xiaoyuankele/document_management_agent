@echo off
chcp 65001 >nul
title PaperQuest 一键启动
color 0A

echo ==========================================
echo   PaperQuest 本地文献检索系统 - 一键启动
echo   混合架构模式（线上 AI + 本地存储）
echo ==========================================
echo.

:: 1. 加载全局配置文件（config.env）
set CONFIG_FILE=%~dp0config.env
if exist "%CONFIG_FILE%" (
    echo [1/5] 加载配置文件: %CONFIG_FILE%
    for /f "usebackq tokens=1,2 delims==" %%a in ("%CONFIG_FILE%") do (
        set %%a=%%b
    )
    echo      配置文件已加载 ✓
) else (
    echo [1/5] 配置文件 config.env 不存在！
    echo      请复制 config.env.example 为 config.env，并填入你的 API Key
    echo      或运行: powershell -ExecutionPolicy Bypass -File scripts\setup_hybrid.ps1
    pause
    exit /b 1
)

:: 2. 检查数据库
echo [2/5] 检查 PostgreSQL 数据库...
docker ps --format "{{.Names}}" | findstr /I "paperquest-db" >nul
if %errorlevel% neq 0 (
    echo      数据库未运行，正在启动...
    docker start paperquest-db 2>nul
    if %errorlevel% neq 0 (
        echo      错误: 数据库容器不存在，请先创建:
        echo        docker run -d --name paperquest-db -p 5432:5432 -e POSTGRES_PASSWORD=paperquest ankane/pgvector
        pause
        exit /b 1
    )
    timeout /t 3 /nobreak >nul
) else (
    echo      数据库已运行 ✓
)

:: 3. 检查 AI 配置
echo [3/5] 检查 AI 服务配置...
if "%PQ_LLM_PROVIDER%"=="" (
    echo      [WARN] LLM 提供商未配置
)
if "%PQ_LLM_API_KEY%"=="" (
    echo      [WARN] LLM API Key 未配置
)
if "%PQ_EMBED_PROVIDER%"=="" (
    echo      [WARN] 嵌入提供商未配置
)
if "%PQ_EMBED_API_KEY%"=="" (
    echo      [WARN] 嵌入 API Key 未配置
)
echo      配置检查完成 ✓

:: 4. 启动 PDF 解析服务（独立窗口，低资源模式）
echo [4/5] 启动 PDF 解析服务（低资源模式: 10页限制, 无OCR）...
start "PDF Parser" cmd /c "cd /d %~dp0 && python scripts/pdf_parser_server.py --server && pause"
timeout /t 2 /nobreak >nul

:: 5. 启动 Go 后端
echo [5/5] 启动 PaperQuest 后端...
start "PaperQuest Server" cmd /c "cd /d %~dp0 && paper-quest-server.exe && pause"
timeout /t 2 /nobreak >nul

echo.
echo ==========================================
echo   所有服务已启动！
echo   - 前端: 用浏览器打开 frontend/index.html
echo   - 后端: http://localhost:8080
echo   - 解析服务: http://127.0.0.1:11500
echo ==========================================
echo.
echo 注意：Ollama 不再需要！线上 AI 已接管推理和嵌入。
echo.
echo 按任意键关闭此窗口（服务会继续在后台运行）
pause >nul
