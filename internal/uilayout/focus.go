package uilayout

import (
	"math"

	"github.com/mefoxdev/vide-formats/uispec"
)

// canFocus reports whether n can have the keyboard focus right now: visible,
// enabled, a focus mode other than none, and inside the modal popup if one is
// open.
func (t *Tree) canFocus(n *Node) bool {
	if n == nil || n.tree != t || !t.attached(n) || !n.Visible() || !n.Enabled() || n.R.Empty() {
		return false
	}
	if uispec.EffFocus(n.Kind, &n.P) == uispec.FocusNone {
		return false
	}
	if m := t.modalPopup(); m != nil && !insideOf(n, m) {
		return false
	}
	return true
}

// attached reports whether n is still in the tree (not removed with an ancestor).
func (t *Tree) attached(n *Node) bool {
	for n.Parent != nil {
		n = n.Parent
	}
	return t.isRoot(n)
}

// scrollIntoView scrolls the Scroll nodes around n so that n is visible.
func (t *Tree) scrollIntoView(n *Node) {
	t.Layout()
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Kind != uispec.Scroll {
			continue
		}
		dy, dx := 0.0, 0.0
		if n.Y < p.Y {
			dy = n.Y - p.Y
		} else if n.Y+n.H > p.Y+p.H {
			dy = math.Min(n.Y+n.H-(p.Y+p.H), n.Y-p.Y)
		}
		if p.P.ScrollH {
			if n.X < p.X {
				dx = n.X - p.X
			} else if n.X+n.W > p.X+p.W {
				dx = math.Min(n.X+n.W-(p.X+p.W), n.X-p.X)
			}
		}
		if dx != 0 || dy != 0 {
			t.SetScroll(p, p.ScrollX+dx, p.ScrollY+dy)
		}
	}
}

// validateFocus drops a focus that is no longer possible (hidden, disabled,
// removed or behind a modal popup) without blur ceremony.
func (t *Tree) validateFocus() {
	f := t.in.focus
	if f == nil {
		return
	}
	if f.tree != t || f.Parent == nil && !t.isRoot(f) || !t.canFocus(f) {
		t.in.focus = nil
		t.onFocusChange(f, nil)
		t.emit(f, EvBlur, 0)
	}
}

func (t *Tree) isRoot(n *Node) bool {
	for _, r := range t.Roots {
		if r == n {
			return true
		}
	}
	return false
}

// order lists the nodes in tab order: tree order, the canvases in order, popups
// after the rest of their canvas.
func (t *Tree) focusOrder(within *Node) []*Node {
	var out []*Node
	add := func(n *Node) {
		if uispec.EffFocus(n.Kind, &n.P) == uispec.FocusAll && t.canFocus(n) {
			out = append(out, n)
		}
	}
	var visit func(n *Node, popups bool)
	visit = func(n *Node, popups bool) {
		if n.IsHidden() {
			return
		}
		add(n)
		for _, c := range n.Kids {
			if c.Kind.Floating() {
				continue
			}
			visit(c, false)
		}
	}
	if within != nil {
		visit(within, false)
		return out
	}
	for _, r := range t.Roots {
		visit(r, false)
		for _, c := range r.Kids {
			if c.Kind.Floating() {
				visit(c, false)
			}
		}
	}
	return out
}

func (t *Tree) firstFocusable(within *Node) *Node {
	if l := t.focusOrder(within); len(l) > 0 {
		return l[0]
	}
	return nil
}

// FocusNext moves the focus to the next (or previous) focusable node in tab
// order, wrapping around. It reports whether the focus moved.
func (t *Tree) FocusNext(back bool) bool {
	order := t.focusOrder(nil)
	if len(order) == 0 {
		return false
	}
	cur := -1
	for i, n := range order {
		if n == t.in.focus {
			cur = i
		}
	}
	var next int
	switch {
	case cur < 0 && back:
		next = len(order) - 1
	case cur < 0:
		next = 0
	case back:
		next = (cur - 1 + len(order)) % len(order)
	default:
		next = (cur + 1) % len(order)
	}
	return t.SetFocus(order[next])
}

// Direction of focus navigation.
type Direction int

// The four directions.
const (
	DirLeft Direction = iota
	DirRight
	DirUp
	DirDown
)

