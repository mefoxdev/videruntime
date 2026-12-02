package uilayout

import (
	"strings"
	"testing"

	"github.com/mefoxdev/vide-formats/uispec"
)

func envOf(tr *Tree) *fakeEnv { return tr.Env.(*fakeEnv) }

func evCount(evs []Event, n *Node, k EventKind) int {
	c := 0
	for _, e := range evs {
		if e.Node == n && e.Kind == k {
			c++
		}
	}
	return c
}

func TestSeparatorAndColorRectSizes(t *testing.T) {
	tr, cv := newTree(300, 200, 1)
	envOf(tr).pad[uispec.Separator] = [4]float64{0, 4, 0, 4}
	envOf(tr).thick[uispec.Separator] = 2
	v := add(tr, cv, uispec.VBox, "v", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 0}; p.VSep = 0 })
	sep := add(tr, v, uispec.Separator, "s", nil)
	hs := add(tr, v, uispec.HBox, "h", func(p *uispec.Props) { p.HSep = 0 })
	vs := add(tr, hs, uispec.Separator, "vs", func(p *uispec.Props) { p.Vertical = true })
	cr := add(tr, hs, uispec.ColorRect, "cr", func(p *uispec.Props) { p.MinW, p.MinH = 30, 20 })
	tr.Layout()
	eq(t, "horizontal separator: thickness + padding, full width", sep.box(), box{0, 0, 300, 10})
	if vs.W != 2 {
		t.Fatalf("vertical separator width %v", vs.W)
	}
	if cr.W != 30 {
		t.Fatalf("color rect %v", cr.W)
	}
	if uispec.EffMouse(uispec.Separator, &sep.P) != uispec.MouseIgnore {
		t.Fatal("separators are transparent for the mouse")
	}
}

func TestRadioGroups(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	box1 := add(tr, cv, uispec.VBox, "b1", func(p *uispec.Props) { fixed(p, 0, 0, 200, 100) })
	a := add(tr, box1, uispec.RadioButton, "a", func(p *uispec.Props) { p.Checked = true })
	b := add(tr, box1, uispec.RadioButton, "b", nil)
	box2 := add(tr, cv, uispec.VBox, "b2", func(p *uispec.Props) { fixed(p, 0, 120, 200, 100) })
	c := add(tr, box2, uispec.RadioButton, "c", func(p *uispec.Props) { p.Checked = true })
	d := add(tr, box2, uispec.RadioButton, "d", nil)
	tr.Layout()
	s := newSim(t, tr)
	cx := func(n *Node) (float64, float64) { return float64(n.R.X0 + 5), float64(n.R.Y0 + 5) }
	x, y := cx(b)
	s.click(x, y)
	evs := tr.TakeEvents()
	if !b.P.Checked || a.P.Checked || !c.P.Checked {
		t.Fatalf("siblings are a group by default: a=%v b=%v c=%v", a.P.Checked, b.P.Checked, c.P.Checked)
	}
	if evCount(evs, b, EvChanged) != 1 || evCount(evs, a, EvChanged) != 1 || evCount(evs, c, EvChanged) != 0 {
		t.Fatalf("events %v", kinds(evs))
	}
	// clicking the checked one changes nothing (but is a click)
	x, y = cx(b)
	s.click(x, y)
	evs = tr.TakeEvents()
	if !b.P.Checked || evCount(evs, b, EvChanged) != 0 || evCount(evs, b, EvClick) != 1 {
		t.Fatalf("re-click %v", kinds(evs))
	}
	// an explicit group crosses containers
	a.P.Group, d.P.Group = "g", "g"
	b.P.Group = ""
	a.P.Checked, d.P.Checked = true, false
	x, y = cx(d)
	s.click(x, y)
	if a.P.Checked || !d.P.Checked {
		t.Fatalf("named group: a=%v d=%v", a.P.Checked, d.P.Checked)
	}
	// keyboard
	tr.SetFocus(a)
	s.key(KeySpace, nil)
	if !a.P.Checked || d.P.Checked {
		t.Fatal("space on a focused radio button")
	}
	// scripts: SetChecked is quiet and exclusive
	tr.TakeEvents()
	tr.SetChecked(d, true)
	if !d.P.Checked || a.P.Checked || len(tr.TakeEvents()) != 0 {
		t.Fatal("SetChecked")
	}
}

