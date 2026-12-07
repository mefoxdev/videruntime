// Package vtsynth renders a vtune.Song to PCM.
//
// It is the synthesizer of the Vtune editor (github.com/mefoxdev/vtune,
// internal/synth, commit 0e80ead), copied here so that a game plays its .vtune
// music exactly as the editor does. Keep the two in step.
// Rendering is a pure,
// deterministic function of the song and the sample rate: integer sample
// positions, a fixed noise seed, no global state, no time or randomness.
//
// Timing: one row is a sixteenth note, so a row lasts 15/BPM seconds. Row
// boundaries are computed from the absolute row index in integer arithmetic,
// so rounding never accumulates over a long song.
//
// Cells: a note (Pitch 0..127, MIDI numbering, 69 = A4 = 440 Hz) starts a
// voice on its channel. An empty cell (Pitch -1) with Volume > 0 lets the
// voice go on; an empty cell with Volume 0 is note-off. A voice also ends at
// the next note of the same channel or at the end of the song.
package vtsynth

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"

	"github.com/mefoxdev/vide-formats/vtune"
)

// Limits.
const (
	MinSampleRate = 8000
	MaxSampleRate = 192000
	MaxSeconds    = 600 // longest song Render accepts
	// MasterGain keeps the sum of all channels below full scale.
	MasterGain = 0.8

	// Shortest attack and release, whatever the envelope says: a level that
	// jumps is a click.
	minAttackMs  = 1.0
	minReleaseMs = 2.0
)

// ErrTooLong is returned when the song would exceed MaxSeconds.
var ErrTooLong = errors.New("synth: song is too long")

// Freq returns the frequency in Hz of a MIDI pitch.
func Freq(pitch int) float64 { return 440 * math.Pow(2, float64(pitch-69)/12) }

// RowStart returns the first sample of the given absolute row (row 0 = 0).
func RowStart(row int, bpm, sampleRate int) int {
	return int(int64(row) * int64(sampleRate) * 15 / int64(bpm))
}

// TotalRows is the number of rows played by one pass through Order.
func TotalRows(s *vtune.Song) int {
	n := 0
	for _, o := range s.Order {
		if o >= 0 && o < len(s.Patterns) {
			n += len(s.Patterns[o].Rows)
		}
	}
	return n
}

// Frames is the exact length in samples of Render's result.
func Frames(s *vtune.Song, sampleRate int) int {
	return RowStart(TotalRows(s), s.BPM, sampleRate)
}

func checkArgs(s *vtune.Song, sampleRate int) error {
	if s == nil {
		return errors.New("synth: nil song")
	}
	if err := s.Validate(); err != nil {
		return err
	}
	if sampleRate < MinSampleRate || sampleRate > MaxSampleRate {
		return fmt.Errorf("synth: sample rate %d out of range %d..%d", sampleRate, MinSampleRate, MaxSampleRate)
	}
	return nil
}

// Render synthesizes one pass of the song (Order once) as mono float32 in
// -1..1. Looping is the player's business.
func Render(s *vtune.Song, sampleRate int) ([]float32, error) {
	return RenderInto(nil, s, sampleRate)
}

// RenderInto is Render that reuses the memory of dst when it is big enough (the
// player renders the song again after every edit, and a new buffer of tens of
// megabytes each time keeps the garbage collector busy). The result may share
// dst's array; do not use dst while the result is in use.
func RenderInto(dst []float32, s *vtune.Song, sampleRate int) ([]float32, error) {
	if err := checkArgs(s, sampleRate); err != nil {
		return nil, err
	}
	total := Frames(s, sampleRate)
	if total > MaxSeconds*sampleRate {
		return nil, ErrTooLong
	}
	var out []float32
	if cap(dst) >= total {
		out = dst[:total]
		clear(out)
	} else {
		out = make([]float32, total)
	}
	if total == 0 {
		return out, nil
	}
	// Flatten the order into one list of rows: rows[r][ch].
	rows := make([][]vtune.Note, 0, TotalRows(s))
	for _, o := range s.Order {
		rows = append(rows, s.Patterns[o].Rows...)
	}
	// Every channel is mixed at full gain, then the whole song is scaled down
	// once if its loudest moment would pass MasterGain. This is a single linear
	// factor: nothing is clipped or saturated (a limiter or a clip distorts, and
	// that is what stacked voices sounded like), and neither the number of
	// channels nor an empty channel changes the loudness of a quiet song.
	plans := make([]channelPlan, len(s.Channels))
	parallel(len(plans), func(ch int) {
		plans[ch] = planChannel(rows, ch, s.Channels[ch], s.BPM, sampleRate, MasterGain)
	})
	wins := windows(total)
	peaks := make([]float64, len(wins))
	parallel(len(wins), func(w int) {
		lo, hi := wins[w][0], wins[w][1]
		for _, p := range plans { // in channel order, as the sum must be the same in every run
			p.render(out, lo, hi)
		}
		peaks[w] = peakOf(out[lo:hi])
	})
	peak := 0.0
	for _, p := range peaks {
		peak = math.Max(peak, p)
	}
	if peak > MasterGain {
		k := float32(MasterGain / peak)
		parallel(len(wins), func(w int) {
			part := out[wins[w][0]:wins[w][1]]
			for i := range part {
				part[i] *= k
			}
		})
	}
	return out, nil
}