// FocusDir moves the focus to the neighbor in a direction: the explicit
// neighbor of the focused node if it names one, otherwise the nearest
// focusable node in that direction. It reports whether the focus moved.
func (t *Tree) FocusDir(d Direction) bool {
	cur := t.in.focus
	if cur == nil {
		return false
	}
	if name := cur.P.Neighbors[d]; name != "" {
		if n := cur.Canvas().findName(name); n != nil && t.canFocus(n) {
			return t.SetFocus(n)
		}
	}
	best, bestScore := (*Node)(nil), math.Inf(1)
	cx0, cy0 := center(cur)
	for _, n := range t.focusOrder(nil) {
		if n == cur {
			continue
		}
		if s, ok := dirScore(cur, cx0, cy0, n, d); ok && s < bestScore {
			best, bestScore = n, s
		}
	}
	if best == nil {
		return false
	}
	return t.SetFocus(best)
}

func (n *Node) findName(name string) *Node {
	var found *Node
	walk(n, func(x *Node) {
		if found == nil && x.Name == name {
			found = x
		}
	})
	return found
}

func center(n *Node) (float64, float64) {
	return float64(n.R.X0+n.R.X1) / 2, float64(n.R.Y0+n.R.Y1) / 2
}

// dirScore rates candidate c as the next focus from cur in direction d. The
// candidate must lie in that direction (its center beyond the center of cur
// and not behind cur's edge); the score is the gap along the direction plus
// twice the offset across it, so aligned neighbors win over diagonal ones.
func dirScore(cur *Node, cx, cy float64, c *Node, d Direction) (float64, bool) {
	ox, oy := center(c)
	var along, across float64
	switch d {
	case DirRight:
		if ox <= cx {
			return 0, false
		}
		along, across = math.Max(float64(c.R.X0-cur.R.X1), 0), math.Abs(oy-cy)
		along += math.Max(ox-cx, 0) * 0.001
	case DirLeft:
		if ox >= cx {
			return 0, false
		}
		along, across = math.Max(float64(cur.R.X0-c.R.X1), 0), math.Abs(oy-cy)
		along += math.Max(cx-ox, 0) * 0.001
	case DirDown:
		if oy <= cy {
			return 0, false
		}
		along, across = math.Max(float64(c.R.Y0-cur.R.Y1), 0), math.Abs(ox-cx)
		along += math.Max(oy-cy, 0) * 0.001
	case DirUp:
		if oy >= cy {
			return 0, false
		}
		along, across = math.Max(float64(cur.R.Y0-c.R.Y1), 0), math.Abs(ox-cx)
		along += math.Max(cy-oy, 0) * 0.001
	}
	return along + 2*across, true
}

// ---- keys ----

func (t *Tree) keys(in *Input, res *Result) {
	s := &t.in
	if in.Text != "" {
		if f := s.focus; f != nil && textual(f) && f.Enabled() {
			if t.editReplace(f, in.Text) {
				f.ensureCaret()
				if f.Kind != uispec.SpinBox { // a spin box reports the number when it is committed
					t.emit(f, EvChanged, 0)
				}
			}
		}
	}
	for _, k := range in.Keys {
		t.key(k, in, res)
	}
}

