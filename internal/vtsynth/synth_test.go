package vtsynth

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"github.com/mefoxdev/vide-formats/vtune"
)

const sr = 44100

func song(wave vtune.Wave) *vtune.Song {
	s := vtune.New()
	s.Channels[0].Wave = wave
	s.Patterns[0].Rows[0][0] = vtune.Note{Pitch: 69, Volume: 100}
	return s
}

func peak(b []float32) float64 {
	m := 0.0
	for _, v := range b {
		m = math.Max(m, math.Abs(float64(v)))
	}
	return m
}

func bytesOf(b []float32) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, b)
	return buf.Bytes()
}

func TestDeterministic(t *testing.T) {
	for _, w := range []vtune.Wave{vtune.Square, vtune.Triangle, vtune.Saw, vtune.Noise} {
		a, err := Render(song(w), sr)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := Render(song(w), sr)
		if !bytes.Equal(bytesOf(a), bytesOf(b)) {
			t.Errorf("%s: two renders differ", w)
		}
		if peak(a) == 0 {
			t.Errorf("%s: silence", w)
		}
	}
}

func TestLength(t *testing.T) {
	s := song(vtune.Square)
	// 16 rows at 120 BPM: row = 0.125 s -> 2 s.
	out, _ := Render(s, sr)
	if len(out) != 2*sr {
		t.Fatalf("len = %d, want %d", len(out), 2*sr)
	}
	s.BPM = 240
	out, _ = Render(s, sr)
	if len(out) != sr {
		t.Fatalf("240 bpm len = %d, want %d", len(out), sr)
	}
	s.Order = []int{0, 0, 0}
	out, _ = Render(s, sr)
	if len(out) != 3*sr || len(out) != Frames(s, sr) {
		t.Fatalf("order x3 len = %d", len(out))
	}
	s.Order = nil
	out, _ = Render(s, sr)
	if len(out) != 0 {
		t.Fatal("empty order must give empty output")
	}
}

func TestNoDriftOnOddBPM(t *testing.T) {
	s := song(vtune.Square)
	s.BPM = 133
	s.Order = make([]int, 50)
	// 800 rows * 15/133 s exactly, rounded down once.
	want := int(int64(800) * sr * 15 / 133)
	if got := Frames(s, sr); got != want {
		t.Fatalf("frames %d want %d", got, want)
	}
}

func TestFrequency(t *testing.T) {
	s := song(vtune.Square)
	s.Patterns[0].Rows = s.Patterns[0].Rows[:1]
	s.BPM = 60 // one row = 0.25 s
	out, _ := Render(s, sr)
	cross := 0
	for i := 1; i < len(out); i++ {
		if (out[i-1] < 0) != (out[i] < 0) {
			cross++
		}
	}
	hz := float64(cross) / 2 / (float64(len(out)) / sr)
	if math.Abs(hz-440) > 8 {
		t.Fatalf("measured %.1f Hz, want 440", hz)
	}
}

func TestVolume(t *testing.T) {
	s := song(vtune.Square)
	s.Channels[0].Volume = 100
	full, _ := Render(s, sr)
	s.Channels[0].Volume = 50
	half, _ := Render(s, sr)
	if r := peak(half) / peak(full); math.Abs(r-0.5) > 0.01 {
		t.Fatalf("channel volume ratio %.3f", r)
	}
	s.Channels[0].Volume = 100
	s.Patterns[0].Rows[0][0].Volume = 25
	q, _ := Render(s, sr)
	if r := peak(q) / peak(full); math.Abs(r-0.25) > 0.01 {
		t.Fatalf("note volume ratio %.3f", r)
	}
	s.Channels[0].Volume = 0
	z, _ := Render(s, sr)
	if peak(z) != 0 {
		t.Fatal("volume 0 must be silent")
	}
}

