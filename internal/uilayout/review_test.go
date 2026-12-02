package uilayout

import (
	"testing"

	"github.com/mefoxdev/vide-formats/uispec"
)

// panicEnv panics in Style while armed (a crafted font can make the shaper panic).
type panicEnv struct {
	*fakeEnv
	armed bool
}

func (e *panicEnv) Style(n *Node) Style {
	if e.armed {
		panic("shaper exploded")
	}
	return e.fakeEnv.Style(n)
}

func TestPanicInLayoutIsContained(t *testing.T) {
	env := &panicEnv{fakeEnv: newEnv()}
	tr := NewTree(env, 400, 300, 1)
	cv := tr.NewNode(uispec.Canvas, "UI")
	tr.Add(nil, cv)
	add(tr, cv, uispec.Label, "l", nil)
	var got []string
	var stack []byte
	tr.OnPanic = func(where string, v any, st []byte) { got = append(got, where); stack = st }
	env.armed = true
	tr.InvalidateStyles()
	if tr.Layout() {
		t.Fatal("a failed layout reported success")
	}
	if !tr.Dirty() {
		t.Fatal("a failed layout left the tree looking clean")
	}
	if len(got) != 1 || got[0] != "layout" || len(stack) == 0 {
		t.Fatalf("panic report: %v (stack %d bytes)", got, len(stack))
	}
	// the retries back off: not a panic per frame
	for i := 0; i < 5; i++ {
		tr.Layout()
	}
	if len(got) > 3 {
		t.Fatalf("%d panics in 6 frames: no backoff", len(got))
	}
	// Update must survive too
	res := tr.Update(&Input{})
	_ = res
	// once the cause is gone the layout recovers by itself
	env.armed = false
	for i := 0; i < 1000 && tr.Dirty(); i++ {
		tr.Layout()
	}
	if tr.Dirty() || tr.Roots[0].Kids[0].W <= 0 {
		t.Fatal("the tree did not recover")
	}
}

func TestPanicInUpdateIsContained(t *testing.T) {
	env := &panicEnv{fakeEnv: newEnv()}
	tr := NewTree(env, 400, 300, 1)
	cv := tr.NewNode(uispec.Canvas, "UI")
	tr.Add(nil, cv)
	add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 0, 0, 100, 30) })
	tr.Layout()
	n := 0
	tr.OnPanic = func(where string, v any, st []byte) {
		if where == "update" {
			n++
		}
	}
	tr.Roots[0].Kids[0].Kind = uispec.Kind("Bogus")  // makes the widget code walk into a nil style path
	tr.Roots[0].Kids = append(tr.Roots[0].Kids, nil) // a nil child: dereferenced by the hit test
	res := tr.Update(&Input{MouseX: 5, MouseY: 5, MouseDown: true})
	if n != 1 || res.MouseCaptured {
		t.Fatalf("update panic: reports %d captured %v", n, res.MouseCaptured)
	}
}

func TestWrapLabelShrinksAndGrows(t *testing.T) {
	tr, cv := newTree(800, 400, 1)
	h := add(tr, cv, uispec.HBox, "h", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.HSep = 0 })
	lab := add(tr, h, uispec.Label, "lab", func(p *uispec.Props) {
		p.Text = "aaaa bbbb cccc dddd eeee ffff gggg hhhh"
		p.Wrap, p.HExpand = true, true
	})
	add(tr, h, uispec.Button, "b", func(p *uispec.Props) { p.Text = "OK" })
	tr.Layout()
	if _, h := tr.MinSize(lab); h != 20 {
		t.Fatalf("wide window: one line expected, height %v", h)
	}
	tr.SetWindow(150, 400, 1)
	tr.Layout()
	_, narrow := tr.MinSize(lab)
	if narrow <= 20 || lab.W > 150 {
		t.Fatalf("narrow window: height %v width %v", narrow, lab.W)
	}
	tr.SetWindow(800, 400, 1)
	tr.Layout()
	if _, h := tr.MinSize(lab); h != 20 {
		t.Fatalf("after growing back the label stayed %v high", h)
	}
	tr.SetWindow(70, 400, 1) // narrower than the longest word plus the button: no panic, no NaN
	tr.Layout()
	if w, _ := tr.MinSize(lab); w != 40 {
		t.Fatalf("min width of a wrapping label is its longest word: %v", w)
	}
}

