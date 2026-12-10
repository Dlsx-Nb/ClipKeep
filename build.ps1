<#
.SYNOPSIS
    拾笺（ClipKeep）自动化测试、编译与发行打包脚本 (Windows x64)

.EXAMPLE
    .\build.ps1
    仅测试并编译轻量单文件 .\拾笺.exe

.EXAMPLE
    .\build.ps1 -Release -Version 1.0.0
    测试、编译并输出完整发行包到 .\dist\（含 拾笺.exe、发行 ZIP 与 SHA256SUMS.txt）
#>
param(
    [string]$Version = "1.0.0",
    [switch]$Release,
    [switch]$SkipTest
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$AppExeName = "拾笺.exe"
$OutExe = if ($Release) { Join-Path $PSScriptRoot "dist\$AppExeName" } else { Join-Path $PSScriptRoot $AppExeName }

Write-Host "========================================" -ForegroundColor DarkCyan
Write-Host "  拾笺 ClipKeep 自动化打包工具 (v$Version)" -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor DarkCyan

# 1. 检查 Go 环境
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "未检测到 Go 编译器，请先安装 Go 1.22+：https://go.dev/dl/"
}

# 2. 运行单元测试
if (-not $SkipTest) {
    Write-Host "`n[1/4] 运行核心单元测试..." -ForegroundColor Cyan
    go test -v ./internal/clipkeep/...
    if ($LASTEXITCODE -ne 0) { throw "单元测试未通过，已中止打包。" }
} else {
    Write-Host "`n[1/4] 已跳过单元测试 (-SkipTest)" -ForegroundColor Yellow
}

# 3. 编译超轻量单文件 EXE
Write-Host "`n[2/4] 编译超轻量单文件 $AppExeName (CGO_ENABLED=0, 无黑框, 裁剪符号)..." -ForegroundColor Cyan
if ($Release) {
    New-Item -ItemType Directory -Force -Path (Join-Path $PSScriptRoot "dist") | Out-Null
}
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -ldflags="-H windowsgui -s -w" -trimpath -o $OutExe .
if ($LASTEXITCODE -ne 0) { throw "Go 编译失败。" }

$exeFile = Get-Item $OutExe
$sizeMB = [math]::Round($exeFile.Length / 1MB, 2)
$exeHash = (Get-FileHash $exeFile.FullName -Algorithm SHA256).Hash

Write-Host "    输出文件: $($exeFile.FullName)" -ForegroundColor Green
Write-Host "    文件体积: $sizeMB MB ($($exeFile.Length) bytes)" -ForegroundColor Green
Write-Host "    SHA256  : $exeHash" -ForegroundColor DarkGray

# 4. 发行模式：同步输出根目录副本、发行压缩包与 SHA256 校验清单
if ($Release) {
    Write-Host "`n[3/4] 生成发行压缩包与校验清单..." -ForegroundColor Cyan
    $distDir = Join-Path $PSScriptRoot "dist"
    $stageDir = Join-Path $distDir "ClipKeep-v$Version-windows-amd64"
    $zipPath = Join-Path $distDir "ClipKeep-v$Version-windows-amd64.zip"
    $sumPath = Join-Path $distDir "SHA256SUMS.txt"

    if (Test-Path $stageDir) { Remove-Item -Recurse -Force $stageDir }
    if (Test-Path $zipPath) { Remove-Item -Force $zipPath }
    New-Item -ItemType Directory -Force -Path $stageDir | Out-Null

    Copy-Item $exeFile.FullName (Join-Path $stageDir $AppExeName) -Force
    Copy-Item (Join-Path $PSScriptRoot "docs\使用说明书.md") (Join-Path $stageDir "使用说明书.md") -Force
    Copy-Item (Join-Path $PSScriptRoot "LICENSE") (Join-Path $stageDir "LICENSE") -Force

    Compress-Archive -Path "$stageDir\*" -DestinationPath $zipPath -CompressionLevel Optimal
    Remove-Item -Recurse -Force $stageDir

    # 同步更新根目录一份可直接双击体验的 拾笺.exe
    Copy-Item $exeFile.FullName (Join-Path $PSScriptRoot $AppExeName) -Force

    $zipFile = Get-Item $zipPath
    $zipHash = (Get-FileHash $zipFile.FullName -Algorithm SHA256).Hash
    @(
        "$exeHash  $AppExeName"
        "$zipHash  $($zipFile.Name)"
    ) | Set-Content -Path $sumPath -Encoding UTF8

    Write-Host "    发行压缩包: $($zipFile.FullName) ($([math]::Round($zipFile.Length / 1MB, 2)) MB)" -ForegroundColor Green
    Write-Host "    校验清单  : $sumPath" -ForegroundColor Green
}

Write-Host "`n[4/4] 全部自动化打包任务完成！" -ForegroundColor Green