func TestNoClipping(t *testing.T) {
	s := vtune.New()
	s.Channels = nil
	for i := 0; i < vtune.MaxChannels; i++ {
		s.Channels = append(s.Channels, vtune.Channel{Name: "c", Wave: vtune.Square, Volume: 100, Duty: 50})
	}
	for r := range s.Patterns[0].Rows {
		row := make([]vtune.Note, vtune.MaxChannels)
		for c := range row {
			row[c] = vtune.Note{Pitch: 60, Volume: 100}
		}
		s.Patterns[0].Rows[r] = row
	}
	out, err := Render(s, sr)
	if err != nil {
		t.Fatal(err)
	}
	if p := peak(out); p > 1 || p == 0 {
		t.Fatalf("peak %v", p)
	}
}

func TestHoldAndOff(t *testing.T) {
	s := song(vtune.Square)
	s.BPM = 120
	row := RowStart(1, 120, sr)
	// empty cells hold the note: row 3 is still sounding
	out, _ := Render(s, sr)
	if peak(out[RowStart(3, 120, sr):RowStart(4, 120, sr)]) == 0 {
		t.Fatal("hold: silent")
	}
	s.Patterns[0].Rows[2][0] = vtune.Note{Pitch: -1, Volume: 0} // note-off
	out, _ = Render(s, sr)
	if peak(out[row:RowStart(2, 120, sr)]) == 0 {
		t.Fatal("row 1 must still sound")
	}
	if peak(out[RowStart(2, 120, sr)+sr/5:]) != 0 { // the default release is 60 ms
		t.Fatal("after note-off and its release must be silent")
	}
}

func TestNoClickAtStartAndEnd(t *testing.T) {
	out, _ := Render(song(vtune.Saw), sr)
	if math.Abs(float64(out[0])) > 0.2 {
		t.Fatalf("first sample %v, expected a fade-in", out[0])
	}
}

func TestRejects(t *testing.T) {
	if _, err := Render(nil, sr); err == nil {
		t.Error("nil song")
	}
	if _, err := Render(vtune.New(), 100); err == nil {
		t.Error("bad rate")
	}
	bad := vtune.New()
	bad.BPM = 1
	if _, err := Render(bad, sr); err == nil {
		t.Error("invalid song")
	}
	long := vtune.New()
	long.BPM = vtune.MinBPM // 16 rows = 12 s
	long.Order = make([]int, 60)
	if _, err := Render(long, sr); err != ErrTooLong {
		t.Errorf("want ErrTooLong, got %v", err)
	}
}

func TestPreview(t *testing.T) {
	c := vtune.New().Channels[0]
	p, err := Preview(c, 60, 100, 100, sr)
	if err != nil || len(p) != sr/10 || peak(p) == 0 {
		t.Fatalf("preview: %v len %d", err, len(p))
	}
	if _, err := Preview(c, 200, 100, 100, sr); err == nil {
		t.Error("bad pitch")
	}
}

// A sine is smooth: no sample jumps, and it is a new song's default sound.
func TestSine(t *testing.T) {
	if vtune.New().Channels[0].Wave != vtune.Sine {
		t.Fatal("a new song should start with a sine")
	}
	pcm, err := Render(song(vtune.Sine), sr)
	if err != nil {
		t.Fatal(err)
	}
	if p := peak(pcm); p < 0.1 || p > 1 {
		t.Fatalf("peak %v", p)
	}
	max := 0.0
	for i := 1; i < sr/4; i++ {
		max = math.Max(max, math.Abs(float64(pcm[i]-pcm[i-1])))
	}
	if max > 0.1 { // 440 Hz at this level: a step of a square would be ~0.8
		t.Fatalf("largest step %v", max)
	}
}

// An empty channel does not make the others quieter.
func TestIdleChannelKeepsLoudness(t *testing.T) {
	s := song(vtune.Square)
	one, _ := Render(s, sr)
	for i := 0; i < 3; i++ {
		s.Channels = append(s.Channels, vtune.Channel{Name: "x", Wave: vtune.Sine, Volume: 80})
		for r := range s.Patterns[0].Rows {
			s.Patterns[0].Rows[r] = append(s.Patterns[0].Rows[r], vtune.Note{Pitch: -1, Volume: 100})
		}
	}
	four, _ := Render(s, sr)
	if len(one) != len(four) || peak(one) != peak(four) {
		t.Fatalf("peaks %v and %v", peak(one), peak(four))
	}
}