func TestNonExpandingWrapLabelGetsPreferredWidth(t *testing.T) {
	tr, cv := newTree(800, 100, 1)
	h := add(tr, cv, uispec.HBox, "h", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.HSep = 0 })
	lab := add(tr, h, uispec.Label, "lab", func(p *uispec.Props) { p.Text = "one two three"; p.Wrap = true })
	tr.Layout()
	// not collapsed to its longest word: one line fits, so it takes it (13 chars)
	if _, mh := tr.MinSize(lab); lab.W != 130 || mh != 20 {
		t.Fatalf("preferred width: %vx%v", lab.W, mh)
	}
	tr.SetWindow(70, 100, 1)
	tr.Layout()
	if _, mh := tr.MinSize(lab); lab.W < 50 || lab.W > 70 || mh <= 20 {
		t.Fatalf("capped by the room: %vx%v", lab.W, mh)
	}
}

func TestScrollbarPressDoesNotPressNodeUnderIt(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 200, 100) })
	v := add(tr, sc, uispec.VBox, "v", nil)
	sl := add(tr, v, uispec.Slider, "sl", func(p *uispec.Props) { p.MinH = 60 })
	add(tr, v, uispec.Spacer, "sp", func(p *uispec.Props) { p.MinH = 300 })
	in := add(tr, v, uispec.TextInput, "in", nil)
	_ = in
	tr.Layout()
	s := newSim(t, tr)
	// a drag on the slider is in progress...
	s.move(50, 9)
	s.press()
	s.release()
	tr.TakeEvents()
	s.move(50, 9)
	s.press()
	if tr.in.dragSlider != sl {
		t.Fatal("setup: slider drag not started")
	}
	s.release()
	// ...now press on the scroll bar zone, over the slider
	tr.TakeEvents()
	s.move(198, 10)
	s.press()
	if tr.in.dragSlider != nil || tr.in.dragText != nil {
		t.Fatal("scroll bar press left a slider drag active")
	}
	if tr.in.dragBar != sc {
		t.Fatal("scroll bar not grabbed")
	}
	if has(tr.TakeEvents(), sl, EvPress) {
		t.Fatal("scroll bar press was delivered to the slider under it")
	}
	s.move(198, 90)
	s.release()
	if sc.ScrollY == 0 {
		t.Fatal("bar drag did not scroll")
	}
}

func TestPopupWithScrollChildKeepsADefaultSize(t *testing.T) {
	tr, cv := newTree(800, 600, 1)
	p := add(tr, cv, uispec.Popup, "p", nil)
	sc := add(tr, p, uispec.Scroll, "sc", nil)
	add(tr, sc, uispec.Spacer, "s", func(p *uispec.Props) { p.MinH = 1000 })
	tr.OpenPopup(p)
	tr.Layout()
	if p.W < 120 || p.H < 80 || sc.W < 120 || sc.H < 80 {
		t.Fatalf("popup %vx%v scroll %vx%v", p.W, p.H, sc.W, sc.H)
	}
	sc.P.MinW, sc.P.MinH = 300, 200
	sc.Touch()
	tr.Layout()
	if p.W != 300 || p.H != 200 {
		t.Fatalf("explicit min_size wins: %vx%v", p.W, p.H)
	}
}

func TestScrollChildHonorsSizeFlags(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 200, 200) })
	c := spacer(tr, sc, "c", 50, 40, func(p *uispec.Props) { p.HAlign, p.VAlign = uispec.AlignCenter, uispec.AlignEnd })
	tr.Layout()
	eq(t, "centered, at the end", c.box(), box{75, 160, 50, 40})
	c.P.MinH = 500
	c.Touch()
	tr.Layout()
	if c.H != 500 || sc.ContentH != 500 {
		t.Fatalf("taller content scrolls: %v %v", c.H, sc.ContentH)
	}
}