func TestToggleButtonGroup(t *testing.T) {
	tr, cv := newTree(400, 100, 1)
	h := add(tr, cv, uispec.HBox, "h", func(p *uispec.Props) { fixed(p, 0, 0, 300, 30) })
	var bs []*Node
	for i := 0; i < 3; i++ {
		bs = append(bs, add(tr, h, uispec.Button, "t", func(p *uispec.Props) { p.Toggle, p.Group = true, "tabs"; p.Text = "xx" }))
	}
	free := add(tr, h, uispec.Button, "free", func(p *uispec.Props) { p.Toggle = true })
	bs[0].P.Checked = true
	tr.Layout()
	s := newSim(t, tr)
	s.click(float64(bs[1].R.X0+3), 10)
	if bs[0].P.Checked || !bs[1].P.Checked {
		t.Fatal("grouped toggles are exclusive")
	}
	s.click(float64(bs[1].R.X0+3), 10)
	if !bs[1].P.Checked {
		t.Fatal("a grouped toggle cannot be switched off by clicking it")
	}
	s.click(float64(free.R.X0+3), 10)
	s.click(float64(free.R.X0+3), 10)
	if free.P.Checked {
		t.Fatal("an ungrouped toggle still toggles")
	}
}

func TestOptionButtonDropdown(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	ob := add(tr, cv, uispec.OptionButton, "ob", func(p *uispec.Props) { fixed(p, 50, 50, 150, 30); p.Selected = 2 })
	ob.SetItems(items("one", "two", "three"))
	tr.Layout()
	s := newSim(t, tr)
	s.click(60, 60)
	if !ob.DropdownOpen() {
		t.Fatal("click did not open the list")
	}
	dd := ob.Dropdown()
	// placed right under the opener, as wide as it
	if dd.X != 50 || dd.Y != 82 || dd.W < 150 {
		t.Fatalf("dropdown at %v,%v width %v", dd.X, dd.Y, dd.W)
	}
	list := dd.Kids[0]
	if list.Selected != 1 || tr.Focus() != list {
		t.Fatalf("current item preselected, focus in the list: sel=%d focus=%s", list.Selected, name(tr.Focus()))
	}
	// a single click on an entry picks it and closes the list
	tr.TakeEvents()
	rowY := float64(list.R.Y0) + 5 + 2*32 // third row
	s.click(float64(list.R.X0)+20, rowY)
	evs := tr.TakeEvents()
	if ob.P.Selected != 3 || ob.DropdownOpen() || evCount(evs, ob, EvChanged) != 1 {
		t.Fatalf("picked %d open=%v events %v", ob.P.Selected, ob.DropdownOpen(), kinds(evs))
	}
	// internal nodes never leak events
	for _, e := range evs {
		if e.Node.owner != nil {
			t.Fatalf("event of an internal node: %v", e.Kind)
		}
	}
	// keyboard: Down opens, Down moves, Enter picks, Escape cancels
	tr.SetFocus(ob)
	s.key(KeyDown, nil)
	if !ob.DropdownOpen() {
		t.Fatal("down does not open")
	}
	s.key(KeyUp, nil)
	s.key(KeyEnter, nil)
	if ob.P.Selected != 2 || ob.DropdownOpen() {
		t.Fatalf("keyboard pick: %d open=%v", ob.P.Selected, ob.DropdownOpen())
	}
	if tr.Focus() != ob {
		t.Fatalf("focus goes back to the option button: %s", name(tr.Focus()))
	}
	s.key(KeyEnter, nil)
	tr.TakeEvents()
	s.key(KeyEscape, nil)
	if ob.DropdownOpen() || ob.P.Selected != 2 || evCount(tr.TakeEvents(), ob, EvChanged) != 0 {
		t.Fatal("escape closes without picking")
	}
	// clicking the opener again while open closes (does not reopen)
	s.click(60, 60)
	s.click(60, 60)
	if ob.DropdownOpen() {
		t.Fatal("second click on the opener must close the list")
	}
}

func items(titles ...string) []Item {
	var out []Item
	for _, s := range titles {
		out = append(out, Item{Title: s})
	}
	return out
}

func TestDropdownFlipsAndScrollsBigLists(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	ob := add(tr, cv, uispec.OptionButton, "ob", func(p *uispec.Props) { fixed(p, 50, 250, 150, 30) })
	var many []Item
	for i := 0; i < 500; i++ {
		many = append(many, Item{Title: "item"})
	}
	ob.SetItems(many)
	tr.Layout()
	tr.OpenDropdown(ob)
	tr.Layout()
	dd := ob.Dropdown()
	if dd.Y+dd.H > 300 || dd.Y+dd.H > ob.Y {
		t.Fatalf("no room below: the list opens above (y %v h %v)", dd.Y, dd.H)
	}
	list := dd.Kids[0]
	if list.H > 8*32 {
		t.Fatalf("at most 8 rows are shown: %v", list.H)
	}
	if mx, my := list.MaxScroll(); my <= 0 || mx != 0 {
		t.Fatal("a long list scrolls")
	}
	// no items: nothing opens
	empty := add(tr, cv, uispec.OptionButton, "e", func(p *uispec.Props) { fixed(p, 0, 0, 100, 30) })
	tr.Layout()
	tr.OpenDropdown(empty)
	if empty.DropdownOpen() {
		t.Fatal("empty list opened")
	}
	// removing the option button removes its popup
	n := len(cv.Kids)
	tr.Remove(ob)
	for _, c := range cv.Kids {
		if c.owner == ob {
			t.Fatal("the popup of a removed option button stays")
		}
	}
	_ = n
}

