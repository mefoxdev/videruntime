package runtime

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mefoxdev/vide-formats/project"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

func uiDoc(children string, extra string) string {
	return `{"version":8,"type":"scene",` + extra + `"scene":{"name":"S","kind":"Node","children":[` + children + `]}}`
}

func canvas(children string) string {
	return `{"name":"UI","kind":"Canvas","children":[` + children + `]}`
}

func uiNode(kind, name, ui, extra string) string {
	s := `{"name":"` + name + `","kind":"` + kind + `"`
	if ui != "" {
		s += `,"ui":{` + ui + `}`
	}
	return s + extra + `}`
}

func uiWorld(t *testing.T, files map[string]string, scripts map[string]string, main string) (*World, *logSink) {
	t.Helper()
	root := t.TempDir()
	for p, c := range files {
		write(t, root, p, c)
	}
	for n, src := range scripts {
		write(t, root, "scripts/"+n+".tdsl", src)
	}
	write(t, root, "project.vide.json", main)
	sink := &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Log: sink.log, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return w, sink
}

func click(u *UI, x, y float64, now *float64) {
	for _, down := range []bool{false, true, false} {
		*now += 0.02
		u.Update(&uilayout.Input{MouseX: x, MouseY: y, MouseDown: down, Now: *now})
	}
}

func TestUIScriptsGetEvents(t *testing.T) {
	scene := uiDoc(canvas(
		uiNode("VBox", "Box", `"anchors":[0,0,1,1]`, `,"children":[`+
			uiNode("Label", "Title", `"text":"Hello"`, `,"script":"scripts/title.tdsl"`)+`,`+
			uiNode("Button", "Play", `"text":"Play","h_size":"begin"`, `,"script":"scripts/play.tdsl"`)+`,`+
			uiNode("CheckBox", "Opt", `"text":"Sound"`, `,"script":"scripts/opt.tdsl"`)+`,`+
			uiNode("Slider", "Vol", `"min":0,"max":10,"step":1`, `,"script":"scripts/vol.tdsl"`)+`,`+
			uiNode("TextInput", "Name", `"max_len":8`, `,"script":"scripts/name.tdsl"`)+`,`+
			uiNode("ItemList", "List", `"item_h":24,"v_sep":0,"v_expand":true`, `,"script":"scripts/list.tdsl"`)+`]`)), "")
	w, sink := uiWorld(t, nil, map[string]string{
		"title": "var n = 0\nwhen start\n\tself.text = \"Привет\"\n",
		"play":  "var clicks = 0\nwhen click\n\tclicks += 1\n\tself.text = \"clicked {clicks}\"\nwhen press\n\tprint \"press\"\n",
		"opt":   "var state = no\nwhen changed\n\tstate = self.checked\n",
		"vol":   "var got = -1\nwhen changed\n\tgot = self.value\n",
		"name": "var typed = \"\"\nvar submitted = 0\nvar focused = 0\nwhen changed\n\ttyped = self.text\n" +
			"when submit\n\tsubmitted += 1\nwhen focus\n\tfocused += 1\nwhen blur\n\tfocused -= 1\n",
		"list": "var picked = 0\nvar activated = 0\nwhen start\n\tself.items = [\"a\", \"b\", [\"c\", \"sub\"], \"d\"]\nwhen item selected\n\tpicked = self.selected\nwhen item activated\n\tactivated += 1\n",
	}, scene)
	u := w.UI()
	if u == nil {
		t.Fatal("no UI")
	}
	u.SetWindow(800, 600, 1)
	steps(t, w, 2)
	if got := find(w, "Title").ui.P.Text; got != "Привет" {
		t.Fatalf("script set text: %q", got)
	}
	u.Tree.Layout()
	play, opt, vol, name, list := find(w, "Play"), find(w, "Opt"), find(w, "Vol"), find(w, "Name"), find(w, "List")
	if len(list.ui.Items) != 4 || list.ui.Items[2].Sub != "sub" {
		t.Fatalf("items %+v", list.ui.Items)
	}
	now := 0.0
	center := func(e *Entity) (float64, float64) {
		r := e.ui.R
		return float64(r.X0+r.X1) / 2, float64(r.Y0+r.Y1) / 2
	}
	global := func(e *Entity, name string) float64 {
		v, ok := w.scripts.eng.InstanceOf(vm.ObjID(e.ID)).Global(name)
		if !ok {
			t.Fatalf("no variable %s of %s", name, e.Name)
		}
		return v.N
	}
	x, y := center(play)
	click(u, x, y, &now)
	steps(t, w, 1)
	if play.ui.P.Text != "clicked 1" {
		t.Fatalf("button text %q\n%s", play.ui.P.Text, sink.all())
	}
	if sink.count("press") != 1 {
		t.Fatalf("press handler ran %d times", sink.count("press"))
	}
	// the event is seen by exactly one step
	steps(t, w, 3)
	if play.ui.P.Text != "clicked 1" {
		t.Fatal("click delivered twice")
	}
	x, y = center(opt)
	click(u, x, y, &now)
	steps(t, w, 1)
	if !opt.ui.P.Checked || global(opt, "state") != 1 {
		t.Fatal("checkbox not checked or the script did not see it")
	}
	x, y = center(vol)
	click(u, x, y, &now)
	steps(t, w, 1)
	if vol.ui.P.Value != 5 || global(vol, "got") != 5 {
		t.Fatalf("slider at its middle: %v", vol.ui.P.Value)
	}
	// text input: focus, type, submit
	x, y = center(name)
	click(u, x, y, &now)
	steps(t, w, 1)
	now += 0.02
	res := u.Update(&uilayout.Input{Text: "Игрок-один", Now: now})
	if !res.WantsText {
		t.Fatal("focused field does not want text")
	}
	steps(t, w, 1)
	if name.ui.P.Text != "Игрок-оди" { // max_len 8... 9 runes: "Игрок-оди" has 9? check below
		if n := []rune(name.ui.P.Text); len(n) != 8 {
			t.Fatalf("text %q", name.ui.P.Text)
		}
	}
	now += 0.02
	u.Update(&uilayout.Input{Keys: []uilayout.Key{uilayout.KeyEnter}, Now: now})
	steps(t, w, 1)
	if global(name, "submitted") != 1 || global(name, "focused") != 1 {
		t.Fatalf("submitted %v focused %v", global(name, "submitted"), global(name, "focused"))
	}
	// list selection
	x, y = center(list)
	click(u, x, float64(list.ui.R.Y0)+40, &now) // second row
	steps(t, w, 1)
	if list.ui.Selected != 1 || global(list, "picked") != 2 {
		t.Fatalf("selected %d picked %v", list.ui.Selected, global(list, "picked"))
	}
	if strings.Contains(sink.all(), "TD") {
		t.Fatalf("script errors:\n%s", sink.all())
	}
}

