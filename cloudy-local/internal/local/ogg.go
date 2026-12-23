package local

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"
	"time"
)

// maxOggComments is how much of an Ogg file's comments is read, the cover in
// them included.
const maxOggComments = 32 << 20

// oggPage is a page of an Ogg file: where its body starts, and the lengths of
// what is in it, of which 255 goes on and less ends a packet.
type oggPage struct {
	flags   byte
	granule int64
	serial  uint32
	segs    []byte
	body    int64
	size    int64 // of the body
}

func readOggPage(r io.ReaderAt, off int64) (oggPage, bool) {
	h := make([]byte, 27+255)
	n, _ := r.ReadAt(h, off)
	if n < 27 || string(h[:4]) != "OggS" || n < 27+int(h[26]) {
		return oggPage{}, false
	}
	p := oggPage{
		flags:   h[5],
		granule: int64(binary.LittleEndian.Uint64(h[6:])),
		serial:  binary.LittleEndian.Uint32(h[14:]),
		segs:    h[27 : 27+int(h[26])],
		body:    off + 27 + int64(h[26]),
	}
	for _, s := range p.segs {
		p.size += int64(s)
	}
	return p, true
}

// readOGG reads an Ogg Vorbis file's comments, with the cover in them, and
// its length, which its last page tells.
func readOGG(r io.ReaderAt, size int64, s *Song) {
	var serial, rate uint32
	var packet []byte
	for off := id3TagSize(r); off < size; {
		p, ok := readOggPage(r, off)
		if !ok {
			return
		}
		off = p.body + p.size
		if p.flags&2 != 0 { // the first page of a stream: its format
			b := make([]byte, 30)
			if n, _ := r.ReadAt(b, p.body); n == len(b) && rate == 0 && bytes.HasPrefix(b, []byte("\x01vorbis")) {
				serial, rate = p.serial, binary.LittleEndian.Uint32(b[12:])
			}
			continue
		}
		if rate == 0 {
			return
		}
		if p.serial != serial {
			continue
		}
		b := make([]byte, p.size)
		if n, _ := r.ReadAt(b, p.body); int64(n) != p.size {
			return
		}
		n, whole := 0, false
		for _, seg := range p.segs {
			n += int(seg)
			if whole = seg < 255; whole {
				break
			}
		}
		if packet = append(packet, b[:n]...); whole {
			break
		}
		if len(packet) > maxOggComments {
			return
		}
	}
	if b, ok := bytes.CutPrefix(packet, []byte("\x03vorbis")); ok {
		readVorbisComment(b, s)
	}
	if rate > 0 {
		s.Duration = time.Duration(float64(lastGranule(r, size, serial)) / float64(rate) * float64(time.Second))
	}
}

// lastGranule returns the sample the stream's last page ends at, or 0.
func lastGranule(r io.ReaderAt, size int64, serial uint32) int64 {
	b := make([]byte, min(size, 128<<10)) // no page is larger than half of it
	n, _ := r.ReadAt(b, size-int64(len(b)))
	for b = b[:n]; ; {
		at := bytes.LastIndex(b, []byte("OggS"))
		if at < 0 {
			return 0
		}
		if h := b[at:]; len(h) >= 18 && h[4] == 0 && binary.LittleEndian.Uint32(h[14:]) == serial {
			if g := int64(binary.LittleEndian.Uint64(h[6:])); g >= 0 {
				return g
			}
		}
		b = b[:at]
	}
}

// readCommentPicture reads the cover a Vorbis comment holds, as a FLAC's
// picture block in base64.
func readCommentPicture(v string, s *Song) {
	if b, err := base64.StdEncoding.DecodeString(v); err == nil {
		readFLACPicture(b, s)
	}
}