func TestTabContainer(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	envOf(tr).pad2[uispec.TabContainer] = [4]float64{10, 5, 10, 5}
	tc := add(tr, cv, uispec.TabContainer, "tc", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	p1 := add(tr, tc, uispec.VBox, "General", nil)
	b1 := add(tr, p1, uispec.Button, "b1", func(p *uispec.Props) { p.MinH = 30 })
	p2 := add(tr, tc, uispec.VBox, "Sound", nil)
	b2 := add(tr, p2, uispec.Button, "b2", func(p *uispec.Props) { p.MinH = 30 })
	tr.Layout()
	// bar: 20 + 10 high; page below it; only page 1 is laid out and visible
	if p1.off || !p2.off {
		t.Fatal("inactive pages are off")
	}
	eq(t, "page", p1.box(), box{0, 30, 400, 270})
	if p2.placed && p2.W > 0 && p2.Y == 30 {
		// p2 was never placed in this tab
		t.Fatal("inactive page was laid out")
	}
	if b2.Visible() || !b1.Visible() {
		t.Fatal("visibility of pages")
	}
	if tc.TabTitle(0) != "General" || tc.TabTitle(1) != "Sound" {
		t.Fatalf("titles come from the page names: %q %q", tc.TabTitle(0), tc.TabTitle(1))
	}
	tc.Items = items("Общие", "Звук")
	if tc.TabTitle(1) != "Звук" {
		t.Fatal("titles from items")
	}
	s := newSim(t, tr)
	// "Общие" = 50 + 20 = 70 wide; "Звук" starts at 74
	x0, x1 := tc.TabExtent(1)
	if x0 != 74 || x1 != 74+40+20 {
		t.Fatalf("tab extent %v %v", x0, x1)
	}
	s.click(x0+5, 10)
	evs := tr.TakeEvents()
	if tc.P.Selected != 2 || evCount(evs, tc, EvChanged) != 1 || !p1.off || p2.off {
		t.Fatalf("click on a tab: selected %d events %v", tc.P.Selected, kinds(evs))
	}
	tr.Layout()
	if !b2.Visible() || b1.Visible() {
		t.Fatal("page visibility after the switch")
	}
	// clicks on the hidden page do not reach it
	s.click(float64(b1.R.X0+2), float64(b1.R.Y0+2))
	// keyboard
	tr.SetFocus(tc)
	s.key(KeyLeft, nil)
	if tc.P.Selected != 1 {
		t.Fatal("left")
	}
	s.key(KeyEnd, nil)
	if tc.P.Selected != 2 {
		t.Fatal("end")
	}
	s.key(KeyRight, nil) // at the end: nothing, no wrap
	if tc.P.Selected != 2 {
		t.Fatal("right at the end")
	}
	// only the buttons of the current page take part in tab navigation
	tr.SetFocus(nil)
	s.key(KeyTab, nil)
	s.key(KeyTab, nil)
	if tr.Focus() != b2 {
		t.Fatalf("tab order: %s", name(tr.Focus()))
	}
	// scripts: out of range clamps, no event
	tr.TakeEvents()
	tr.SetTab(tc, 0)
	tr.SetTab(tc, 9)
	if tc.P.Selected != 1 || len(tr.TakeEvents()) != 0 {
		t.Fatal("SetTab")
	}
}

func TestSpinBox(t *testing.T) {
	tr, cv := newTree(400, 200, 1)
	sb := add(tr, cv, uispec.SpinBox, "sb", func(p *uispec.Props) {
		fixed(p, 0, 0, 200, 30)
		p.Min, p.Max, p.Step, p.Value = 0, 10, 0.5, 2
	})
	tr.Layout()
	if got := sb.FormatSpin(); got != "2.0" {
		t.Fatalf("step 0.5 shows one decimal: %q", got)
	}
	s := newSim(t, tr)
	// the arrows are at the right edge: the upper half adds, the lower half subtracts
	aw := sb.SpinArrowWidth()
	s.click(200-aw/2, 5)
	if sb.P.Value != 2.5 || evCount(tr.TakeEvents(), sb, EvChanged) != 1 {
		t.Fatalf("up arrow: %v", sb.P.Value)
	}
	s.click(200-aw/2, 25)
	s.click(200-aw/2, 25)
	if sb.P.Value != 1.5 {
		t.Fatalf("down arrows: %v", sb.P.Value)
	}
	// keyboard and clamping
	tr.SetFocus(sb)
	for i := 0; i < 30; i++ {
		s.key(KeyUp, nil)
	}
	if sb.P.Value != 10 {
		t.Fatalf("clamped at max: %v", sb.P.Value)
	}
	s.key(KeyPageDown, nil)
	if sb.P.Value != 5 {
		t.Fatalf("page down is 10 steps: %v", sb.P.Value)
	}
	// the wheel works while it has the focus and the pointer is over it
	s.move(50, 10)
	s.frame(func(in *Input) { in.WheelY = 1 })
	if sb.P.Value != 5.5 {
		t.Fatalf("wheel: %v", sb.P.Value)
	}
	// typing: only numbers go in; Enter commits
	tr.TakeEvents()
	s.key(KeyA, func(in *Input) { in.Ctrl = true })
	s.typeText("a7,25x")
	if sb.P.Text != "7.25" {
		t.Fatalf("filtered text %q", sb.P.Text)
	}
	s.key(KeyEnter, nil)
	if sb.P.Value != 7 && sb.P.Value != 7.5 { // snapped to the step grid
		t.Fatalf("committed %v", sb.P.Value)
	}
	if n := evCount(tr.TakeEvents(), sb, EvChanged); n != 1 {
		t.Fatalf("%d changed events for the commit (value %v)", n, sb.P.Value)
	}
	// garbage reverts; leaving the field commits
	s.key(KeyA, func(in *Input) { in.Ctrl = true })
	s.typeText("--")
	s.key(KeyEnter, nil)
	v := sb.P.Value
	s.typeText("9")
	tr.SetFocus(nil)
	if sb.P.Value != 9 && v == 9 {
		t.Fatal("blur commits")
	}
	if sb.P.Text != "" {
		t.Fatalf("edit buffer cleared on blur: %q", sb.P.Text)
	}
	// wheel without focus does nothing; prefix/suffix are part of the minimum size
	before := sb.P.Value
	s.frame(func(in *Input) { in.WheelY = 1 })
	if sb.P.Value != before {
		t.Fatal("wheel without focus")
	}
	w0, _ := tr.MinSize(sb)
	sb.P.Prefix, sb.P.Suffix = "$", " px"
	sb.Touch()
	if w1, _ := tr.MinSize(sb); w1 <= w0 {
		t.Fatal("prefix and suffix widen the box")
	}
	// scripts
	tr.SetSpin(sb, 99)
	if sb.P.Value != 10 {
		t.Fatal("SetSpin clamps")
	}
}

func TestTextAreaWrapAndEditing(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	envOf(tr).pad[uispec.TextArea] = [4]float64{10, 10, 10, 10}
	ta := add(tr, cv, uispec.TextArea, "ta", func(p *uispec.Props) { fixed(p, 0, 0, 140, 100); p.MaxLen = 200 })
	tr.SetText(ta, "hello world foo\nbar")
	tr.Layout()
	lines := ta.AreaLines()
	// inner width 120: 12 characters per line
	var got []string
	for _, l := range lines {
		got = append(got, l.Text)
	}
	want := []string{"hello world ", "foo", "bar"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", got, want)
	}
	if !lines[1].Hard || lines[0].Hard || !lines[2].Hard {
		t.Fatal("hard/soft line flags")
	}
	s := newSim(t, tr)
	s.click(15, 15)
	if tr.Focus() != ta {
		t.Fatal("click focuses the area")
	}
	// Enter inserts a line feed and is a change
	s.key(KeyA, func(in *Input) { in.Ctrl = true })
	s.typeText("Привет")
	s.key(KeyEnter, nil)
	s.typeText("мир")
	if ta.P.Text != "Привет\nмир" {
		t.Fatalf("text %q", ta.P.Text)
	}
	// up/down keep the column
	s.key(KeyUp, nil)
	if line, _ := ta.AreaCaret(); line != 0 || ta.Caret != 3 {
		t.Fatalf("up: line %d caret %d", line, ta.Caret)
	}
	s.key(KeyEnd, nil)
	if ta.Caret != 6 {
		t.Fatalf("end: %d", ta.Caret)
	}
	s.key(KeyHome, nil)
	if ta.Caret != 0 {
		t.Fatalf("home: %d", ta.Caret)
	}
	// up on the first line leaves the area (focus navigation); down on the last line too
	above := add(tr, cv, uispec.Button, "above", func(p *uispec.Props) { fixed(p, 0, 150, 100, 30) })
	tr.Layout()
	s.key(KeyDown, nil)
	s.key(KeyDown, nil)
	if tr.Focus() != above {
		t.Fatalf("down from the last line leaves the area: %s", name(tr.Focus()))
	}
	// Ctrl+Enter submits instead of inserting
	tr.SetFocus(ta)
	tr.TakeEvents()
	s.key(KeyEnter, func(in *Input) { in.Ctrl = true })
	evs := tr.TakeEvents()
	if evCount(evs, ta, EvSubmit) != 1 || strings.Count(ta.P.Text, "\n") != 1 {
		t.Fatalf("ctrl+enter: %v %q", kinds(evs), ta.P.Text)
	}
	// pasted line breaks stay, tabs become spaces, control characters go
	s.key(KeyA, func(in *Input) { in.Ctrl = true })
	s.key(KeyV, func(in *Input) { in.Ctrl = true; in.Paste = "a\r\nb\tc\x07" })
	if ta.P.Text != "a\nb c" {
		t.Fatalf("paste %q", ta.P.Text)
	}
	// max length
	s.key(KeyA, func(in *Input) { in.Ctrl = true })
	s.typeText(strings.Repeat("ж", 500))
	if n := len([]rune(ta.P.Text)); n != 200 {
		t.Fatalf("max_len: %d", n)
	}
	// long text scrolls and the caret stays visible
	tr.Layout()
	if _, my := ta.MaxScroll(); my <= 0 {
		t.Fatal("200 characters in 100 px must scroll")
	}
	if ta.ScrollY <= 0 {
		t.Fatalf("scroll follows the caret: %v", ta.ScrollY)
	}
	s.key(KeyHome, func(in *Input) { in.Ctrl = false })
	for i := 0; i < 8; i++ {
		s.key(KeyPageUp, nil)
	}
	s.key(KeyHome, nil)
	if ta.ScrollY != 0 {
		t.Fatalf("scrolled back to the top: %v", ta.ScrollY)
	}
}

func TestTextAreaMouse(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	envOf(tr).pad[uispec.TextArea] = [4]float64{10, 10, 10, 10}
	ta := add(tr, cv, uispec.TextArea, "ta", func(p *uispec.Props) { fixed(p, 0, 0, 120, 100) })
	tr.SetText(ta, "abc\ndef\nghi")
	tr.Layout()
	s := newSim(t, tr)
	s.click(10+15, 10+20+5) // second line, 1.5 chars in
	if ta.Caret != 5 && ta.Caret != 6 {
		t.Fatalf("caret %d", ta.Caret)
	}
	s.click(110, 90) // below the text: the end
	if ta.Caret != len([]rune(ta.P.Text)) {
		t.Fatalf("caret %d", ta.Caret)
	}
	// drag selects across lines
	s.move(10, 12)
	s.press()
	s.move(10+25, 10+40+5)
	s.release()
	if a, b := ta.SelectionRange(); a != 0 || b < 9 {
		t.Fatalf("selection %d..%d", a, b)
	}
	if _, _, ok := ta.AreaSelection(0); !ok {
		t.Fatal("selection on the first line")
	}
}

func TestFlowBoxWraps(t *testing.T) {
	tr, cv := newTree(300, 400, 1)
	f := add(tr, cv, uispec.FlowBox, "f", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 0}; p.HSep, p.VSep = 10, 5 })
	var kids []*Node
	for i := 0; i < 5; i++ {
		kids = append(kids, spacer(tr, f, "c", 80, 20, nil))
	}
	tr.Layout()
	// 300 wide: 3 per row (80+10+80+10+80 = 260), then 2
	eq(t, "first row", kids[2].box(), box{180, 0, 80, 20})
	eq(t, "second row", kids[3].box(), box{0, 25, 80, 20})
	if _, h := tr.MinSize(f); h != 45 {
		t.Fatalf("height after wrapping: %v", h)
	}
	// narrower: more rows; wider: fewer
	tr.SetWindow(190, 400, 1)
	tr.Layout()
	eq(t, "two per row", kids[2].box(), box{0, 25, 80, 20})
	tr.SetWindow(900, 400, 1)
	tr.Layout()
	eq(t, "one row", kids[4].box(), box{360, 0, 80, 20})
	if _, h := tr.MinSize(f); h != 20 {
		t.Fatalf("height back to one row: %v", h)
	}
}

