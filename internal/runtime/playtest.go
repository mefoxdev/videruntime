package runtime

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Playtest runs a game without a window, as the local player of a server, for
// tools (the AI agent, videx playtest): it steps the simulation exactly, holds
// keys, reads the "shared" variables and the objects, and collects the log.
type Playtest struct {
	srv *Server
	in  *InputState
	log []string
}

// MaxPlaytestSteps bounds one Playtest.Run (ten minutes at 120 Hz).
const MaxPlaytestSteps = 120 * 600

// NewPlaytest loads the scene file rel of the project at root.
func NewPlaytest(root, rel string, seed uint64) (*Playtest, error) {
	p := &Playtest{}
	logf := func(msg string) {
		if len(p.log) < 1000 {
			p.log = append(p.log, msg)
		}
	}
	w, _, err := Load(filepath.Join(root, filepath.FromSlash(rel)), root, Options{Scripts: true, Log: logf, Audio: &FakeAudio{}, Seed: seed})
	if err != nil {
		return nil, err
	}
	s, err := NewServer(w, root, true, logf)
	if err != nil {
		return nil, err
	}
	p.srv = s
	p.in = w.PlayerInput(LocalPlayer)
	return p, nil
}

// World is the world being played (it changes with "go to scene").
func (p *Playtest) World() *World { return p.srv.Sim.World }

// Press holds a key (or "mouse") down until Release.
func (p *Playtest) Press(key string) {
	if key == "mouse" {
		p.input().PressMouse()
		return
	}
	p.input().Press(key)
}

// Release lets a key go.
func (p *Playtest) Release(key string) {
	if key == "mouse" {
		p.input().ReleaseMouse()
		return
	}
	p.input().Release(key)
}

// Mouse moves the mouse to a point of the world.
func (p *Playtest) Mouse(x, y float64) { p.input().SetMouse(x, y) }

func (p *Playtest) input() *InputState {
	if in := p.World().PlayerInput(LocalPlayer); in != nil {
		p.in = in
	}
	return p.in
}

// Step runs n simulation steps.
func (p *Playtest) Step(n int) error {
	for i := 0; i < n; i++ {
		rate := p.World().TickRate
		// a little more than one step of time: exactly one step is due
		if _, err := p.srv.Update(time.Second/time.Duration(rate) + time.Microsecond); err != nil {
			return err
		}
	}
	return nil
}

// TakeLog returns the messages logged since the last call.
func (p *Playtest) TakeLog() []string {
	out := p.log
	p.log = nil
	return out
}

// Shared returns the "shared" variables, as text, sorted by name.
func (p *Playtest) Shared() []string {
	w := p.World()
	if w.scripts == nil {
		return nil
	}
	vals := w.scripts.eng.ExportShared()
	out := make([]string, 0, len(vals))
	for k, v := range vals {
		out = append(out, fmt.Sprintf("%s = %s", k, v.String()))
	}
	sort.Strings(out)
	return out
}

// Objects describes the live objects: name, tags, position and size; at most max.
func (p *Playtest) Objects(filter string, max int) []string {
	var out []string
	filter = strings.ToLower(filter)
	p.World().Each(func(e *Entity) {
		if len(out) >= max || e.Dead {
			return
		}
		tags := strings.Join(e.Tags, ",")
		if filter != "" && !strings.Contains(strings.ToLower(e.Name), filter) && !strings.Contains(strings.ToLower(tags), filter) {
			return
		}
		s := fmt.Sprintf("%s at (%.1f, %.1f) size %gx%g", e.Name, e.X, e.Y, e.W, e.H)
		if tags != "" {
			s += " tags " + tags
		}
		if !e.Visible {
			s += " hidden"
		}
		if e.Owner != 0 {
			s += fmt.Sprintf(" player %d", e.Owner)
		}
		if e.Text != "" {
			s += fmt.Sprintf(" text %q", e.Text)
		}
		out = append(out, s)
	})
	return out
}
