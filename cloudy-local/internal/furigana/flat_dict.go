package furigana

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/ikawaha/kagome-dict/dict"
	"github.com/ikawaha/kagome/v2/tokenizer"
)

const (
	flatDictMagic      = "FURI\x01\x00\x00\x00"
	flatDictHeaderSize = 144
	flatDictSecCount   = 10
	flatDictMaxUnkLen  = 1024
	flatMaxCost        = 1<<31 - 1
)

const (
	secDA = iota
	secDup
	secMorphs
	secUnkMorphs
	secConn
	secCharCat
	secClasses
	secReadingOffs
	secUnkReadingOffs
	secReadings
)

const (
	tokDummy uint8 = iota
	tokKnown
	tokUnknown
)

type furiganaToken struct {
	surface string
	reading string
	dummy   bool
}

type furiganaEngine interface {
	tokenize(text string) []furiganaToken
	close() error
}

type kagomeEngine struct {
	tok *tokenizer.Tokenizer
}

func (k kagomeEngine) tokenize(text string) []furiganaToken {
	tokens := k.tok.Tokenize(text)
	out := make([]furiganaToken, 0, len(tokens))
	for _, tok := range tokens {
		reading := ""
		if tok.Class != tokenizer.DUMMY {
			if r, ok := tok.Reading(); ok {
				reading = r
			}
		}
		out = append(out, furiganaToken{
			surface: tok.Surface,
			reading: reading,
			dummy:   tok.Class == tokenizer.DUMMY,
		})
	}
	return out
}

func (k kagomeEngine) close() error { return nil }

func flatDictPath(srcPath string) string {
	ext := filepath.Ext(srcPath)
	if ext == "" {
		return srcPath + ".furi"
	}
	return strings.TrimSuffix(srcPath, ext) + ".furi"
}

type flatSection struct {
	off  uint32
	size uint32
}

// flatDict is a pointer-free, read-only memory-mapped Japanese morphological
// dictionary storing only what furigana extraction needs (DA trie, morph costs,
// connection table, char categories, unknown word rules, and deduplicated
// UTF-8 readings). Zero dictionary objects reside on the Go heap.
type flatDict struct {
	mf          *mappedFile
	data        []byte
	connRow     uint32
	connCol     uint32
	daLen       uint32
	morphLen    uint32
	unkMorphLen uint32
	charCatLen  uint32
	classLen    uint32
	dupLen      uint32
	secs        [flatDictSecCount]flatSection
}

func openFlatOrCompile(srcPath string) (furiganaEngine, error) {
	flatPath := flatDictPath(srcPath)
	if fd, err := openFlatDict(flatPath, srcPath); err == nil {
		return fd, nil
	}
	if err := compileFlatDict(srcPath, flatPath); err == nil {
		// Reclaim the temporary ~88 MB kagome heap immediately after the
		// one-time offline conversion finishes.
		go func() {
			runtime.GC()
			debug.FreeOSMemory()
		}()
		if fd, openErr := openFlatDict(flatPath, srcPath); openErr == nil {
			return fd, nil
		}
	}
	// Fallback (e.g. read-only dictionary directory): load kagome directly.
	tok, err := openKagomeTokenizer(srcPath)
	if err != nil {
		return nil, err
	}
	return kagomeEngine{tok: tok}, nil
}

func openKagomeTokenizer(path string) (*tokenizer.Tokenizer, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	d, err := dict.Load(&zr.Reader, true)
	if err != nil {
		return nil, err
	}
	return tokenizer.New(d, tokenizer.OmitBosEos())
}

