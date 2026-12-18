param(
  [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
if ([string]::IsNullOrWhiteSpace($OutDir)) {
  $OutDir = Join-Path $root "dist"
}
if (-not (Test-Path $OutDir)) {
  New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
}

$plugins = @(
  "cloudy-plugin-qq",
  "cloudy-plugin-kugou",
  "cloudy-plugin-bodian",
  "cloudy-plugin-bilibili",
  "cloudy-plugin-lx",
  "cloudy-plugin-fnos"
)

foreach ($name in $plugins) {
  $dir = Join-Path $root $name
  if (-not (Test-Path $dir)) {
    throw "Missing plugin directory: $dir"
  }
  $zipPath = Join-Path $OutDir "$name.zip"
  if (Test-Path $zipPath) {
    Remove-Item $zipPath -Force
  }
  $files = Get-ChildItem -Path $dir -File | Select-Object -ExpandProperty FullName
  Compress-Archive -Path $files -DestinationPath $zipPath -Force
  Write-Host "Packed $zipPath"
}