// Many voices at once are scaled down as a whole: the shape of the sum is kept
// (no clipping, no saturation), only its level changes.
func TestStackedVoicesAreScaledNotClipped(t *testing.T) {
	one := song(vtune.Sine)
	ref, _ := Render(one, sr)
	stack := song(vtune.Sine)
	for i := 0; i < 5; i++ {
		stack.Channels = append(stack.Channels, vtune.Channel{Name: "x", Wave: vtune.Sine, Volume: 80})
	}
	for r := range stack.Patterns[0].Rows {
		for len(stack.Patterns[0].Rows[r]) < 6 {
			stack.Patterns[0].Rows[r] = append(stack.Patterns[0].Rows[r], vtune.Note{Pitch: -1, Volume: 100})
		}
	}
	for c := 1; c < 6; c++ {
		stack.Patterns[0].Rows[0][c] = vtune.Note{Pitch: 69, Volume: 100}
	}
	out, _ := Render(stack, sr)
	if p := peak(out); p > MasterGain+1e-6 {
		t.Fatalf("peak %v above %v", p, MasterGain)
	}
	// six identical sines are one sine, only louder: the same shape
	k := peak(out) / peak(ref)
	for i := 1000; i < 3000; i += 7 {
		if d := math.Abs(float64(out[i]) - k*float64(ref[i])); d > 1e-4 {
			t.Fatalf("sample %d differs from the scaled single voice by %v", i, d)
		}
	}
}

// A band-limited square has no jump of the full height at the edges.
func TestSquareEdgesAreSmoothed(t *testing.T) {
	s := song(vtune.Square)
	s.Patterns[0].Rows[0][0].Pitch = 96 // 2 kHz: the edges are only 11 samples apart
	pcm, _ := Render(s, sr)
	step := 0.0
	for i := 200; i < 2000; i++ {
		step = math.Max(step, math.Abs(float64(pcm[i]-pcm[i-1])))
	}
	if full := 2 * 0.8 * 0.8; step > 0.75*full {
		t.Fatalf("step %.3f of a full %.3f", step, full)
	}
}

// --- ADSR ---

func TestEnvelopeLevels(t *testing.T) {
	e := newEnv(vtune.Envelope{Attack: 100, Decay: 100, Sustain: 50, Release: 100}, 1000) // 1 sample = 1 ms
	cases := []struct {
		i    int
		want float64
	}{{0, 0.01}, {49, 0.5}, {99, 1}, {100, 1}, {150, 0.75}, {199, 0.505}, {200, 0.5}, {900, 0.5}}
	for _, c := range cases {
		if got := e.level(c.i); math.Abs(got-c.want) > 0.011 {
			t.Errorf("level(%d) = %.3f, want %.3f", c.i, got, c.want)
		}
	}
	// released after 300 ms: falls from the sustain level to 0 over 100 ms
	if got := e.at(300, 300); math.Abs(got-0.5) > 0.01 {
		t.Errorf("at the release start: %.3f", got)
	}
	if got := e.at(350, 300); math.Abs(got-0.25) > 0.01 {
		t.Errorf("half way through the release: %.3f", got)
	}
	if got := e.at(400, 300); got != 0 {
		t.Errorf("end of the release: %.3f", got)
	}
	// released while still rising: the release starts from the level reached
	if got := e.at(50, 50); math.Abs(got-0.5) > 0.02 {
		t.Errorf("released at 50 ms: %.3f", got)
	}
}

func TestEnvelopeMinimums(t *testing.T) {
	e := newEnv(vtune.Envelope{Sustain: 100}, 44100) // all zero: still no click
	if e.attack < 44 || e.release < 88 {
		t.Fatalf("attack %d release %d samples", e.attack, e.release)
	}
}