func compileFlatDict(srcPath, dstPath string) error {
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	zr, err := zip.OpenReader(srcPath)
	if err != nil {
		return err
	}
	d, err := dict.Load(&zr.Reader, true)
	_ = zr.Close()
	if err != nil {
		return err
	}
	data, err := encodeFlatDict(d, srcInfo.Size(), srcInfo.ModTime().UnixNano())
	d = nil //nolint:ineffassign
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tf, err := os.CreateTemp(filepath.Dir(dstPath), ".furi-*.tmp")
	if err != nil {
		return err
	}
	tmp := tf.Name()
	if _, err := tf.Write(data); err != nil {
		_ = tf.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := tf.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func encodeFlatDict(d *dict.Dict, srcSize, srcModNano int64) ([]byte, error) {
	if d == nil {
		return nil, errors.New("furigana: nil dict")
	}
	if d.Connection.Row <= 0 || d.Connection.Col <= 0 {
		return nil, errors.New("furigana: empty connection table")
	}
	if len(d.CharCategory) == 0 || len(d.InvokeList) == 0 || len(d.GroupList) == 0 {
		return nil, errors.New("furigana: missing char definitions")
	}

	// 1. Double-array trie: [Base int32, Check int32]
	daBuf := make([]byte, len(d.Index.Da)*8)
	for i, e := range d.Index.Da {
		binary.LittleEndian.PutUint32(daBuf[i*8:], uint32(e.Base))
		binary.LittleEndian.PutUint32(daBuf[i*8+4:], uint32(e.Check))
	}

	// 2. Sorted dup table: [Key int32, Extra int32]
	dupKeys := make([]int32, 0, len(d.Index.Dup))
	for k := range d.Index.Dup {
		dupKeys = append(dupKeys, k)
	}
	sort.Slice(dupKeys, func(i, j int) bool { return dupKeys[i] < dupKeys[j] })
	dupBuf := make([]byte, len(dupKeys)*8)
	for i, k := range dupKeys {
		binary.LittleEndian.PutUint32(dupBuf[i*8:], uint32(k))
		binary.LittleEndian.PutUint32(dupBuf[i*8+4:], uint32(d.Index.Dup[k]))
	}

	// 3. Known morphs: [LeftID int16, RightID int16, Weight int16]
	morphBuf := make([]byte, len(d.Morphs)*6)
	for i, m := range d.Morphs {
		binary.LittleEndian.PutUint16(morphBuf[i*6:], uint16(m.LeftID))
		binary.LittleEndian.PutUint16(morphBuf[i*6+2:], uint16(m.RightID))
		binary.LittleEndian.PutUint16(morphBuf[i*6+4:], uint16(m.Weight))
	}

	// 4. Unknown morphs
	unkMorphBuf := make([]byte, len(d.UnkDict.Morphs)*6)
	for i, m := range d.UnkDict.Morphs {
		binary.LittleEndian.PutUint16(unkMorphBuf[i*6:], uint16(m.LeftID))
		binary.LittleEndian.PutUint16(unkMorphBuf[i*6+2:], uint16(m.RightID))
		binary.LittleEndian.PutUint16(unkMorphBuf[i*6+4:], uint16(m.Weight))
	}

	// 5. Connection matrix (already transposed in kagome: Row*col + row)
	connBuf := make([]byte, len(d.Connection.Vec)*2)
	for i, v := range d.Connection.Vec {
		binary.LittleEndian.PutUint16(connBuf[i*2:], uint16(v))
	}

	// 6. Character categories
	charCatBuf := append([]byte(nil), d.CharCategory...)

	// 7. Class flags & unknown dict range: [invoke byte, group byte, unkID int32, unkDup int32]
	classCount := max(len(d.InvokeList), len(d.GroupList))
	classBuf := make([]byte, classCount*10)
	for i := range classCount {
		var inv, grp byte
		if i < len(d.InvokeList) && d.InvokeList[i] {
			inv = 1
		}
		if i < len(d.GroupList) && d.GroupList[i] {
			grp = 1
		}
		unkID := int32(-1)
		var unkDup int32
		if id, ok := d.UnkDict.Index[int32(i)]; ok {
			unkID = id
			unkDup = d.UnkDict.IndexDup[int32(i)]
		}
		off := i * 10
		classBuf[off] = inv
		classBuf[off+1] = grp
		binary.LittleEndian.PutUint32(classBuf[off+2:], uint32(unkID))
		binary.LittleEndian.PutUint32(classBuf[off+6:], uint32(unkDup))
	}

	// 8–10. Deduplicated UTF-8 null-terminated reading pool (offset 0 = empty).
	var readPool bytes.Buffer
	readPool.WriteByte(0)
	readOffMap := make(map[string]uint32, len(d.Morphs)/2)
	internReading := func(s string) uint32 {
		if s == "" || s == "*" {
			return 0
		}
		if off, ok := readOffMap[s]; ok {
			return off
		}
		off := uint32(readPool.Len())
		readPool.WriteString(s)
		readPool.WriteByte(0)
		readOffMap[s] = off
		return off
	}

	readOffBuf := make([]byte, len(d.Morphs)*4)
	if rIdx, ok := d.ContentsMeta[dict.ReadingIndex]; ok && rIdx >= 0 {
		for i := range d.Morphs {
			idx := int(rIdx)
			if i < len(d.POSTable.POSs) {
				pos := d.POSTable.POSs[i]
				if idx < len(pos) {
					pid := int(pos[idx])
					if pid >= 0 && pid < len(d.POSTable.NameList) {
						binary.LittleEndian.PutUint32(readOffBuf[i*4:], internReading(d.POSTable.NameList[pid]))
					}
					continue
				}
				idx -= len(pos)
			}
			if i < len(d.Contents) && idx < len(d.Contents[i]) {
				binary.LittleEndian.PutUint32(readOffBuf[i*4:], internReading(d.Contents[i][idx]))
			}
		}
	}

	unkReadOffBuf := make([]byte, len(d.UnkDict.Morphs)*4)
	if rIdx, ok := d.UnkDict.ContentsMeta[dict.ReadingIndex]; ok && rIdx >= 0 {
		idx := int(rIdx)
		for i := range d.UnkDict.Morphs {
			if i < len(d.UnkDict.Contents) && idx < len(d.UnkDict.Contents[i]) {
				binary.LittleEndian.PutUint32(unkReadOffBuf[i*4:], internReading(d.UnkDict.Contents[i][idx]))
			}
		}
	}

	parts := [flatDictSecCount][]byte{
		secDA:             daBuf,
		secDup:            dupBuf,
		secMorphs:         morphBuf,
		secUnkMorphs:      unkMorphBuf,
		secConn:           connBuf,
		secCharCat:        charCatBuf,
		secClasses:        classBuf,
		secReadingOffs:    readOffBuf,
		secUnkReadingOffs: unkReadOffBuf,
		secReadings:       readPool.Bytes(),
	}

	var secs [flatDictSecCount]flatSection
	cursor := uint32(flatDictHeaderSize)
	for i, p := range parts {
		if rem := cursor % 8; rem != 0 {
			cursor += 8 - rem
		}
		secs[i] = flatSection{off: cursor, size: uint32(len(p))}
		cursor += uint32(len(p))
	}

	out := make([]byte, cursor)
	copy(out[0:8], flatDictMagic)
	binary.LittleEndian.PutUint64(out[8:16], uint64(srcSize))
	binary.LittleEndian.PutUint64(out[16:24], uint64(srcModNano))
	binary.LittleEndian.PutUint32(out[24:28], uint32(d.Connection.Row))
	binary.LittleEndian.PutUint32(out[28:32], uint32(d.Connection.Col))
	binary.LittleEndian.PutUint32(out[32:36], uint32(len(d.Index.Da)))
	binary.LittleEndian.PutUint32(out[36:40], uint32(len(d.Morphs)))
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(d.UnkDict.Morphs)))
	binary.LittleEndian.PutUint32(out[44:48], uint32(len(d.CharCategory)))
	binary.LittleEndian.PutUint32(out[48:52], uint32(classCount))
	binary.LittleEndian.PutUint32(out[52:56], uint32(len(dupKeys)))
	for i, s := range secs {
		binary.LittleEndian.PutUint32(out[56+i*8:], s.off)
		binary.LittleEndian.PutUint32(out[56+i*8+4:], s.size)
		copy(out[s.off:s.off+s.size], parts[i])
	}
	return out, nil
}

