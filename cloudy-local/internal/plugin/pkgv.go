package plugin

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxPKGVEntries    = 10000
	maxPKGVVerLen     = 32
	maxPKGVNameLen    = 4096
	maxExtractBytes   = 512 * 1024 * 1024 // 512 MiB cap for safety
	texHeaderProbeLen = 256
)

// ScenePkgMedia describes the extracted playable media asset from a Wallpaper Engine PKGV package.
type ScenePkgMedia struct {
	Kind      string // "video" | "image" | "none"
	Path      string // cached extracted file path
	EntryName string // entry path inside the pkg
	Ext       string // ".mp4" | ".png" | ".jpg"
	Width     int
	Height    int
}

type pkgvEntry struct {
	name   string
	offset uint64
	size   uint64
}

func readPKGVIndex(f *os.File, fileSize int64) (string, []pkgvEntry, uint64, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", nil, 0, err
	}
	var verLen uint32
	if err := binary.Read(f, binary.LittleEndian, &verLen); err != nil {
		return "", nil, 0, err
	}
	if verLen == 0 || verLen > maxPKGVVerLen {
		return "", nil, 0, fmt.Errorf("invalid pkgv version length %d", verLen)
	}
	verBuf := make([]byte, verLen)
	if _, err := io.ReadFull(f, verBuf); err != nil {
		return "", nil, 0, err
	}
	ver := string(verBuf)
	if !pkgvHeaderRegexp.MatchString(ver) {
		return "", nil, 0, fmt.Errorf("unsupported pkgv signature %q", ver)
	}
	var count uint32
	if err := binary.Read(f, binary.LittleEndian, &count); err != nil {
		return "", nil, 0, err
	}
	if count > maxPKGVEntries {
		return "", nil, 0, fmt.Errorf("too many pkgv entries: %d", count)
	}
	entries := make([]pkgvEntry, 0, count)
	for i := uint32(0); i < count; i++ {
		var nameLen uint32
		if err := binary.Read(f, binary.LittleEndian, &nameLen); err != nil {
			return "", nil, 0, err
		}
		if nameLen == 0 || nameLen > maxPKGVNameLen {
			return "", nil, 0, fmt.Errorf("invalid pkgv entry name length %d", nameLen)
		}
		nameBuf := make([]byte, nameLen)
		if _, err := io.ReadFull(f, nameBuf); err != nil {
			return "", nil, 0, err
		}
		var off, sz uint32
		if err := binary.Read(f, binary.LittleEndian, &off); err != nil {
			return "", nil, 0, err
		}
		if err := binary.Read(f, binary.LittleEndian, &sz); err != nil {
			return "", nil, 0, err
		}
		entries = append(entries, pkgvEntry{
			name:   string(nameBuf),
			offset: uint64(off),
			size:   uint64(sz),
		})
	}
	dataBase, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", nil, 0, err
	}
	if dataBase < 0 {
		return "", nil, 0, errors.New("negative pkgv data base offset")
	}
	base := uint64(dataBase)
	valid := make([]pkgvEntry, 0, len(entries))
	for _, e := range entries {
		if fileSize >= 0 && (base+e.offset > uint64(fileSize) || base+e.offset+e.size > uint64(fileSize) || base+e.offset+e.size < base) {
			continue
		}
		valid = append(valid, e)
	}
	return ver, valid, base, nil
}

type texPayloadInfo struct {
	kind       string // "video" | "image"
	ext        string // ".mp4" | ".png" | ".jpg"
	relStart   uint64
	payloadLen uint64
	width      int
	height     int
}

