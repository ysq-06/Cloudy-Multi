package local

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// oggFile returns the pages of an Ogg file that hold packets, one of them
// after another, with a last page that ends at granule.
func oggFile(granule int64, packets ...[]byte) []byte {
	var out []byte
	seq := uint32(0)
	page := func(flags byte, granule int64, segs, body []byte) {
		h := append([]byte("OggS\x00"), flags)
		h = binary.LittleEndian.AppendUint64(h, uint64(granule))
		h = binary.LittleEndian.AppendUint32(h, 7)
		h = binary.LittleEndian.AppendUint32(h, seq)
		h = append(h, 0, 0, 0, 0, byte(len(segs)))
		out = append(append(append(out, h...), segs...), body...)
		seq++
	}
	for i, p := range packets {
		segs := append(bytes.Repeat([]byte{255}, len(p)/255), byte(len(p)%255))
		flags := byte(0)
		if i == 0 {
			flags = 2
		}
		for len(segs) > 0 {
			n := min(255, len(segs))
			size := min(255*n, len(p))
			at := int64(0)
			if n == 255 && segs[n-1] == 255 {
				at = -1
			}
			page(flags, at, segs[:n], p[:size])
			segs, p, flags = segs[n:], p[size:], 1
		}
	}
	page(4, granule, []byte{3}, []byte{1, 2, 3})
	return out
}

// An Ogg Vorbis file from the listener's folder shows its name, artist,
// album, cover, lyrics and length. The cover makes its comments run over
// several pages.
func TestReadOGG(t *testing.T) {
	ident := append([]byte("\x01vorbis\x00\x00\x00\x00\x02"), make([]byte, 18)...)
	binary.LittleEndian.PutUint32(ident[12:], 48000)
	cover := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 150_000)...)
	pic := binary.BigEndian.AppendUint32(nil, 3)
	pic = append(binary.BigEndian.AppendUint32(pic, 9), "image/png"...)
	pic = append(pic, make([]byte, 20)...)
	pic = append(binary.BigEndian.AppendUint32(pic, uint32(len(cover))), cover...)
	text := func(b []byte, s string) []byte {
		return append(binary.LittleEndian.AppendUint32(b, uint32(len(s))), s...)
	}
	comments := text([]byte("\x03vorbis"), "test")
	tags := []string{"title=海阔天空", "ARTIST=Beyond", "Album=乐与怒", "TRACKNUMBER=3", "LYRICS=[00:01.00]今天我",
		"METADATA_BLOCK_PICTURE=" + base64.StdEncoding.EncodeToString(pic)}
	comments = binary.LittleEndian.AppendUint32(comments, uint32(len(tags)))
	for _, s := range tags {
		comments = text(comments, s)
	}
	file := oggFile(48000*200, ident, comments, []byte("\x05vorbis"))
	path := filepath.Join(t.TempDir(), "x.ogg")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "海阔天空" || s.Artist != "Beyond" || s.Album != "乐与怒" || s.Track != 3 || s.Lyrics != "[00:01.00]今天我" {
		t.Errorf("read %q %q %q %d %q", s.Title, s.Artist, s.Album, s.Track, s.Lyrics)
	}
	if s.Duration != 200*time.Second {
		t.Errorf("length %v", s.Duration)
	}
	if !bytes.Equal(s.Picture, cover) {
		t.Errorf("a cover of %d bytes, want %d", len(s.Picture), len(cover))
	}
	// Cut anywhere, it reads what is there, and does not crash.
	for n := 0; n < len(file); n += 997 {
		readOGG(bytes.NewReader(file[:n]), int64(n), &Song{})
	}
	// A length that no file has does not run past what is there.
	binary.LittleEndian.PutUint32(comments[7:], math.MaxUint32)
	b := oggFile(1, ident, comments)
	readOGG(bytes.NewReader(b), int64(len(b)), &Song{})
}
