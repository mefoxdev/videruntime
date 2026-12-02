package uilayout

import (
	"testing"

	"github.com/mefoxdev/vide-formats/uispec"
)

// sim drives a tree with frames of input.
type sim struct {
	t   *testing.T
	tr  *Tree
	now float64
	x   float64
	y   float64
	dn  bool
}

func newSim(t *testing.T, tr *Tree) *sim { return &sim{t: t, tr: tr} }

func (s *sim) frame(mod func(in *Input)) Result {
	s.now += 0.016
	in := &Input{MouseX: s.x, MouseY: s.y, MouseDown: s.dn, Now: s.now}
	if mod != nil {
		mod(in)
	}
	return s.tr.Update(in)
}

func (s *sim) move(x, y float64) Result { s.x, s.y = x, y; return s.frame(nil) }
func (s *sim) press() Result            { s.dn = true; return s.frame(nil) }
func (s *sim) release() Result          { s.dn = false; return s.frame(nil) }
func (s *sim) click(x, y float64) {
	s.move(x, y)
	s.press()
	s.release()
}
func (s *sim) key(k Key, f func(in *Input)) Result {
	return s.frame(func(in *Input) {
		in.Keys = []Key{k}
		if f != nil {
			f(in)
		}
	})
}
func (s *sim) typeText(txt string) Result { return s.frame(func(in *Input) { in.Text = txt }) }

func kinds(evs []Event) []EventKind {
	var out []EventKind
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

func has(evs []Event, n *Node, k EventKind) bool {
	for _, e := range evs {
		if e.Node == n && e.Kind == k {
			return true
		}
	}
	return false
}

func fixed(p *uispec.Props, x, y, w, h float64) {
	p.Anchors = [4]float64{}
	p.Offsets = [4]float64{x, y, x + w, y + h}
}

func TestButtonClick(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	b := add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 10, 10, 100, 40) })
	s := newSim(t, tr)
	res := s.move(50, 30)
	if !b.Hover || !res.MouseCaptured || res.Cursor != CursorHand {
		t.Fatalf("hover %v captured %v cursor %v", b.Hover, res.MouseCaptured, res.Cursor)
	}
	s.press()
	if !b.Pressed {
		t.Fatal("not pressed")
	}
	s.release()
	evs := tr.TakeEvents()
	if !has(evs, b, EvPress) || !has(evs, b, EvClick) {
		t.Fatalf("events %v", kinds(evs))
	}
	// a Button does not keep the keyboard after a mouse click (Enter and Space stay with the game)
	if b.Pressed || tr.Focus() != nil {
		t.Fatalf("pressed %v focus %v", b.Pressed, tr.Focus())
	}
	// press on the button, drag away, release: no click
	s.move(50, 30)
	s.press()
	s.move(300, 200)
	s.release()
	if has(tr.TakeEvents(), b, EvClick) {
		t.Fatal("click after dragging off the button")
	}
	// disabled: no events at all
	b.P.Disabled = true
	s.click(50, 30)
	for _, e := range tr.TakeEvents() {
		if e.Kind == EvClick || e.Kind == EvPress || e.Kind == EvChanged {
			t.Fatalf("disabled button made event %v", e.Kind)
		}
	}
	// the press that starts outside and moves onto the button is not a click on it
	b.P.Disabled = false
	s.move(300, 200)
	s.press()
	s.move(50, 30)
	s.release()
	if has(tr.TakeEvents(), b, EvClick) {
		t.Fatal("click for a press that began elsewhere")
	}
}

func TestToggleAndCheckBox(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	tg := add(tr, cv, uispec.Button, "tg", func(p *uispec.Props) { fixed(p, 0, 0, 100, 30); p.Toggle = true })
	cb := add(tr, cv, uispec.CheckBox, "cb", func(p *uispec.Props) { fixed(p, 0, 50, 100, 30); p.Focus = uispec.FocusAll })
	s := newSim(t, tr)
	s.click(10, 10)
	if !tg.P.Checked || !has(tr.TakeEvents(), tg, EvChanged) {
		t.Fatal("toggle did not turn on")
	}
	s.click(10, 10)
	if tg.P.Checked {
		t.Fatal("toggle did not turn off")
	}
	tr.TakeEvents()
	s.click(10, 60)
	if !cb.P.Checked || !has(tr.TakeEvents(), cb, EvChanged) {
		t.Fatal("checkbox")
	}
	// keyboard: focus is on the checkbox, Space toggles
	s.key(KeySpace, nil)
	if cb.P.Checked {
		t.Fatal("space did not toggle")
	}
}