// inspectTEXHeader inspects a Wallpaper Engine TEXV0005 container header for raw embedded MP4/PNG/JPEG payloads.
func inspectTEXHeader(hdr []byte, entrySize uint64) (texPayloadInfo, bool) {
	if len(hdr) < 40 || !bytes.HasPrefix(hdr, []byte("TEXV")) {
		return texPayloadInfo{}, false
	}
	w, h := 0, 0
	// Standard TEXV0005\0 + TEXI0001\0 (18 bytes): format(4), flags(4), texW(4), texH(4), imgW(4), imgH(4)
	if bytes.HasPrefix(hdr, []byte("TEXV0005\x00TEXI0001\x00")) && len(hdr) >= 42 {
		w = int(binary.LittleEndian.Uint32(hdr[26:30]))
		h = int(binary.LittleEndian.Uint32(hdr[30:34]))
		if w <= 0 || w > 16384 || h <= 0 || h > 16384 {
			w, h = 0, 0
		}
	}

	// Scan for raw embedded MP4 ("ftyp" box starting 4 bytes earlier), PNG, or JPEG after the TEXB header.
	searchStart := 32
	if idx := bytes.Index(hdr, []byte("TEXB")); idx >= 0 && idx+16 < len(hdr) {
		searchStart = idx + 16
	}
	if searchStart >= len(hdr) {
		return texPayloadInfo{}, false
	}
	sub := hdr[searchStart:]

	// 1. Embedded MP4 (ftyp box)
	if ftypRel := bytes.Index(sub, []byte("ftyp")); ftypRel >= 4 {
		mp4Rel := uint64(searchStart + ftypRel - 4)
		if mp4Rel < entrySize {
			pLen := entrySize - mp4Rel
			if ftypRel >= 8 {
				declared := uint64(binary.LittleEndian.Uint32(hdr[searchStart+ftypRel-8 : searchStart+ftypRel-4]))
				if declared > 32 && declared <= pLen {
					pLen = declared
				}
			}
			return texPayloadInfo{
				kind:       "video",
				ext:        ".mp4",
				relStart:   mp4Rel,
				payloadLen: pLen,
				width:      w,
				height:     h,
			}, true
		}
	}

	// 2. Embedded PNG
	if pngRel := bytes.Index(sub, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}); pngRel >= 0 {
		rel := uint64(searchStart + pngRel)
		if rel < entrySize {
			pLen := entrySize - rel
			if pngRel >= 4 {
				declared := uint64(binary.LittleEndian.Uint32(hdr[searchStart+pngRel-4 : searchStart+pngRel]))
				if declared > 32 && declared <= pLen {
					pLen = declared
				}
			}
			return texPayloadInfo{
				kind:       "image",
				ext:        ".png",
				relStart:   rel,
				payloadLen: pLen,
				width:      w,
				height:     h,
			}, true
		}
	}

	// 3. Embedded JPEG (FF D8 FF)
	if jpgRel := bytes.Index(sub, []byte{0xFF, 0xD8, 0xFF}); jpgRel >= 0 {
		rel := uint64(searchStart + jpgRel)
		if rel < entrySize {
			pLen := entrySize - rel
			if jpgRel >= 4 {
				declared := uint64(binary.LittleEndian.Uint32(hdr[searchStart+jpgRel-4 : searchStart+jpgRel-4+4]))
				if declared > 32 && declared <= pLen {
					pLen = declared
				}
			}
			return texPayloadInfo{
				kind:       "image",
				ext:        ".jpg",
				relStart:   rel,
				payloadLen: pLen,
				width:      w,
				height:     h,
			}, true
		}
	}

	return texPayloadInfo{}, false
}

func isCandidateSceneTex(name string) bool {
	low := strings.ToLower(name)
	if !strings.HasSuffix(low, ".tex") {
		return false
	}
	if strings.Contains(low, "/masks/") || strings.Contains(low, "/particle/") || strings.Contains(low, "/presets/") {
		return false
	}
	return true
}

func scoreSceneImageCandidate(name string, info texPayloadInfo, size uint64) (int, bool) {
	w, h := info.width, info.height
	if w > 0 && h > 0 {
		// Reject tiny sprites/icons (e.g. 158x264 postcard) and extreme strip cutouts (e.g. 3883x527 rock).
		if w < 640 || h < 360 {
			return 0, false
		}
		aspect := float64(w) / float64(h)
		if aspect < 0.5 || aspect > 3.0 {
			return 0, false
		}
	}
	low := strings.ToLower(name)
	score := 100
	if strings.Contains(low, "bg") || strings.Contains(low, "background") || strings.Contains(low, "fondo") || strings.Contains(low, "wallpaper") || strings.Contains(low, "base") {
		score += 40
	}
	for _, bad := range []string{"_fg", "foreground", "overlay", "mask", "shadow", "glow", "spark", "trail", "cursor", "preset"} {
		if strings.Contains(low, bad) {
			score -= 60
		}
	}
	if w >= 1280 && h >= 720 {
		score += 25
	}
	// Tie-break gently by byte size (bounded so huge cutouts don't outrank clean bg).
	score += int(min(size/(512*1024), 20))
	return score, true
}