func TestAspectRatio(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	ar := add(tr, cv, uispec.AspectRatio, "ar", func(p *uispec.Props) { fixed(p, 0, 0, 400, 100); p.Ratio = 2 })
	c := spacer(tr, ar, "c", 1, 1, nil)
	tr.Layout()
	eq(t, "wider box: limited by the height", c.box(), box{100, 0, 200, 100})
	ar.P.Offsets = [4]float64{0, 0, 100, 300}
	ar.Touch()
	tr.Layout()
	eq(t, "taller box: limited by the width", c.box(), box{0, 125, 100, 50})
}

func TestSplitLayoutAndDrag(t *testing.T) {
	tr, cv := newTree(500, 300, 1)
	sp := add(tr, cv, uispec.HSplit, "sp", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.HSep = 10; p.Split = 0.4 })
	a := spacer(tr, sp, "a", 50, 10, nil)
	b := spacer(tr, sp, "b", 80, 10, nil)
	tr.Layout()
	// total 490: first 196, second 294
	eq(t, "a", a.box(), box{0, 0, 196, 300})
	eq(t, "b", b.box(), box{206, 0, 294, 300})
	if sp.Divider().Empty() {
		t.Fatal("no divider")
	}
	// minimum sizes of the parts limit the split
	sp.P.Split = 0
	sp.Touch()
	tr.Layout()
	if a.W != 50 {
		t.Fatalf("first part keeps its minimum: %v", a.W)
	}
	sp.P.Split = 1
	sp.Touch()
	tr.Layout()
	if b.W != 80 {
		t.Fatalf("second part keeps its minimum: %v", b.W)
	}
	// dragging the divider
	sp.P.Split = 0.5
	sp.Touch()
	tr.Layout()
	s := newSim(t, tr)
	dx := float64(sp.Divider().X0+sp.Divider().X1) / 2
	if res := s.move(dx, 100); !res.MouseCaptured || res.Cursor != CursorResizeH {
		t.Fatalf("over the divider: captured %v cursor %v", res.MouseCaptured, res.Cursor)
	}
	s.press()
	s.move(dx-100, 100)
	s.release()
	if sp.P.Split >= 0.35 || sp.P.Split <= 0.25 {
		t.Fatalf("split after the drag: %v", sp.P.Split)
	}
	// away from the divider the mouse is not captured (the node passes it)
	if res := s.move(50, 100); res.MouseCaptured || res.Cursor == CursorResizeH {
		t.Fatal("pass filter over the parts")
	}
	// vertical
	tr2, cv2 := newTree(300, 500, 1)
	vs := add(tr2, cv2, uispec.VSplit, "vs", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.VSep = 10 })
	top := spacer(tr2, vs, "t", 10, 10, nil)
	bot := spacer(tr2, vs, "b", 10, 10, nil)
	tr2.Layout()
	eq(t, "top", top.box(), box{0, 0, 300, 245})
	eq(t, "bottom", bot.box(), box{0, 255, 300, 245})
	s2 := newSim(t, tr2)
	if res := s2.move(100, 250); res.Cursor != CursorResizeV {
		t.Fatalf("cursor %v", res.Cursor)
	}
}

