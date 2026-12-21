# 生成 mygo.Updater 签名更新包与 update-windows-amd64.json 清单
param(
    [string]$Version = '',
    [string]$KeyFile = (Join-Path $HOME '.cloudy-multi-updater\mygo-update.key'),
    [string]$NotesFile = ''
)

$ErrorActionPreference = 'Stop'
$go = if ($env:GO_EXE) { $env:GO_EXE } else { 'go' }
$root = Split-Path -Parent $PSScriptRoot
$cloudyDir = Join-Path $root 'cloudy-local'
$cfg = Get-Content -Raw -Encoding UTF8 (Join-Path $cloudyDir 'mygo.json') | ConvertFrom-Json

if (-not $Version) {
    $Version = $cfg.version
}
if (-not $cfg.updates.github -or -not $cfg.updates.publicKey) {
    throw 'cloudy-local/mygo.json 缺少 updates.github 或 updates.publicKey'
}

$exe = Join-Path $cloudyDir 'Cloudy-Multi.exe'
$lic = Join-Path $cloudyDir 'LICENSE'
$ico = Join-Path $cloudyDir 'installer\Cloudy-Multi.ico'
if (-not (Test-Path $exe)) { throw "未找到 $exe，请先运行 scripts\build-pc.ps1" }

$outDir = Join-Path $cloudyDir 'installer\build'
$stage = Join-Path $outDir '_update_stage'
if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
New-Item -ItemType Directory -Path $stage -Force | Out-Null
try {
    Copy-Item -LiteralPath $exe -Destination (Join-Path $stage 'Cloudy-Multi.exe') -Force
    Copy-Item -LiteralPath $lic -Destination (Join-Path $stage 'LICENSE') -Force
    Copy-Item -LiteralPath $ico -Destination (Join-Path $stage 'Cloudy-Multi.ico') -Force

    Push-Location $cloudyDir
    try {
        $argsList = @(
            'run', './cmd/cloudy-update-sign',
            '-version', $Version,
            '-repo', $cfg.updates.github,
            '-target', 'windows-amd64',
            '-dir', $stage,
            '-entries', 'Cloudy-Multi.exe,LICENSE,Cloudy-Multi.ico',
            '-out', $outDir,
            '-pub', $cfg.updates.publicKey
        )
        if (-not $env:MYGO_UPDATER_PRIVATE_KEY) {
            $argsList += @('-key', $KeyFile)
        }
        if ($NotesFile) {
            $argsList += @('-notes', $NotesFile)
        }
        & $go @argsList
        if ($LASTEXITCODE -ne 0) { throw "签名失败（exit $LASTEXITCODE）" }
    } finally {
        Pop-Location
    }
} finally {
    if (Test-Path $stage) { Remove-Item -Recurse -Force $stage }
}