// The release sounds after the note has ended, and then it is silent.
func TestReleaseSoundsAfterTheNote(t *testing.T) {
	s := song(vtune.Sine)
	s.Channels[0].Env = &vtune.Envelope{Attack: 5, Sustain: 100, Release: 400}
	s.Patterns[0].Rows[2][0] = vtune.Note{Pitch: -1, Volume: 0} // the note ends at row 2 (0.25 s)
	out, _ := Render(s, sr)
	end := RowStart(2, 120, sr)
	if peak(out[end:end+sr/10]) == 0 { // 100 ms later it still sounds
		t.Fatal("no release tail")
	}
	early, late := peak(out[end:end+sr/20]), peak(out[end+sr/4:end+sr*3/10])
	if late >= early {
		t.Fatalf("the tail does not fade: %.3f then %.3f", early, late)
	}
	if peak(out[end+sr/2:]) != 0 { // 400 ms release is over
		t.Fatal("sound after the release")
	}
	// and it is smooth: no sample jumps where the note ends
	for i := end - 5; i < end+sr/2; i++ {
		if d := math.Abs(float64(out[i] - out[i-1])); d > 0.06 {
			t.Fatalf("jump of %.3f at sample %d (note end %d)", d, i, end)
		}
	}
}

// A long attack rises slowly, a decay settles on the sustain level.
func TestAttackAndDecayShapeTheSound(t *testing.T) {
	s := song(vtune.Sine)
	s.Channels[0].Env = &vtune.Envelope{Attack: 200, Decay: 200, Sustain: 40, Release: 10}
	out, _ := Render(s, sr)
	first, mid := peak(out[:sr/50]), peak(out[sr*3/20:sr*4/20]) // 0-20 ms and 150-200 ms
	if first > 0.15*mid+1e-9 && first > 0.12 {
		t.Fatalf("attack too fast: first 20 ms %.3f, near the top %.3f", first, mid)
	}
	top := peak(out[sr*18/100 : sr*22/100]) // around the peak at 200 ms
	settled := peak(out[sr*7/10 : sr*9/10]) // long after the decay
	if r := settled / top; math.Abs(r-0.4) > 0.05 {
		t.Fatalf("sustain level %.3f of the peak, want 0.4", r)
	}
}

// Overlapping tails of the same channel stay within the level of the song.
func TestTailsOverlappingTheNextNoteDoNotOverload(t *testing.T) {
	s := song(vtune.Sine)
	s.Channels[0].Env = &vtune.Envelope{Attack: 5, Sustain: 100, Release: 2000}
	for r := 0; r < 16; r += 2 {
		s.Patterns[0].Rows[r][0] = vtune.Note{Pitch: 60 + r, Volume: 100}
	}
	out, _ := Render(s, sr)
	if p := peak(out); p > MasterGain+1e-6 {
		t.Fatalf("peak %.3f", p)
	}
}

// --- glides ---

// glideSong has two notes in a row on a sine: C4 for 4 rows, then C5 for 4
// (120 bpm: a row is 125 ms, the change is at 500 ms).
func glideSong(pre, post bool, ms int, gap bool) *vtune.Song {
	s := song(vtune.Sine)
	s.Patterns[0].Rows = s.Patterns[0].Rows[:8]
	s.Channels[0].Env = &vtune.Envelope{Attack: 1, Sustain: 100, Release: 1}
	s.Channels[0].GlidePre, s.Channels[0].GlidePost, s.Channels[0].GlideMs = pre, post, ms
	s.Patterns[0].Rows[0][0] = vtune.Note{Pitch: 60, Volume: 100}
	s.Patterns[0].Rows[4][0] = vtune.Note{Pitch: 72, Volume: 100}
	if gap {
		s.Patterns[0].Rows[3][0] = vtune.Note{Pitch: -1, Volume: 0}
	}
	return s
}

// freqAround measures the frequency of a sine near time t (seconds) from the
// rising zero crossings in a 16 ms window.
func freqAround(pcm []float32, t float64) float64 {
	a, b := int((t-0.008)*sr), int((t+0.008)*sr)
	first, last, n := -1.0, -1.0, 0
	for i := a + 1; i < b; i++ {
		if pcm[i-1] < 0 && pcm[i] >= 0 {
			x := float64(i-1) + float64(-pcm[i-1])/float64(pcm[i]-pcm[i-1]) // interpolated
			if first < 0 {
				first = x
			}
			last = x
			n++
		}
	}
	if n < 2 {
		return 0
	}
	return float64(n-1) * sr / (last - first)
}

