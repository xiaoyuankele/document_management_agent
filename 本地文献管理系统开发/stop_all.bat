@echo off
chcp 65001 >nul
title PaperQuest 一键关闭
color 0C

echo ==========================================
echo   PaperQuest 本地文献检索系统 - 一键关闭
echo ==========================================
echo.

echo [1/3] 关闭 PaperQuest 后端...
taskkill /FI "WINDOWTITLE eq PaperQuest Server" /F >nul 2>nul
taskkill /FI "IMAGENAME eq paper-quest-server.exe" /F >nul 2>nul
echo       已关闭 ✓

echo [2/3] 关闭 PDF 解析服务...
taskkill /FI "WINDOWTITLE eq PDF Parser" /F >nul 2>nul
taskkill /FI "IMAGENAME eq python.exe" /FI "WINDOWTITLE eq PDF Parser*" /F >nul 2>nul
echo       已关闭 ✓

echo [3/3] 注意：数据库和 Ollama 保持运行（不影响系统性能）
echo       如需关闭数据库: docker stop paperquest-db
echo       如需关闭 Ollama: 任务栏右键退出
echo.
echo ==========================================
echo   核心服务已关闭
echo ==========================================
pause
