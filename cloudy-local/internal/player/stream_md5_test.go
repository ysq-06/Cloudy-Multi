package player

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func md5HexOf(b []byte) string {
	sum := md5.Sum(b)
	return hex.EncodeToString(sum[:])
}

func waitDownloadDone(t *testing.T, dl *download) error {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	dl.mu.Lock()
	defer dl.mu.Unlock()
	for !dl.done {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for download completion")
		}
		dl.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		dl.mu.Lock()
	}
	return dl.err
}

func setupTestCDNServers(t *testing.T, hosts ...*httptest.Server) []string {
	t.Helper()
	oldHosts := cdnCandidateHosts
	oldMatch := matchCDNHost
	addrs := make([]string, len(hosts))
	for i, s := range hosts {
		u, err := url.Parse(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		addrs[i] = u.Host
	}
	cdnCandidateHosts = addrs
	matchCDNHost = func(host string) bool {
		for _, a := range addrs {
			if strings.EqualFold(host, a) {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() {
		cdnCandidateHosts = oldHosts
		matchCDNHost = oldMatch
	})
	return addrs
}

func TestDownloadMD5BadNodeSwitchesToGoodNodeAndKeepsFile(t *testing.T) {
	goodBytes := []byte("valid-flac-payload-from-good-cdn-node-1234567890")
	badBytes := []byte("corrupt-zeroed-cdn-copy-from-m701-1234567890abcd")
	wantMD5 := md5HexOf(goodBytes)

	var badHits, goodHits atomic.Int32
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(badBytes)
	}))
	defer badSrv.Close()
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goodHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(goodBytes)
	}))
	defer goodSrv.Close()

	// Candidate order puts goodSrv before badSrv (matching m804 before m701).
	setupTestCDNServers(t, goodSrv, badSrv)

	dir := t.TempDir()
	part, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		t.Fatal(err)
	}
	var keptPath string
	keep := func(p string, n int64) (string, bool) {
		dst := filepath.Join(dir, "kept.flac")
		if err := os.Rename(p, dst); err != nil {
			return p, false
		}
		keptPath = dst
		return dst, true
	}

	dl := startDownloadMD5(badSrv.URL+"/song.flac", nil, int64(len(goodBytes)), wantMD5, part, keep, nil)
	if err := waitDownloadDone(t, dl); err != nil {
		t.Fatalf("download failed: %v", err)
	}
	dl.Close()

	if badHits.Load() != 1 || goodHits.Load() != 1 {
		t.Fatalf("hits bad=%d good=%d, want 1 and 1", badHits.Load(), goodHits.Load())
	}
	got, err := os.ReadFile(keptPath)
	if err != nil {
		t.Fatalf("read kept file: %v", err)
	}
	if string(got) != string(goodBytes) {
		t.Fatalf("kept bytes mismatch: %q", got)
	}
}

func TestDownloadMD5AllCorruptFailsWithoutKeepingFile(t *testing.T) {
	goodBytes := []byte("expected-good-audio-bytes")
	badBytes := []byte("corrupt-audio-bytes-12345")
	wantMD5 := md5HexOf(goodBytes)

	bad1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(badBytes)
	}))
	defer bad1.Close()
	bad2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(badBytes)
	}))
	defer bad2.Close()

	setupTestCDNServers(t, bad2, bad1)

	dir := t.TempDir()
	part, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		t.Fatal(err)
	}
	partPath := part.Name()
	keptCalled := false
	keep := func(p string, n int64) (string, bool) {
		keptCalled = true
		return p, true
	}

	dl := startDownloadMD5(bad1.URL+"/song.flac", nil, int64(len(badBytes)), wantMD5, part, keep, nil)
	err = waitDownloadDone(t, dl)
	if !errors.Is(err, errStreamCorrupt) {
		t.Fatalf("want errStreamCorrupt, got %v", err)
	}
	dl.Close()
	if keptCalled {
		t.Fatal("keep must not be called when all nodes are corrupt")
	}
	if _, statErr := os.Stat(partPath); !os.IsNotExist(statErr) {
		t.Fatalf("temp part file %s should be removed, err=%v", partPath, statErr)
	}
}

func TestDownloadMD5HTTP502SwitchesToGoodNode(t *testing.T) {
	goodBytes := []byte("good-audio-after-http-502")
	wantMD5 := md5HexOf(goodBytes)

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer errSrv.Close()
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(goodBytes)
	}))
	defer goodSrv.Close()

	setupTestCDNServers(t, goodSrv, errSrv)

	dl := startDownloadMD5(errSrv.URL+"/track.flac", nil, int64(len(goodBytes)), wantMD5, nil, nil, nil)
	if err := waitDownloadDone(t, dl); err != nil {
		t.Fatalf("download after 502 failed: %v", err)
	}
	dl.mu.Lock()
	got := string(dl.data[:dl.n])
	dl.mu.Unlock()
	dl.Close()
	if got != string(goodBytes) {
		t.Fatalf("got %q, want %q", got, string(goodBytes))
	}
}