// minParallelFrames is the shortest song that is rendered by several workers
// (3 seconds): below that the work is smaller than the cost of sharing it.
const minParallelFrames = 3 * 44100

// Workers is how many goroutines render a song at once. A test sets it to
// compare with a single worker.
//
// On a computer it leaves one core to the interface and the audio and uses at
// most 6. A phone gets two at most: its cores are of different speeds, its
// audio thread and its interface thread must never wait for a core, and a
// render that takes every core for a moment (as it does when the song is
// edited while it plays) makes the sound stutter and the timeline jerk, which
// is worse than a render that takes a little longer.
var Workers = func() int {
	n := max(1, runtime.GOMAXPROCS(0)-1)
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return min(2, n)
	}
	return min(6, n)
}

// windows splits [0, total) into parts for the workers.
func windows(total int) [][2]int {
	n := Workers()
	if total < minParallelFrames {
		n = 1
	}
	size := (total + n - 1) / n
	var out [][2]int
	for lo := 0; lo < total; lo += size {
		out = append(out, [2]int{lo, min(total, lo+size)})
	}
	return out
}

// parallel runs f(0..n-1), each in its own goroutine, and waits for all.
func parallel(n int, f func(i int)) {
	if n == 1 {
		f(0)
		return
	}
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			f(i)
		}()
	}
	wg.Wait()
}

// peakOf is the largest absolute sample.
func peakOf(b []float32) float64 {
	m := 0.0
	for _, v := range b {
		m = math.Max(m, math.Abs(float64(v)))
	}
	return m
}

// segment is one note of a channel as rows: from start to end (exclusive).
type segment struct{ start, end, pitch, vol int }

// segments lists the notes of channel ch. A note ends at the next note, at a
// note-off, or at the end of the song.
func segments(rows [][]vtune.Note, ch int) []segment {
	var out []segment
	cur := -1
	closeAt := func(r int) {
		if cur >= 0 {
			out[cur].end = r
			cur = -1
		}
	}
	for r, row := range rows {
		n := row[ch]
		switch {
		case n.Pitch >= 0:
			closeAt(r)
			out = append(out, segment{start: r, pitch: n.Pitch, vol: n.Volume})
			cur = len(out) - 1
		case n.Volume == 0: // note-off
			closeAt(r)
		}
	}
	closeAt(len(rows))
	return out
}

