package runtime

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mefoxdev/videruntime/internal/uilayout"
)

func loadDemo(t *testing.T) (*World, *UI, *logSink) {
	t.Helper()
	path, _ := filepath.Abs("../../examples/ui-demo/project.vide.json")
	sink := &logSink{}
	w, _, err := Load(path, "", Options{Scripts: true, Log: sink.log, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	u := w.UI()
	u.SetWindow(1280, 720, 1)
	steps(t, w, 3)
	u.Tree.Layout()
	return w, u, sink
}

func center(n *uilayout.Node) (float64, float64) {
	return float64(n.R.X0+n.R.X1) / 2, float64(n.R.Y0+n.R.Y1) / 2
}

func TestDemoSettingsDialogWithNewWidgets(t *testing.T) {
	w, u, sink := loadDemo(t)
	now := 0.0
	btn := find(w, "PrefsButton").ui
	x, y := center(btn)
	click(u, x, y, &now)
	steps(t, w, 1)
	dlg := find(w, "Prefs").ui
	if dlg.P.Hidden {
		t.Fatal("the dialog did not open")
	}
	u.Tree.Layout()
	if dlg.W < 560 || dlg.H < 300 {
		t.Fatalf("dialog %vx%v", dlg.W, dlg.H)
	}
	tabs := find(w, "PrefTabs").ui
	if tabs.P.Selected != 1 || find(w, "Quality").ui.Visible() == false || find(w, "Music").ui.Visible() {
		t.Fatal("the first tab is shown, the others are not")
	}
	// the dropdown: open, pick "Ультра", a toast appears
	q := find(w, "Quality").ui
	x, y = center(q)
	click(u, x, y, &now)
	if !q.DropdownOpen() {
		t.Fatal("dropdown did not open")
	}
	list := q.Dropdown().Kids[0]
	click(u, float64(list.R.X0)+30, float64(list.R.Y0)+(3*32+15)*u.Scale(), &now) // the fourth row
	steps(t, w, 1)
	if q.P.Selected != 4 {
		t.Fatalf("selected %d", q.P.Selected)
	}
	texts, _ := u.ActiveToasts(now)
	if len(texts) != 1 || texts[0] != "Качество: Ультра" {
		t.Fatalf("toasts %q\n%s", texts, sink.all())
	}
	// radio buttons: Hard unchecks Normal; the script reports in the status line
	hard := find(w, "Hard").ui
	x, y = center(hard)
	click(u, x, y, &now)
	steps(t, w, 1)
	if !hard.P.Checked || find(w, "Normal").ui.P.Checked {
		t.Fatal("radio group")
	}
	if st := find(w, "Status").ui.P.Text; st != "Сложность: Сложная" {
		t.Fatalf("status %q", st)
	}
	// the spin box: its arrow adds a step (15), the suffix is shown
	fps := find(w, "Fps").ui
	u.Tree.Layout()
	ax := float64(fps.R.X1) - fps.SpinArrowWidth()*u.Scale()/2
	click(u, ax, float64(fps.R.Y0)+3, &now)
	steps(t, w, 1)
	if fps.P.Value != 75 {
		t.Fatalf("fps %v", fps.P.Value)
	}
	// the second tab
	x0, x1 := tabs.TabExtent(1)
	click(u, float64(tabs.R.X0)+(x0+x1)/2*u.Scale(), float64(tabs.R.Y0)+5, &now)
	steps(t, w, 1)
	if tabs.P.Selected != 2 || !find(w, "Music").ui.Visible() || find(w, "Quality").ui.Visible() {
		t.Fatalf("second tab: selected %d", tabs.P.Selected)
	}
	// OK: confirmed -> a toast, the dialog closes
	ok := dlg.Kids[len(dlg.Kids)-1].Kids[2]
	click(u, float64(ok.R.X0+4), float64(ok.R.Y0+4), &now)
	steps(t, w, 1)
	texts, _ = u.ActiveToasts(now)
	if !dlg.P.Hidden || len(texts) == 0 || texts[len(texts)-1] != "Настройки сохранены" {
		t.Fatalf("after OK: hidden=%v toasts %q\n%s", dlg.P.Hidden, texts, sink.all())
	}
	if strings.Contains(sink.all(), "TD") || strings.Contains(sink.all(), "Проблема") {
		t.Fatalf("script problems:\n%s", sink.all())
	}
}

func TestDemoContextMenu(t *testing.T) {
	w, u, sink := loadDemo(t)
	now := 0.0
	games := find(w, "Games").ui
	x, y := center(games)
	now += 0.02
	u.Update(&uilayout.Input{MouseX: x, MouseY: y, Now: now})
	now += 0.02
	u.Update(&uilayout.Input{MouseX: x, MouseY: y, RightDown: true, Now: now})
	now += 0.02
	u.Update(&uilayout.Input{MouseX: x, MouseY: y, Now: now})
	steps(t, w, 1)
	menu := find(w, "GameMenu").ui
	if menu.P.Hidden {
		t.Fatalf("right click did not open the menu\n%s", sink.all())
	}
	u.Tree.Layout()
	if menu.X != x/u.Scale() || menu.Y != y/u.Scale() {
		t.Fatalf("menu at %v,%v, pointer %v,%v", menu.X, menu.Y, x, y)
	}
	rows := menu.MenuRows()
	click(u, float64(menu.R.X0)+20, float64(menu.R.Y0)+rows[4]*u.Scale()+4, &now) // the last entry
	steps(t, w, 1)
	if !menu.P.Hidden {
		t.Fatal("the menu stays open after a choice")
	}
	if st := find(w, "Status").ui.P.Text; st != "Меню: О игре…" {
		t.Fatalf("status %q\n%s", st, sink.all())
	}
	texts, _ := u.ActiveToasts(now)
	if len(texts) != 1 {
		t.Fatalf("toast %q", texts)
	}
}

func TestToastsExpireAndStack(t *testing.T) {
	w, _ := uiWorld(t, nil, nil, uiDoc(canvas(uiNode("Label", "L", "", "")), ""))
	u := w.UI()
	u.now = 10
	for i := 0; i < 8; i++ {
		u.Toast("t")
	}
	texts, alpha := u.ActiveToasts(10.5)
	if len(texts) != maxToasts || alpha[0] != 1 {
		t.Fatalf("%d toasts, alpha %v", len(texts), alpha)
	}
	texts, alpha = u.ActiveToasts(10 + toastSeconds - 0.2)
	if len(texts) != maxToasts || alpha[0] >= 1 || alpha[0] <= 0 {
		t.Fatalf("fading: %v", alpha)
	}
	if texts, _ = u.ActiveToasts(10 + toastSeconds + 0.1); len(texts) != 0 {
		t.Fatal("toasts expire")
	}
	u.Toast("")
	u.Toast(strings.Repeat("я", 1000))
	if texts, _ = u.ActiveToasts(u.now); len(texts) != 1 || len([]rune(texts[0])) != 300 {
		t.Fatal("empty toasts are dropped, long ones cut")
	}
}

func TestShowToastWorksWithoutAnyUINode(t *testing.T) {
	scene := `{"version":5,"type":"scene","scene":{"name":"S","kind":"Node","children":[{"name":"a","kind":"Sprite","x":0,"y":0,"w":4,"h":4,"script":"scripts/s.tdsl"}]}}`
	w, sink := uiWorld(t, nil, map[string]string{"s": "when start\n\tshow toast \"привет\"\n"}, scene)
	steps(t, w, 2)
	if w.UI() == nil {
		t.Fatalf("no UI\n%s", sink.all())
	}
	if texts, _ := w.UI().ActiveToasts(0); len(texts) != 1 || texts[0] != "привет" {
		t.Fatalf("%q", texts)
	}
}

func TestNewWidgetProperties(t *testing.T) {
	ui := uiNode("TabContainer", "Tabs", `"items":["a","b"]`, `,"script":"scripts/s.tdsl","children":[`+
		uiNode("VBox", "P1", "", "")+`,`+uiNode("VBox", "P2", "", "")+`]`) + `,` +
		uiNode("SpinBox", "Sp", `"min":0,"max":10,"step":2`, "") + `,` +
		uiNode("OptionButton", "Opt", `"items":["x","y"]`, "") + `,` +
		uiNode("HSplit", "Spl", "", `,"children":[`+uiNode("Spacer", "a", "", "")+`,`+uiNode("Spacer", "b", "", "")+`]`) + `,` +
		uiNode("RadioButton", "R1", `"group":"g"`, "") + `,` + uiNode("RadioButton", "R2", `"group":"g","checked":true`, "") + `,` +
		uiNode("TextArea", "Area", "", "")
	w, sink := scriptsFor(t, `when start
	self.current = 2
	var sp = find("Sp")
	sp.value = 7
	sp.prefix = "$"
	sp.suffix = "!"
	var o = find("Opt")
	o.selected = 2
	var spl = find("Spl")
	spl.split = 0.25
	var r1 = find("R1")
	r1.checked = yes
	var area = find("Area")
	area.text = "много\nстрок"
	print "ok {self.current} {sp.value} {o.selected} {spl.split} {find("R2").checked} {area.text.length}"
	self.items = ["Первая", "Вторая"]
	print "titles {self.items[1]}"
`, ui)
	steps(t, w, 2)
	if sink.count("ok 2 8 2 0.25 no 11") != 1 { // 7 is snapped to the grid of 2 (8)
		t.Fatalf("%s", sink.all())
	}
	if sink.count("titles Первая") != 1 {
		t.Fatalf("%s", sink.all())
	}
	// out-of-range values are errors with a code, not crashes
	w2, sink2 := scriptsFor(t, "when start\n\tself.current = 9\n\tvar o = find(\"Opt\")\n\to.selected = 7\n\tvar a = find(\"Area\")\n\ta.value = 1\n", ui)
	steps(t, w2, 2)
	if strings.Count(sink2.all(), "TD309") < 1 {
		t.Fatalf("%s", sink2.all())
	}
}

func TestSpinnerUsesGameTime(t *testing.T) {
	w, _ := uiWorld(t, nil, nil, uiDoc(canvas(uiNode("Spinner", "S", "", "")), ""))
	u := w.UI()
	steps(t, w, 30)
	a := u.anim
	if a <= 0 || a > 1 {
		t.Fatalf("animation time %v after 30 steps", a)
	}
	steps(t, w, 30)
	if d := u.anim - a; d < 0.49 || d > 0.51 {
		t.Fatalf("one second of game time is 60 steps: %v", d)
	}
}