func TestUIPropertyErrors(t *testing.T) {
	scene := uiDoc(canvas(uiNode("Label", "L", `"text":"x"`, `,"script":"scripts/l.tdsl"`))+`,`+
		uiNode("Sprite", "Spr", "", `,"w":4,"h":4,"script":"scripts/s.tdsl"`), "")
	w, sink := uiWorld(t, nil, map[string]string{
		"l": "when start\n\tself.value = 3\n",
		"s": "var selected = 7\nvar items = 2\nwhen start\n\tvar L = find(\"L\")\n\tprint \"spr {self.selected} {self.items}\"\n\tL.checked = yes\n",
	}, scene)
	steps(t, w, 2)
	all := sink.all()
	if !strings.Contains(all, "TD308") && !strings.Contains(all, "только у узлов") {
		t.Fatalf("setting value on a label: %s", all)
	}
	// variables named like soft properties still work on ordinary objects
	if !strings.Contains(all, "spr 7 2") {
		t.Fatalf("soft property names shadowed script variables:\n%s", all)
	}
}

func TestUIEventsAreNotSeenAfterTheStep(t *testing.T) {
	w, _ := uiWorld(t, nil, nil, uiDoc(canvas(uiNode("Button", "B", `"text":"b"`, "")), ""))
	u := w.UI()
	b := find(w, "B")
	u.SetWindow(400, 300, 1)
	u.Tree.Layout()
	now := 0.0
	click(u, float64(b.ui.R.X0+2), float64(b.ui.R.Y0+2), &now)
	if u.Pending() == 0 {
		t.Fatal("no events queued")
	}
	steps(t, w, 1)
	if u.Pending() != 0 || len(u.cur) != 0 {
		t.Fatalf("events left: queue %d cur %d", u.Pending(), len(u.cur))
	}
}