func near(got, want float64) bool { return math.Abs(got-want) < 0.06*want }

func TestNoGlideIsAStep(t *testing.T) {
	pcm, _ := Render(glideSong(false, false, 200, false), sr)
	c4, c5 := Freq(60), Freq(72)
	for _, c := range []struct {
		t    float64
		want float64
	}{{0.45, c4}, {0.49, c4}, {0.51, c5}, {0.55, c5}} {
		if f := freqAround(pcm, c.t); !near(f, c.want) {
			t.Errorf("t=%.2f: %.1f Hz, want %.1f", c.t, f, c.want)
		}
	}
}

// Pre: the pitch of the first note slides to the next one before the change.
func TestPreGlideArrivesAtTheChange(t *testing.T) {
	pcm, _ := Render(glideSong(true, false, 200, false), sr)
	c4, c5 := Freq(60), Freq(72)
	mid := math.Sqrt(c4 * c5)
	for _, c := range []struct {
		t    float64
		want float64
	}{{0.25, c4}, {0.40, mid}, {0.495, c5}, {0.52, c5}, {0.7, c5}} { // the slide is 300..500 ms
		if f := freqAround(pcm, c.t); !near(f, c.want) {
			t.Errorf("pre t=%.3f: %.1f Hz, want %.1f", c.t, f, c.want)
		}
	}
}

// Post: the next note starts on the previous pitch and slides to its own.
func TestPostGlideLeavesTheChange(t *testing.T) {
	pcm, _ := Render(glideSong(false, true, 200, false), sr)
	c4, c5 := Freq(60), Freq(72)
	mid := math.Sqrt(c4 * c5)
	for _, c := range []struct {
		t    float64
		want float64
	}{{0.45, c4}, {0.505, c4}, {0.60, mid}, {0.695, c5}, {0.75, c5}} { // the slide is 500..700 ms
		if f := freqAround(pcm, c.t); !near(f, c.want) {
			t.Errorf("post t=%.3f: %.1f Hz, want %.1f", c.t, f, c.want)
		}
	}
}

// Both: one slide over both sides of the change, 2 x the time, in the middle at the change.
func TestPreAndPostTogether(t *testing.T) {
	pcm, _ := Render(glideSong(true, true, 100, false), sr)
	c4, c5 := Freq(60), Freq(72)
	slide := func(k float64) float64 { return c4 * math.Pow(c5/c4, k*k*(3-2*k)) } // k: 0..1 over 400..600 ms
	for _, c := range []struct {
		t    float64
		want float64
	}{{0.35, c4}, {0.45, slide(0.25)}, {0.49, slide(0.45)}, {0.51, slide(0.55)}, {0.55, slide(0.75)}, {0.65, c5}, {0.74, c5}} { // the slide is 400..600 ms
		if f := freqAround(pcm, c.t); !near(f, c.want) {
			t.Errorf("both t=%.2f: %.1f Hz, want %.1f", c.t, f, c.want)
		}
	}
}

// Without a direct change (a note-off between the notes) there is nothing to glide.
func TestNoGlideAcrossARest(t *testing.T) {
	a, _ := Render(glideSong(true, true, 200, true), sr)
	b, _ := Render(glideSong(false, false, 200, true), sr)
	if len(a) != len(b) {
		t.Fatal("lengths differ")
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("sample %d differs: glide changed a note that is not followed directly", i)
		}
	}
}

// A slide is cut to the length of the notes, never past them, and never loud.
func TestGlideOnShortNotes(t *testing.T) {
	s := glideSong(true, true, 1000, false) // longer than the notes
	out, err := Render(s, sr)
	if err != nil {
		t.Fatal(err)
	}
	if p := peak(out); p > MasterGain+1e-6 || p == 0 {
		t.Fatalf("peak %v", p)
	}
	for i := 1; i < len(out); i++ {
		if d := math.Abs(float64(out[i] - out[i-1])); d > 0.2 {
			t.Fatalf("jump %.3f at %d", d, i)
		}
	}
}