func TestMouseFilters(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	back := add(tr, cv, uispec.Button, "back", func(p *uispec.Props) { fixed(p, 0, 0, 200, 200) })
	stop := add(tr, cv, uispec.Panel, "stop", func(p *uispec.Props) { fixed(p, 0, 0, 100, 100) })
	pass := add(tr, cv, uispec.Panel, "pass", func(p *uispec.Props) { fixed(p, 100, 0, 100, 100); p.Mouse = uispec.MousePass })
	ign := add(tr, cv, uispec.Panel, "ign", func(p *uispec.Props) { fixed(p, 0, 100, 100, 100); p.Mouse = uispec.MouseIgnore })
	s := newSim(t, tr)

	// over a Stop panel: the button behind does not see the mouse
	s.click(50, 50)
	evs := tr.TakeEvents()
	if has(evs, back, EvClick) || !has(evs, stop, EvClick) {
		t.Fatalf("stop: %v", kinds(evs))
	}
	if back.Hover {
		t.Fatal("hover leaked through a Stop node")
	}
	// over a Pass panel: the panel hovers and the button behind gets the click
	s.move(150, 50)
	if !pass.Hover || !back.Hover {
		t.Fatalf("pass: hover pass=%v back=%v", pass.Hover, back.Hover)
	}
	s.press()
	s.release()
	evs = tr.TakeEvents()
	if !has(evs, back, EvClick) {
		t.Fatalf("click did not reach the node behind a Pass node: %v", kinds(evs))
	}
	// over an Ignore panel: transparent
	s.move(50, 150)
	if ign.Hover || !back.Hover {
		t.Fatal("ignore")
	}
	// over empty space: nothing captured
	if res := s.move(350, 250); res.MouseCaptured {
		t.Fatal("empty space captured the mouse")
	}
	// a label ignores the mouse by default, a Stop label does not
	lab := add(tr, cv, uispec.Label, "lab", func(p *uispec.Props) { fixed(p, 300, 0, 100, 40) })
	if res := s.move(310, 10); res.MouseCaptured {
		t.Fatal("label captured")
	}
	lab.P.Mouse = uispec.MouseStop
	if res := s.move(310, 11); !res.MouseCaptured {
		t.Fatal("stop label did not capture")
	}
}

func TestClipHidesScrolledOutNodes(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 100, 100) })
	v := add(tr, sc, uispec.VBox, "v", func(p *uispec.Props) { p.VSep = 0 })
	var btns []*Node
	for i := 0; i < 10; i++ {
		btns = append(btns, add(tr, v, uispec.Button, "b", func(p *uispec.Props) { p.MinH = 50 }))
	}
	below := add(tr, cv, uispec.Button, "below", func(p *uispec.Props) { fixed(p, 0, 150, 100, 40) })
	tr.Layout()
	s := newSim(t, tr)
	// the 5th button lies below the viewport at y = 200; the point (10, 150) is the button "below"
	s.click(10, 160)
	evs := tr.TakeEvents()
	if !has(evs, below, EvClick) || has(evs, btns[3], EvClick) {
		t.Fatalf("clip: %v", kinds(evs))
	}
	// wheel scrolls the content, and then the point hits another button
	res := s.frame(func(in *Input) { in.MouseX, in.MouseY, in.WheelY = 10, 10, -1 })
	if !res.MouseCaptured || sc.ScrollY != wheelStep {
		t.Fatalf("scrollY %v", sc.ScrollY)
	}
	s.move(10, 10)
	s.press()
	s.release()
	if !has(tr.TakeEvents(), btns[1], EvClick) {
		t.Fatal("button 1 should be under the cursor after scrolling by 48")
	}
	// wheel over a non-scrolling area does nothing
	before := sc.ScrollY
	s.frame(func(in *Input) { in.MouseX, in.MouseY, in.WheelY = 250, 250, -1 })
	if sc.ScrollY != before {
		t.Fatal("wheel scrolled from outside")
	}
}

