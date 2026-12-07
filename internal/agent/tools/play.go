package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"strings"

	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/videruntime/internal/runtime"
)

// Limits of the check and playtest tools.
const (
	maxPlayActions = 500
	maxPlayShots   = 4
	maxPlayObjects = 60
	maxCheckScenes = 50
)

func (b *Box) checkTools() []Tool {
	return []Tool{{
		Name: "check_project", Kind: Read,
		Description: "Check the whole project: every script compiles, and every scene loads and runs its first steps without errors. Run it after changes and fix what it finds.",
		Schema:      schema(nil),
		Run:         b.checkProject,
	}}
}

func (b *Box) playTools() []Tool {
	return []Tool{{
		Name: "playtest", Kind: Read,
		Description: `Play the game without a window, exactly and repeatably, as the local player, and see what happens: the log (print output and errors), the "shared" variables, the objects, and screenshots.
actions is a list run in order; each is an object with "op":
  {"op":"press","key":"right"}  hold a key (left right up down space enter escape shift ctrl a..z, "mouse")
  {"op":"release","key":"right"}
  {"op":"tap","key":"space"}    press for one step, then release
  {"op":"wait","steps":60}  or {"op":"wait","seconds":1.5}   run the game
  {"op":"mouse","x":100,"y":40}  move the mouse to a point of the world
  {"op":"look","filter":"enemy"}  list the objects whose name or tag contains filter ("" = all)
  {"op":"shot"}  take a screenshot (at most 4)
At the end the shared variables, the last objects and the log are reported.`,
		Schema: json.RawMessage(`{"type":"object","properties":{
"scene":{"type":"string","description":"scene file, default project.vide.json"},
"seed":{"type":"integer","description":"random seed, default 1"},
"actions":{"type":"array","items":{"type":"object","properties":{
 "op":{"type":"string","enum":["press","release","tap","wait","mouse","look","shot"]},
 "key":{"type":"string"},"steps":{"type":"integer"},"seconds":{"type":"number"},
 "x":{"type":"number"},"y":{"type":"number"},"filter":{"type":"string"}},"required":["op"]}}},
"additionalProperties":false}`),
		Run: b.playtest,
	}}
}

func (b *Box) checkProject(ctx context.Context, args json.RawMessage) Result {
	var a struct{}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	top, _ := projfs.Scan(b.Dir())
	var sb strings.Builder
	problems := 0
	for _, f := range projfs.Files(top, projfs.KindCode) {
		src, err := b.readText(f.Path)
		if err != nil {
			fmt.Fprintf(&sb, "%s: %v\n", f.Path, err)
			problems++
			continue
		}
		if errs := checkScript(f.Path, src); errs != "" {
			sb.WriteString(errs)
			problems++
		}
	}
	scenes := projfs.Files(top, projfs.KindScene)
	for i, f := range scenes {
		if i >= maxCheckScenes || ctx.Err() != nil {
			break
		}
		p, err := runtime.NewPlaytest(b.Dir(), f.Path, 1)
		if err != nil {
			fmt.Fprintf(&sb, "scene %s does not load: %v\n", f.Path, err)
			problems++
			continue
		}
		if err := p.Step(3); err != nil {
			fmt.Fprintf(&sb, "scene %s stops: %v\n", f.Path, err)
			problems++
		}
		for _, msg := range p.TakeLog() {
			fmt.Fprintf(&sb, "scene %s: %s\n", f.Path, msg)
			problems++
		}
	}
	if problems == 0 {
		return Text("no problems: %d scene(s) and the scripts are fine", len(scenes))
	}
	return Result{Parts: []Part{{Text: sb.String()}}, IsError: true}
}

type playAction struct {
	Op      string
	Key     string
	Steps   int
	Seconds float64
	X, Y    float64
	Filter  string
}

func (b *Box) playtest(ctx context.Context, args json.RawMessage) Result {
	var a struct {
		Scene   string
		Seed    *uint64
		Actions []playAction
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	if len(a.Actions) > maxPlayActions {
		return Fail("at most %d actions", maxPlayActions)
	}
	rel := projfs.ProjectFile
	if a.Scene != "" {
		var err error
		if rel, err = relPath(a.Scene); err != nil {
			return Fail("%v", err)
		}
	}
	seed := uint64(1)
	if a.Seed != nil {
		seed = *a.Seed
	}
	p, err := runtime.NewPlaytest(b.Dir(), rel, seed)
	if err != nil {
		return Fail("the scene does not load: %v", err)
	}
	var out strings.Builder
	var parts []Part
	total := 0
	logs := func() {
		for _, m := range p.TakeLog() {
			fmt.Fprintf(&out, "  log: %s\n", m)
		}
	}
	run := func(n int) error {
		if total+n > runtime.MaxPlaytestSteps {
			return fmt.Errorf("the playtest is longer than %d steps", runtime.MaxPlaytestSteps)
		}
		total += n
		return p.Step(n)
	}
	for i, act := range a.Actions {
		if ctx.Err() != nil {
			return Fail("stopped")
		}
		var err error
		switch act.Op {
		case "press":
			p.Press(act.Key)
		case "release":
			p.Release(act.Key)
		case "tap":
			p.Press(act.Key)
			err = run(1)
			p.Release(act.Key)
		case "wait":
			n := act.Steps
			if act.Seconds > 0 {
				n = int(act.Seconds*float64(p.World().TickRate) + 0.5)
			}
			if n <= 0 {
				n = 1
			}
			err = run(n)
		case "mouse":
			p.Mouse(act.X, act.Y)
		case "look":
			fmt.Fprintf(&out, "step %d, objects:\n", total)
			for _, s := range p.Objects(act.Filter, maxPlayObjects) {
				fmt.Fprintf(&out, "  %s\n", s)
			}
		case "shot":
			if len(parts) >= maxPlayShots {
				fmt.Fprintf(&out, "step %d: no more screenshots (at most %d)\n", total, maxPlayShots)
				break
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, p.World().Snapshot(1)); err == nil {
				parts = append(parts, Part{Text: fmt.Sprintf("screenshot at step %d:", total)}, Part{PNG: buf.Bytes()})
			}
		default:
			return Fail("action %d: unknown op %q", i+1, act.Op)
		}
		logs()
		if err != nil {
			fmt.Fprintf(&out, "the game stopped at step %d: %v\n", total, err)
			break
		}
	}
	w := p.World()
	fmt.Fprintf(&out, "after %d steps (%.2f s) the scene is %s\n", total, float64(total)/float64(w.TickRate), w.SceneRel())
	if sh := p.Shared(); len(sh) > 0 {
		out.WriteString("shared variables:\n")
		for _, s := range sh {
			fmt.Fprintf(&out, "  %s\n", s)
		}
	}
	if av := w.Avatar(runtime.LocalPlayer); av != nil {
		fmt.Fprintf(&out, "the player's object: %s at (%.1f, %.1f)\n", av.Name, av.X, av.Y)
	}
	return Result{Parts: append([]Part{{Text: out.String()}}, parts...)}
}