func TestScrollOverEmptySpaceDoesNotCaptureTheMouse(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 200, 200) })
	v := add(tr, sc, uispec.VBox, "v", nil)
	sp := spacer(tr, v, "s", 10, 50, nil)
	s := newSim(t, tr)
	if res := s.move(100, 100); res.MouseCaptured {
		t.Fatal("a Scroll with nothing to scroll captured the mouse over empty space")
	}
	sp.P.MinH = 500
	sp.Touch()
	if res := s.move(100, 101); !res.MouseCaptured {
		t.Fatal("a Scroll that scrolls must take the mouse (and the wheel)")
	}
}

func TestPopupsLightDismissAndOpener(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	opener := add(tr, cv, uispec.Button, "open", func(p *uispec.Props) { fixed(p, 300, 0, 80, 30) })
	pop := add(tr, cv, uispec.Popup, "pop", func(p *uispec.Props) { p.Modal = false })
	spacer(tr, pop, "x", 100, 100, nil)
	s := newSim(t, tr)
	reopen := func() {
		for _, e := range tr.TakeEvents() {
			if e.Kind == EvClick && e.Node == opener {
				tr.OpenPopup(pop)
			}
		}
	}
	tr.OpenPopup(pop)
	// clicking the opener closes the popup and does not reopen it
	s.click(310, 10)
	reopen()
	if !pop.P.Hidden {
		t.Fatal("the click on the opener reopened the popup it just closed")
	}
	// the next click on the opener is an ordinary click again
	s.click(310, 10)
	reopen()
	if pop.P.Hidden {
		t.Fatal("opener does not open the popup")
	}
	// a modal popup above: a click outside must not dismiss the non-modal one beneath it
	modal := add(tr, cv, uispec.Popup, "modal", nil)
	spacer(tr, modal, "y", 50, 50, nil)
	tr.OpenPopup(modal)
	s.click(5, 290)
	if pop.P.Hidden {
		t.Fatal("light dismiss went through a modal popup")
	}
}

func TestFocusedNodeRemoved(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	b := add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 0, 0, 80, 30) })
	tr.Layout()
	tr.SetFocus(b)
	tr.TakeEvents()
	tr.Remove(b)
	blurs := 0
	for _, e := range tr.TakeEvents() {
		if e.Kind == EvBlur && e.Node == b {
			blurs++
		}
	}
	if blurs != 1 || tr.Focus() != nil {
		t.Fatalf("blur events %d focus %v", blurs, tr.Focus())
	}
	tr.Update(&Input{})
	if len(tr.TakeEvents()) != 0 {
		t.Fatal("a second blur for the same node")
	}
}

func TestClosePopupDoesNotRefocusARemovedNode(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	opener := add(tr, cv, uispec.Button, "o", func(p *uispec.Props) { fixed(p, 0, 0, 80, 30); p.Focus = uispec.FocusAll })
	pop := add(tr, cv, uispec.Popup, "p", nil)
	in := add(tr, pop, uispec.Button, "in", nil)
	tr.Layout()
	tr.SetFocus(opener)
	tr.OpenPopup(pop)
	if tr.Focus() != in {
		t.Fatal("setup")
	}
	tr.Remove(opener)
	tr.ClosePopup(pop, false)
	if tr.Focus() == opener {
		t.Fatal("focus restored to a node that is no longer in the tree")
	}
}