func TestModalPopupBlocks(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	under := add(tr, cv, uispec.Button, "under", func(p *uispec.Props) { fixed(p, 0, 0, 100, 40) })
	pop := add(tr, cv, uispec.Popup, "pop", nil)
	inside := add(tr, pop, uispec.Button, "inside", func(p *uispec.Props) { p.MinW, p.MinH = 100, 40 })
	s := newSim(t, tr)
	s.click(10, 10)
	if !has(tr.TakeEvents(), under, EvClick) {
		t.Fatal("setup")
	}
	tr.OpenPopup(pop)
	if tr.Focus() != inside {
		t.Fatalf("focus %v, want the first focusable in the popup", tr.Focus())
	}
	res := s.move(10, 10)
	if !res.MouseCaptured {
		t.Fatal("modal popup did not capture")
	}
	s.press()
	s.release()
	if evs := tr.TakeEvents(); has(evs, under, EvClick) {
		t.Fatalf("modal popup let a click through: %v", kinds(evs))
	}
	if under.Hover {
		t.Fatal("hover under modal")
	}
	// the popup's own button works
	s.click(200, 150)
	if !has(tr.TakeEvents(), inside, EvClick) {
		t.Fatal("button in popup does not click")
	}
	// Tab cannot leave the popup
	s.key(KeyTab, nil)
	if tr.Focus() != inside {
		t.Fatalf("tab left the popup: %v", tr.Focus())
	}
	// Escape closes it, the focus goes back
	tr.SetFocus(nil)
	tr.SetFocus(under) // refused: behind a modal popup
	if tr.Focus() != nil {
		t.Fatal("focused a node behind the modal popup")
	}
	res = s.key(KeyEscape, nil)
	if !pop.P.Hidden || !res.KeyUsed[KeyEscape] || !has(tr.TakeEvents(), pop, EvClose) {
		t.Fatal("escape did not close the popup")
	}
	s.click(10, 10)
	if !has(tr.TakeEvents(), under, EvClick) {
		t.Fatal("UI is blocked after the popup closed")
	}
}

func TestModelessPopupLightDismiss(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	pop := add(tr, cv, uispec.Popup, "pop", func(p *uispec.Props) { p.Modal = false })
	spacer(tr, pop, "x", 100, 100, nil)
	tr.OpenPopup(pop)
	s := newSim(t, tr)
	s.click(5, 5)
	if !pop.P.Hidden {
		t.Fatal("click outside did not close a non-modal popup")
	}
	if !has(tr.TakeEvents(), pop, EvClose) {
		t.Fatal("no close event")
	}
}

func TestSlider(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	sl := add(tr, cv, uispec.Slider, "sl", func(p *uispec.Props) { fixed(p, 0, 0, 218, 18); p.Min, p.Max, p.Step = 0, 10, 1 })
	s := newSim(t, tr)
	// track runs from 9 to 209 (handle radius 9)
	s.move(9, 9)
	s.press()
	if sl.P.Value != 0 {
		t.Fatalf("value %v", sl.P.Value)
	}
	s.move(109, 9)
	if sl.P.Value != 5 {
		t.Fatalf("middle: %v", sl.P.Value)
	}
	s.move(1000, 9) // dragging outside the node still works and clamps
	if sl.P.Value != 10 {
		t.Fatalf("clamped: %v", sl.P.Value)
	}
	s.release()
	evs := tr.TakeEvents()
	n := 0
	for _, e := range evs {
		if e.Kind == EvChanged {
			n++
		}
	}
	if n != 2 { // 0 -> 5 -> 10; the initial press at 0 changes nothing
		t.Fatalf("changed events: %d (%v)", n, kinds(evs))
	}
	// keyboard
	s.key(KeyLeft, nil)
	if sl.P.Value != 9 {
		t.Fatalf("left: %v", sl.P.Value)
	}
	s.key(KeyHome, nil)
	if sl.P.Value != 0 {
		t.Fatal("home")
	}
	// step snapping from a drag
	sl.P.Step = 2
	s.move(9+int2f(70), 9)
	s.press()
	s.release()
	if sl.P.Value != 4 { // 3.5 rounds to the grid of 2 -> 4
		t.Fatalf("snap: %v", sl.P.Value)
	}
}

