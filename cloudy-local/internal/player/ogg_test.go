package player

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// toneOf is how much of hz there is in the left or right channel of stereo, as
// the amplitude of a sine.
func toneOf(stereo []float32, channel int, rate, hz float64) float64 {
	var re, im float64
	n := len(stereo) / 2
	for i := range n {
		sin, cos := math.Sincos(2 * math.Pi * hz * float64(i) / rate)
		re += float64(stereo[2*i+channel]) * cos
		im += float64(stereo[2*i+channel]) * sin
	}
	return 2 * math.Hypot(re, im) / float64(n)
}

// An Ogg Vorbis song plays whole, to the sample, each channel in its place,
// and a seek lands on the very sample. seek.ogg is 12 s: next to silence,
// then noise, then a tone of 440 Hz on the left and 550 Hz on the right, so
// its bytes say little of where in the song they are.
func TestOggSeek(t *testing.T) {
	b := readTestdata(t, "seek.ogg")
	ref := decodeAll(t, b)
	if len(ref) != 12*44100*2 {
		t.Fatalf("decoded %d frames, want %d", len(ref)/2, 12*44100)
	}
	end := ref[2*9*44100 : 2*11*44100]
	for ch, hz := range []float64{440, 550} {
		if a := toneOf(end, ch, 44100, hz); math.Abs(a-0.1) > 0.01 {
			t.Errorf("channel %d has %.3f of its tone, want 0.1", ch, a)
		}
		if a := toneOf(end, 1-ch, 44100, hz); a > 0.01 {
			t.Errorf("channel %d has %.3f of the other's tone", 1-ch, a)
		}
	}
	s, err := openStream(downloaded(b), 11000)
	if err != nil {
		t.Fatal(err)
	}
	if s.SampleRate() != 44100 || s.Len() != 12*44100 {
		t.Fatalf("rate %d, length %d", s.SampleRate(), s.Len())
	}
	buf := make([]float32, 4096)
	targets := []int64{0, 1, 127, 8767, 8768, 8769, 12*44100 - 1}
	for f := int64(0); f < 12*44100; f += 9973 {
		targets = append(targets, f)
	}
	for _, frame := range targets {
		if err := s.SetPosition(frame); err != nil {
			t.Fatal(err)
		}
		n, err := s.Read(buf)
		if err != nil || n == 0 {
			t.Fatalf("seek to %d: read %d, %v", frame, n, err)
		}
		if d := maxDiff(buf[:n], ref[frame*2:]); d > 1e-6 {
			t.Errorf("seek to %d: off by up to %.4f", frame, d)
		}
	}
	if err := s.SetPosition(12 * 44100); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Read(buf); n != 0 || err == nil {
		t.Errorf("read %d samples past the end, %v", n, err)
	}
}

