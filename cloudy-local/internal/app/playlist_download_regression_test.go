package app

import (
	"netease-music-mygo/internal/download"
	"os"
	"path/filepath"
	"testing"
)

func TestAggPlaylistRecoverTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lists.json")
	s := &aggPlaylistStore{}
	s.SetPath(path)
	created, err := s.Create("", "keep")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Rename("", created.ID, "latest"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		loaded := &aggPlaylistStore{}
		loaded.SetPath(path)
		if got := loaded.List(""); len(got) != 2 || got[1].ID != created.ID {
			t.Fatalf("recovery %d: %+v", i, got)
		}
	}
}

func TestDeleteDownloadSameSongDifferentFiles(t *testing.T) {
	for _, batch := range []bool{false, true} {
		a := testDownloadApp(t)
		dir := a.settings.DownloadFolder
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		tr := namedSong(8, "test")
		one, two := filepath.Join(dir, "one.mp3"), filepath.Join(dir, "two.flac")
		for _, p := range []string{one, two} {
			if err := os.WriteFile(p, []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
			a.dl.items = append(a.dl.items, download.Item{Track: tr, Path: p})
		}
		tracks := a.downloadTracks()
		if batch {
			a.startDownloadBatch()
			a.clickBatch(tracks, 1, 0)
			if a.downloadBatchCount() != 1 || a.batchRowSelected(tracks[0]) {
				t.Fatal("selection leaked")
			}
			a.confirmDeleteSelectedDownloads()
		} else {
			a.confirmDeleteDownload(tracks[1])
		}
		a.deleteDownload()
		if len(a.dl.items) != 1 || a.dl.items[0].Path != one {
			t.Fatalf("batch=%t: %+v", batch, a.dl.items)
		}
		if _, err := os.Stat(one); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(two); !os.IsNotExist(err) {
			t.Fatalf("second file: %v", err)
		}
	}
}

func TestDownloadQueuePinSurvivesFailureAndRestart(t *testing.T) {
	a := testDownloadApp(t)
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	tr := namedSong(9, "pinned")
	pin := sourceQualityOption{SourceID: "qq", TrackID: "xyz", Level: "lossless", RawLevel: "flac"}
	other := namedSong(10, "running")
	a.dl.queue.running = &other
	a.startDownloadWithOption(tr, pin)
	a.startDownloadWithOption(tr, sourceQualityOption{SourceID: "wrong"})
	if a.dl.pinned[tr.Ref()] != pin {
		t.Fatal("duplicate changed pin")
	}
	a.dl.queue.running = nil
	job, ok := a.dl.queue.next()
	if !ok {
		t.Fatal("job missing")
	}
	a.dl.queue.fail(job, "failed")
	a.saveDownloadQueue()
	b := testDownloadApp(t)
	b.settings.path = a.settings.path
	b.restoreDownloadQueue()
	if b.dl.queue.retry() != 1 || b.dl.pinned[tr.Ref()] != pin {
		t.Fatalf("lost pin: %+v", b.dl.pinned)
	}
	b.dl.queue.clear()
	b.saveDownloadQueue()
	if len(b.dl.pinned) != 0 {
		t.Fatal("stale pin")
	}
}
