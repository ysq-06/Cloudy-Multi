# 交叉编译 Android 用的 libcloudycore.so（arm64-v8a / x86_64）。
# 必须 GOOS=linux CGO_ENABLED=0 -tags mobile；不要用 GOOS=android。
$ErrorActionPreference = 'Stop'
$go = if ($env:GO_EXE) { $env:GO_EXE } else { 'go' }
$root = Split-Path -Parent $PSScriptRoot
Set-Location (Join-Path $root 'cloudy-local')

$targets = @(
    @{ Arch = 'arm64'; Abi = 'arm64-v8a' },
    @{ Arch = 'amd64'; Abi = 'x86_64' }
)
$saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
try {
    $env:GOOS = 'linux'
    $env:CGO_ENABLED = '0'
    foreach ($t in $targets) {
        $outDir = Join-Path $root ("cloudy-android\app\src\main\jniLibs\" + $t.Abi)
        New-Item -ItemType Directory -Path $outDir -Force | Out-Null
        $env:GOARCH = $t.Arch
        & $go build -tags mobile -ldflags '-s -w' -o (Join-Path $outDir 'libcloudycore.so') ./cmd/cloudy-mobile-core
        if ($LASTEXITCODE -ne 0) { throw "编译 $($t.Abi) 失败（exit $LASTEXITCODE）" }
        Get-Item (Join-Path $outDir 'libcloudycore.so') | Select-Object FullName, Length, LastWriteTime
    }
}
finally {
    $env:GOOS = $saved.GOOS; $env:GOARCH = $saved.GOARCH; $env:CGO_ENABLED = $saved.CGO_ENABLED
}
