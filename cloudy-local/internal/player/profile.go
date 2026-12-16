package player

import (
	"context"
	"math"
	"slices"
	"time"

	"netease-music-mygo/internal/automix"
	"netease-music-mygo/internal/beat"
)

// What a smart transition knows of the two songs it joins, beyond where
// their sound ends and begins: the tempo and beats of the end of one and
// the beginning of the other, which beat starts a bar, the key, how the
// sound divides between low, middle and high, and how loud and how hot
// each edge is. Measured in the same pass that finds the silence, as the
// window decodes, keeping only what is measured: an envelope of the low end,
// a few hundred numbers, not the sound.
//
// The ideas are those of Folia's automix (chthollyphile/folia-major,
// src/services/automix, AGPL-3.0, as Cloudy is): the measures a transition
// is chosen by, the key relations, the bands at 250 Hz and 4 kHz.

// An edge is what is measured of the beginning or the end of a song.
type edge struct {
	bpm        float64         // the tempo, 0 if none was found
	confidence float64         // how clearly the sound beats, as beat.Live says
	beats      []time.Duration // where the beats fall, from the song's start
	bar        int             // the index in beats of one that starts a bar, -1 if not known
	key        int             // the key's pitch class, C 0, -1 if not known
	major      bool
	keyConf    float64    // how far the key stands out from the next likeliest, 0 to 1
	tone       [3]float64 // the shares of the sound under 250 Hz, to 4 kHz, and over

	// Where Beat This! heard the edge (#394): the beats above are its,
	// and these the ones of them that start a bar, and how many beats a
	// bar has, 0 if not known. The estimate's are not mixed in.
	model     bool
	downbeats []time.Duration
	meter     int
	// A beat of the line through the steadiest run of them, on which the
	// grids are laid; lined false without one.
	line, lineEnd time.Duration // its first beat and last
	lined         bool
}

// A BeatFinder hears the beats and the bar lines of mono, at
// automix.BeatRate, as automix.Analyzer.Beats does.
type BeatFinder func(ctx context.Context, mono []float32) (automix.Grid, error)

// modelWait is how long a window waits for the model to hear it.
const modelWait = 15 * time.Second

// The tempos the model's beats are believed at.
const (
	leastModelBPM = 60
	mostModelBPM  = 200
)

// beatPeriod is how long apart beats are, in seconds, as the line through
// them all. The model hears them on frames a fiftieth of a second apart, so
// any one gap, the middle one too, is off by as much: near 140 bpm a step
// of 4.6% between the tempos it can say. Along a line through them all the
// frames' error averages away. The line goes through the longest run of
// beats that keep one tempo: an intro the model hears no steady beat in, or
// a stretch it hears in double time, is left out. In a run one beat follows
// another a period on, or two where one was missed, give or take
// steadyTol of one; two missed in a row are another tempo. With the period,
// a moment the line has a beat on, where a beat is where the model heard
// it give or take its frame. 0 without a run of leastRun beats at a tempo
// believed.
func beatPeriod(beats []float64) (period, on, last float64) {
	best, bestN := 0.0, 0
	for i := 0; i+leastRun <= len(beats); i++ {
		// The run from beats[i], each counted by the periods from it.
		xs := []float64{0}
		p := beats[i+1] - beats[i]
		j, missed := i+1, false
		for ; j < len(beats); j++ {
			gap := beats[j] - beats[j-1]
			k := math.Round(gap / p)
			if k < 1 || k > 2 || k == 2 && missed || math.Abs(gap-k*p) > steadyTol*p {
				break
			}
			missed = k == 2
			x := xs[len(xs)-1] + k
			xs = append(xs, x)
			p = (beats[j] - beats[i]) / x
		}
		if n := len(xs); n > bestN && n >= leastRun {
			// Not a run of hi-hats, nor of every other beat.
			if q, a := linePeriod(xs, beats[i:j]); q > 60.0/mostModelBPM && q < 60.0/leastModelBPM {
				best, on, last, bestN = q, a, beats[j-1], n
			}
		}
	}
	return best, on, last
}