func int2f(i int) float64 { return float64(i) }

func TestSliderVertical(t *testing.T) {
	tr, cv := newTree(100, 300, 1)
	sl := add(tr, cv, uispec.Slider, "v", func(p *uispec.Props) { fixed(p, 0, 0, 18, 118); p.Vertical = true })
	s := newSim(t, tr)
	s.move(9, 109) // bottom: min
	s.press()
	if sl.P.Value != 0 {
		t.Fatal(sl.P.Value)
	}
	s.move(9, 9) // top: max
	if sl.P.Value != 1 {
		t.Fatal(sl.P.Value)
	}
	s.release()
}

func TestTextInputEditing(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	in := add(tr, cv, uispec.TextInput, "in", func(p *uispec.Props) { fixed(p, 0, 0, 300, 30); p.MaxLen = 10 })
	s := newSim(t, tr)
	s.click(10, 10)
	if tr.Focus() != in {
		t.Fatal("not focused")
	}
	tr.TakeEvents()
	res := s.typeText("Привет")
	if in.P.Text != "Привет" || !res.WantsText || !has(tr.TakeEvents(), in, EvChanged) {
		t.Fatalf("typed: %q", in.P.Text)
	}
	if in.Caret != 6 {
		t.Fatalf("caret %d", in.Caret)
	}
	s.key(KeyLeft, nil)
	s.key(KeyBackspace, nil)
	if in.P.Text != "Привт" || in.Caret != 4 {
		t.Fatalf("backspace: %q caret %d", in.P.Text, in.Caret)
	}
	s.key(KeyDelete, nil)
	if in.P.Text != "Прив" {
		t.Fatalf("delete: %q", in.P.Text)
	}
	s.key(KeyHome, nil)
	s.key(KeyEnd, func(in *Input) { in.Shift = true }) // select to the end
	if f, to := in.SelectionRange(); f != 0 && to != 4 {
		t.Fatalf("selection %d %d", f, to)
	}
	s.typeText("ab")
	if in.P.Text != "ab" {
		t.Fatalf("typing over a selection: %q", in.P.Text)
	}
	// max length
	s.typeText("0123456789XYZ")
	if r := []rune(in.P.Text); len(r) != 10 {
		t.Fatalf("max_len: %q", in.P.Text)
	}
	// newlines and control characters are dropped
	s.key(KeyA, func(i *Input) { i.Ctrl = true })
	s.typeText("x\ny\x07z")
	if in.P.Text != "xyz" {
		t.Fatalf("cleaning: %q", in.P.Text)
	}
	// copy, cut, paste (the clipboard text is given by the owner)
	s.key(KeyA, func(i *Input) { i.Ctrl = true })
	res = s.key(KeyC, func(i *Input) { i.Ctrl = true })
	if !res.SetClipboard || res.Clipboard != "xyz" {
		t.Fatalf("copy: %+v", res)
	}
	res = s.key(KeyX, func(i *Input) { i.Ctrl = true })
	if in.P.Text != "" || res.Clipboard != "xyz" {
		t.Fatalf("cut: %q", in.P.Text)
	}
	s.key(KeyV, func(i *Input) { i.Ctrl = true; i.Paste = "pasted\nline" })
	if in.P.Text != "pastedline" {
		t.Fatalf("paste: %q", in.P.Text)
	}
	// submit
	tr.TakeEvents()
	s.key(KeyEnter, nil)
	if !has(tr.TakeEvents(), in, EvSubmit) {
		t.Fatal("no submit")
	}
	// Escape gives the keyboard back
	res = s.key(KeyEscape, nil)
	if tr.Focus() != nil || !res.KeyUsed[KeyEscape] {
		t.Fatal("escape")
	}
	if res = s.typeText("q"); in.P.Text != "pastedline" || res.WantsText {
		t.Fatal("text typed into an unfocused field")
	}
}