func openFlatDict(flatPath, srcPath string) (*flatDict, error) {
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return nil, err
	}
	mf, err := openMappedFile(flatPath)
	if err != nil {
		return nil, err
	}
	fd, err := parseFlatDictHeader(mf, srcInfo.Size(), srcInfo.ModTime().UnixNano())
	if err != nil {
		_ = mf.close()
		return nil, err
	}
	return fd, nil
}

func parseFlatDictHeader(mf *mappedFile, wantSrcSize, wantModNano int64) (*flatDict, error) {
	data := mf.data
	if len(data) < flatDictHeaderSize || string(data[0:8]) != flatDictMagic {
		return nil, errors.New("furigana: invalid flat dict header")
	}
	srcSize := int64(binary.LittleEndian.Uint64(data[8:16]))
	modNano := int64(binary.LittleEndian.Uint64(data[16:24]))
	if wantSrcSize >= 0 && (srcSize != wantSrcSize || modNano != wantModNano) {
		return nil, errors.New("furigana: stale flat dict")
	}
	fd := &flatDict{
		mf:          mf,
		data:        data,
		connRow:     binary.LittleEndian.Uint32(data[24:28]),
		connCol:     binary.LittleEndian.Uint32(data[28:32]),
		daLen:       binary.LittleEndian.Uint32(data[32:36]),
		morphLen:    binary.LittleEndian.Uint32(data[36:40]),
		unkMorphLen: binary.LittleEndian.Uint32(data[40:44]),
		charCatLen:  binary.LittleEndian.Uint32(data[44:48]),
		classLen:    binary.LittleEndian.Uint32(data[48:52]),
		dupLen:      binary.LittleEndian.Uint32(data[52:56]),
	}
	for i := range flatDictSecCount {
		off := binary.LittleEndian.Uint32(data[56+i*8:])
		sz := binary.LittleEndian.Uint32(data[56+i*8+4:])
		if uint64(off)+uint64(sz) > uint64(len(data)) {
			return nil, errors.New("furigana: truncated flat dict section")
		}
		fd.secs[i] = flatSection{off: off, size: sz}
	}
	// Validate expected table capacities so lookups cannot go out of bounds.
	if fd.secs[secDA].size < fd.daLen*8 ||
		fd.secs[secDup].size < fd.dupLen*8 ||
		fd.secs[secMorphs].size < fd.morphLen*6 ||
		fd.secs[secUnkMorphs].size < fd.unkMorphLen*6 ||
		uint64(fd.secs[secConn].size) < uint64(fd.connRow)*uint64(fd.connCol)*2 ||
		fd.secs[secCharCat].size < fd.charCatLen ||
		fd.secs[secClasses].size < fd.classLen*10 ||
		fd.secs[secReadingOffs].size < fd.morphLen*4 ||
		fd.secs[secUnkReadingOffs].size < fd.unkMorphLen*4 ||
		fd.secs[secReadings].size == 0 ||
		fd.connRow == 0 || fd.charCatLen == 0 || fd.classLen == 0 {
		return nil, errors.New("furigana: corrupt flat dict dimensions")
	}
	return fd, nil
}