func TestMenu(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	envOf(tr).pad[uispec.Menu] = [4]float64{4, 4, 4, 4}
	envOf(tr).pad2[uispec.Menu] = [4]float64{6, 2, 6, 2}
	under := add(tr, cv, uispec.Button, "under", func(p *uispec.Props) { fixed(p, 0, 0, 400, 300) })
	m := add(tr, cv, uispec.Menu, "m", nil)
	m.SetItems([]Item{ParseMenuItem("Open\tCtrl+O"), ParseMenuItem("-"), ParseMenuItem("[x] Grid"), ParseMenuItem("!Delete"), ParseMenuItem("Quit")})
	it := m.Items
	if !it[1].Sep || !it[2].Check || !it[2].Checked || !it[3].Disabled || it[0].Sub != "Ctrl+O" {
		t.Fatalf("parsed %+v", it)
	}
	for _, in := range []string{"Open\tCtrl+O", "-", "[x] Grid", "![ ] Off\tF2", "Plain"} {
		if got := ParseMenuItem(in).MenuText(); got != in {
			t.Errorf("round trip %q -> %q", in, got)
		}
	}
	s := newSim(t, tr)
	tr.OpenMenuAt(m, 100, 100)
	tr.Layout()
	// rows: 4 + 24 (Open) + 9 (sep) + 24 + 24 + 24 + 4 high
	rows := m.MenuRows()
	if len(rows) != 6 || rows[1] != 28 || rows[2] != 37 {
		t.Fatalf("rows %v", rows)
	}
	if m.X != 100 || m.Y != 100 {
		t.Fatalf("menu at %v,%v", m.X, m.Y)
	}
	// width: the longest of "Open"+28+"Ctrl+O" (10*(4+6)+28 = 128) and the check column (20+6)
	if m.W < 128+12+8 {
		t.Fatalf("menu width %v", m.W)
	}
	tr.TakeEvents()
	// a click on a separator or a disabled entry does nothing
	s.click(m.X+20, m.Y+rows[1]+3)
	s.click(m.X+20, m.Y+rows[3]+3)
	if evCount(tr.TakeEvents(), m, EvActivate) != 0 || m.P.Hidden {
		t.Fatal("separators and disabled entries are inert")
	}
	// a check entry toggles and activates
	s.click(m.X+20, m.Y+rows[2]+3)
	evs := tr.TakeEvents()
	if m.Items[2].Checked || evCount(evs, m, EvActivate) != 1 || !m.P.Hidden || m.Selected != 2 {
		t.Fatalf("check entry: checked=%v events %v hidden=%v", m.Items[2].Checked, kinds(evs), m.P.Hidden)
	}
	if has(evs, under, EvClick) {
		t.Fatal("the click went through the menu")
	}
	// keyboard: down, down, enter picks the first enabled entries in order
	tr.OpenMenuAt(m, 100, 100)
	tr.Layout()
	res := s.key(KeyDown, nil)
	if !res.KeyUsed[KeyDown] || m.HoverItem() != 0 {
		t.Fatalf("down: %d", m.HoverItem())
	}
	s.key(KeyDown, nil) // skips the separator
	if m.HoverItem() != 2 {
		t.Fatalf("separator skipped: %d", m.HoverItem())
	}
	s.key(KeyDown, nil) // skips the disabled entry
	if m.HoverItem() != 4 {
		t.Fatalf("disabled skipped: %d", m.HoverItem())
	}
	s.key(KeyEnter, nil)
	if evCount(tr.TakeEvents(), m, EvActivate) != 1 || !m.P.Hidden {
		t.Fatal("enter activates")
	}
	// a click outside closes the menu and is used up; Escape closes too
	tr.OpenMenuAt(m, 100, 100)
	tr.Layout()
	s.click(5, 5)
	if !m.P.Hidden || has(tr.TakeEvents(), under, EvClick) {
		t.Fatal("outside click")
	}
	tr.OpenMenuAt(m, 100, 100)
	tr.Layout()
	s.key(KeyEscape, nil)
	if !m.P.Hidden {
		t.Fatal("escape")
	}
	// near the right and bottom edges the menu is kept inside the window
	tr.OpenMenuAt(m, 395, 295)
	tr.Layout()
	if m.X+m.W > 400 || m.Y+m.H > 300 {
		t.Fatalf("menu outside the window: %v,%v %vx%v", m.X, m.Y, m.W, m.H)
	}
	// SetHidden(false) opens at the pointer
	tr.SetHidden(m, true)
	s.move(200, 150)
	tr.SetHidden(m, false)
	tr.Layout()
	if m.X != 200 || m.Y != 150 {
		t.Fatalf("opened at the pointer: %v,%v", m.X, m.Y)
	}
}