func findBestSceneMedia(f *os.File, fileSize int64) (pkgvEntry, texPayloadInfo, uint64, bool, error) {
	_, entries, dataBase, err := readPKGVIndex(f, fileSize)
	if err != nil {
		return pkgvEntry{}, texPayloadInfo{}, 0, false, err
	}
	var cands []pkgvEntry
	for _, e := range entries {
		if isCandidateSceneTex(e.name) && e.size >= 128 && e.size <= maxExtractBytes {
			cands = append(cands, e)
		}
	}
	slices.SortFunc(cands, func(a, b pkgvEntry) int {
		if a.size != b.size {
			if b.size > a.size {
				return 1
			}
			return -1
		}
		return strings.Compare(a.name, b.name)
	})

	var bestEntry pkgvEntry
	var bestInfo texPayloadInfo
	bestScore := -1_000_000
	found := false
	var hdrBuf [texHeaderProbeLen]byte

	// Prefer embedded video over embedded image; among images score full backgrounds highest
	// and skip tiny sprites / strip cutouts so we fall back cleanly to preview.gif instead.
	for _, e := range cands {
		toRead := min(uint64(len(hdrBuf)), e.size)
		if _, err := f.Seek(int64(dataBase+e.offset), io.SeekStart); err != nil {
			continue
		}
		n, err := io.ReadFull(f, hdrBuf[:toRead])
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			continue
		}
		info, ok := inspectTEXHeader(hdrBuf[:n], e.size)
		if !ok {
			continue
		}
		if info.kind == "video" {
			return e, info, dataBase, true, nil
		}
		score, usable := scoreSceneImageCandidate(e.name, info, e.size)
		if !usable {
			continue
		}
		if !found || score > bestScore {
			bestEntry = e
			bestInfo = info
			bestScore = score
			found = true
		}
	}
	return bestEntry, bestInfo, dataBase, found, nil
}

// ProbeScenePkgMediaKind quickly inspects a PKGV scene.pkg index and candidate .tex headers
// without extracting any files.
func ProbeScenePkgMediaKind(pkgPath string) (kind, entryName string, width, height int) {
	f, err := os.Open(pkgPath)
	if err != nil {
		return "none", "", 0, 0
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return "none", "", 0, 0
	}
	entry, info, _, ok, err := findBestSceneMedia(f, fi.Size())
	if err != nil || !ok {
		return "none", "", 0, 0
	}
	return info.kind, entry.name, info.width, info.height
}

// ExtractScenePkgMedia extracts the best raw embedded video (MP4) or image (PNG/JPEG)
// from a Wallpaper Engine PKGV scene.pkg into cacheDir.
func ExtractScenePkgMedia(pkgPath, cacheDir string) (ScenePkgMedia, error) {
	if strings.TrimSpace(cacheDir) == "" {
		return ScenePkgMedia{}, errors.New("cacheDir is required")
	}
	f, err := os.Open(pkgPath)
	if err != nil {
		return ScenePkgMedia{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return ScenePkgMedia{}, fmt.Errorf("invalid scene package %q", pkgPath)
	}
	entry, info, dataBase, ok, err := findBestSceneMedia(f, fi.Size())
	if err != nil {
		return ScenePkgMedia{}, err
	}
	if !ok {
		return ScenePkgMedia{Kind: "none"}, nil
	}
	if info.payloadLen == 0 || info.payloadLen > maxExtractBytes {
		return ScenePkgMedia{}, fmt.Errorf("extracted media size %d out of bounds", info.payloadLen)
	}

	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return ScenePkgMedia{}, err
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d|%s", pkgPath, fi.Size(), fi.ModTime().UnixNano(), entry.name)))
	tag := hex.EncodeToString(sum[:8])
	dirID := sanitizeCacheStem(filepath.Base(filepath.Dir(pkgPath)))
	outPath := filepath.Join(cacheDir, dirID+"-"+tag+info.ext)

	if existing, err := os.Stat(outPath); err == nil && !existing.IsDir() && uint64(existing.Size()) == info.payloadLen {
		return ScenePkgMedia{
			Kind:      info.kind,
			Path:      outPath,
			EntryName: entry.name,
			Ext:       info.ext,
			Width:     info.width,
			Height:    info.height,
		}, nil
	}

	if _, err := f.Seek(int64(dataBase+entry.offset+info.relStart), io.SeekStart); err != nil {
		return ScenePkgMedia{}, err
	}
	tmp, err := os.CreateTemp(cacheDir, ".pkgv-extract-*")
	if err != nil {
		return ScenePkgMedia{}, err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	written, err := io.CopyN(tmp, f, int64(info.payloadLen))
	if err != nil || uint64(written) != info.payloadLen {
		cleanupTmp()
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return ScenePkgMedia{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return ScenePkgMedia{}, err
	}
	_ = os.Remove(outPath)
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return ScenePkgMedia{}, err
	}

	return ScenePkgMedia{
		Kind:      info.kind,
		Path:      outPath,
		EntryName: entry.name,
		Ext:       info.ext,
		Width:     info.width,
		Height:    info.height,
	}, nil
}

func sanitizeCacheStem(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "scene"
	}
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}