func (f *flatDict) close() error {
	if f == nil || f.mf == nil {
		return nil
	}
	err := f.mf.close()
	f.mf = nil
	f.data = nil
	return err
}

func (f *flatDict) daAt(idx uint32) (base, check int32) {
	off := f.secs[secDA].off + idx*8
	return int32(binary.LittleEndian.Uint32(f.data[off:])), int32(binary.LittleEndian.Uint32(f.data[off+4:]))
}

func (f *flatDict) dupExtra(id int32) int32 {
	if f.dupLen == 0 {
		return 0
	}
	baseOff := f.secs[secDup].off
	lo, hi := uint32(0), f.dupLen
	for lo < hi {
		mid := lo + (hi-lo)/2
		k := int32(binary.LittleEndian.Uint32(f.data[baseOff+mid*8:]))
		if k < id {
			lo = mid + 1
		} else if k > id {
			hi = mid
		} else {
			return int32(binary.LittleEndian.Uint32(f.data[baseOff+mid*8+4:]))
		}
	}
	return 0
}

func (f *flatDict) morphAt(class uint8, id uint32) (left, right, weight int16) {
	var sec uint32
	if class == tokUnknown {
		if id >= f.unkMorphLen {
			return 0, 0, 0
		}
		sec = f.secs[secUnkMorphs].off
	} else {
		if id >= f.morphLen {
			return 0, 0, 0
		}
		sec = f.secs[secMorphs].off
	}
	off := sec + id*6
	left = int16(binary.LittleEndian.Uint16(f.data[off:]))
	right = int16(binary.LittleEndian.Uint16(f.data[off+2:]))
	weight = int16(binary.LittleEndian.Uint16(f.data[off+4:]))
	return
}