// A song still coming in starts from its first bytes, without its end, and a
// jump far ahead plays from there without what lies before.
func TestOggPlaysWhileComingIn(t *testing.T) {
	song := readTestdata(t, "seek.ogg")
	ref := decodeAll(t, song)
	body := oggSpread(t, song)
	blocked := make(chan struct{})
	defer close(blocked)
	var mu sync.Mutex
	var asked []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from := 0
		if rng := r.Header.Get("Range"); rng != "" {
			s, _, _ := strings.Cut(strings.TrimPrefix(rng, "bytes="), "-")
			from, _ = strconv.Atoi(s)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)-from))
		if from > 0 {
			mu.Lock()
			asked = append(asked, from)
			mu.Unlock()
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(body)-1, len(body)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(body[from:])
			return
		}
		// The head stops part way: a slow connection.
		w.Write(body[:len(body)/4])
		w.(http.Flusher).Flush()
		select {
		case <-blocked:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	c := NewCache(t.TempDir(), 1<<30)
	dl := c.download("qq-1", &Stream{URL: srv.URL, Size: int64(len(body)), Level: "128", Type: "ogg", ownLevel: true})
	defer dl.Close()
	type result struct {
		at  int64
		got []float32
		len int64
		err error
	}
	done := make(chan result, 2)
	go func() {
		s, err := openStream(dl, 12000)
		if err != nil {
			done <- result{err: err}
			return
		}
		buf := make([]float32, 4096)
		n, err := s.Read(buf)
		done <- result{0, slices.Clone(buf[:n]), s.Len(), err}
		const at = 10 * 44100
		s.SetPosition(at)
		n, err = s.Read(buf)
		done <- result{at, buf[:n], s.Len(), err}
	}()
	for range 2 {
		select {
		case r := <-done:
			if r.err != nil {
				t.Fatal(r.err)
			}
			if d := maxDiff(r.got, ref[2*r.at:]); len(r.got) == 0 || d > 1e-6 {
				t.Errorf("from %d: %d samples, off by up to %.4f", r.at, len(r.got), d)
			}
			if r.len != 12*44100 {
				t.Errorf("length %d", r.len)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("waits for bytes that are not on their way")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) == 0 || len(asked) > 2 {
		t.Errorf("the seek took %d connections, at %v of %d", len(asked), asked, len(body))
	}
}

// oggSpread returns the song with a page of another stream after each of its
// own, as a file with a video in it has, which makes it large enough for a
// seek to jump rather than wait.
func oggSpread(t *testing.T, song []byte) []byte {
	t.Helper()
	other := append([]byte("OggS\x00\x00"), make([]byte, 21)...)
	other = le32(other[:14], 0xdecade)
	other = append(other, make([]byte, 8)...)
	other = append(other, 255)
	other = append(other, bytes.Repeat([]byte{254}, 255)...)
	other = append(other, make([]byte, 254*255)...)
	copy(other[22:], le32(nil, oggCRC(other)))
	var out []byte
	for len(song) > 0 {
		n := oggPageSize(song)
		if n == 0 {
			t.Fatal("not a page")
		}
		out = append(out, song[:n]...)
		if song = song[n:]; len(song) > 0 {
			out = append(out, other...)
		}
	}
	return out
}

func le32(b []byte, v uint32) []byte { return append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24)) }

// A damaged stretch is passed over, and what follows plays on; one cut short
// ends where it was cut.
func TestOggDamaged(t *testing.T) {
	b := readTestdata(t, "seek.ogg")
	ref := decodeAll(t, b)
	bad := slices.Clone(b)
	copy(bad[20000:], bytes.Repeat([]byte{0x55}, 900))
	got := decodeAll(t, bad)
	if len(got) >= len(ref) || len(got) < len(ref)*8/10 {
		t.Fatalf("decoded %d samples of %d", len(got), len(ref))
	}
	tail := 4 * 44100
	if d := maxDiff(got[len(got)-tail:], ref[len(ref)-tail:]); d > 1e-6 {
		t.Errorf("after the damage: off by up to %.4f", d)
	}
	if got := decodeAll(t, b[:len(b)/2]); len(got) == 0 || maxDiff(got, ref) > 1e-6 {
		t.Errorf("cut short: %d samples", len(got))
	}
	// Bytes wrong under checksums that hold must not crash the player: in
	// the headers, then in the sound.
	try := func(at, reads int) {
		x := slices.Clone(b)
		x[at] ^= 0x5a
		for o := 0; o < len(x); {
			n := oggPageSize(x[o:])
			if n == 0 || o+n > len(x) {
				break
			}
			copy(x[o+22:], le32(nil, oggCRC(x[o:o+n])))
			o += n
		}
		s, err := openStream(downloaded(x), 12000)
		if err != nil {
			return
		}
		buf := make([]float32, 8192)
		for range reads {
			if _, err := s.Read(buf); err != nil {
				return
			}
		}
	}
	for at := 0; at < 3934; at += 31 {
		try(at, 2)
	}
	for at := 4000; at < len(b); at += 5003 {
		try(at, 200)
	}
}

// Opus is in the same container, and is said to be unsupported by its own
// name, and skipped, as is Vorbis with no sound in it, not fetched again.
func TestOggUnsupported(t *testing.T) {
	for _, c := range []struct {
		b    []byte
		want string
	}{{readTestdata(t, "sine.opus"), "Opus"}, {readTestdata(t, "seek.ogg")[:3000], "OGG"}, {[]byte("OggS, but no more"), "OGG"}} {
		_, err := openStream(downloaded(c.b), 300)
		var format *UnsupportedError
		if !errors.As(err, &format) || format.Format != c.want {
			t.Errorf("%v, want %s unsupported", err, c.want)
		}
		if _, again := retryWait(err, 0); again {
			t.Errorf("%s: fetched again", c.want)
		}
	}
}