func TestTextInputMouseCaretAndPassword(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	tr.Env.(*fakeEnv).pad[uispec.TextInput] = [4]float64{10, 5, 10, 5}
	in := add(tr, cv, uispec.TextInput, "in", func(p *uispec.Props) { fixed(p, 0, 0, 300, 30); p.Text = "hello" })
	s := newSim(t, tr)
	s.click(10+25, 10) // between "he" and "llo": 2.5 characters in -> nearest boundary
	if in.Caret != 2 && in.Caret != 3 {
		t.Fatalf("caret %d", in.Caret)
	}
	s.click(10+80, 10)
	if in.Caret != 5 {
		t.Fatalf("caret at far right: %d", in.Caret)
	}
	// drag to select
	s.move(10, 10)
	s.press()
	s.move(10+30, 10)
	s.release()
	if f, to := in.SelectionRange(); f != 0 || to != 3 {
		t.Fatalf("drag selection %d..%d", f, to)
	}
	// double click selects a word
	in.P.Text = "ab cd"
	s.now += 1
	s.click(10+45, 10)
	s.click(10+45, 10)
	if f, to := in.SelectionRange(); f != 3 || to != 5 {
		t.Fatalf("word selection %d..%d", f, to)
	}
	// password text is masked for measuring and never copied
	in.P.Password = true
	if displayText(in) != "•••••" {
		t.Fatalf("mask %q", displayText(in))
	}
	s.key(KeyA, func(i *Input) { i.Ctrl = true })
	if res := s.key(KeyC, func(i *Input) { i.Ctrl = true }); res.SetClipboard {
		t.Fatal("password copied")
	}
}

func TestTextScrollKeepsCaretVisible(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	in := add(tr, cv, uispec.TextInput, "in", func(p *uispec.Props) { fixed(p, 0, 0, 100, 30); p.MaxLen = 100 })
	s := newSim(t, tr)
	s.click(5, 5)
	s.typeText("abcdefghijklmnopqrstuvwxyz") // 260 px of text in a 100 px field
	if in.CaretX()-in.TextScroll() > in.W || in.CaretX()-in.TextScroll() < 0 {
		t.Fatalf("caret off the field: x=%v scroll=%v", in.CaretX(), in.TextScroll())
	}
	s.key(KeyHome, nil)
	if in.TextScroll() != 0 {
		t.Fatalf("scroll after home: %v", in.TextScroll())
	}
}

func TestSetTextFromOutside(t *testing.T) {
	tr, cv := newTree(100, 100, 1)
	in := add(tr, cv, uispec.TextInput, "in", func(p *uispec.Props) { p.MaxLen = 5 })
	tr.SetText(in, "abcdefghi\n")
	if in.P.Text != "abcde" || in.Caret != 5 {
		t.Fatalf("%q %d", in.P.Text, in.Caret)
	}
	if len(tr.TakeEvents()) != 0 {
		t.Fatal("SetText made an event")
	}
}

