package animation2d

import (
	"encoding/binary"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mefoxdev/vide-formats/vimg"
)

func testVIMG(t *testing.T, animations []vimg.Anim) string {
	t.Helper()
	doc, err := vimg.New(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	doc.Palette[2] = color.NRGBA{255, 0, 0, 255}
	doc.Frames[0].Layers[0].Pix[0] = 2
	doc.Frames = append(doc.Frames, &vimg.Frame{Name: "Second", Layers: []*vimg.Layer{
		{Name: "Layer", Visible: true, Opacity: 255, Pix: []byte{0, 2}},
	}})
	doc.Anims = animations
	data, err := vimg.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "frames.vimg")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAndFrameTiming(t *testing.T) {
	path := testVIMG(t, nil)
	p, err := Load(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if w, h := p.Size(); w != 2 || h != 1 {
		t.Fatalf("Size() = %d, %d", w, h)
	}
	if w, h := p.Layout(400, 500); w != 2 || h != 1 {
		t.Fatalf("Layout() = %d, %d", w, h)
	}
	for _, tt := range []struct {
		ms   int
		want int
	}{{0, 0}, {99, 0}, {100, 1}, {199, 1}, {200, 0}, {-1, 0}} {
		if got := p.frameAt(time.Duration(tt.ms) * time.Millisecond); got != tt.want {
			t.Errorf("frameAt(%dms) = %d, want %d", tt.ms, got, tt.want)
		}
	}
	if err := p.Update(); err != nil || p.Frame() != 0 {
		t.Fatalf("first Update: frame %d, error %v", p.Frame(), err)
	}
	p.start = time.Now().Add(-150 * time.Millisecond)
	if err := p.Update(); err != nil || p.Frame() != 1 {
		t.Fatalf("second Update: frame %d, error %v", p.Frame(), err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Update(); err == nil {
		t.Fatal("closed player accepted Update")
	}
}

func TestNamedAnimationAndRepeatedSteps(t *testing.T) {
	path := testVIMG(t, []vimg.Anim{
		{Name: "idle", DurationMs: 200, Frames: []int{1}},
		{Name: "walk", DurationMs: 75, Frames: []int{1, 0, 1}},
	})
	p, err := Load(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Frame() != 1 || p.frameAt(time.Second) != 1 {
		t.Fatal("default should select first animation")
	}
	p, err = Load(path, Options{Animation: "walk"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		ms, want int
	}{{0, 1}, {74, 1}, {75, 0}, {150, 1}, {225, 1}} {
		if got := p.frameAt(time.Duration(tt.ms) * time.Millisecond); got != tt.want {
			t.Errorf("frameAt(%dms) = %d, want %d", tt.ms, got, tt.want)
		}
	}
	if _, err := Load(path, Options{Animation: "missing"}); err == nil {
		t.Fatal("missing animation accepted")
	}
}

func TestLoadErrors(t *testing.T) {
	path := testVIMG(t, nil)
	if _, err := Load(strings.TrimSuffix(path, ".vimg")+".png", Options{}); err == nil {
		t.Fatal("non-VIMG path accepted")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.vimg"), Options{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	broken := filepath.Join(t.TempDir(), "bad.vimg")
	if err := os.WriteFile(broken, []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(broken, Options{}); err == nil {
		t.Fatal("corrupt VIMG accepted")
	}
	if err := RunWithAudio(path, ""); err == nil {
		t.Fatal("empty sound path accepted")
	}
	if _, err := Load(path, Options{AudioPath: "bad.xyz"}); err == nil {
		t.Fatal("unsupported sound extension accepted")
	}
	if _, err := Load(path, Options{AudioPath: filepath.Join(t.TempDir(), "missing.wav")}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing sound: %v", err)
	}
	badSound := filepath.Join(t.TempDir(), "bad.wav")
	if err := os.WriteFile(badSound, []byte("not wav"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, Options{AudioPath: badSound}); err == nil {
		t.Fatal("corrupt sound accepted")
	}
}

func TestLoadWAVWithoutAudioDevice(t *testing.T) {
	path := testVIMG(t, nil)
	// A 16-bit, stereo PCM WAV with one sample: loading must be headless.
	wavData := make([]byte, 48)
	copy(wavData, "RIFF")
	binary.LittleEndian.PutUint32(wavData[4:], 40)
	copy(wavData[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wavData[16:], 16)
	binary.LittleEndian.PutUint16(wavData[20:], 1)
	binary.LittleEndian.PutUint16(wavData[22:], 2)
	binary.LittleEndian.PutUint32(wavData[24:], 44100)
	binary.LittleEndian.PutUint32(wavData[28:], 176400)
	binary.LittleEndian.PutUint16(wavData[32:], 4)
	binary.LittleEndian.PutUint16(wavData[34:], 16)
	copy(wavData[36:], "data")
	binary.LittleEndian.PutUint32(wavData[40:], 4)
	sound := filepath.Join(t.TempDir(), "sound.wav")
	if err := os.WriteFile(sound, wavData, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(path, Options{AudioPath: sound})
	if err != nil {
		t.Fatal(err)
	}
	if p.audio != nil || len(p.sound) != len(wavData) {
		t.Fatal("Load opened a device or discarded the encoded sound")
	}
}
