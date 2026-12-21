package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxMuteSceneJSONBytes = 32 * 1024 * 1024
	maxMuteWalkDepth      = 128
	maxMuteWalkNodes      = 250000
	mutedPkgCacheVersion  = "1"
)

// forceSceneAudioSilent walks scene.json recursively and forces every audio object
// (matching Mineradio-paused's visitSceneAudioObjects) to startsilent=true and volume=0.
func forceSceneAudioSilent(node any, depth int, visited *int, count *int) error {
	if node == nil || depth > maxMuteWalkDepth {
		return nil
	}
	*visited++
	if *visited > maxMuteWalkNodes {
		return errors.New("scene.json too complex to mute safely")
	}
	switch v := node.(type) {
	case map[string]any:
		if snd, ok := v["sound"]; ok {
			switch snd.(type) {
			case string, []any:
				v["startsilent"] = true
				v["volume"] = 0
				*count++
			}
		}
		for _, child := range v {
			if err := forceSceneAudioSilent(child, depth+1, visited, count); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range v {
			if err := forceSceneAudioSilent(child, depth+1, visited, count); err != nil {
				return err
			}
		}
	}
	return nil
}

// PrepareMutedScenePkg returns a cached copy of a PKGV scene.pkg whose embedded
// scene.json has all audio objects patched to startsilent=true and volume=0
// (padded with trailing spaces so the PKGV index offsets remain byte-identical).
// If the package has no audio objects or cannot be patched in place safely, it
// returns the original pkgPath and count=0 without error.
func PrepareMutedScenePkg(pkgPath, cacheDir string) (outPath string, mutedCount int, err error) {
	if strings.TrimSpace(cacheDir) == "" {
		return pkgPath, 0, nil
	}
	f, err := os.Open(pkgPath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return "", 0, fmt.Errorf("invalid scene package %q", pkgPath)
	}
	_, entries, dataBase, err := readPKGVIndex(f, fi.Size())
	if err != nil {
		return pkgPath, 0, nil
	}
	var sceneEntry *pkgvEntry
	for i := range entries {
		norm := strings.ToLower(strings.ReplaceAll(entries[i].name, "\\", "/"))
		if norm == "scene.json" {
			sceneEntry = &entries[i]
			break
		}
	}
	if sceneEntry == nil || sceneEntry.size == 0 || sceneEntry.size > maxMuteSceneJSONBytes {
		return pkgPath, 0, nil
	}
	if _, err := f.Seek(int64(dataBase+sceneEntry.offset), io.SeekStart); err != nil {
		return "", 0, err
	}
	rawScene := make([]byte, sceneEntry.size)
	if _, err := io.ReadFull(f, rawScene); err != nil {
		return "", 0, err
	}
	trimmed := bytes.TrimPrefix(rawScene, []byte{0xEF, 0xBB, 0xBF})
	var parsed map[string]any
	if err := json.Unmarshal(trimmed, &parsed); err != nil || parsed == nil {
		return pkgPath, 0, nil
	}
	visited, count := 0, 0
	if err := forceSceneAudioSilent(parsed, 0, &visited, &count); err != nil {
		return pkgPath, 0, nil
	}
	if count == 0 {
		return pkgPath, 0, nil
	}
	compact, err := json.Marshal(parsed)
	if err != nil {
		return pkgPath, 0, nil
	}
	if uint64(len(compact)) > sceneEntry.size {
		// Cannot pad in place without rewriting PKGV offsets; fall back to runtime applyProperties mute.
		return pkgPath, 0, nil
	}
	patched := bytes.Repeat([]byte{' '}, int(sceneEntry.size))
	copy(patched, compact)

	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("v%s|%s|%d|%d", mutedPkgCacheVersion, pkgPath, fi.Size(), fi.ModTime().UnixNano())))
	stem := sanitizeCacheStem(filepath.Base(filepath.Dir(pkgPath)))
	cached := filepath.Join(cacheDir, stem+"-muted-"+hex.EncodeToString(sum[:8])+".pkg")

	if existing, err := os.Stat(cached); err == nil && !existing.IsDir() && existing.Size() == fi.Size() {
		return cached, count, nil
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(cacheDir, ".pkgv-muted-*")
	if err != nil {
		return "", 0, err
	}
	tmpPath := tmp.Name()
	fail := func(e error) (string, int, error) {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", 0, e
	}
	sceneStart := int64(dataBase + sceneEntry.offset)
	sceneLen := int64(sceneEntry.size)

	// 1. Copy everything before scene.json.
	if _, err := io.CopyN(tmp, f, sceneStart); err != nil {
		return fail(err)
	}
	// 2. Write silent patched scene.json (exact same length).
	if _, err := tmp.Write(patched); err != nil {
		return fail(err)
	}
	// 3. Skip original scene.json and stream the remainder untouched.
	if _, err := f.Seek(sceneLen, io.SeekCurrent); err != nil {
		return fail(err)
	}
	if _, err := io.Copy(tmp, f); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	_ = os.Remove(cached)
	if err := os.Rename(tmpPath, cached); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	return cached, count, nil
}
