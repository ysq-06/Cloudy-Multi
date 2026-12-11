param(
    [Parameter(Mandatory)][string]$OutputPath,
    [ValidatePattern('^Cloudy-Multi-REQ\d+-Source$')][string]$ArchiveRoot = 'Cloudy-Multi-REQ035-Source'
)
$ErrorActionPreference = 'Stop'
$destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputPath)
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
Push-Location (Split-Path $PSScriptRoot -Parent)
try {
    $paths = @(git -c core.quotePath=false ls-files --cached --others --exclude-standard)
    if ($LASTEXITCODE -ne 0) { throw "git ls-files failed ($LASTEXITCODE)" }
    $files = @($paths | Where-Object {
        ($_ -match '^(internal|icon|resources|scripts|mcp)/' -or
        $_ -match '^installer/[^/]+\.(ps1|md)$' -or
        $_ -match '^(main\.go|go\.(mod|sum)|mygo\.json|README\.md|LICENSE|RELEASING\.md|bun\.lock|package\.json)$') -and
        $_ -notmatch '(?i)(\.(exe|msi|zip)$|(^|/)(\.env|qq-cookie|session\.json|settings\.json)(/|$))' -and
        (Test-Path -LiteralPath $_ -PathType Leaf)
    } | Sort-Object -Unique)
    foreach ($required in @('LICENSE', 'go.mod', 'main.go', 'installer/Build-Handoff.ps1', 'internal/distprofile/profile.go', 'internal/source/qq/cookie.go')) {
        if ($required -notin $files) { throw "Missing source file: $required" }
    }
    $zip = [IO.Compression.ZipFile]::Open($destination, [IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($file in $files) {
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, (Resolve-Path -LiteralPath $file).Path, "$ArchiveRoot/$file", [IO.Compression.CompressionLevel]::Optimal)
        }
    } finally { $zip.Dispose() }
    Get-Item -LiteralPath $destination
} finally { Pop-Location }