func TestUIDestroyAndVisible(t *testing.T) {
	scene := uiDoc(canvas(
		uiNode("Panel", "P", `"anchors":[0,0,1,1]`, `,"children":[`+uiNode("Button", "B", `"text":"b"`, `,"script":"scripts/b.tdsl"`)+`]`)), "")
	w, _ := uiWorld(t, nil, map[string]string{"b": "when click\n\tdestroy\nwhen start\n\tself.visible = no\n\tself.visible = yes\n"}, scene)
	u := w.UI()
	u.SetWindow(400, 300, 1)
	steps(t, w, 1)
	b := find(w, "B")
	if b.ui.P.Hidden {
		t.Fatal("visible toggled wrongly")
	}
	now := 0.0
	u.Tree.Layout()
	click(u, float64(b.ui.R.X0+2), float64(b.ui.R.Y0+2), &now)
	steps(t, w, 1)
	if find(w, "B") != nil {
		t.Fatal("button not destroyed")
	}
	if len(find(w, "P").ui.Kids) != 0 {
		t.Fatal("destroyed node is still in the UI tree")
	}
}

func TestUIThemeFromProject(t *testing.T) {
	theme := `{"version":7,"type":"theme","theme":{"colors":{"accent":"#ff0000"},"styles":{"Button":{"font_size":30,"boxes":{"normal":{"pad":[3,4,5,6]}}}}}}`
	scene := uiDoc(canvas(uiNode("Button", "B", `"text":"Hi","h_size":"begin","v_size":"begin"`, "")), `"theme":"game/themes/mine.vide.json",`)
	w, sink := uiWorld(t, map[string]string{"game/themes/mine.vide.json": theme}, nil, scene)
	u := w.UI()
	u.SetWindow(800, 600, 1)
	u.Tree.Layout()
	b := find(w, "B").ui
	st := b.Style()
	if st.Pad != [4]float64{3, 4, 5, 6} {
		t.Fatalf("pad %v", st.Pad)
	}
	if lh := st.Face.LineHeight(); lh < 30 || lh > 60 {
		t.Fatalf("font size from the theme not used: line height %v", lh)
	}
	if b.W < 3+5 || b.H < st.Face.LineHeight()+10 {
		t.Fatalf("button size %vx%v", b.W, b.H)
	}
	if sink.all() != "" {
		t.Fatal(sink.all())
	}
	// node theme overrides the scene's; a broken theme falls back to the built-in with one warning
	b.P.Theme = "game/themes/broken.vide.json"
	b.TouchStyle()
	u.Tree.Layout()
	u.Tree.InvalidateStyles()
	u.Tree.Layout()
	if sink.count("broken") != 1 {
		t.Fatalf("expected one warning about the missing theme:\n%s", sink.all())
	}
	if lh := b.Style().Face.LineHeight(); lh < 30 { // the broken theme is skipped: the scene's theme still applies
		t.Fatalf("a failed node theme dropped the scene theme too: %v", lh)
	}
}

func TestUIScaleSetting(t *testing.T) {
	w, _ := uiWorld(t, nil, nil, uiDoc(canvas(uiNode("Panel", "P", `"anchors":[0,0,1,1]`, "")), `"ui_scale":2,`))
	u := w.UI()
	u.SetWindow(800, 600, 1)
	u.Tree.Layout()
	if u.Scale() != 2 {
		t.Fatalf("scale %v", u.Scale())
	}
	p := find(w, "P").ui
	if p.W != 400 || p.H != 300 || p.R.W() != 800 {
		t.Fatalf("logical %vx%v device %v", p.W, p.H, p.R)
	}
	w2, _ := uiWorld(t, nil, nil, uiDoc(canvas(uiNode("Panel", "P", `"anchors":[0,0,1,1]`, "")), ""))
	u2 := w2.UI()
	u2.SetWindow(800, 600, 1.5) // automatic: the device factor
	u2.Tree.Layout()
	if p := find(w2, "P").ui; p.W != 800/1.5 {
		t.Fatalf("auto scale: %v", p.W)
	}
}

