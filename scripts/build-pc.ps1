# 生成 PC 安装版可执行文件（固定 installed 链接参数 + mygo.Updater 签名更新配置）。
$ErrorActionPreference = 'Stop'
$go = if ($env:GO_EXE) { $env:GO_EXE } else { 'go' }
$root = Split-Path -Parent $PSScriptRoot
$cloudyDir = Join-Path $root 'cloudy-local'
$cfg = Get-Content -Raw -Encoding UTF8 (Join-Path $cloudyDir 'mygo.json') | ConvertFrom-Json
Set-Location $cloudyDir

$ver = $cfg.version
$updateRepo = $cfg.updates.github
$updateKey = $cfg.updates.publicKey
$updateFeed = if ($updateRepo) { "https://github.com/$updateRepo/releases/latest/download/update-windows-amd64.json" } else { '' }

$ldflags = '-H windowsgui -s -w ' +
    '-X netease-music-mygo/internal/distprofile.mode=installed ' +
    '-X netease-music-mygo/internal/app.qqCommentsExperiment=on ' +
    '-X netease-music-mygo/internal/app.qqSQExperiment=on ' +
    '-X github.com/egoist/mygo.production=1 ' +
    "-X github.com/egoist/mygo.packageName=$($cfg.name) " +
    "-X github.com/egoist/mygo.packageVersion=$ver " +
    "-X github.com/egoist/mygo.packageIdentifier=$($cfg.identifier)"

if ($updateFeed -and $updateKey) {
    $ldflags += " -X github.com/egoist/mygo.packageUpdateFeed=$updateFeed -X github.com/egoist/mygo.packageUpdateKey=$updateKey"
}

& $go build -ldflags $ldflags -o 'Cloudy-Multi.exe' .
if ($LASTEXITCODE -ne 0) { throw "go build 失败（exit $LASTEXITCODE）" }
Get-Item 'Cloudy-Multi.exe' | Select-Object FullName, Length, LastWriteTime