// planChannel works out the notes of one channel: their voices, slides and joins.
func planChannel(rows [][]vtune.Note, ch int, c vtune.Channel, bpm, sr int, gain float32) channelPlan {
	chVol := float64(c.Volume) / 100
	if chVol == 0 {
		return channelPlan{}
	}
	segs := segments(rows, ch)
	voices := make([]voice, len(segs))
	for i, sg := range segs {
		voices[i] = voice{wave: c.Wave, duty: c.Duty, freq: Freq(sg.pitch), sr: sr, seed: seedFor(ch, sg.start), env: newEnv(c.Envelope(), sr)}
	}
	// Glides: where a note is directly followed by another (no note-off between
	// them) the pitch moves smoothly from one to the other. The slide ends at
	// the change with GlidePre, begins at it with GlidePost, and spans both
	// sides with both. Both voices follow the same curve, so the end of the
	// first (its release) and the start of the second do not jump in pitch.
	join := make([]bool, len(segs)) // join[i]: note i+1 goes on from note i
	if c.GlidePre || c.GlidePost {
		ms := c.GlideTime()
		for i := 0; i+1 < len(segs); i++ {
			A, B := segs[i], segs[i+1]
			if A.end != B.start {
				continue
			}
			a0, b, e := RowStart(A.start, bpm, sr), RowStart(B.start, bpm, sr), RowStart(B.end, bpm, sr)
			glideN := int(int64(ms) * int64(sr) / 1000)
			pre, post := 0, 0
			if c.GlidePre {
				pre = min(glideN, b-a0)
			}
			if c.GlidePost {
				post = min(glideN, e-b)
			}
			if pre+post == 0 {
				continue
			}
			join[i] = true
			w0, w1 := b-pre, b+post
			fa, fb := voices[i].freq, voices[i+1].freq
			voices[i].glides = append(voices[i].glides, newGlide(false, w0-a0, w1-a0, fa, fb))
			voices[i+1].glides = append(voices[i+1].glides, newGlide(true, w0-b, w1-b, fa, fb))
		}
	}
	// Joined notes go on from the phase and the level where the previous note
	// stopped. They are worked out here, for the whole channel and without
	// running the voices (see voice.advance), so that a window of the song never
	// has to render the notes before it just to find them out.
	for i := 0; i+1 < len(segs); i++ {
		if !join[i] {
			continue
		}
		a, b := RowStart(segs[i].start, bpm, sr), RowStart(segs[i].end, bpm, sr)
		amp := gain * float32(chVol*float64(segs[i].vol)/100)
		next := &voices[i+1]
		next.phase0 = voices[i].advance(b - a)
		ampNext := gain * float32(chVol*float64(segs[i+1].vol)/100)
		if ampNext > 0 && b > a {
			// The same absolute level as where the previous note stopped, then
			// on to its own level over the glide time (a note of another volume
			// slides in level as it slides in pitch, with no step).
			next.env.start = math.Min(4, voices[i].env.level(b-a-1)*float64(amp)/float64(ampNext))
			nextLen := RowStart(segs[i+1].end, bpm, sr) - b
			next.env.attack = max(next.env.attack, min(int(int64(c.GlideTime())*int64(sr)/1000), nextLen))
		}
	}
	p := channelPlan{voices: voices, join: join, starts: make([]int, len(segs)), ends: make([]int, len(segs)), amps: make([]float32, len(segs))}
	for i, sg := range segs {
		p.starts[i], p.ends[i] = RowStart(sg.start, bpm, sr), RowStart(sg.end, bpm, sr)
		p.amps[i] = gain * float32(chVol*float64(sg.vol)/100)
	}
	return p
}

// channelPlan is a channel ready to be rendered: its voices with their slides
// and joins worked out, and where each one starts and ends (in samples). It is
// not changed while rendering, so any number of workers may use it.
type channelPlan struct {
	voices       []voice
	join         []bool
	starts, ends []int // of the held part of every note
	amps         []float32
}

// render adds the channel to out[lo:hi] only.
func (p channelPlan) render(out []float32, lo, hi int) {
	for i := range p.voices {
		a, b := p.starts[i], p.ends[i]
		// The release sounds after the note has ended (up to the end of the
		// song), except when the next note is joined to this one: then the next
		// note goes on from this one's phase and level, and nothing is left to
		// fade out (two voices of one pitch in different phases would
		// interfere, and the glide would pump and sound torn).
		end := min(len(out), b+p.voices[i].env.release)
		if p.join[i] {
			end = b
		}
		if a >= hi {
			break // the notes are in order: no later one is in this window
		}
		vlo, vhi := max(0, lo-a), min(end-a, hi-a)
		if vhi <= vlo {
			continue
		}
		p.voices[i].mix(out[a:end], b-a, p.amps[i], vlo, vhi)
	}
}

// advance is the phase of the voice after n samples, worked out without
// running it. It adds up the same steps as mix does: the pitch is constant, or,
// with slides, set every 8 samples.
func (v voice) advance(n int) float64 {
	phase := v.phase0
	if len(v.glides) == 0 {
		phase += float64(n) * v.freq / float64(v.sr)
	} else {
		for i := 0; i < n; i += 8 {
			inc := v.freqAt(i) / float64(v.sr)
			phase += float64(min(8, n-i)) * inc
		}
	}
	return phase - math.Floor(phase)
}

// seedFor gives every voice its own fixed noise seed.
func seedFor(ch, row int) uint32 {
	x := uint32(ch+1)*0x9E3779B1 ^ uint32(row+1)*0x85EBCA6B
	x ^= x >> 15
	if x&0x7FFF == 0 {
		x = 1
	}
	return x
}