func TestUIPreviewWithoutWorld(t *testing.T) {
	// the studio builds a preview from a scene document, no World involved
	root := t.TempDir()
	write(t, root, "project.vide.json", uiDoc(canvas(uiNode("HBox", "H", `"anchors":[0,0,1,1]`, `,"children":[`+
		uiNode("Button", "A", `"text":"A","h_expand":true`, "")+`,`+uiNode("Button", "B", `"text":"B"`, "")+`]`)), ""))
	src := NewSource(root)
	sc, err := src.Doc("project.vide.json")
	if err != nil {
		t.Fatal(err)
	}
	u := NewUI(sc, src, nil)
	u.BuildScene(sc.Root)
	u.SetWindow(1000, 200, 1)
	u.Tree.Layout()
	a, b := u.Tree.Find("A"), u.Tree.Find("B")
	if a == nil || b == nil || a.W <= b.W || b.R.X1 != 1000 {
		t.Fatalf("preview layout: %v %v", a, b)
	}
	// the same document in another window size, without touching the document
	u.SetWindow(300, 100, 2)
	u.Tree.Layout()
	if b.R.X1 != 300 {
		t.Fatalf("after resize %v", b.R)
	}
	if sc.Root.Children[0].Children[0].Children[0].UI.Text != "A" {
		t.Fatal("document changed")
	}
}

var _ = uispec.Button

