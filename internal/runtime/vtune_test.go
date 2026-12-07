package runtime

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mefoxdev/vide-formats/vtune"
)

func TestVTuneMusicPlays(t *testing.T) {
	s := vtune.New()
	s.Patterns[0].Rows[0][0] = vtune.Note{Pitch: 69, Volume: 100}
	data, err := vtune.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	c := &Clip{Name: "assets/theme.vtune", Format: FormatVTune, Data: data}
	if err := checkClip(c); err != nil {
		t.Fatal(err)
	}
	st, err := DecodeClip(c, 44100)
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := io.ReadAll(st)
	if err != nil || len(pcm) == 0 || len(pcm)%4 != 0 {
		t.Fatalf("%d bytes, %v", len(pcm), err)
	}
	nonzero := false
	for _, b := range pcm {
		if b != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		t.Fatal("silence")
	}
	if err := checkClip(&Clip{Name: "assets/x.vtune", Format: FormatVTune, Data: []byte("{}")}); err == nil {
		t.Fatal("broken song accepted")
	}
}

func TestScriptPlaysVTuneByBareName(t *testing.T) {
	root := t.TempDir()
	data, _ := vtune.Marshal(vtune.New())
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "theme.vtune"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, root, "scripts/m.tdsl", "when start\n\tplay music \"theme\"\n")
	write(t, root, "project.vide.json", doc("scene", `"tick_rate":60,`, sprite("m", 0, 0, `,"script":"scripts/m.tdsl"`)))
	fa, sink := &FakeAudio{}, &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Log: sink.log, Audio: fa})
	if err != nil {
		t.Fatal(err)
	}
	steps(t, w, 1)
	if fa.MusicNow != "assets/theme.vtune" {
		t.Fatalf("music %q\n%s", fa.MusicNow, sink.all())
	}
}