// voice is one sounding note.
type voice struct {
	wave vtune.Wave
	duty int
	freq float64
	sr   int
	seed uint32
	env  env
	// phase0 is the phase the voice starts at (a joined note goes on from the
	// phase of the previous one).
	phase0 float64
	// glides bend the pitch around a change to a neighbouring note.
	glides []glide
}

// glide is a slide of the pitch from one note to the next, in samples counted
// from the start of the voice (w0 may be negative for the voice that starts
// inside the slide).
type glide struct {
	in     bool // false: leaving this note for the next; true: arriving from the previous
	w0, w1 int  // the slide runs from sample w0 to sample w1
	from   float64
	to     float64 // frequencies (Hz) of the previous and the next note
	ln     float64 // log(to/from), worked out once
}

// at is the frequency of the slide at sample i: a smoothstep in the logarithm
// of the frequency, which is even in semitones. Outside the window it is one of
// the two ends, which costs no exponential.
func (g glide) at(i int) float64 {
	if i <= g.w0 {
		return g.from
	}
	if i >= g.w1 {
		return g.to
	}
	k := float64(i-g.w0) / float64(g.w1-g.w0)
	k = k * k * (3 - 2*k)
	return g.from * math.Exp(k*g.ln)
}

// newGlide makes a slide from frequency from to frequency to between samples
// w0 and w1.
func newGlide(in bool, w0, w1 int, from, to float64) glide {
	return glide{in: in, w0: w0, w1: w1, from: from, to: to, ln: math.Log(to / from)}
}

// freqAt is the frequency of the voice at sample i, with its slides.
func (v voice) freqAt(i int) float64 {
	f := v.freq
	for _, g := range v.glides {
		if (g.in && i < g.w1) || (!g.in && i >= g.w0) {
			f = g.at(i)
		}
	}
	return f
}

// env is an ADSR envelope in samples.
type env struct {
	attack, decay, release int
	sustain                float64 // 0..1
	// start is the level the attack rises from (0 for a note that starts the
	// sound; the level of the previous note for a note joined to it).
	start float64
}

func newEnv(e vtune.Envelope, sr int) env {
	ms := func(v int) int { return int(int64(v) * int64(sr) / 1000) }
	return env{
		attack:  max(ms(e.Attack), int(minAttackMs*float64(sr)/1000)),
		decay:   ms(e.Decay),
		release: max(ms(e.Release), int(minReleaseMs*float64(sr)/1000)),
		sustain: float64(e.Sustain) / 100,
	}
}

// level is the envelope at sample i of a note that is still held: it rises to 1
// over the attack, falls to the sustain level over the decay, and stays there.
func (e env) level(i int) float64 {
	if i < e.attack {
		return e.start + (1-e.start)*float64(i+1)/float64(e.attack)
	}
	i -= e.attack
	if i < e.decay {
		return 1 - (1-e.sustain)*float64(i)/float64(e.decay)
	}
	return e.sustain
}

// envIter evaluates the envelope sample by sample without a call chain and
// without divisions in the loop (the slopes are worked out once). It gives the
// same values as env.at; the synth is run for minutes of audio, so this loop
// is where the time goes.
type envIter struct {
	attack, decay, held int
	start, sustain      float64
	atkK, decK          float64 // slope per sample of the attack and of the decay
	from, relK          float64 // level at the end of the held part; release slope
}

func newEnvIter(e env, held int) envIter {
	it := envIter{attack: e.attack, decay: e.decay, held: held, start: e.start, sustain: e.sustain}
	it.atkK = (1 - e.start) / float64(max(1, e.attack))
	it.decK = (1 - e.sustain) / float64(max(1, e.decay))
	if held > 0 {
		it.from = e.level(held - 1)
	}
	it.relK = 1 / float64(max(1, e.release))
	return it
}

// next is the envelope at sample i (samples are asked for in order).
func (it *envIter) next(i int) float64 {
	if i < it.held {
		if i < it.attack {
			return it.start + it.atkK*float64(i+1)
		}
		if j := i - it.attack; j < it.decay {
			return 1 - it.decK*float64(j)
		}
		return it.sustain
	}
	if it.held <= 0 {
		return 0
	}
	if g := it.from * (1 - float64(i-it.held)*it.relK); g > 0 {
		return g
	}
	return 0
}

// at is the envelope at sample i of a note that is held for held samples and
// then released: after that it falls from where it was to 0 over the release.
func (e env) at(i, held int) float64 {
	if i < held {
		return e.level(i)
	}
	if held <= 0 {
		return 0
	}
	from := e.level(held - 1)
	return from * math.Max(0, 1-float64(i-held)/float64(e.release))
}

