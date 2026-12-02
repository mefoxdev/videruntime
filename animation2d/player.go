// Package animation2d plays VIMG animations as a standalone Ebitengine game or
// as a Game embedded in another application.
package animation2d

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/mp3"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"
	"github.com/mefoxdev/vide-formats/vimg"
)

const (
	defaultFrameDuration = 100 * time.Millisecond
	maxSoundBytes        = 32 << 20
	defaultSampleRate    = 44100
)

// Options selects a named animation and an optional external WAV, MP3 or OGG
// file. An empty Animation uses the first animation, or all document frames in
// order at 100 ms per frame when the document defines no animations.
type Options struct {
	Animation string
	AudioPath string
}

// Player implements ebiten.Game. Load prepares the document without opening a
// window or sound device. Use ebiten.RunGame(player) in your own application,
// or Run/RunWithAudio to create a standalone window. Call Close when finished.
// The player is intended to be used on the game loop goroutine.
type Player struct {
	doc      *vimg.Doc
	steps    []int
	duration time.Duration
	frame    int
	start    time.Time
	texture  *ebiten.Image
	drawn    int

	sound  []byte
	format string
	audio  *audio.Player
	closed bool
}

// Load reads and validates a .vimg and, if requested, an external audio file.
// File and audio decoding errors are returned before the window is opened.
func Load(path string, opts Options) (*Player, error) {
	if !strings.EqualFold(filepath.Ext(path), vimg.Ext) {
		return nil, fmt.Errorf("animation2d: %q is not a .vimg file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("animation2d: open %q: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(vimg.MaxFileBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("animation2d: read %q: %w", path, err)
	}
	if len(data) > vimg.MaxFileBytes {
		return nil, fmt.Errorf("animation2d: %q exceeds the VIMG file limit", path)
	}
	doc, err := vimg.Unmarshal(data)
	if err != nil {
		return nil, fmt.Errorf("animation2d: decode %q: %w", path, err)
	}
	p := &Player{doc: doc, drawn: -1}
	if opts.Animation != "" {
		found := false
		for _, a := range doc.Anims {
			if a.Name == opts.Animation {
				p.steps = a.Frames
				p.duration = time.Duration(a.DurationMs) * time.Millisecond
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("animation2d: animation %q does not exist", opts.Animation)
		}
	} else if len(doc.Anims) != 0 {
		a := doc.Anims[0]
		p.steps = a.Frames
		p.duration = time.Duration(a.DurationMs) * time.Millisecond
	} else {
		p.steps = make([]int, len(doc.Frames))
		for i := range p.steps {
			p.steps[i] = i
		}
		p.duration = defaultFrameDuration
	}
	p.frame = p.steps[0]
	if opts.AudioPath != "" {
		if err := p.loadSound(opts.AudioPath); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Run plays a VIMG in a new window, without sound.
func Run(path string) error { return run(path, Options{}) }

// RunWithAudio plays a VIMG and an external WAV, MP3 or OGG file in a new
// window. Audio starts with the animation and plays once.
func RunWithAudio(path, soundPath string) error {
	if soundPath == "" {
		return fmt.Errorf("animation2d: sound path is empty")
	}
	return run(path, Options{AudioPath: soundPath})
}

func run(path string, opts Options) error {
	p, err := Load(path, opts)
	if err != nil {
		return err
	}
	w, h := p.Size()
	ebiten.SetWindowSize(min(1280, max(320, w*4)), min(960, max(240, h*4)))
	ebiten.SetWindowTitle(filepath.Base(path))
	return errors.Join(ebiten.RunGame(p), p.Close())
}

// Size returns the logical canvas size in pixels.
func (p *Player) Size() (int, int) { return p.doc.W, p.doc.H }

// Frame returns the index of the document frame currently displayed.
func (p *Player) Frame() int { return p.frame }

// Layout implements ebiten.Game. The window size does not change pixel-art
// coordinates; Ebitengine scales the logical canvas with nearest filtering.
func (p *Player) Layout(_, _ int) (int, int) { return p.Size() }

// Update implements ebiten.Game. Playback uses elapsed wall time, so pauses
// and slow updates do not make the animation progressively fall behind.
func (p *Player) Update() error {
	if p.closed {
		return fmt.Errorf("animation2d: player is closed")
	}
	now := time.Now()
	if p.start.IsZero() {
		p.start = now
		if len(p.sound) != 0 {
			if err := p.startAudio(); err != nil {
				return err
			}
		}
	}
	p.frame = p.frameAt(now.Sub(p.start))
	return nil
}

func (p *Player) frameAt(elapsed time.Duration) int {
	if elapsed < 0 {
		elapsed = 0
	}
	step := (elapsed / p.duration) % time.Duration(len(p.steps))
	return p.steps[int(step)]
}

// Draw implements ebiten.Game. Only the displayed frame is uploaded, and
// changes of frame reuse the same texture rather than keeping all frames on
// the GPU (a VIMG may contain up to 256 large frames).
func (p *Player) Draw(screen *ebiten.Image) {
	if p.texture == nil {
		p.texture = ebiten.NewImage(p.doc.W, p.doc.H)
	}
	if p.drawn != p.frame {
		p.texture.WritePixels(p.doc.Flatten(p.frame).Pix)
		p.drawn = p.frame
	}
	screen.DrawImage(p.texture, nil)
}

// Close stops the player's sound and releases its texture. A closed player
// cannot be restarted; repeated calls are safe.
func (p *Player) Close() error {
	if p.closed {
		return nil
	}
	p.closed = true
	if p.texture != nil {
		p.texture.Deallocate()
		p.texture = nil
	}
	if p.audio != nil {
		return p.audio.Close()
	}
	return nil
}

func (p *Player) loadSound(path string) error {
	format := strings.ToLower(filepath.Ext(path))
	switch format {
	case ".wav", ".mp3", ".ogg":
	default:
		return fmt.Errorf("animation2d: unsupported sound format %q (use .wav, .mp3 or .ogg)", format)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("animation2d: open sound %q: %w", path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSoundBytes+1))
	if err != nil {
		return fmt.Errorf("animation2d: read sound %q: %w", path, err)
	}
	if len(data) > maxSoundBytes {
		return fmt.Errorf("animation2d: sound %q exceeds %d MiB", path, maxSoundBytes>>20)
	}
	stream, err := decodeSound(format, data, defaultSampleRate)
	if err != nil {
		return fmt.Errorf("animation2d: decode sound %q: %w", path, err)
	}
	var probe [4096]byte
	if _, err := stream.Read(probe[:]); err != nil && err != io.EOF {
		return fmt.Errorf("animation2d: decode sound %q: %w", path, err)
	}
	p.sound, p.format = data, format
	return nil
}

func decodeSound(format string, data []byte, sampleRate int) (io.ReadSeeker, error) {
	r := bytes.NewReader(data)
	switch format {
	case ".wav":
		return wav.DecodeWithSampleRate(sampleRate, r)
	case ".mp3":
		return mp3.DecodeWithSampleRate(sampleRate, r)
	case ".ogg":
		return vorbis.DecodeWithSampleRate(sampleRate, r)
	default:
		return nil, fmt.Errorf("unsupported sound format %q", format)
	}
}

func (p *Player) startAudio() error {
	ctx := audio.CurrentContext()
	if ctx == nil {
		ctx = audio.NewContext(defaultSampleRate)
	}
	stream, err := decodeSound(p.format, p.sound, ctx.SampleRate())
	if err != nil {
		return fmt.Errorf("animation2d: decode sound: %w", err)
	}
	player, err := ctx.NewPlayer(stream)
	if err != nil {
		return fmt.Errorf("animation2d: start sound: %w", err)
	}
	p.audio = player
	player.Play()
	return nil
}