func TestFocusTabOrderAndDirections(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	a := add(tr, cv, uispec.Button, "a", func(p *uispec.Props) { fixed(p, 0, 0, 80, 30) })
	b := add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 100, 0, 80, 30) })
	c := add(tr, cv, uispec.Button, "c", func(p *uispec.Props) { fixed(p, 0, 100, 80, 30) })
	d := add(tr, cv, uispec.Button, "d", func(p *uispec.Props) { fixed(p, 100, 100, 80, 30) })
	off := add(tr, cv, uispec.Button, "off", func(p *uispec.Props) { fixed(p, 200, 0, 80, 30); p.Disabled = true })
	nf := add(tr, cv, uispec.Button, "nofocus", func(p *uispec.Props) { fixed(p, 300, 0, 80, 30); p.Focus = uispec.FocusNone })
	hid := add(tr, cv, uispec.Button, "hid", func(p *uispec.Props) { fixed(p, 200, 100, 80, 30); p.Hidden = true })
	_ = []*Node{off, nf, hid}
	tr.Layout()
	s := newSim(t, tr)

	// arrows do not steal the keyboard while nothing is focused
	if res := s.key(KeyDown, nil); res.KeyUsed[KeyDown] || tr.Focus() != nil {
		t.Fatal("arrow key took the focus from the game")
	}
	s.key(KeyTab, nil)
	if tr.Focus() != a {
		t.Fatalf("first tab: %v", name(tr.Focus()))
	}
	for _, want := range []*Node{b, c, d, a} {
		s.key(KeyTab, nil)
		if tr.Focus() != want {
			t.Fatalf("tab: got %s want %s", name(tr.Focus()), want.Name)
		}
	}
	s.key(KeyTab, func(i *Input) { i.Shift = true })
	if tr.Focus() != d {
		t.Fatalf("shift+tab: %s", name(tr.Focus()))
	}
	s.key(KeyUp, nil)
	if tr.Focus() != b {
		t.Fatalf("up: %s", name(tr.Focus()))
	}
	s.key(KeyLeft, nil)
	if tr.Focus() != a {
		t.Fatalf("left: %s", name(tr.Focus()))
	}
	s.key(KeyDown, nil)
	if tr.Focus() != c {
		t.Fatalf("down: %s", name(tr.Focus()))
	}
	s.key(KeyRight, nil)
	if tr.Focus() != d {
		t.Fatalf("right: %s", name(tr.Focus()))
	}
	// nothing to the right of d: stays
	s.key(KeyRight, nil)
	if tr.Focus() != d {
		t.Fatalf("right of the last: %s", name(tr.Focus()))
	}
	// Enter activates
	tr.TakeEvents()
	s.key(KeyEnter, nil)
	if !has(tr.TakeEvents(), d, EvClick) {
		t.Fatal("enter did not click")
	}
	// explicit neighbors win over geometry
	d.P.Neighbors[DirLeft] = "a"
	s.key(KeyLeft, nil)
	if tr.Focus() != a {
		t.Fatalf("explicit neighbor: %s", name(tr.Focus()))
	}
	// a node that disappears loses the focus
	b.P.Hidden = true
	b.Touch()
	tr.SetFocus(c)
	c.P.Hidden = true
	c.Touch()
	s.frame(nil)
	if tr.Focus() != nil {
		t.Fatalf("focus kept on a hidden node: %s", name(tr.Focus()))
	}
	evs := tr.TakeEvents()
	if !has(evs, c, EvBlur) {
		t.Fatal("no blur for the hidden node")
	}
}

func name(n *Node) string {
	if n == nil {
		return "<nil>"
	}
	return n.Name
}

func TestFocusEvents(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	a := add(tr, cv, uispec.Button, "a", func(p *uispec.Props) { fixed(p, 0, 0, 80, 30); p.Focus = uispec.FocusClick })
	b := add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 100, 0, 80, 30); p.Focus = uispec.FocusClick })
	s := newSim(t, tr)
	s.click(10, 10)
	s.click(110, 10)
	var order []string
	for _, e := range tr.TakeEvents() {
		switch e.Kind {
		case EvFocus:
			order = append(order, "focus "+e.Node.Name)
		case EvBlur:
			order = append(order, "blur "+e.Node.Name)
		}
	}
	want := []string{"focus a", "blur a", "focus b"}
	if len(order) != 3 || order[0] != want[0] || order[1] != want[1] || order[2] != want[2] {
		t.Fatalf("%v", order)
	}
	// clicking empty space blurs
	s.click(300, 250)
	if tr.Focus() != nil {
		t.Fatal("empty click kept focus")
	}
	_ = a
	_ = b
}

