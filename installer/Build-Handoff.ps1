param(
    [string]$Go = 'go.exe',
    [string]$OutputDirectory = (Join-Path $PSScriptRoot 'build'),
    [ValidatePattern('^\d+\.\d+\.\d+$')][string]$Version = '1.4.33',
    [ValidatePattern('^Cloudy-Multi-REQ\d+-Setup-x64\.msi$')][string]$PackageName = 'Cloudy-Multi-REQ033-Setup-x64.msi'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$out = (New-Item -ItemType Directory -Force -Path $OutputDirectory).FullName
$app = Join-Path $out 'Cloudy-Multi.exe'
$msi = Join-Path $out $PackageName
$oldArch = $env:GOARCH; $oldOS = $env:GOOS; $oldCGO = $env:CGO_ENABLED
Push-Location $root
try {
    $env:GOARCH = 'amd64'; $env:GOOS = 'windows'; $env:CGO_ENABLED = '0'
    $flags = '-H windowsgui -X netease-music-mygo/internal/distprofile.mode=installed -X netease-music-mygo/internal/app.qqCommentsExperiment=on -X netease-music-mygo/internal/app.qqSQExperiment=on'
    & $Go build -trimpath -buildvcs=false -ldflags $flags -o $app .
    if ($LASTEXITCODE -ne 0) { throw "Go build failed ($LASTEXITCODE)" }
    & (Join-Path $PSScriptRoot 'Build-Installer.ps1') -AppExe $app -Version $Version -OutputPath $msi -Documentation (Join-Path $root 'LICENSE')
} finally {
    Pop-Location
    $env:GOARCH = $oldArch; $env:GOOS = $oldOS; $env:CGO_ENABLED = $oldCGO
}