// steadiness is how sure a song is to keep the tempo of the run of beats
// from on to last at period, 0 to 1: as much as the run covers of all the
// beats heard, and less as they waver off its line. A song slowing to its
// end, or a beat the model hears only now and then, keeps it less (#583).
func steadiness(beats []float64, period, on, last float64) float64 {
	span := beats[len(beats)-1] - beats[0]
	if span <= 0 || period <= 0 {
		return 0
	}
	cover := min(1, (last-on)/span)
	var sum float64
	n := 0
	for _, b := range beats {
		if b < on-period/2 || b > last+period/2 {
			continue
		}
		x := (b - on) / period
		off := x - math.Round(x)
		sum += off * off
		n++
	}
	if n == 0 {
		return 0
	}
	// A tenth of a beat off, the most the model's frames put it off near
	// 200 bpm, still counts as steady; a quarter is off the run (steadyTol).
	waver := math.Sqrt(sum / float64(n))
	return cover * min(1, max(0, (steadyTol-waver)/(steadyTol-0.1)))
}

// leastRun is the fewest beats at one tempo the tempo is taken from: two
// bars.
const leastRun = 8

// steadyTol is how far from the tempo of a run a beat may fall and stay in
// it, as a share of a beat: the model wavers by a tenth of one where the
// kick is soft, and a beat heard in double time falls half a beat off.
const steadyTol = 0.25

// linePeriod is the slope of the least-squares line of ts on xs, and where
// it is at x 0.
func linePeriod(xs, ts []float64) (slope, at0 float64) {
	var sx, sy, sxx, sxy float64
	n := float64(len(xs))
	for i, x := range xs {
		sx, sy, sxx, sxy = sx+x, sy+ts[i], sxx+x*x, sxy+x*ts[i]
	}
	d := n*sxx - sx*sx
	if d <= 0 {
		return 0, 0
	}
	slope = (n*sxy - sx*sy) / d
	return slope, (sy - slope*sx) / n
}

// fromModel lays what the model heard of the window from start on over
// the edge, in place of the estimate: its beats, the tempo they keep, its
// bar lines. False, leaving the estimate, with too few beats to trust.
func (e *edge) fromModel(g automix.Grid, start time.Duration) bool {
	if len(g.Beats) < 8 {
		return false
	}
	at := func(s float64) time.Duration { return start + time.Duration(s*float64(time.Second)) }
	beats := make([]time.Duration, len(g.Beats))
	for i, b := range g.Beats {
		beats[i] = at(b)
	}
	p, on, last := beatPeriod(g.Beats)
	if p <= 0 {
		// No steady beat, or only hi-hats heard as one, or a pulse in a
		// drone: not a tempo to bend a song to.
		return false
	}
	// To a ten-thousandth: past what any join can hear, and whole tempos
	// stay whole.
	bpm := math.Round(60/p*1e4) / 1e4
	e.beats, e.bpm, e.confidence, e.model = beats, bpm, steadiness(g.Beats, p, on, last), true
	e.line, e.lineEnd, e.lined = at(on), at(last), true
	e.downbeats, e.bar, e.meter = nil, -1, 0
	for _, d := range g.Downbeats {
		e.downbeats = append(e.downbeats, at(d))
	}
	if len(e.downbeats) > 0 {
		// A downbeat is one of the beats, to the sample.
		e.bar = slices.Index(e.beats, e.downbeats[0])
	}
	// The beats a bar has: how many most often lie from one bar line to
	// the next.
	var counts []int
	for i := 1; i < len(e.downbeats); i++ {
		a, b := slices.Index(e.beats, e.downbeats[i-1]), slices.Index(e.beats, e.downbeats[i])
		if a >= 0 && b > a {
			counts = append(counts, b-a)
		}
	}
	if len(counts) >= 2 {
		slices.Sort(counts)
		if m := counts[len(counts)/2]; m >= 2 && m <= 7 {
			e.meter = m
		}
	}
	return true
}