func TestItemListSelectionAndWindow(t *testing.T) {
	tr, cv := newTree(400, 200, 1)
	l := add(tr, cv, uispec.ItemList, "l", func(p *uispec.Props) { fixed(p, 0, 0, 200, 100); p.ItemH, p.VSep = 20, 0 })
	var items []Item
	for i := 0; i < 1000; i++ {
		items = append(items, Item{Title: "item"})
	}
	l.SetItems(items)
	tr.Layout()
	g := l.Geom()
	if g.Cols != 1 || g.Rows != 1000 || g.ContentHeight() != 20000 {
		t.Fatalf("geom %+v", g)
	}
	from, to := g.Window(0, 1000)
	if from != 0 || to != 5 {
		t.Fatalf("window at the top: %d..%d", from, to)
	}
	from, to = g.Window(30, 1000) // 30..130: rows 1..6
	if from != 1 || to != 7 {
		t.Fatalf("window at 30: %d..%d", from, to)
	}
	from, to = g.Window(19900, 1000)
	if to != 1000 || from != 995 {
		t.Fatalf("window at the end: %d..%d", from, to)
	}
	s := newSim(t, tr)
	s.click(10, 45)
	if l.Selected != 2 {
		t.Fatalf("selected %d", l.Selected)
	}
	evs := tr.TakeEvents()
	var idx = -1
	for _, e := range evs {
		if e.Kind == EvSelect {
			idx = e.Index
		}
	}
	if idx != 2 {
		t.Fatalf("select event %d", idx)
	}
	// double click activates
	s.click(10, 45)
	evs = tr.TakeEvents()
	act := false
	for _, e := range evs {
		act = act || (e.Kind == EvActivate && e.Index == 2)
	}
	if !act {
		t.Fatalf("no activate: %v", kinds(evs))
	}
	// keyboard
	s.key(KeyDown, nil)
	if l.Selected != 3 {
		t.Fatalf("down: %d", l.Selected)
	}
	s.key(KeyEnd, nil)
	if l.Selected != 999 {
		t.Fatalf("end: %d", l.Selected)
	}
	if l.ScrollY != 19900 { // scrolled so that the last item is visible
		t.Fatalf("scroll after end: %v", l.ScrollY)
	}
	s.key(KeyHome, nil)
	if l.Selected != 0 || l.ScrollY != 0 {
		t.Fatalf("home: %d %v", l.Selected, l.ScrollY)
	}
	// replacing the items keeps a valid selection only
	l.Selected = 500
	l.SetItems(items[:10])
	if l.Selected != -1 {
		t.Fatal("selection kept past the end")
	}
}

func TestItemListGridGeometry(t *testing.T) {
	tr, cv := newTree(400, 400, 1)
	tr.Env.(*fakeEnv).pad[uispec.ItemList] = [4]float64{5, 5, 5, 5}
	l := add(tr, cv, uispec.ItemList, "l", func(p *uispec.Props) {
		fixed(p, 0, 0, 330, 200)
		p.ItemW, p.ItemH, p.HSep, p.VSep = 100, 50, 10, 10
	})
	items := make([]Item, 10)
	l.SetItems(items)
	tr.Layout()
	g := l.Geom()
	// inner width 320: (320 + 10) / 110 = 3 columns; item width (320 - 20) / 3 = 100
	if g.Cols != 3 || g.Rows != 4 || g.ItemW != 100 {
		t.Fatalf("%+v", g)
	}
	x, y, w, h := l.ItemRect(g, 4)
	if x != 5+110 || y != 5+60 || w != 100 || h != 50 {
		t.Fatalf("item 4 at %v %v %v %v", x, y, w, h)
	}
	if got := l.ItemAt(float64(5+110+10), float64(5+60+10)); got != 4 {
		t.Fatalf("ItemAt %d", got)
	}
	if got := l.ItemAt(float64(5+105), 20); got != -1 { // in the gap between columns
		t.Fatalf("gap hit %d", got)
	}
	// narrower: columns follow the width
	l.P.Offsets[2] = 225
	l.Touch()
	tr.Layout()
	if g = l.Geom(); g.Cols != 2 {
		t.Fatalf("cols %d", g.Cols)
	}
	// total content: 5 rows of 50 + 4 gaps of 10 + padding 10
	if l.ContentH != 10+250+40 {
		t.Fatalf("content height %v", l.ContentH)
	}
}

func TestListWindowEdgeCases(t *testing.T) {
	g := ListGeom{Cols: 3, Rows: 4, ItemH: 50, VSep: 10, InnerH: 100, PadTop: 5}
	if a, b := g.Window(0, 0); a != 0 || b != 0 {
		t.Fatal("empty list")
	}
	if a, b := g.Window(-100, 10); a != 0 || b <= a {
		t.Fatalf("negative scroll: %d %d", a, b)
	}
	if a, b := g.Window(1e9, 10); b != 10 || a > b {
		t.Fatalf("huge scroll: %d %d", a, b)
	}
}