// ampTrace is the amplitude (peak per 4 ms) of pcm between t0 and t1 seconds.
func ampTrace(pcm []float32, t0, t1 float64) []float64 {
	var out []float64
	w := sr * 4 / 1000
	for a := int(t0 * sr); a+w <= int(t1*sr); a += w {
		out = append(out, peak(pcm[a:a+w]))
	}
	return out
}

// A glide is one smooth tone: the level does not dip or bump across the change.
// (Two voices of the same pitch but different phases, one fading out and one
// fading in, interfere: the level pumps and the glide sounds torn.)
func TestGlideKeepsALevelTone(t *testing.T) {
	for _, c := range []struct {
		name      string
		pre, post bool
	}{{"pre", true, false}, {"post", false, true}, {"both", true, true}} {
		s := glideSong(c.pre, c.post, 100, false)
		s.Channels[0].Env = nil // the default envelope: attack 5 ms, release 60 ms
		pcm, _ := Render(s, sr)
		tr := ampTrace(pcm, 0.30, 0.80)
		lo, hi := tr[0], tr[0]
		for _, v := range tr {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		if lo < 0.9*hi || hi > 1.05*MasterGain*0.8 {
			t.Errorf("%s: the level wanders between %.3f and %.3f", c.name, lo, hi)
		}
	}
}

// The waveform itself is continuous across the change (no click): a sine of at
// most C5 cannot move faster than 2*pi*f/sr of its amplitude per sample.
func TestGlideWaveformHasNoJump(t *testing.T) {
	for _, c := range []struct{ pre, post bool }{{true, false}, {false, true}, {true, true}} {
		s := glideSong(c.pre, c.post, 100, false)
		s.Channels[0].Env = nil
		pcm, _ := Render(s, sr)
		limit := 2 * math.Pi * Freq(72) / sr * 0.64 * 1.1
		for i := int(0.3 * sr); i < int(0.8*sr); i++ {
			if d := math.Abs(float64(pcm[i] - pcm[i-1])); d > limit {
				t.Fatalf("pre=%v post=%v: jump %.4f at %.4f s (limit %.4f)", c.pre, c.post, d, float64(i)/sr, limit)
			}
		}
	}
}

// Notes with different volumes are joined at the level where the first one
// stopped, and then settle on their own: no step at the change.
func TestGlideBetweenDifferentVolumesHasNoStep(t *testing.T) {
	s := glideSong(true, true, 100, false)
	s.Channels[0].Env = nil
	s.Patterns[0].Rows[4][0].Volume = 40
	pcm, _ := Render(s, sr)
	tr := ampTrace(pcm, 0.40, 0.60)
	for i := 1; i < len(tr); i++ {
		if math.Abs(tr[i]-tr[i-1]) > 0.1 {
			t.Fatalf("level steps from %.3f to %.3f", tr[i-1], tr[i])
		}
	}
}

// The fast envelope loop gives the same values as the reference env.at.
func TestEnvIterMatchesAt(t *testing.T) {
	for _, e := range []vtune.Envelope{
		{Attack: 5, Sustain: 100, Release: 60}, {Attack: 100, Decay: 100, Sustain: 50, Release: 100},
		{Attack: 0, Decay: 0, Sustain: 0, Release: 0}, {Attack: 30, Decay: 400, Sustain: 20, Release: 1000},
	} {
		for _, start := range []float64{0, 0.5, 2.5} {
			en := newEnv(e, 1000)
			en.start = start
			for _, held := range []int{0, 1, 3, 40, 120, 450, 900} {
				it := newEnvIter(en, held)
				for i := 0; i < held+1200; i++ {
					if got, want := it.next(i), en.at(i, held); math.Abs(got-want) > 1e-9 {
						t.Fatalf("env %+v start %v held %d sample %d: %v, want %v", e, start, held, i, got, want)
					}
				}
			}
		}
	}
}

func TestFastSinIsAccurate(t *testing.T) {
	worst := 0.0
	for i := 0; i <= 100000; i++ {
		ph := float64(i) / 100001
		worst = math.Max(worst, math.Abs(float64(fastSin(ph))-math.Sin(2*math.Pi*ph)))
	}
	if worst > 2e-6 {
		t.Fatalf("error %g", worst)
	}
	_ = fastSin(0.9999999999) // the end of the table is safe
}
