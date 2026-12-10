<#
.SYNOPSIS
    一键测试并编译超轻量单文件「拾笺.exe」(Windows x64)
#>
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

Write-Host "==> 1/3 运行核心单元测试..." -ForegroundColor Cyan
go test -v ./internal/clipkeep/...

Write-Host "==> 2/3 编译轻量单文件 拾笺.exe (无黑框、裁剪调试符号)..." -ForegroundColor Cyan
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -ldflags="-H windowsgui -s -w" -trimpath -o ".\拾笺.exe" .

Write-Host "==> 3/3 构建完成！" -ForegroundColor Green
$file = Get-Item ".\拾笺.exe"
$sizeMB = [math]::Round($file.Length / 1MB, 2)
$hash = (Get-FileHash $file.FullName -Algorithm SHA256).Hash
Write-Host "    文件: $($file.FullName)"
Write-Host "    体积: $sizeMB MB ($($file.Length) bytes)"
Write-Host "    SHA256: $hash"