func (f *flatDict) connAt(row, col int) int16 {
	idx := uint64(f.connRow)*uint64(col) + uint64(row)
	if idx*2+2 > uint64(f.secs[secConn].size) {
		return 0
	}
	off := f.secs[secConn].off + uint32(idx*2)
	return int16(binary.LittleEndian.Uint16(f.data[off:]))
}

func (f *flatDict) charCategory(r rune) byte {
	if r >= 0 && uint32(r) < f.charCatLen {
		return f.data[f.secs[secCharCat].off+uint32(r)]
	}
	return f.data[f.secs[secCharCat].off]
}

func (f *flatDict) classInfo(c byte) (invoke, group bool, unkID, unkDup int32) {
	if uint32(c) >= f.classLen {
		return false, false, -1, 0
	}
	off := f.secs[secClasses].off + uint32(c)*10
	return f.data[off] != 0,
		f.data[off+1] != 0,
		int32(binary.LittleEndian.Uint32(f.data[off+2:])),
		int32(binary.LittleEndian.Uint32(f.data[off+6:]))
}

func (f *flatDict) readingAt(class uint8, id uint32) string {
	var secOff uint32
	if class == tokUnknown {
		if id >= f.unkMorphLen {
			return ""
		}
		secOff = f.secs[secUnkReadingOffs].off
	} else if class == tokKnown {
		if id >= f.morphLen {
			return ""
		}
		secOff = f.secs[secReadingOffs].off
	} else {
		return ""
	}
	rOff := binary.LittleEndian.Uint32(f.data[secOff+id*4:])
	if rOff == 0 || rOff >= f.secs[secReadings].size {
		return ""
	}
	pool := f.data[f.secs[secReadings].off : f.secs[secReadings].off+f.secs[secReadings].size]
	end := bytes.IndexByte(pool[rOff:], 0)
	if end <= 0 {
		return ""
	}
	return string(pool[rOff : int(rOff)+end])
}

func (f *flatDict) commonPrefixSearch(input string, fn func(id, l int)) {
	var p, q int32
	daLen := int32(f.daLen)
	for i := range len(input) {
		if input[i] == 0 {
			return
		}
		p = q
		base, _ := f.daAt(uint32(p))
		q = base + int32(input[i])
		if q < 0 || q >= daLen {
			break
		}
		qBase, qCheck := f.daAt(uint32(q))
		if qCheck != p {
			break
		}
		ahead := qBase
		if ahead >= 0 && ahead < daLen {
			aBase, aCheck := f.daAt(uint32(ahead))
			if aCheck == q && aBase <= 0 {
				seed := -aBase
				extra := f.dupExtra(seed)
				for id := seed; id <= seed+extra; id++ {
					fn(int(id), i+1)
				}
			}
		}
	}
}

