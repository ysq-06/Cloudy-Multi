# 生成 PC 安装版可执行文件（固定 installed 链接参数 + mygo.Updater 签名更新配置）。
param([switch]$DisplayDiagnostic)
$ErrorActionPreference = 'Stop'
$go = if ($env:GO_EXE) { $env:GO_EXE } else { 'go' }
$root = Split-Path -Parent $PSScriptRoot
$cloudyDir = Join-Path $root 'cloudy-local'
$cfg = Get-Content -Raw -Encoding UTF8 (Join-Path $cloudyDir 'mygo.json') | ConvertFrom-Json
Set-Location $cloudyDir

$ver = $cfg.version
$output = 'Cloudy-Multi.exe'
if ($DisplayDiagnostic) {
    $ver = '1.20.2-rc.2'
    $dir = Join-Path $cloudyDir 'installer\build\display'
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    $output = Join-Path $dir 'Cloudy-Multi.exe'
}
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

if ($DisplayDiagnostic) {
    $ldflags += " -X netease-music-mygo/internal/app.appMultiVersion=$ver -X netease-music-mygo/internal/app.displayBuild=display-$ver"
}
$main = '.'
if ($DisplayDiagnostic) {
    # Keep the original icon/manifest and the release .syso intact. The RC
    # and 1.20.1 version strings have the same UTF-16 storage length.
    $src = Join-Path $cloudyDir 'rsrc_windows_amd64.syso'
    $stage = Join-Path $dir '_main'
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    $obj = Join-Path $stage 'display_windows_amd64.syso'
    $res = [IO.File]::ReadAllBytes($src)
    $oneByte = [Text.Encoding]::GetEncoding(28591)
    $raw = $oneByte.GetString($res)
    $old = $oneByte.GetString([Text.Encoding]::Unicode.GetBytes('1.20.1.2612'))
    $new = $oneByte.GetString([Text.Encoding]::Unicode.GetBytes($ver))
    $sig = $oneByte.GetString([byte[]](189,4,239,254,0,0,1,0))
    $at = $raw.IndexOf($sig,[StringComparison]::Ordinal)
    if ($at -lt 0 -or $raw.LastIndexOf($sig,[StringComparison]::Ordinal) -ne $at -or
        $old.Length -ne $new.Length -or [regex]::Matches($raw,[regex]::Escape($old)).Count -ne 2) {
        throw 'Unexpected version resource. Check the base .syso before building this RC.'
    }
    $res = $oneByte.GetBytes($raw.Replace($old,$new))
    foreach ($offset in @(8,16)) {
        [BitConverter]::GetBytes([uint32]0x00010014).CopyTo($res,($at+$offset))
        [BitConverter]::GetBytes([uint32]0x00020002).CopyTo($res,($at+$offset+4))
    }
    [IO.File]::WriteAllBytes($obj,$res)
    # Go does not overlay COFF resources when linking. Stage the same
    # main package with the diagnostic resource under the module root.
    Copy-Item -LiteralPath (Join-Path $cloudyDir 'main.go') -Destination $stage -Force
    $main = './installer/build/display/_main'
}
& $go build -ldflags $ldflags -o $output $main
if ($LASTEXITCODE -ne 0) { throw "go build 失败（exit $LASTEXITCODE）" }
Get-Item $output | Select-Object FullName, Length, LastWriteTime
if ($DisplayDiagnostic) {
    if ([Diagnostics.FileVersionInfo]::GetVersionInfo($output).ProductVersion -ne $ver) {
        throw 'Display RC version mismatch'
    }
    $iscc = Join-Path $env:LOCALAPPDATA 'Programs\Inno Setup 6\ISCC.exe'
    if (-not (Test-Path -LiteralPath $iscc)) { $iscc = 'ISCC.exe' }
    & $iscc '/DDisplayDiagnostic' (Join-Path $cloudyDir 'installer\Cloudy-Multi.iss')
    if ($LASTEXITCODE -ne 0) { throw "ISCC failed ($LASTEXITCODE)" }
}