func TestFocusLeavesSlidersAndListsAtTheEnds(t *testing.T) {
	tr, cv := newTree(400, 400, 1)
	up := add(tr, cv, uispec.Button, "up", func(p *uispec.Props) { fixed(p, 0, 0, 100, 30) })
	sl := add(tr, cv, uispec.Slider, "sl", func(p *uispec.Props) { fixed(p, 0, 50, 100, 18); p.Min, p.Max, p.Step = 0, 10, 1 })
	li := add(tr, cv, uispec.ItemList, "li", func(p *uispec.Props) { fixed(p, 0, 100, 100, 60); p.ItemH, p.VSep = 20, 0 })
	li.SetItems(make([]Item, 3))
	below := add(tr, cv, uispec.Button, "below", func(p *uispec.Props) { fixed(p, 0, 200, 100, 30) })
	tr.Layout()
	s := newSim(t, tr)
	tr.SetFocus(sl)
	s.key(KeyUp, nil) // across a horizontal slider: leaves it
	if tr.Focus() != up {
		t.Fatalf("up from the slider: %s", name(tr.Focus()))
	}
	tr.SetFocus(li)
	s.key(KeyDown, nil) // selects 0
	s.key(KeyEnd, nil)
	if li.Selected != 2 {
		t.Fatal(li.Selected)
	}
	s.key(KeyDown, nil) // at the last item: leaves
	if tr.Focus() != below || li.Selected != 2 {
		t.Fatalf("down from the last item: %s", name(tr.Focus()))
	}
	tr.SetFocus(li)
	s.key(KeyHome, nil)
	s.key(KeyUp, nil)
	if tr.Focus() != sl {
		t.Fatalf("up from the first item: %s", name(tr.Focus()))
	}
}

func TestFocusScrollsIntoView(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	sc := add(tr, cv, uispec.Scroll, "sc", func(p *uispec.Props) { fixed(p, 0, 0, 200, 100) })
	v := add(tr, sc, uispec.VBox, "v", func(p *uispec.Props) { p.VSep = 0 })
	var btns []*Node
	for i := 0; i < 10; i++ {
		btns = append(btns, add(tr, v, uispec.Button, "b", func(p *uispec.Props) { p.MinH = 40 }))
	}
	tr.Layout()
	tr.SetFocus(btns[7]) // y 280..320 in a 100 high view
	if btns[7].Y+btns[7].H > sc.Y+sc.H+1e-9 || btns[7].Y < sc.Y {
		t.Fatalf("focused button not visible: y %v h %v scroll %v", btns[7].Y, btns[7].H, sc.ScrollY)
	}
	tr.SetFocus(btns[0])
	if btns[0].Y < sc.Y || sc.ScrollY != 0 {
		t.Fatalf("scrolled back: %v", sc.ScrollY)
	}
}

func TestButtonClickDoesNotKeepTheKeyboard(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	b := add(tr, cv, uispec.Button, "b", func(p *uispec.Props) { fixed(p, 0, 0, 80, 30) })
	f := add(tr, cv, uispec.Button, "f", func(p *uispec.Props) { fixed(p, 100, 0, 80, 30); p.Focus = uispec.FocusAll })
	s := newSim(t, tr)
	s.click(10, 10)
	if tr.Focus() != nil {
		t.Fatal("default button took the focus by click")
	}
	if r := s.key(KeyEnter, nil); r.KeyUsed[KeyEnter] || r.WantsText {
		t.Fatal("Enter was hidden from the game after a click on a HUD button")
	}
	s.click(110, 10)
	if tr.Focus() != f {
		t.Fatal("a button with focus=all takes it by click")
	}
	// Tab still reaches the default button
	tr.SetFocus(nil)
	s.key(KeyTab, nil)
	if tr.Focus() != b {
		t.Fatalf("tab: %s", name(tr.Focus()))
	}
}

func TestFocusedTextInputFrameAllocatesNothing(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	in := add(tr, cv, uispec.TextInput, "in", func(p *uispec.Props) { fixed(p, 0, 0, 200, 30); p.Text = "hello wörld"; p.Tooltip = "tip" })
	s := newSim(t, tr)
	s.click(10, 10)
	in.Caret, in.Anchor = 8, 2
	s.move(20, 10)
	frame := &Input{MouseX: 20, MouseY: 10}
	for i := 0; i < 3; i++ { // warm the caches
		tr.Update(frame)
		in.CaretX()
		in.PrefixWidth(3)
		in.PrefixWidth(8)
		tr.Tooltip(s.now + 1)
	}
	n := testing.AllocsPerRun(50, func() {
		tr.Update(frame)
		in.CaretX()
		in.PrefixWidth(3)
		in.PrefixWidth(8)
		tr.Tooltip(s.now + 1)
	})
	if n != 0 {
		t.Fatalf("%v allocations per idle frame with a focused TextInput and a tooltip", n)
	}
}