type flatNode struct {
	id      uint32
	start   int32
	left    int16
	right   int16
	weight  int16
	class   uint8
	cost    int32
	prevCol int32
	prevIdx int32
	surface string
}

func (f *flatDict) tokenize(inp string) []furiganaToken {
	if inp == "" || f.data == nil || f.daLen == 0 {
		return nil
	}
	rc := utf8.RuneCountInString(inp)
	cols := make([][]flatNode, rc+2)
	cols[0] = []flatNode{{class: tokDummy}}
	cols[rc+1] = []flatNode{{class: tokDummy, start: int32(rc)}}

	addNode := func(runePos int, id uint32, class uint8, surface string) {
		var left, right, weight int16
		if class != tokDummy {
			left, right, weight = f.morphAt(class, id)
		}
		end := runePos + utf8.RuneCountInString(surface)
		cols[end] = append(cols[end], flatNode{
			id:      id,
			start:   int32(runePos),
			left:    left,
			right:   right,
			weight:  weight,
			class:   class,
			surface: surface,
		})
	}

	runePos := -1
	for pos, ch := range inp {
		runePos++
		anyMatch := false
		f.commonPrefixSearch(inp[pos:], func(id, l int) {
			addNode(runePos, uint32(id), tokKnown, inp[pos:pos+l])
			anyMatch = true
		})

		cat := f.charCategory(ch)
		invoke, group, unkID, unkDup := f.classInfo(cat)
		if !anyMatch || invoke {
			_, w := utf8.DecodeRuneInString(inp[pos:])
			if w <= 0 {
				w = 1
			}
			endPos := pos + w
			unkLen := 1
			if group {
				for i, w, size := endPos, 0, len(inp); i < size; i += w {
					var c rune
					c, w = utf8.DecodeRuneInString(inp[i:])
					if f.charCategory(c) != cat {
						break
					}
					endPos += w
					unkLen++
					if unkLen >= flatDictMaxUnkLen {
						break
					}
				}
			}
			prev := pos
			if c, size := utf8.DecodeLastRuneInString(inp[pos:endPos]); c != utf8.RuneError {
				prev = endPos - size
			}
			if unkID >= 0 {
				for x := int32(0); x <= unkDup; x++ {
					uid := uint32(unkID + x)
					if pos < prev {
						addNode(runePos, uid, tokUnknown, inp[pos:prev])
					}
					addNode(runePos, uid, tokUnknown, inp[pos:endPos])
				}
			}
		}
	}

	// Viterbi forward pass (Normal mode, matching kagome OMitBosEos()).
	for i := 1; i < len(cols); i++ {
		cur := cols[i]
		for idx := range cur {
			prevList := cols[cur[idx].start]
			if len(prevList) == 0 {
				cur[idx].cost = flatMaxCost
				continue
			}
			best := int32(flatMaxCost)
			bestIdx := int32(0)
			targetLeft := int(cur[idx].left)
			targetWeight := int64(cur[idx].weight)
			for j := range prevList {
				c := f.connAt(int(prevList[j].right), targetLeft)
				total := int64(c) + targetWeight + int64(prevList[j].cost)
				if total > flatMaxCost {
					total = flatMaxCost
				}
				if j == 0 || int32(total) < best {
					best = int32(total)
					bestIdx = int32(j)
				}
			}
			cur[idx].cost = best
			cur[idx].prevCol = cur[idx].start
			cur[idx].prevIdx = bestIdx
		}
	}

	// Backward pass excluding BOS/EOS.
	var rev []furiganaToken
	col, idx := rc+1, 0
	for col > 0 {
		n := cols[col][idx]
		if n.class != tokDummy {
			rev = append(rev, furiganaToken{
				surface: n.surface,
				reading: f.readingAt(n.class, n.id),
			})
		}
		if n.prevCol == 0 && col == 0 {
			break
		}
		col, idx = int(n.prevCol), int(n.prevIdx)
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}