func (t *Tree) key(k Key, in *Input, res *Result) {
	s := &t.in
	f := s.focus
	use := func() { res.KeyUsed[k] = true }
	if m := t.topMenu(); m != nil && k != KeyEscape && k != KeyTab { // an open menu owns the keyboard
		if t.menuKey(m, k) {
			use()
			return
		}
	}
	switch k {
	case KeyEscape:
		if p := t.topPopup(); p != nil && p.P.EscClose {
			t.ClosePopup(p, true)
			use()
			return
		}
		if f != nil {
			t.SetFocus(nil) // Escape gives the keyboard back to the game
			use()
		}
		return
	case KeyTab:
		if f != nil || t.modalPopup() != nil || len(t.focusOrder(nil)) > 0 {
			if t.FocusNext(in.Shift) {
				use()
			}
		}
		return
	}
	if f == nil {
		if m := t.modalPopup(); m != nil {
			// a modal popup owns the keyboard: arrows start navigation inside it
			if d, ok := arrowDir(k); ok {
				if first := t.firstFocusable(m); first != nil {
					t.SetFocus(first)
				}
				_ = d
				use()
			}
		}
		return
	}
	switch f.Kind {
	case uispec.TextInput, uispec.TextArea, uispec.SpinBox:
		if f.Kind == uispec.SpinBox {
			mult := 1.0
			switch k {
			case KeyPageUp, KeyPageDown:
				mult = 10
			case KeyUp, KeyDown:
			default:
				mult = 0
			}
			if mult > 0 {
				dir := 1.0
				if k == KeyDown || k == KeyPageDown {
					dir = -1
				}
				t.spinStep(f, dir, mult)
				use()
				return
			}
			if k == KeyEnter {
				t.spinCommit(f)
				t.spinBegin(f)
				t.emit(f, EvSubmit, 0)
				use()
				return
			}
		}
		if f.Kind == uispec.TextArea {
			if used, changed := t.areaKey(f, k, in.Shift, in.Ctrl); used {
				if changed {
					t.emit(f, EvChanged, 0)
				}
				use()
				return
			}
		}
		if used, changed := t.editKey(f, k, in.Shift, in.Ctrl, &res.Clipboard, in.Paste); used {
			if changed && f.Kind != uispec.SpinBox {
				t.emit(f, EvChanged, 0)
			}
			if k == KeyC || k == KeyX {
				res.SetClipboard = res.Clipboard != ""
			}
			use()
			return
		}
		if k == KeyEnter {
			t.emit(f, EvSubmit, 0)
			use()
			return
		}
	case uispec.Slider:
		step := f.P.Step
		if step <= 0 {
			step = (f.P.Max - f.P.Min) / 20
		}
		dec, inc := KeyLeft, KeyRight // the keys along the slider adjust it, the others leave it
		if f.P.Vertical {
			dec, inc = KeyDown, KeyUp
		}
		switch k {
		case dec:
			t.setSlider(f, f.P.Value-step)
			use()
			return
		case inc:
			t.setSlider(f, f.P.Value+step)
			use()
			return
		case KeyHome:
			t.setSlider(f, f.P.Min)
			use()
			return
		case KeyEnd:
			t.setSlider(f, f.P.Max)
			use()
			return
		}
	case uispec.ItemList:
		if t.listKey(f, k) {
			use()
			return
		}
	case uispec.Button, uispec.CheckBox, uispec.RadioButton:
		if k == KeyEnter || k == KeySpace {
			t.emit(f, EvPress, 0)
			t.click(f)
			use()
			return
		}
	case uispec.OptionButton:
		if k == KeyEnter || k == KeySpace || k == KeyDown {
			t.click(f)
			use()
			return
		}
	case uispec.TabContainer:
		cur := f.curTab()
		switch k {
		case KeyLeft:
			t.tabSelect(f, max(cur-1, 0))
		case KeyRight:
			t.tabSelect(f, min(cur+1, len(f.Kids)-1))
		case KeyHome:
			t.tabSelect(f, 0)
		case KeyEnd:
			t.tabSelect(f, len(f.Kids)-1)
		default:
			cur = -2
		}
		if cur != -2 {
			use()
			return
		}
	}
	if d, ok := arrowDir(k); ok {
		if t.FocusDir(d) {
			use()
		}
	}
}

func arrowDir(k Key) (Direction, bool) {
	switch k {
	case KeyLeft:
		return DirLeft, true
	case KeyRight:
		return DirRight, true
	case KeyUp:
		return DirUp, true
	case KeyDown:
		return DirDown, true
	}
	return 0, false
}

func (t *Tree) listKey(n *Node, k Key) bool {
	g := n.Geom()
	cur := n.Selected
	page := max(int(n.H/(g.ItemH+g.VSep))*g.Cols, g.Cols)
	next := cur
	switch k {
	case KeyDown:
		next = cur + g.Cols
	case KeyUp:
		next = cur - g.Cols
	case KeyRight:
		if g.Cols == 1 {
			return false
		}
		next = cur + 1
	case KeyLeft:
		if g.Cols == 1 {
			return false
		}
		next = cur - 1
	case KeyHome:
		next = 0
	case KeyEnd:
		next = len(n.Items) - 1
	case KeyPageDown:
		next = cur + page
	case KeyPageUp:
		next = cur - page
	case KeyEnter, KeySpace:
		if cur >= 0 {
			t.emit(n, EvActivate, cur)
			return true
		}
		return false
	default:
		return false
	}
	if len(n.Items) == 0 {
		return false // nothing to move in: the arrow leaves the list
	}
	if cur < 0 {
		next = 0
	}
	next = clampInt(next, 0, len(n.Items)-1)
	if next == cur {
		_, arrow := arrowDir(k)
		if arrow {
			return false // at an end: the arrow moves the focus out of the list
		}
		return true
	}
	if t.Select(n, next) {
		t.emit(n, EvSelect, next)
	}
	return true
}
