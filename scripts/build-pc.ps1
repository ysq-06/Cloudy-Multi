# 生成 PC 安装版可执行文件（固定 installed 链接参数）。
$ErrorActionPreference = 'Stop'
$go = if ($env:GO_EXE) { $env:GO_EXE } else { 'go' }
$root = Split-Path -Parent $PSScriptRoot
Set-Location (Join-Path $root 'cloudy-local')

$ldflags = '-H windowsgui -s -w ' +
    '-X netease-music-mygo/internal/distprofile.mode=installed ' +
    '-X netease-music-mygo/internal/app.qqCommentsExperiment=on ' +
    '-X netease-music-mygo/internal/app.qqSQExperiment=on'

& $go build -ldflags $ldflags -o 'Cloudy-Multi.exe' .
if ($LASTEXITCODE -ne 0) { throw "go build 失败（exit $LASTEXITCODE）" }
Get-Item 'Cloudy-Multi.exe' | Select-Object FullName, Length, LastWriteTime
