package player

import (
	"math"
	"math/cmplx"
)

// The pitch classes are measured over about a third of a second of frames:
// long enough to tell a bass note's semitones apart (2.7 Hz a bin at 44.1
// kHz, where C2 and C♯2 are 3.9 Hz apart), so that the bass counts. Counted
// from 190 Hz only, as the analysis did, the bass's fundamental and octave
// were lost and its third harmonic, a fifth above, kept; and the first bin
// counted, a G, took the bass's leakage: the key came out a fifth high
// (#572), and the transition's, measured as coarsely from 80 Hz, as far
// off (#577). keyLow and keyHigh bound the peaks counted: under keyLow is
// the kick's thump, over keyHigh little but overtones.
const (
	keySeconds = 0.33
	keyLow     = 50.0
	keyHigh    = 4200.0
)

// keyFrames is how many frames at rate a measure of the pitch classes
// takes: the power of two nearest above keySeconds of them.
func keyFrames(rate int) int {
	n := 1
	for float64(n) < keySeconds*float64(rate) {
		n *= 2
	}
	return n
}

// A pitchMeter measures the pitch classes of mono frames, keyFrames of
// them at a time.
type pitchMeter struct {
	rate int
	acc  []float32
	win  []float32
	fft  []complex128 // the last measure's transform, once measured
	mag  []float64
}

func newPitchMeter(rate int) *pitchMeter {
	n := keyFrames(rate)
	pm := &pitchMeter{
		rate: rate,
		acc:  make([]float32, 0, n),
		win:  make([]float32, n),
		fft:  make([]complex128, n),
		mag:  make([]float64, n/2),
	}
	for i := range pm.win {
		pm.win[i] = float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1)))
	}
	return pm
}

// size is how many frames a measure takes.
func (pm *pitchMeter) size() int { return len(pm.win) }

// add gathers the frame x, and says whether a measure's frames are in.
func (pm *pitchMeter) add(x float32) bool {
	pm.acc = append(pm.acc, x)
	return len(pm.acc) == len(pm.win)
}

// cut drops the frames gathered for the next measure: what comes next does
// not follow on from them, after a seek.
func (pm *pitchMeter) cut() { pm.acc = pm.acc[:0] }

// measure measures the frames gathered, once add has said they are in:
// the energy of each class, in the peaks of the spectrum, each placed
// between its bins by the parabola through their log magnitudes, so that a
// note is counted at its pitch rather than at the bin nearest it. The
// measure's loudest class is made 1, and the classes are given as the
// square root of their share of it, so that loud and quiet passages count
// alike and the loudest note does not drown the harmony. false for
// silence, which says nothing of the key. The transform stays in fft.
func (pm *pitchMeter) measure() (cls [12]float64, ok bool) {
	n := len(pm.win)
	for i, v := range pm.acc {
		pm.fft[i] = complex(float64(v*pm.win[i]), 0)
	}
	pm.acc = pm.acc[:0]
	fft(pm.fft)
	hz := float64(pm.rate) / float64(n)
	lo, hi := max(2, int(keyLow/hz)), min(n/2-2, int(keyHigh/hz)+1)
	for k := lo - 1; k <= hi+1; k++ {
		pm.mag[k] = cmplx.Abs(pm.fft[k])
	}
	// A sine at full scale is a magnitude of a quarter of n through the
	// window; under -120 dB of it is not a note.
	floor := float64(n) / 4 * 1e-6
	for k := lo; k <= hi; k++ {
		m := pm.mag[k]
		if m < floor || m < pm.mag[k-1] || m <= pm.mag[k+1] {
			continue
		}
		p := math.Log(max(pm.mag[k-1], 1e-12) / m)
		q := math.Log(max(pm.mag[k+1], 1e-12) / m)
		f := (float64(k) + 0.5*(p-q)/(p+q)) * hz
		if f < keyLow || f > keyHigh {
			continue
		}
		c := (int(math.Round(69+12*math.Log2(f/440)))%12 + 12) % 12
		cls[c] += m * m
	}
	var top float64
	for _, v := range cls {
		top = max(top, v)
	}
	if top <= 0 {
		return cls, false
	}
	for c, v := range cls {
		cls[c] = math.Sqrt(v / top)
	}
	return cls, true
}

// The key profiles of Albrecht and Shanahan (Music Perception, 2013): how
// often each pitch class, from the tonic up, is heard in a major key and in
// a minor one, counted over a corpus. Krumhansl and Kessler's, measured by
// ear, weigh the dominant nearly as the tonic; over the pitch classes of a
// recording, where every note's third harmonic lifts the fifth above it,
// they named the dominant's key, a fifth high, for the tonic's (#572).
var (
	keyMajor = [12]float64{0.238, 0.006, 0.111, 0.006, 0.137, 0.094, 0.016, 0.214, 0.009, 0.080, 0.008, 0.081}
	keyMinor = [12]float64{0.220, 0.006, 0.104, 0.123, 0.019, 0.103, 0.012, 0.214, 0.062, 0.022, 0.061, 0.052}
)

// KeyOf is the key the pitch classes chroma, C first, are likeliest in, as
// the Krumhansl–Schmuckler finds it: the tonic, C 0, and mode of the
// profile, of the 24 keys, they correlate with best, that correlation, and
// the next best of the others. -1 for a tonic with no sound at all.
func KeyOf(chroma [12]float64) (tonic int, major bool, best, next float64) {
	tonic, best, next = -1, -2, -2
	for t := range 12 {
		for m, prof := range [2]*[12]float64{&keyMajor, &keyMinor} {
			var rot [12]float64
			for i := range 12 {
				rot[(t+i)%12] = prof[i]
			}
			r, ok := correlate(chroma, rot)
			if !ok {
				return -1, false, 0, 0
			}
			switch {
			case r > best:
				next, best, tonic, major = best, r, t, m == 0
			case r > next:
				next = r
			}
		}
	}
	return tonic, major, best, next
}

// correlate is Pearson's correlation of a and b; false where either does
// not vary.
func correlate(a, b [12]float64) (float64, bool) {
	var ma, mb float64
	for i := range 12 {
		ma += a[i] / 12
		mb += b[i] / 12
	}
	var num, da, db float64
	for i := range 12 {
		x, y := a[i]-ma, b[i]-mb
		num += x * y
		da += x * x
		db += y * y
	}
	if da == 0 || db == 0 {
		return 0, false
	}
	return num / math.Sqrt(da*db), true
}
