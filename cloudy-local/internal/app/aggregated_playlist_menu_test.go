package app

import (
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/source/multi"
)

// TestAggregatedPlaylistImportExportMenu keeps JSON backup actions available on local playlists.
func TestAggregatedPlaylistImportExportMenu(t *testing.T) {
	oldBridge := multiBridge
	t.Cleanup(func() { multiBridge = oldBridge })
	multiBridge = multi.New()
	multiBridge.SetLocalPlaylistPath(filepath.Join(t.TempDir(), "aggregated.json"))

	a := newTestApp()
	local := multiBridge.LocalPlaylists()
	if len(local) == 0 {
		t.Fatal("expected default local playlist")
	}
	menu := a.playlistMenu(&local[0])
	var foundImport, foundExport bool
	for _, group := range menu {
		for _, action := range group {
			switch action.label {
			case "导入聚合歌单…":
				foundImport = action.do != nil
			case "导出聚合歌单…":
				foundExport = action.do != nil
			}
		}
	}
	if !foundImport || !foundExport {
		t.Fatalf("local playlist menu missing import/export actions: import=%t export=%t", foundImport, foundExport)
	}
}
