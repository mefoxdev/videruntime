package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mefoxdev/vide-formats/project"
	"github.com/mefoxdev/videruntime/internal/uilayout"
)

func TestParseStepsValid(t *testing.T) {
	steps, err := ParseSteps([]byte(`[
		{"op":"wait","frames":5},
		{"op":"wait","seconds":1.5},
		{"op":"click","node":"Play"},
		{"op":"click","node":"Games","item":3,"button":"right"},
		{"op":"click","x":10,"y":20},
		{"op":"move","node":"A/B/C"},
		{"op":"type","text":"Привет"},
		{"op":"key","key":"Enter"},
		{"op":"key","key":"a","mods":["ctrl"]},
		{"op":"key","key":"shift","state":"press"},
		{"op":"scroll","node":"List","dy":-3},
		{"op":"shot","file":"main.png"},
		{"op":"quit"}]`))
	if err != nil || len(steps) != 13 {
		t.Fatalf("%v %d", err, len(steps))
	}
	if !NeedsShots(steps) {
		t.Fatal("NeedsShots")
	}
	if s2, err := ParseSteps([]byte(`{"steps":[{"op":"quit"}]}`)); err != nil || len(s2) != 1 {
		t.Fatalf("object form: %v", err)
	}
}

func TestParseStepsRejects(t *testing.T) {
	long := strings.Repeat("n", maxDriveNode+1)
	bad := map[string]string{
		"empty":             `[]`,
		"junk":              `nope`,
		"unknown field":     `[{"op":"quit","bogus":1}]`,
		"unknown op":        `[{"op":"explode"}]`,
		"wait nothing":      `[{"op":"wait"}]`,
		"wait both":         `[{"op":"wait","frames":1,"seconds":1}]`,
		"wait negative":     `[{"op":"wait","frames":-1}]`,
		"wait huge":         `[{"op":"wait","frames":100001}]`,
		"seconds huge":      `[{"op":"wait","seconds":601}]`,
		"click nothing":     `[{"op":"click"}]`,
		"click both":        `[{"op":"click","node":"a","x":1,"y":1}]`,
		"x without y":       `[{"op":"click","x":1}]`,
		"bad button":        `[{"op":"click","node":"a","button":"middle"}]`,
		"node too long":     `[{"op":"click","node":"` + long + `"}]`,
		"empty segment":     `[{"op":"click","node":"a//b"}]`,
		"control char":      `[{"op":"click","node":"a\u0007"}]`,
		"item and tab":      `[{"op":"click","node":"a","item":1,"tab":1}]`,
		"item without node": `[{"op":"click","x":1,"y":1,"item":2}]`,
		"negative item":     `[{"op":"click","node":"a","item":-1}]`,
		"type empty":        `[{"op":"type"}]`,
		"type long":         `[{"op":"type","text":"` + strings.Repeat("x", maxDriveText+1) + `"}]`,
		"unknown key":       `[{"op":"key","key":"f13"}]`,
		"tap a modifier":    `[{"op":"key","key":"shift"}]`,
		"press a key":       `[{"op":"key","key":"a","state":"press"}]`,
		"bad modifier":      `[{"op":"key","key":"a","mods":["alt"]}]`,
		"scroll zero":       `[{"op":"scroll","node":"a"}]`,
		"scroll huge":       `[{"op":"scroll","dy":1e9}]`,
		"shot path":         `[{"op":"shot","file":"../x.png"}]`,
		"shot subdir":       `[{"op":"shot","file":"a/b.png"}]`,
		"shot not png":      `[{"op":"shot","file":"x.jpg"}]`,
		"shot hidden":       `[{"op":"shot","file":".x.png"}]`,
		"shot dotdot":       `[{"op":"shot","file":"a..b.png"}]`,
		"shot absolute":     `[{"op":"shot","file":"/tmp/x.png"}]`,
		"shot backslash":    `[{"op":"shot","file":"a\\b.png"}]`,
		"shot empty":        `[{"op":"shot"}]`,
		"shot long":         `[{"op":"shot","file":"` + strings.Repeat("a", 90) + `.png"}]`,
		"x out of range":    `[{"op":"move","x":1e12,"y":0}]`,
	}
	for name, doc := range bad {
		if _, err := ParseSteps([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var many []string
	for i := 0; i < MaxDriveSteps+1; i++ {
		many = append(many, `{"op":"wait","frames":1}`)
	}
	if _, err := ParseSteps([]byte("[" + strings.Join(many, ",") + "]")); err == nil {
		t.Error("more than 1000 steps accepted")
	}
	if _, err := ParseSteps([]byte("[" + strings.Join(many[:MaxDriveSteps], ",") + "]")); err != nil {
		t.Errorf("exactly 1000 steps: %v", err)
	}
	if _, err := ParseSteps(make([]byte, MaxDriveBytes+1)); err == nil {
		t.Error("oversize file accepted")
	}
}

func FuzzParseSteps(f *testing.F) {
	f.Add([]byte(`[{"op":"click","node":"a/b","item":2},{"op":"shot","file":"x.png"}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		steps, err := ParseSteps(data)
		if err != nil {
			return
		}
		if len(steps) > MaxDriveSteps {
			t.Fatal("limit")
		}
		for _, s := range steps {
			if s.Op == "shot" && !ValidShotName(s.File) {
				t.Fatalf("bad shot name accepted: %q", s.File)
			}
		}
	})
}

func TestValidShotName(t *testing.T) {
	for _, ok := range []string{"a.png", "main-1.png", "Tab_2.v3.png", "0.png"} {
		if !ValidShotName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", ".png", "a", "a.PNG", "a/b.png", "../a.png", "a b.png", "ы.png", "a\x00.png", "a.png/"} {
		if ValidShotName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestWriteShot(t *testing.T) {
	dir := t.TempDir()
	if err := WriteShot(dir, "a.png", []byte("PNG")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.png")); string(b) != "PNG" {
		t.Fatal("content")
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Fatalf("temporary files left: %v", es)
	}
	for _, bad := range []string{"../x.png", "sub/x.png", "/abs.png", ""} {
		if err := WriteShot(dir, bad, []byte("x")); err == nil {
			t.Errorf("%q written", bad)
		}
	}
	if err := WriteShot(filepath.Join(dir, "missing"), "a.png", []byte("x")); err == nil {
		t.Error("a missing directory is not created")
	}
	if err := WriteShot(filepath.Join(dir, "a.png"), "b.png", []byte("x")); err == nil {
		t.Error("a file as the directory")
	}
	// a link inside the directory cannot lead the write elsewhere
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(dir, "link")); err == nil {
		if err := WriteShot(dir, "link", []byte("x")); err == nil {
			// "link" is not a .png name: refused already
			t.Error("accepted")
		}
		os.Symlink(filepath.Join(other, "evil.png"), filepath.Join(dir, "c.png"))
		if err := WriteShot(dir, "c.png", []byte("x")); err != nil {
			t.Logf("write over a dangling link: %v", err)
		}
		if _, err := os.Stat(filepath.Join(other, "evil.png")); err == nil {
			t.Error("the write followed a link out of the directory")
		}
	}
}

// ---- resolving nodes ----

func driveUI(t *testing.T, w, h int) (*UI, *uilayout.Tree) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "project.vide.json", uiDoc(canvas(
		uiNode("VBox", "Box", `"anchors":[0,0,1,1]`, `,"children":[`+
			uiNode("Button", "Play", `"text":"Play","h_size":"begin"`, "")+`,`+
			uiNode("OptionButton", "Quality", `"items":["a","b","c"]`, "")+`,`+
			uiNode("ItemList", "List", `"item_h":30,"v_sep":0,"v_expand":true,"items":["x","y","z"]`, "")+`,`+
			uiNode("TabContainer", "Tabs", `"items":["One","Two"]`, `,"children":[`+uiNode("Button", "InOne", `"text":"1"`, "")+`,`+uiNode("Button", "InTwo", `"text":"2"`, "")+`]`)+`,`+
			uiNode("Button", "Gone", `"visible":false`, "")+`]`)+`,`+
			uiNode("Menu", "Ctx", `"items":["a","-","b"]`, "")+`,`+
			uiNode("Dialog", "Dlg", `"text":"T"`, `,"children":[`+uiNode("Label", "msg", "", "")+`]`)), ""))
	src := NewSource(root)
	sc, err := src.Doc("project.vide.json")
	if err != nil {
		t.Fatal(err)
	}
	u := NewUI(sc, src, nil)
	u.BuildScene(sc.Root)
	u.SetWindow(w, h, 1)
	u.Tree.Layout()
	return u, u.Tree
}

func TestResolveNode(t *testing.T) {
	_, tr := driveUI(t, 800, 600)
	play := tr.Find("Play")
	x, y, err := ResolveNode(tr, "Play", 0, 0)
	if err != nil || x != float64(play.R.X0+play.R.X1)/2 || y != float64(play.R.Y0+play.R.Y1)/2 {
		t.Fatalf("centre: %v %v %v", x, y, err)
	}
	// a path: the child of Tabs named InOne
	if _, _, err := ResolveNode(tr, "Tabs/InOne", 0, 0); err != nil {
		t.Fatal(err)
	}
	// a page that is not open is not visible
	if _, _, err := ResolveNode(tr, "Tabs/InTwo", 0, 0); err == nil || !strings.Contains(err.Error(), "not visible") {
		t.Fatalf("inactive tab page: %v", err)
	}
	// hidden
	if _, _, err := ResolveNode(tr, "Gone", 0, 0); err == nil {
		t.Fatal("hidden node resolved")
	}
	// missing
	for _, spec := range []string{"Nope", "Play/child", "Box/Nope", "", "a//b"} {
		if _, _, err := ResolveNode(tr, spec, 0, 0); err == nil {
			t.Errorf("%q resolved", spec)
		}
	}
	// items of a list
	list := tr.Find("List")
	x, y, err = ResolveNode(tr, "List", 2, 0)
	if err != nil || y < float64(list.R.Y0)+(8+30+15)-1 || y > float64(list.R.Y0)+(8+30+15)+1 {
		t.Fatalf("list item 2: %v %v (list top %d)", y, err, list.R.Y0)
	}
	if _, _, err := ResolveNode(tr, "List", 4, 0); err == nil {
		t.Fatal("item beyond the list")
	}
	if _, _, err := ResolveNode(tr, "Play", 1, 0); err == nil {
		t.Fatal("item of a button")
	}
	// tabs
	tabs := tr.Find("Tabs")
	x, y, err = ResolveNode(tr, "Tabs", 0, 2)
	x0, x1 := tabs.TabExtent(1)
	if err != nil || x != tabs.X+(x0+x1)/2 {
		t.Fatalf("tab 2: %v %v", x, err)
	}
	if _, _, err := ResolveNode(tr, "Tabs", 0, 3); err == nil {
		t.Fatal("tab beyond")
	}
	// the drop-down of an option button exists only while open
	if _, _, err := ResolveNode(tr, "Quality/list", 1, 0); err == nil {
		t.Fatal("list of a closed drop-down")
	}
	tr.OpenDropdown(tr.Find("Quality"))
	tr.Layout()
	if _, _, err := ResolveNode(tr, "Quality/list", 2, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveNode(tr, "Quality/dropdown", 0, 0); err != nil {
		t.Fatal(err)
	}
	// menus and dialogs
	tr.OpenMenuAt(tr.Find("Ctx"), 50, 50)
	tr.Layout()
	if _, _, err := ResolveNode(tr, "Ctx", 3, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveNode(tr, "Dlg/ok", 0, 0); err == nil {
		t.Fatal("button of a closed dialog")
	}
	tr.OpenPopup(tr.Find("Dlg"))
	tr.Layout()
	if _, _, err := ResolveNode(tr, "Dlg/ok", 0, 0); err != nil {
		t.Fatal(err)
	}
	if tr.Find("ok") != nil {
		t.Fatal("internal nodes are found only through their owner")
	}
}

type fakeHost struct {
	tick uint64
	tr   *uilayout.Tree
}

func (h *fakeHost) Tick() uint64           { return h.tick }
func (h *fakeHost) UITree() *uilayout.Tree { return h.tr }
func (h *fakeHost) TickRateHz() int        { return 60 }

func TestDriverRunsAScript(t *testing.T) {
	_, tr := driveUI(t, 800, 600)
	steps, err := ParseSteps([]byte(`[
		{"op":"click","node":"Play"},
		{"op":"wait","seconds":0.5},
		{"op":"click","node":"Quality"},
		{"op":"click","node":"Quality/list","item":2},
		{"op":"key","key":"tab"},
		{"op":"shot","file":"a.png"},
		{"op":"quit"}]`))
	if err != nil {
		t.Fatal(err)
	}
	d := NewDriver(steps)
	h := &fakeHost{tr: tr}
	var events []uilayout.Event
	shots := 0
	frames := 0
	waited := 0
	var res uilayout.Result
	_ = res
	for ; frames < 2000; frames++ {
		f, done := d.Next(h)
		if d.Err != nil {
			t.Fatal(d.Err)
		}
		if done {
			break
		}
		in := f.in
		tr.Update(&in)
		events = append(events, tr.TakeEvents()...)
		if f.shot != "" {
			shots++
		}
		if len(events) > 0 && waited == 0 {
			waited = frames
		}
		if frames%1 == 0 {
			h.tick++ // one simulation step per frame
		}
	}
	if frames >= 2000 {
		t.Fatal("the driver never finished")
	}
	play := tr.Find("Play")
	clicked := false
	for _, e := range events {
		clicked = clicked || (e.Kind == uilayout.EvClick && e.Node == play)
	}
	if !clicked {
		t.Fatalf("click on Play not delivered: %d events", len(events))
	}
	if tr.Find("Quality").P.Selected != 2 {
		t.Fatalf("the drop-down pick: %d", tr.Find("Quality").P.Selected)
	}
	if shots != 1 {
		t.Fatalf("%d shots", shots)
	}
	// the wait of 0.5 s of game time is 30 ticks
	if frames < 30 {
		t.Fatalf("finished after %d frames: the wait was skipped", frames)
	}
	// virtual clock: 60 frames per second
	if c := d.Clock(); c < float64(frames)/60-0.1 || c > float64(frames)/60+0.1 {
		t.Fatalf("clock %v after %d frames", c, frames)
	}
}

func TestDriverReportsAStepThatCannotRun(t *testing.T) {
	_, tr := driveUI(t, 800, 600)
	steps, _ := ParseSteps([]byte(`[{"op":"click","node":"NoSuchNode"},{"op":"quit"}]`))
	d := NewDriver(steps)
	h := &fakeHost{tr: tr}
	for i := 0; i < 5; i++ {
		if _, done := d.Next(h); done {
			break
		}
	}
	if d.Err == nil || !strings.Contains(d.Err.Error(), "step 1 (click)") || !strings.Contains(d.Err.Error(), "NoSuchNode") {
		t.Fatalf("%v", d.Err)
	}
	// without any UI a node step fails clearly, a point step works
	steps, _ = ParseSteps([]byte(`[{"op":"click","node":"x"}]`))
	d = NewDriver(steps)
	d.Next(&fakeHost{})
	if d.Err == nil {
		t.Fatal("node click without UI")
	}
}

func TestDriverModifiersAndKeys(t *testing.T) {
	_, tr := driveUI(t, 800, 600)
	steps, _ := ParseSteps([]byte(`[
		{"op":"key","key":"shift","state":"press"},
		{"op":"key","key":"tab"},
		{"op":"key","key":"shift","state":"release"},
		{"op":"key","key":"a","mods":["ctrl"]},
		{"op":"type","text":"hi"},
		{"op":"scroll","x":5,"y":6,"dy":-2}]`))
	d := NewDriver(steps)
	h := &fakeHost{tr: tr}
	var got []uilayout.Input
	for i := 0; i < 20; i++ {
		f, done := d.Next(h)
		if done {
			break
		}
		got = append(got, f.in)
	}
	find := func(pred func(uilayout.Input) bool) bool {
		for _, in := range got {
			if pred(in) {
				return true
			}
		}
		return false
	}
	if !find(func(in uilayout.Input) bool { return in.Shift && len(in.Keys) == 1 && in.Keys[0] == uilayout.KeyTab }) {
		t.Error("shift+tab")
	}
	if !find(func(in uilayout.Input) bool { return in.Ctrl && len(in.Keys) == 1 && in.Keys[0] == uilayout.KeyA }) {
		t.Error("ctrl+a")
	}
	if !find(func(in uilayout.Input) bool { return in.Text == "hi" && !in.Shift }) {
		t.Error("type after the modifier was released")
	}
	if !find(func(in uilayout.Input) bool { return in.WheelY == -2 && in.MouseX == 5 && in.MouseY == 6 }) {
		t.Error("scroll at a point")
	}
	_ = project.Version
	_ = fmt.Sprint
}