// barGridNear is the bar lines of e, laid on the one the model heard
// nearest t. False without them.
func (e edge) barGridNear(t time.Duration) (grid, bool) {
	bpm := e.tempo()
	if !e.model || e.meter == 0 || len(e.downbeats) == 0 || bpm <= 0 {
		return grid{}, false
	}
	best := e.downbeats[0]
	for _, d := range e.downbeats {
		if (d - t).Abs() < (best - t).Abs() {
			best = d
		}
	}
	return grid{offset: e.onLine(best), period: time.Duration(float64(e.meter) * 60 / bpm * float64(time.Second))}, true
}

// lineReach is how many beats past its run the line still lays the beats:
// four bars, an intro the model heard in double time, while a song that
// changes its tempo is not taken on far past where it did.
const lineReach = 16

// onLine is the beat of the line through the model's beats nearest t, a
// beat it heard: where it would be heard but for the model's frames and
// wavering, by which a beat lands as much as 40 ms either way. t as it is
// without the line, or more than lineReach beats beyond the run it goes
// through.
func (e edge) onLine(t time.Duration) time.Duration {
	bpm := e.tempo()
	p := 60 / bpm * float64(time.Second)
	reach := time.Duration(lineReach * p)
	if !e.lined || bpm <= 0 || t < e.line-reach || t > e.lineEnd+reach {
		// Far off the run, where the tempo may be another.
		return t
	}
	n := math.Round(float64(t-e.line) / p)
	return (e.line + time.Duration(n*p)).Round(time.Microsecond) // a frame is over 20 µs
}

// The bands the sound is divided into for its tone, as Folia's.
const (
	toneLow  = 250.0
	toneHigh = 4000.0
)

// barLook is how long after a beat its low end is weighed for the bar line.
const barLook = 150 * time.Millisecond

// An edgeMeter measures an edge as its frames are read.
type edgeMeter struct {
	rate  float64
	start time.Duration // where in the song the first frame is
	live  *beat.Live
	beats []time.Duration

	// The pitch classes and the bands, measured a pitchMeter's frames at a
	// time: the bands from the same transform.
	key    *pitchMeter
	chroma [12]float64
	energy [3]float64

	// The low end's envelope, every envStep, for which beat starts a bar:
	// a one-pole low-pass at 150 Hz, and its mean square over the step.
	lowA, low float64
	lowSum    float64
	lowN      int
	step      int
	lows      []float64

	// The window, mono at automix.BeatRate, for the model to hear, when
	// there is one.
	hear *automix.Resampler
	mono []float32
	keep bool

	// The window as it is, two channels, for its stems, when they are
	// to be parted.
	part bool
	pcm  []float32
}

func newEdgeMeter(rate int, start time.Duration) *edgeMeter {
	m := &edgeMeter{
		rate:  float64(rate),
		start: start,
		live:  beat.NewLive(rate),
		key:   newPitchMeter(rate),
		step:  max(1, int(envStep.Seconds()*float64(rate))),
		lowA:  1 - math.Exp(-2*math.Pi*150/float64(rate)),
	}
	return m
}

// write takes frames of ch channels, interleaved.
func (m *edgeMeter) write(frames []float32, ch int) {
	if m.keep {
		if m.hear == nil {
			m.hear = automix.NewResampler(int(m.rate), ch, automix.BeatRate)
		}
		m.mono = m.hear.Push(m.mono, frames)
	}
	stereo := frames
	if ch != 2 {
		stereo = make([]float32, len(frames)/ch*2)
		for i := 0; i+ch <= len(frames); i += ch {
			stereo[i/ch*2], stereo[i/ch*2+1] = frames[i], frames[i+min(1, ch-1)]
		}
	}
	if m.part {
		m.pcm = append(m.pcm, stereo...)
	}
	for _, b := range m.live.Write(stereo) {
		m.beats = append(m.beats, m.start+b)
	}
	for i := 0; i+1 < len(stereo); i += 2 {
		x := float64(stereo[i]+stereo[i+1]) / 2
		m.low += m.lowA * (x - m.low)
		m.lowSum += m.low * m.low
		if m.lowN++; m.lowN == m.step {
			m.lows = append(m.lows, m.lowSum/float64(m.lowN))
			m.lowSum, m.lowN = 0, 0
		}
		if m.key.add(float32(x)) {
			m.measure()
		}
	}
}

