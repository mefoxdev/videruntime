package vtsynth

import (
	"testing"

	"github.com/mefoxdev/vide-formats/vtune"
)

// bigSong is 8 channels, 960 rows (2 minutes at 120 bpm), a note every 2 rows.
func bigSong(glide bool) *vtune.Song {
	s := vtune.New()
	s.Channels = nil
	waves := []vtune.Wave{vtune.Sine, vtune.Square, vtune.Triangle, vtune.Saw, vtune.Noise, vtune.Sine, vtune.Square, vtune.Saw}
	for i := 0; i < 8; i++ {
		s.Channels = append(s.Channels, vtune.Channel{Name: "c", Wave: waves[i], Volume: 80, GlidePre: glide, GlidePost: glide})
	}
	rows := make([][]vtune.Note, 960)
	for r := range rows {
		row := make([]vtune.Note, 8)
		for c := range row {
			row[c] = vtune.Note{Pitch: -1, Volume: 100}
			if r%2 == 0 {
				row[c] = vtune.Note{Pitch: 48 + (r+c*3)%24, Volume: 100}
			}
		}
		rows[r] = row
	}
	s.Patterns[0].Rows = rows
	return s
}

func BenchmarkRender2min8ch(b *testing.B) {
	s := bigSong(false)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Render(s, 44100); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRender2min8chGlide(b *testing.B) {
	s := bigSong(true)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Render(s, 44100); err != nil {
			b.Fatal(err)
		}
	}
}

// Rendering with several workers gives exactly the same samples as with one:
// notes that cross the borders of the windows (sustained ones, slides, joined
// notes) are the same on both sides.
func TestParallelRenderIsIdentical(t *testing.T) {
	old := Workers
	defer func() { Workers = old }()
	for _, glide := range []bool{false, true} {
		s := bigSong(glide)
		s.Patterns[0].Rows = s.Patterns[0].Rows[:200] // 25 s
		// a long note across everything, and rests, so that notes start before windows
		for r := 0; r < 200; r++ {
			s.Patterns[0].Rows[r][5] = vtune.Note{Pitch: -1, Volume: 100}
		}
		s.Patterns[0].Rows[3][5] = vtune.Note{Pitch: 57, Volume: 100}
		s.Patterns[0].Rows[190][5] = vtune.Note{Pitch: -1, Volume: 0}
		Workers = func() int { return 1 }
		want, err := Render(s, 44100)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []int{2, 3, 6} {
			Workers = func() int { return w }
			got, _ := Render(s, 44100)
			if len(got) != len(want) {
				t.Fatalf("glide=%v workers=%d: length %d, want %d", glide, w, len(got), len(want))
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("glide=%v workers=%d: sample %d differs: %v vs %v", glide, w, i, got[i], want[i])
				}
			}
		}
	}
}

func BenchmarkRender2min8chOneWorker(b *testing.B) {
	old := Workers
	defer func() { Workers = old }()
	Workers = func() int { return 1 }
	s := bigSong(true)
	for i := 0; i < b.N; i++ {
		Render(s, 44100)
	}
}