// mix adds the voice to dst with the given amplitude. The note is held for the
// first held samples of dst; the rest of dst is its release.
func (v voice) mix(dst []float32, held int, amp float32, lo, hi int) {
	if amp == 0 || len(dst) == 0 {
		return
	}
	// Only dst[lo:hi] is written, and the voice is run only that far. This lets
	// several workers render different parts of the song at once.
	n := min(hi, len(dst))
	duty := float64(v.duty) / 100
	if v.duty == 0 {
		duty = 0.5
	}
	inc := v.freq / float64(v.sr)
	sliding := len(v.glides) > 0
	ev := newEnvIter(v.env, held)
	phase := v.phase0
	lfsr := v.seed
	noiseOut := float32(1)
	for i := 0; i < n; i++ {
		if sliding && i&7 == 0 { // a slide is slow: its pitch is set every 8 samples (0.2 ms)
			inc = v.freqAt(i) / float64(v.sr)
		}
		var s float32
		switch v.wave {
		case vtune.Sine:
			s = fastSin(phase)
		case vtune.Square:
			// PolyBLEP: the two edges are smoothed so that they do not fold
			// back into the audible range as inharmonic whistles.
			s = -1
			if phase < duty {
				s = 1
			}
			s += float32(blep(phase, inc))
			x := phase + 1 - duty // phase < 1 and 0 < duty < 1: x is in (0, 2)
			if x >= 1 {
				x--
			}
			s -= float32(blep(x, inc))
		case vtune.Triangle:
			s = float32(4*math.Abs(phase-0.5) - 1)
		case vtune.Saw:
			s = float32(2*phase-1) - float32(blep(phase, inc))
		case vtune.Noise:
			s = noiseOut
		}
		if i >= lo && i < hi {
			dst[i] += s * amp * float32(ev.next(i))
		}
		phase += inc
		if phase >= 1 {
			phase -= math.Floor(phase)
			if v.wave == vtune.Noise {
				// 15-bit LFSR, taps 0 and 1, clocked once per period.
				bit := (lfsr ^ lfsr>>1) & 1
				lfsr = lfsr>>1 | bit<<14
				lfsr &= 0x7FFF
				if lfsr&1 == 1 {
					noiseOut = 1
				} else {
					noiseOut = -1
				}
			}
		}
	}

}

// blep is the PolyBLEP correction for a step at phase 0: t is the phase, dt the
// phase increment per sample.
func blep(t, dt float64) float64 {
	switch {
	case t < dt:
		t /= dt
		return t + t - t*t - 1
	case t > 1-dt:
		t = (t - 1) / dt
		return t*t + t + t + 1
	}
	return 0
}

// Preview renders a single note for auditioning in the editor.
// ms is the length in milliseconds (1..5000).
func Preview(c vtune.Channel, pitch, volume, ms, sampleRate int) ([]float32, error) {
	if sampleRate < MinSampleRate || sampleRate > MaxSampleRate {
		return nil, fmt.Errorf("synth: sample rate %d out of range", sampleRate)
	}
	if pitch < 0 || pitch > 127 || volume < 0 || volume > 100 || ms < 1 || ms > 5000 {
		return nil, errors.New("synth: bad preview arguments")
	}
	out := make([]float32, sampleRate*ms/1000)
	v := voice{wave: c.Wave, duty: c.Duty, freq: Freq(pitch), sr: sampleRate, seed: seedFor(0, 0), env: newEnv(c.Envelope(), sampleRate)}
	// The note is held for the part of the preview that is left once the
	// release has room to sound (at least half of it).
	held := max(len(out)/2, len(out)-v.env.release)
	v.mix(out, held, MasterGain*float32(c.Volume)/100*float32(volume)/100, 0, len(out))
	return out, nil
}

// sinTab is one period of a sine, 2048 steps (and a few more so that the
// interpolation never reads past the end).
var sinTab = func() (t [2051]float32) {
	for i := range t {
		t[i] = float32(math.Sin(2 * math.Pi * float64(i) / 2048))
	}
	return
}()

// fastSin is sin(2*pi*phase) for phase in [0, 1), from a table with linear
// interpolation: an error below 1.3e-6 (about -118 dB), several times faster
// than math.Sin, which was a third of the time of rendering a song.
func fastSin(phase float64) float32 {
	x := phase * 2048
	i := int(x)
	f := float32(x - float64(i))
	return sinTab[i] + (sinTab[i+1]-sinTab[i])*f
}