// measure adds a full measure's pitch classes and bands.
func (m *edgeMeter) measure() {
	cls, ok := m.key.measure()
	if ok {
		for c, v := range cls {
			m.chroma[c] += v
		}
	}
	n := m.key.size()
	hz := m.rate / float64(n)
	for k := 1; k < n/2; k++ {
		re, im := real(m.key.fft[k]), imag(m.key.fft[k])
		f := float64(k) * hz
		switch {
		case f < toneLow:
			m.energy[0] += re*re + im*im
		case f < toneHigh:
			m.energy[1] += re*re + im*im
		default:
			m.energy[2] += re*re + im*im
		}
	}
}

// listen keeps the window for find to hear, if there is one.
func (m *edgeMeter) listen(find BeatFinder) {
	m.keep = find != nil
}

// heard is the edge measured, its beats as find hears them where it can,
// in time.
func (m *edgeMeter) heard(ctx context.Context, find BeatFinder) edge {
	e := m.result()
	if find == nil || len(m.mono) == 0 {
		return e
	}
	ctx, cancel := context.WithTimeout(ctx, modelWait)
	defer cancel()
	if g, err := find(ctx, m.mono); err == nil {
		e.fromModel(g, m.start)
	}
	m.mono = nil
	return e
}

// result is the edge measured.
func (m *edgeMeter) result() edge {
	e := edge{bpm: m.live.BPM(), confidence: m.live.Confidence(), beats: m.beats, bar: -1, key: -1}
	if total := m.energy[0] + m.energy[1] + m.energy[2]; total > 0 {
		for i := range e.tone {
			e.tone[i] = m.energy[i] / total
		}
	}
	e.key, e.major, e.keyConf = keyOf(m.chroma)
	e.bar = m.barStart()
	return e
}

// barStart is the index in the beats of one that starts a bar, of four
// beats: the phase whose beats carry the most low end, where a kick and a
// bass note land on the first beat more than on the others. -1 where no
// phase stands out from the rest.
func (m *edgeMeter) barStart() int {
	if len(m.beats) < 8 || len(m.lows) == 0 {
		return -1
	}
	var sum [4]float64
	var n [4]int
	// The low end just after each beat: a beat may be found a few
	// milliseconds early, and the step that holds it then holds the tail
	// of the beat before.
	span := max(1, int(barLook/envStep))
	for i, b := range m.beats {
		k := int((b - m.start + envStep/2) / envStep)
		if k < 0 || k+span > len(m.lows) {
			continue
		}
		var v float64
		for _, l := range m.lows[k : k+span] {
			v += l
		}
		sum[i%4] += v / float64(span)
		n[i%4]++
	}
	best, all := -1, 0.0
	for p := range 4 {
		if n[p] == 0 {
			return -1
		}
		sum[p] /= float64(n[p])
		all += sum[p] / 4
		if best < 0 || sum[p] > sum[best] {
			best = p
		}
	}
	// A quarter more than the mean, or the phases are as alike as noise.
	if all <= 0 || sum[best] < 1.25*all {
		return -1
	}
	return best
}

// keyOf is the key whose profile best matches chroma, and how far it stands
// out from the next best of the twenty-four: -1 with no sound at all.
func keyOf(chroma [12]float64) (key int, major bool, conf float64) {
	key, major, best, next := KeyOf(chroma)
	if key < 0 {
		return -1, false, 0
	}
	// Ten times the gap to the next likeliest: 0.1 of correlation is a
	// clear key; most music measured stands within 0.02 of a neighbour
	// only when it is not in one key at all.
	return key, major, min(1, max(0, (best-next)*10))
}
