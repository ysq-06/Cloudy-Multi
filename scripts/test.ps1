# 运行与源/搜索/歌手/移动核心相关的 Go 单元测试。
# 注意：./internal/app 的全量测试含软件光栅渲染与联网用例，耗时长且依赖网络，
# 这里只跑稳定的子集；如需全量请自行执行 go test ./...
$ErrorActionPreference = 'Stop'
$go = if ($env:GO_EXE) { $env:GO_EXE } else { 'go' }
$root = Split-Path -Parent $PSScriptRoot
Set-Location (Join-Path $root 'cloudy-local')

& $go test -count=1 ./internal/source/... ./internal/netease/... ./internal/music/... ./cmd/cloudy-mobile-core/...
if ($LASTEXITCODE -ne 0) { throw "核心包测试失败（exit $LASTEXITCODE）" }

& $go test -count=1 -run 'TestArtist|TestSearch|TestAggregatedPlaylist|TestQQ|TestPlaylist|TestQuality|TestOriginal|TestIsolatedCover|TestLegacyQQTrackArtistNameFallbackNavigation' ./internal/app
if ($LASTEXITCODE -ne 0) { throw "internal/app 子集测试失败（exit $LASTEXITCODE）" }
Write-Host 'OK: 全部通过'