func TestWheelScrollsListAndClamps(t *testing.T) {
	tr, cv := newTree(400, 400, 1)
	l := add(tr, cv, uispec.ItemList, "l", func(p *uispec.Props) { fixed(p, 0, 0, 200, 100); p.ItemH, p.VSep = 20, 0 })
	l.SetItems(make([]Item, 20))
	s := newSim(t, tr)
	for i := 0; i < 50; i++ {
		s.frame(func(in *Input) { in.MouseX, in.MouseY, in.WheelY = 10, 10, -1 })
	}
	if l.ScrollY != 300 {
		t.Fatalf("scroll %v", l.ScrollY)
	}
	s.frame(func(in *Input) { in.MouseX, in.MouseY, in.WheelY = 10, 10, 100 })
	if l.ScrollY != 0 {
		t.Fatalf("scroll up %v", l.ScrollY)
	}
}

func TestTouchScrollDoesNotClick(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 100, 100) })
	v := add(tr, sc, uispec.VBox, "v", nil)
	b := add(tr, v, uispec.Button, "b", func(p *uispec.Props) { p.MinH = 400 })
	s := newSim(t, tr)
	tch := func(y float64, down bool) {
		s.y, s.x, s.dn = y, 50, down
		s.frame(func(in *Input) { in.Touch = true })
	}
	tch(80, true)
	tch(60, true)
	tch(30, true)
	tch(30, false)
	if sc.ScrollY != 50 {
		t.Fatalf("touch scroll %v", sc.ScrollY)
	}
	if has(tr.TakeEvents(), b, EvClick) {
		t.Fatal("a scroll gesture clicked the button")
	}
	// a tap clicks
	tch(80, true)
	tch(80, false)
	if !has(tr.TakeEvents(), b, EvClick) {
		t.Fatal("a tap did not click")
	}
}

func TestScrollBarDrag(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 100, 100) })
	v := add(tr, sc, uispec.VBox, "v", nil)
	add(tr, v, uispec.Spacer, "s", func(p *uispec.Props) { p.MinH = 400 })
	tr.Layout()
	th, ok := sc.Thumb()
	if !ok || th.H() < 24 {
		t.Fatalf("thumb %v %v", th, ok)
	}
	s := newSim(t, tr)
	s.move(95, float64(th.Y0)+2)
	s.press()
	s.move(95, 300)
	s.release()
	if sc.ScrollY != 300 {
		t.Fatalf("dragged to the end: %v", sc.ScrollY)
	}
	if _, ok := (&Node{tree: tr, Kind: uispec.Scroll}).Thumb(); ok {
		t.Fatal("thumb without overflow")
	}
}

func TestTooltip(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 0, 0, 100, 40); p.Tooltip = "Play the game" })
	s := newSim(t, tr)
	s.move(10, 10)
	if _, _, _, ok := tr.Tooltip(s.now + 0.1); ok {
		t.Fatal("tooltip shown at once")
	}
	if txt, _, _, ok := tr.Tooltip(s.now + 1); !ok || txt != "Play the game" {
		t.Fatal("no tooltip after the delay")
	}
	s.move(250, 250)
	if _, _, _, ok := tr.Tooltip(s.now + 1); ok {
		t.Fatal("tooltip over empty space")
	}
}

func TestEventsBounded(t *testing.T) {
	tr, cv := newTree(100, 100, 1)
	b := add(tr, cv, uispec.Button, "b", nil)
	for i := 0; i < maxEvents*3; i++ {
		tr.emit(b, EvClick, 0)
	}
	if n := len(tr.TakeEvents()); n != maxEvents {
		t.Fatalf("%d events", n)
	}
}

func TestInputGarbage(t *testing.T) {
	tr, cv := newTree(200, 200, 1)
	add(tr, cv, uispec.TextInput, "in", func(p *uispec.Props) { fixed(p, 0, 0, 100, 30) })
	add(tr, cv, uispec.Slider, "sl", func(p *uispec.Props) { fixed(p, 0, 40, 100, 18) })
	s := newSim(t, tr)
	nan := func() float64 { var z float64; return z / z }
	for _, p := range [][2]float64{{nan(), nan()}, {1e300, -1e300}, {-5, -5}} {
		s.x, s.y = p[0], p[1]
		s.dn = true
		s.frame(func(in *Input) {
			in.WheelX, in.WheelY = nan(), 1e300
			in.Keys = []Key{Key(-3), Key(999), KeyBackspace, KeyDelete, KeyLeft}
		})
		s.dn = false
		s.frame(func(in *Input) { in.Text = "\x00\xff\xfe�" })
	}
}