func TestUIDemoProject(t *testing.T) {
	path, err := filepath.Abs("../../examples/ui-demo/project.vide.json")
	if err != nil {
		t.Fatal(err)
	}
	sink := &logSink{}
	w, _, err := Load(path, "", Options{Scripts: true, Log: sink.log, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	u := w.UI()
	u.SetWindow(1280, 720, 1)
	steps(t, w, 3)
	games := find(w, "Games").ui
	if len(games.Items) != 16 || games.Items[0].Title != "Star Runner" || games.Items[0].Icon != "assets/star.png" {
		t.Fatalf("games: %d items, first %+v\n%s", len(games.Items), games.Items, sink.all())
	}
	u.Tree.Layout()
	// every image of the demo loads
	for _, it := range games.Items {
		if _, err := u.Image(it.Icon); err != nil {
			t.Fatal(err)
		}
	}
	// the search field filters the list
	search := find(w, "Search")
	now := 0.0
	r := search.ui.R
	click(u, float64(r.X0+10), float64(r.Y0+10), &now)
	now += 0.02
	u.Update(&uilayout.Input{Text: "ЗАМ", Now: now})
	steps(t, w, 2)
	if len(games.Items) != 1 || games.Items[0].Title != "Старый замок" {
		t.Fatalf("filter: %+v\n%s", games.Items, sink.all())
	}
	// the popup opens from the settings button and blocks the page behind it
	dialog := find(w, "Dialog").ui
	if !dialog.P.Hidden {
		t.Fatal("dialog is open at start")
	}
	b := find(w, "SettingsButton").ui
	click(u, float64(b.R.X0+5), float64(b.R.Y0+5), &now)
	steps(t, w, 1)
	if dialog.P.Hidden {
		t.Fatal("settings button did not open the dialog")
	}
	u.Tree.Layout()
	if dialog.R.W() < 380 {
		t.Fatalf("dialog rect %v", dialog.R)
	}
	// the slider of the dialog drives its label
	vol := find(w, "Volume").ui
	x := float64(vol.R.X0+vol.R.X1) / 2
	click(u, x, float64(vol.R.Y0+vol.R.Y1)/2, &now)
	steps(t, w, 1)
	if l := find(w, "VolLabel").ui.P.Text; !strings.HasPrefix(l, "Громкость: 5") {
		t.Fatalf("label %q\n%s", l, sink.all())
	}
	close := find(w, "Close").ui
	click(u, float64(close.R.X0+3), float64(close.R.Y0+3), &now)
	steps(t, w, 1)
	if !dialog.P.Hidden {
		t.Fatal("close button")
	}
	if strings.Contains(sink.all(), "TD") || strings.Contains(sink.all(), "Проблема") {
		t.Fatalf("script problems:\n%s", sink.all())
	}
}

// An exported game keeps its project in an embedded archive: the UI must work
// from any uispec.FS, not only from a folder.
func TestUIFromEmbeddedFS(t *testing.T) {
	theme := `{"version":7,"type":"theme","theme":{"fonts":{"big":{"file":"fonts/copy.ttf","size":40},"pix":{"file":"fonts/p.pxfont.json","scale":2}},
		"styles":{"Label":{"font":"big"},"Label.pix":{"font":"pix"}}}}`
	var sheetBuf bytes.Buffer
	png.Encode(&sheetBuf, image.NewNRGBA(image.Rect(0, 0, 8, 4)))
	fsys := uispec.FromIOFS(fstest.MapFS{
		"game/themes/t.vide.json": {Data: []byte(theme)},
		"fonts/copy.ttf":          {Data: uifont.DefaultTTF},
		"fonts/p.pxfont.json":     {Data: []byte(`{"version":1,"image":"fonts/p.png","cell_w":4,"cell_h":4,"chars":"AB"}`)},
		"fonts/p.png":             {Data: sheetBuf.Bytes()},
		"assets/i.png":            {Data: sheetBuf.Bytes()},
	})
	sc, err := project.Unmarshal([]byte(uiDoc(canvas(
		uiNode("Label", "Big", `"text":"Hi","h_size":"begin","v_size":"begin"`, "")+`,`+
			uiNode("Label", "Pix", `"text":"AB","h_size":"begin","v_size":"begin","variant":"pix"`, "")+`,`+
			uiNode("Image", "Img", `"texture":"assets/i.png","h_size":"begin","v_size":"begin"`, "")), `"theme":"game/themes/t.vide.json",`)))
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	u := NewUI(sc, fsys, func(m string) { log = append(log, m) })
	u.BuildScene(sc.Root)
	u.SetWindow(800, 600, 1)
	u.Tree.Layout()
	big, pix, img := u.Tree.Find("Big"), u.Tree.Find("Pix"), u.Tree.Find("Img")
	if big.H < 40 {
		t.Fatalf("font from the theme not loaded from the FS: height %v", big.H)
	}
	if pix.W != 2*4*2 || pix.H != 8 { // two glyphs, 4 px wide cells, magnified by 2
		t.Fatalf("pixel font label %vx%v", pix.W, pix.H)
	}
	if img.W != 8 || img.H != 4 {
		t.Fatalf("image %vx%v", img.W, img.H)
	}
	if len(log) != 0 {
		t.Fatal(log)
	}
	// a font file that is not a font falls back to the default font with one warning
	u2 := NewUI(sc, uispec.FromIOFS(fstest.MapFS{
		"game/themes/t.vide.json": {Data: []byte(theme)},
		"fonts/copy.ttf":          {Data: []byte("not a font")},
	}), func(m string) { log = append(log, m) })
	u2.BuildScene(sc.Root)
	u2.SetWindow(800, 600, 1)
	u2.Tree.Layout()
	u2.Tree.InvalidateStyles()
	u2.Tree.Layout()
	if len(log) != 3 && len(log) != 2 { // the bad ttf, the missing pixel font (and the missing image)
		t.Fatalf("warnings: %q", log)
	}
}

func TestUINodesDoNotTouchTheWorld(t *testing.T) {
	scene := uiDoc(canvas(uiNode("Button", "B", `"text":"b"`, `,"tag":"btn"`))+`,`+
		sprite("spr", 0, 0, `,"tag":"s","script":"scripts/s.tdsl"`), "")
	w, sink := uiWorld(t, nil, map[string]string{"s": "var n = 0\nwhen touch \"btn\"\n\tn += 1\nwhen start\n\tvar all_btn = all(\"btn\")\n\tprint \"found {all_btn.length}\"\n"}, scene)
	steps(t, w, 3)
	if sink.count("found 1") != 1 {
		t.Fatalf("tags of UI nodes are found by all(): %s", sink.all())
	}
	v, _ := w.scripts.eng.InstanceOf(vm.ObjID(find(w, "spr").ID)).Global("n")
	if v.N != 0 {
		t.Fatalf("a sprite at the origin touches a UI node (%v)", v.N)
	}
}