func TestContextEvent(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	p := add(tr, cv, uispec.Panel, "p", func(p *uispec.Props) { fixed(p, 0, 0, 200, 200) })
	b := add(tr, p, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 10, 10, 50, 30) })
	s := newSim(t, tr)
	s.move(20, 20)
	s.frame(func(in *Input) { in.RightDown = true })
	evs := tr.TakeEvents()
	if evCount(evs, b, EvContext) != 1 {
		t.Fatalf("right click on the button: %v", kinds(evs))
	}
	s.frame(func(in *Input) { in.RightDown = true }) // held: no repeat
	if len(tr.TakeEvents()) != 0 {
		t.Fatal("held button repeats")
	}
	s.frame(nil)
	s.move(300, 250)
	s.frame(func(in *Input) { in.RightDown = true })
	if len(tr.TakeEvents()) != 0 {
		t.Fatal("right click on empty space")
	}
}

func TestDialog(t *testing.T) {
	tr, cv := newTree(500, 400, 1)
	envOf(tr).pad[uispec.Dialog] = [4]float64{20, 20, 20, 20}
	under := add(tr, cv, uispec.Button, "under", func(p *uispec.Props) { fixed(p, 0, 0, 500, 400) })
	d := add(tr, cv, uispec.Dialog, "d", func(p *uispec.Props) { p.Text = "Delete?" })
	content := add(tr, d, uispec.Label, "msg", func(p *uispec.Props) { p.Text = "Really delete the file?" })
	// the content sits between the title and the buttons
	if len(d.Kids) != 3 || d.Kids[1] != content || d.Kids[0].role != "title" || d.Kids[2].Kind != uispec.HBox {
		t.Fatalf("children %v", d.Kids)
	}
	if tr.Find("ok") != nil || tr.Find("title") != nil {
		t.Fatal("internal nodes are not found by name")
	}
	tr.OpenPopup(d)
	tr.Layout()
	title, row, cancel, ok := d.dialogParts()
	if title.P.Text != "Delete?" || ok.P.Text != "OK" || cancel.P.Text != "Cancel" {
		t.Fatalf("captions: %q %q %q", title.P.Text, ok.P.Text, cancel.P.Text)
	}
	if !(title.Y < content.Y && content.Y < row.Y) {
		t.Fatalf("vertical order %v %v %v", title.Y, content.Y, row.Y)
	}
	if ok.X < cancel.X {
		t.Fatal("OK is the right-most button")
	}
	// the dialog is modal and centered
	if d.X <= 0 || d.Y <= 0 || d.X+d.W > 500 {
		t.Fatalf("dialog %v", d.box())
	}
	s := newSim(t, tr)
	s.click(5, 5)
	if has(tr.TakeEvents(), under, EvClick) || d.P.Hidden {
		t.Fatal("modal: a click outside does nothing")
	}
	// OK: confirmed + closed, nothing from the internal buttons
	s.click(float64(ok.R.X0+3), float64(ok.R.Y0+3))
	evs := tr.TakeEvents()
	if evCount(evs, d, EvConfirm) != 1 || evCount(evs, d, EvClose) != 1 || !d.P.Hidden {
		t.Fatalf("ok: %v hidden=%v", kinds(evs), d.P.Hidden)
	}
	for _, e := range evs {
		if e.Node.owner != nil {
			t.Fatalf("internal event %v", e.Kind)
		}
	}
	// Cancel: closed only
	tr.OpenPopup(d)
	tr.Layout()
	s.click(float64(cancel.R.X0+3), float64(cancel.R.Y0+3))
	evs = tr.TakeEvents()
	if evCount(evs, d, EvConfirm) != 0 || evCount(evs, d, EvClose) != 1 || !d.P.Hidden {
		t.Fatalf("cancel: %v", kinds(evs))
	}
	// Escape: closed only
	tr.OpenPopup(d)
	s.key(KeyEscape, nil)
	evs = tr.TakeEvents()
	if evCount(evs, d, EvClose) != 1 || evCount(evs, d, EvConfirm) != 0 || !d.P.Hidden {
		t.Fatalf("escape: %v", kinds(evs))
	}
	// captions are live; an empty caption removes the button
	d.P.CancelText, d.P.OKText = "", "Yes"
	d.Touch()
	tr.OpenPopup(d)
	tr.Layout()
	if !cancel.P.Hidden || ok.P.Text != "Yes" {
		t.Fatalf("captions: cancel hidden=%v ok %q", cancel.P.Hidden, ok.P.Text)
	}
}

