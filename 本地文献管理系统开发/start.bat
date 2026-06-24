@echo off
chcp 65001 >nul
echo ==========================================
echo   PaperQuest 本地文献智能检索系统
echo ==========================================
echo.

REM 检查 Ollama 是否运行
echo [1/3] 检查 Ollama 服务...
curl -s http://localhost:11434/api/tags >nul 2>&1
if %errorlevel% neq 0 (
    echo [!] Ollama 未运行，正在启动...
    start /b "" "%LOCALAPPDATA%\Programs\Ollama\ollama.exe" serve >nul 2>&1
    timeout /t 3 /nobreak >nul
) else (
    echo [OK] Ollama 服务正常
)

REM 检查 PostgreSQL 是否运行
echo [2/3] 检查 PostgreSQL 服务...
curl -s http://localhost:5433 >nul 2>&1
if %errorlevel% neq 0 (
    echo [!] PostgreSQL 未运行，请确保 Docker 容器已启动:
    echo     docker start paperquest-db
    pause
    exit /b 1
) else (
    echo [OK] PostgreSQL 服务正常
)

REM 启动后端服务
echo [3/3] 启动 PaperQuest 后端服务...
echo.
echo 服务启动后，请访问: http://localhost:8080
echo 按 Ctrl+C 停止服务
echo ==========================================
echo.

REM 设置环境变量并启动
set PQ_SERVER_ADDR=:8080
set PQ_OLLAMA_URL=http://localhost:11434
set PQ_EMBED_MODEL=nomic-embed-text
set PQ_LLM_MODEL=qwen2.5:7b
set PQ_PDF_DIR=./papers
set PQ_DB_HOST=localhost
set PQ_DB_PORT=5433
set PQ_DB_USER=paperquest
set PQ_DB_PASSWORD=paperquest
set PQ_DB_NAME=paperquest
set GIN_MODE=release

.\paper-quest-server.exe

pause
