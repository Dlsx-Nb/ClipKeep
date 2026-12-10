@echo off
chcp 65001 >nul
cd /d "%~dp0"
set "VER=%~1"
if "%VER%"=="" set "VER=1.0.0"

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0build.ps1" -Release -Version "%VER%"
if errorlevel 1 (
    if "%CI%"=="" pause
    exit /b 1
)
if "%CI%"=="" pause