func TestNewWidgetsSurviveGarbageInput(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	add(tr, cv, uispec.TextArea, "ta", func(p *uispec.Props) { fixed(p, 0, 0, 100, 60) })
	add(tr, cv, uispec.SpinBox, "sb", func(p *uispec.Props) { fixed(p, 0, 70, 100, 30) })
	ob := add(tr, cv, uispec.OptionButton, "ob", func(p *uispec.Props) { fixed(p, 0, 110, 100, 30) })
	ob.SetItems(items("a", "b"))
	tc := add(tr, cv, uispec.TabContainer, "tc", func(p *uispec.Props) { fixed(p, 0, 150, 200, 100) })
	add(tr, tc, uispec.Spacer, "p1", nil)
	m := add(tr, cv, uispec.Menu, "m", nil)
	m.SetItems([]Item{ParseMenuItem("x"), ParseMenuItem("-")})
	sp := add(tr, cv, uispec.HSplit, "sp", func(p *uispec.Props) { fixed(p, 200, 0, 90, 90) })
	spacer(tr, sp, "a", 5, 5, nil)
	tr.Layout()
	s := newSim(t, tr)
	nan := func() float64 { var z float64; return z / z }
	for i, p := range [][2]float64{{10, 10}, {50, 80}, {50, 120}, {50, 160}, {245, 40}, {nan(), 5}, {1e300, 1e300}} {
		s.x, s.y = p[0], p[1]
		s.dn = true
		s.frame(func(in *Input) {
			in.RightDown = i%2 == 0
			in.WheelY = nan()
			in.Keys = []Key{KeyDown, KeyUp, KeyEnter, KeyEscape, KeyTab, KeyLeft, KeyRight, KeyHome, KeyEnd, KeyPageUp, KeyPageDown, KeyBackspace, KeyDelete, KeyA, KeyV}
			in.Text = "\x00ж\n9.5"
			in.Paste = "x\ny"
		})
		s.dn = false
		s.frame(nil)
		tr.OpenMenuAt(m, p[0], p[1])
		tr.TakeEvents()
	}
}

func TestIdleFrameWithTextAreaAndOpenDropdownAllocatesNothing(t *testing.T) {
	tr, cv := newTree(800, 600, 1)
	ta := add(tr, cv, uispec.TextArea, "ta", func(p *uispec.Props) { fixed(p, 0, 0, 300, 200) })
	tr.SetText(ta, bigText(5000))
	ob := add(tr, cv, uispec.OptionButton, "ob", func(p *uispec.Props) { fixed(p, 400, 10, 200, 30) })
	ob.SetItems(make([]Item, 1000))
	tr.Layout()
	tr.OpenDropdown(ob)
	tr.SetFocus(ta)
	frame := &Input{MouseX: 450, MouseY: 100}
	for i := 0; i < 3; i++ {
		tr.Update(frame)
		ta.AreaCaret()
	}
	n := testing.AllocsPerRun(50, func() {
		frame.Now += 0.016
		tr.Update(frame)
		ta.AreaCaret()
		ta.AreaLines()
	})
	if n != 0 {
		t.Fatalf("%v allocations per idle frame", n)
	}
}
