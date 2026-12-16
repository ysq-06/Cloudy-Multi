package player

import (
	"io"
	"math"
	"testing"
)

// tone is a decoder of a sine wave of hz, frames long, in stereo.
type tone struct {
	hz, rate float64
	frames   int64
	at       int64
}

func (t *tone) SampleRate() int { return int(t.rate) }
func (t *tone) Channels() int   { return 2 }
func (t *tone) Len() int64      { return t.frames }
func (t *tone) SetPosition(f int64) error {
	t.at = f
	return nil
}
func (t *tone) Read(dst []float32) (int, error) {
	n := 0
	for ; n+1 < len(dst) && t.at < t.frames; n += 2 {
		v := float32(0.5 * math.Sin(2*math.Pi*t.hz*float64(t.at)/t.rate))
		dst[n], dst[n+1] = v, v
		t.at++
	}
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

// An episode at 1.5 times lasts two thirds as long, and its voice keeps its
// pitch: the wave crosses zero as often a second as it did.
func TestStretchKeepsPitch(t *testing.T) {
	src := &tone{hz: 220, rate: 44100, frames: 44100 * 3}
	s := newStretch(src, 1.5)
	s.SetPosition(0)
	var out []float32
	buf := make([]float32, 4096)
	for {
		n, err := s.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			break
		}
	}
	frames := len(out) / 2
	if want := 44100 * 2; math.Abs(float64(frames-want)) > 44100*0.05 {
		t.Errorf("%d frames, want about %d", frames, want)
	}
	// Away from the ends, which fade.
	crossings := 0
	mid := out[2*4410 : 2*(frames-4410)]
	for i := 2; i < len(mid); i += 2 {
		if (mid[i-2] < 0) != (mid[i] < 0) {
			crossings++
		}
	}
	secs := float64(len(mid)/2) / 44100
	if hz := float64(crossings) / 2 / secs; math.Abs(hz-220) > 6 {
		t.Errorf("plays at %.1f Hz, want 220", hz)
	}
	if s.Len() != int64(float64(src.frames)/1.5) {
		t.Errorf("Len %d, want %d", s.Len(), int64(float64(src.frames)/1.5))
	}
}

// At its own speed it passes the stream through untouched.
func TestStretchAtOneIsTheStream(t *testing.T) {
	src := &tone{hz: 440, rate: 44100, frames: 1000}
	s := newStretch(src, 1)
	a := make([]float32, 2000)
	n, _ := s.Read(a)
	ref := &tone{hz: 440, rate: 44100, frames: 1000}
	b := make([]float32, 2000)
	ref.Read(b)
	for i := range n {
		if a[i] != b[i] {
			t.Fatalf("sample %d differs", i)
		}
	}
}

// sines is a decoder of sines at hz, the right a moment after the left.
type sines struct {
	hz     []float64
	rate   float64
	delay  float64 // of the right, in seconds
	frames int64
	at     int64
}

func (c *sines) SampleRate() int { return int(c.rate) }
func (c *sines) Channels() int   { return 2 }
func (c *sines) Len() int64      { return c.frames }
func (c *sines) SetPosition(f int64) error {
	c.at = f
	return nil
}
func (c *sines) Read(dst []float32) (int, error) {
	n := 0
	for ; n+1 < len(dst) && c.at < c.frames; n += 2 {
		for ch := range 2 {
			t := float64(c.at) / c.rate
			if ch == 1 {
				t -= c.delay
			}
			var v float64
			for _, f := range c.hz {
				v += 0.3 * math.Sin(2*math.Pi*f*t)
			}
			dst[n+ch] = float32(v)
		}
		c.at++
	}
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

// besides is how far under the notes of hz all else in the left of pcm
// lies, in dB, over 1.5 s from frame from: what the pieces add where they
// are laid down out of step.
func besides(pcm []float32, from int, rate float64, hz []float64) float64 {
	const n = 1 << 16
	re, im := make([]float64, n), make([]float64, n)
	for i := range n {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/n)
		re[i] = float64(pcm[2*(from+i)]) * w
	}
	fftInPlace(re, im)
	var notes, rest float64
	for k := 1; k < n/2; k++ {
		f, p := float64(k)*rate/n, re[k]*re[k]+im[k]*im[k]
		near := false
		for _, h := range hz {
			near = near || math.Abs(f-h) < 4
		}
		if near {
			notes += p
		} else {
			rest += p
		}
	}
	return 10 * math.Log10(rest/notes)
}

func fftInPlace(re, im []float64) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j], im[i], im[j] = re[j], re[i], im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		a := -2 * math.Pi / float64(size)
		for s := 0; s < n; s += size {
			for k := 0; k < size/2; k++ {
				c, sn := math.Cos(a*float64(k)), math.Sin(a*float64(k))
				i, j := s+k, s+k+size/2
				tr, ti := re[j]*c-im[j]*sn, re[j]*sn+im[j]*c
				re[i], re[j], im[i], im[j] = re[i]+tr, re[i]-tr, im[i]+ti, im[i]-ti
			}
		}
	}
}

// A bass note and a chord keep their sound bent a few percent either way,
// and slid there as a join does: no buzz where the pieces meet (#582). With
// pieces of 1024 frames and a seek of 160, at 0.95 the bass had 3.5 dB
// under it, the chord 5 dB over, and slid to 0.903 the bass 37 dB over:
// it was gone to a buzz. Two notes whose waves never meet, a low E under
// an A, are what pieces laid down can keep least well.
func TestStretchKeepsTheLowEnd(t *testing.T) {
	sounds := []struct {
		name  string
		hz    []float64
		delay float64
		under float64 // dB, at least
	}{
		{"bass", []float64{55, 82.41}, 0.003, 30},
		{"low bass and a note", []float64{41.2, 440}, 0.007, 20},
		{"chord", []float64{110, 138.59, 164.81, 220}, 0.001, 30},
	}
	for _, rate := range []float64{44100, 48000} {
		for _, snd := range sounds {
			for _, speed := range []float64{0.95, 0.98, 1.02, 1.05} {
				src := &sines{hz: snd.hz, rate: rate, delay: snd.delay, frames: int64(rate * 6)}
				s := newStretch(src, speed)
				s.SetPosition(0)
				out := readAll(t, s)
				if db := besides(out, int(rate), rate, snd.hz); -db < snd.under {
					t.Errorf("%v Hz, %s at %.2f: all else %.1f dB under it, want %v", rate, snd.name, speed, -db, snd.under)
				}
			}
			// Slid from 1 to 0.903 over 4 s, as a join bends a song.
			src := &sines{hz: snd.hz, rate: rate, delay: snd.delay, frames: int64(rate * 10)}
			s := newStretch(src, 1)
			s.SetPosition(0)
			s.bend(int64(rate), int64(rate*4), 0.903)
			out := readAll(t, s)
			for _, at := range []float64{3, 6} {
				if db := besides(out, int(rate*at), rate, snd.hz); -db < snd.under {
					t.Errorf("%v Hz, %s slid to 0.903, at %v s: all else %.1f dB under it, want %v", rate, snd.name, at, -db, snd.under)
				}
			}
		}
	}
}
