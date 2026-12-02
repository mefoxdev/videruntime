package uilayout

import (
	"math"

	"github.com/mefoxdev/vide-formats/uispec"
)

// Key is a keyboard key the UI cares about.
type Key int

// The keys of Input.Keys.
const (
	KeyNone Key = iota
	KeyTab
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
	KeyEnter
	KeySpace
	KeyEscape
	KeyBackspace
	KeyDelete
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyA
	KeyC
	KeyV
	KeyX
	numKeys
)

// Input is the state of the devices for one display frame. The pointer is the
// mouse or the first finger.
type Input struct {
	MouseX, MouseY float64 // device pixels
	MouseDown      bool
	RightDown      bool    // the secondary button (opens context menus)
	Touch          bool    // the pointer is a finger
	WheelX, WheelY float64 // wheel notches; positive Y is "up"
	Keys           []Key   // keys that went down in this frame (auto-repeat included)
	Shift, Ctrl    bool
	Text           string  // characters typed in this frame (IME results included)
	Paste          string  // the clipboard text, used when Ctrl+V is in Keys
	Now            float64 // seconds, from any monotonic clock
}

// Cursor is the mouse cursor the UI wants.
type Cursor int

// The cursors.
const (
	CursorArrow Cursor = iota
	CursorText
	CursorHand
	CursorResizeH // the divider of an HSplit
	CursorResizeV // the divider of a VSplit
)

// Result tells the owner what the UI did with the input of a frame.
type Result struct {
	// MouseCaptured: the pointer is over UI that takes the mouse (or a modal
	// popup is open). The game must not see the click.
	MouseCaptured bool
	// WantsText: a text field has the focus; the game must not see keys.
	WantsText bool
	// KeyUsed[k] is true for the keys the UI used; the game should not see
	// them in this frame.
	KeyUsed [numKeys]bool
	// SetClipboard is true when Clipboard holds new text for the clipboard
	// (Ctrl+C or Ctrl+X in a text field).
	SetClipboard bool
	Clipboard    string
	Cursor       Cursor
}

// EventKind is the kind of an Event.
type EventKind int

// The events of the UI; the runtime turns them into TDSL handlers.
const (
	EvClick    EventKind = iota // released over the node it was pressed on, or Enter/Space on a focused button
	EvPress                     // the pointer went down on the node
	EvChanged                   // text, value or checked state changed by the user
	EvFocus                     // the node got the focus
	EvBlur                      // the node lost the focus
	EvSubmit                    // Enter in a TextInput
	EvSelect                    // another item of an ItemList was selected (Index)
	EvActivate                  // double click or Enter on an item (Index)
	EvClose                     // a popup was closed by the user (Escape or a click outside)
	EvHover                     // the pointer entered the node
	EvConfirm                   // the OK button of a Dialog
	EvContext                   // the secondary button went down on the node
)

// Event is something that happened to a node.
type Event struct {
	Node  *Node
	Kind  EventKind
	Index int // item index for EvSelect and EvActivate
}

// TakeEvents returns the events made since the last call and clears them.
func (t *Tree) TakeEvents() []Event {
	ev := t.events
	t.events = nil
	return ev
}

const maxEvents = 4096

func (t *Tree) emit(n *Node, k EventKind, idx int) {
	if n.owner != nil { // an internal node of a widget: the widget decides
		t.internalEvent(n, k, idx)
		return
	}
	if len(t.events) < maxEvents { // a stuck UI must not grow without bound
		t.events = append(t.events, Event{n, k, idx})
	}
}

// Timing constants.
const (
	doubleClickSecs = 0.4
	tooltipDelay    = 0.5
	wheelStep       = 48.0 // logical pixels per wheel notch
	touchSlop       = 10.0 // logical pixels before a touch becomes a scroll
	scrollBarHit    = 12.0 // logical width of the grab zone of a scroll bar
)

type inputState struct {
	chain     []*Node // the nodes under the pointer, top first
	blocked   bool
	hitValid  bool
	hitGen    uint64
	pressed   *Node // target of the current press
	prevDown  bool
	lastX     float64
	lastY     float64
	moveAt    float64 // when the pointer last moved
	lastClick struct {
		node *Node
		idx  int
		at   float64
	}
	dragSplit   *Node
	prevRight   bool
	dragSlider  *Node
	dragText    *Node
	dragBar     *Node
	barGrab     float64
	touchScroll *Node
	touchStartY float64
	touchStartX float64
	touchOrigY  float64
	touchOrigX  float64
	touchMoving bool
	focus       *Node
	restore     map[*Node]*Node // popup -> the node that had the focus before it opened
	tipNode     *Node
	clip        string // clipboard inside the game, used when the system gives none
}

func (s *inputState) init() { s.restore = map[*Node]*Node{} }

func (t *Tree) forgetState(n *Node) {
	s := &t.in
	n.Walk(func(x *Node) {
		if s.pressed == x {
			s.pressed = nil
		}
		if s.focus == x { // same as validateFocus: the node is told
			s.focus = nil
			t.emit(x, EvBlur, 0)
		}
		for _, p := range []**Node{&s.dragSlider, &s.dragText, &s.dragBar, &s.dragSplit, &s.touchScroll, &s.tipNode, &s.lastClick.node} {
			if *p == x {
				*p = nil
			}
		}
		delete(s.restore, x)
	})
	s.chain = s.chain[:0]
}

// Focus returns the node that has the keyboard focus, or nil.
func (t *Tree) Focus() *Node { return t.in.focus }

// SetFocus moves the focus to n (nil clears it), with blur and focus events.
// A node that cannot take the focus is refused (false).
func (t *Tree) SetFocus(n *Node) bool {
	if n != nil && !t.canFocus(n) {
		return false
	}
	old := t.in.focus
	if old == n {
		return true
	}
	t.in.focus = n
	t.onFocusChange(old, n)
	if old != nil {
		t.emit(old, EvBlur, 0)
	}
	if n != nil {
		t.emit(n, EvFocus, 0)
		t.scrollIntoView(n)
		if n.Kind == uispec.TextInput || n.Kind == uispec.TextArea {
			n.Caret = len(runeSlice(n.P.Text))
			n.Anchor = n.Caret
			n.ensureCaret()
		}
	}
	return true
}

// Update feeds one frame of input to the tree: it lays out first if needed,
// then handles the pointer, the keys and the typed text.
func (t *Tree) Update(in *Input) (res Result) {
	defer func() {
		if r := recover(); r != nil {
			t.reportPanic("update", r)
			t.in.hitValid = false
			res = Result{}
		}
	}()
	t.Layout()
	s := &t.in
	t.validateFocus()

	moved := in.MouseX != s.lastX || in.MouseY != s.lastY
	if moved {
		s.moveAt = in.Now
	}
	s.lastX, s.lastY = in.MouseX, in.MouseY

	// The hit test is skipped while nothing it depends on changed: the pointer, the
	// layout, the scroll positions, the visibility. An idle UI costs almost nothing.
	var chain []*Node
	var blocked bool
	if !moved && s.hitValid && s.hitGen == t.gen {
		chain, blocked = s.chain, s.blocked
	} else {
		chain, blocked = t.hitChain(in.MouseX, in.MouseY)
		t.setHover(s.chain, chain, in.Touch && !in.MouseDown)
		s.chain = append(s.chain[:0], chain...)
		chain = s.chain
		s.blocked, s.hitValid, s.hitGen = blocked, true, t.gen
	}
	res.MouseCaptured = blocked || capturing(chain)

	if in.RightDown && !s.prevRight && len(chain) > 0 {
		for _, c := range chain {
			t.emit(c, EvContext, 0)
		}
	}
	s.prevRight = in.RightDown
	if !res.MouseCaptured {
		for _, c := range chain {
			if (c.Kind == uispec.HSplit || c.Kind == uispec.VSplit) && c.DividerHit(in.MouseX, in.MouseY) {
				res.MouseCaptured = true
			}
		}
	}
	t.pointer(in, chain, blocked, moved, &res)
	t.wheel(in, chain, &res)
	t.keys(in, &res)
	t.cursor(in, chain, &res)

	if f := s.focus; f != nil && textual(f) && f.Enabled() {
		res.WantsText = true
	}
	s.prevDown = in.MouseDown
	return res
}

// capturing reports whether the nodes under the pointer take the mouse away from
// the game: a node that stops it, or a Scroll or ItemList that really scrolls.
// Nodes that only pass the mouse (a Scroll with nothing to scroll, over empty
// space) leave it to the game.
func capturing(chain []*Node) bool {
	for _, n := range chain {
		if stops(n) {
			return true
		}
		if scrolls(n) {
			if mx, my := n.MaxScroll(); mx > 0 || my > 0 {
				return true
			}
		}
	}
	return false
}

// textual reports whether the node takes typed text.
func textual(n *Node) bool {
	return n.Kind == uispec.TextInput || n.Kind == uispec.TextArea || n.Kind == uispec.SpinBox
}

func (t *Tree) setHover(old, chain []*Node, none bool) {
	for _, n := range old {
		n.Hover = false
	}
	if none {
		return
	}
	for _, n := range chain {
		n.Hover = true
	}
}

// ---- hit testing ----

// hitChain returns the nodes under the device point, top first, up to and
// including the first one that stops the mouse. blocked is true when a modal
// popup took the point (the chain then holds only nodes of that popup).
func (t *Tree) hitChain(x, y float64) (chain []*Node, blocked bool) {
	// popups first, newest (last) on top
	for ri := len(t.Roots) - 1; ri >= 0; ri-- {
		root := t.Roots[ri]
		if root.P.Hidden {
			continue
		}
		for ci := len(root.Kids) - 1; ci >= 0; ci-- {
			p := root.Kids[ci]
			if !p.Kind.Floating() || p.P.Hidden {
				continue
			}
			chain = t.hitNode(p, x, y, Rect{-1 << 30, -1 << 30, 1 << 30, 1 << 30}, chain)
			if len(chain) > 0 && stops(chain[len(chain)-1]) {
				return chain, false
			}
			if p.P.Modal {
				return chain, true
			}
		}
	}
	for ri := len(t.Roots) - 1; ri >= 0; ri-- {
		root := t.Roots[ri]
		if root.P.Hidden {
			continue
		}
		chain = t.hitNode(root, x, y, Rect{-1 << 30, -1 << 30, 1 << 30, 1 << 30}, chain)
		if len(chain) > 0 && stops(chain[len(chain)-1]) {
			break
		}
	}
	return chain, false
}

func stops(n *Node) bool { return uispec.EffMouse(n.Kind, &n.P) == uispec.MouseStop }

// hitNode appends the nodes of the subtree under the point, top first. It
// stops after the first node that stops the mouse.
func (t *Tree) hitNode(n *Node, x, y float64, clip Rect, out []*Node) []*Node {
	if n.IsHidden() {
		return out
	}
	childClip := clip
	if n.P.Clip || scrolls(n) || n.Kind.Floating() {
		childClip = clip.Intersect(n.R)
	}
	if !childClip.Empty() {
		for i := len(n.Kids) - 1; i >= 0; i-- {
			c := n.Kids[i]
			if c.Kind.Floating() {
				continue
			}
			before := len(out)
			out = t.hitNode(c, x, y, childClip, out)
			if len(out) > before && stops(out[len(out)-1]) {
				return out
			}
		}
	}
	if n.R.Contains(x, y) && clip.Contains(x, y) && uispec.EffMouse(n.Kind, &n.P) != uispec.MouseIgnore {
		out = append(out, n)
	}
	return out
}

// ---- pointer ----

func interactive(n *Node) bool {
	switch n.Kind {
	case uispec.Button, uispec.CheckBox, uispec.Slider, uispec.TextInput, uispec.ItemList,
		uispec.RadioButton, uispec.OptionButton, uispec.TabContainer, uispec.SpinBox, uispec.TextArea, uispec.Menu:
		return true
	}
	return false
}

func (t *Tree) pointer(in *Input, chain []*Node, blocked, moved bool, res *Result) {
	s := &t.in
	down, was := in.MouseDown, s.prevDown
	if down && !was { // press
		t.onPress(in, chain, blocked, res)
	}
	if down && was && moved {
		t.onDrag(in)
	}
	if !down && was { // release
		t.onRelease(in, chain)
	}
	// hovered item of lists
	for _, n := range chain {
		switch n.Kind {
		case uispec.ItemList:
			n.hoverItem = n.ItemAt(in.MouseX, in.MouseY)
		case uispec.TabContainer:
			n.hoverItem = n.TabAt(in.MouseX, in.MouseY)
		case uispec.Menu:
			if moved {
				n.hoverItem = n.MenuItemAt(in.MouseX, in.MouseY)
			}
		}
	}
}

// clickFocus reports whether a mouse click gives the node the focus. A node
// that sets focus to click or all takes it; none never; by default only the
// widgets one operates with the keyboard take it (TextInput, ItemList, Slider).
// A Button or CheckBox does not keep the keyboard after a click, so Enter and
// Space stay with the game (Tab and arrows still reach them).
func clickFocus(n *Node) bool {
	switch n.P.Focus {
	case uispec.FocusNone:
		return false
	case uispec.FocusClick, uispec.FocusAll:
		return true
	}
	switch n.Kind {
	case uispec.TextInput, uispec.ItemList, uispec.Slider, uispec.SpinBox, uispec.TextArea, uispec.TabContainer:
		return true
	}
	return false
}

// grabBar starts dragging the scroll bar if the press is on one.
func (t *Tree) grabBar(in *Input, chain []*Node) bool {
	if in.Touch {
		return false
	}
	s := &t.in
	for _, c := range chain {
		for p := c; p != nil; p = p.Parent {
			if !scrolls(p) {
				continue
			}
			if _, my := p.MaxScroll(); my <= 0 {
				break
			}
			if in.MouseX >= float64(p.R.X1)-scrollBarHit*t.scale && p.R.Contains(in.MouseX, in.MouseY) {
				s.dragSlider, s.dragText = nil, nil
				s.dragBar = p
				thumbY, thumbH := p.thumb(t)
				if in.MouseY >= thumbY && in.MouseY < thumbY+thumbH {
					s.barGrab = in.MouseY - thumbY
				} else {
					s.barGrab = thumbH / 2
					t.dragBarTo(p, in.MouseY)
				}
				return true
			}
			break
		}
	}
	return false
}

func (t *Tree) onPress(in *Input, chain []*Node, blocked bool, res *Result) {
	s := &t.in
	s.pressed = nil
	if t.grabBar(in, chain) {
		return // the bar belongs to the scroll node: no press, no focus change
	}
	if t.grabSplit(in, chain) {
		return
	}
	// Light dismiss: a click outside a non-modal popup closes it, and only that: the
	// click is used up (so a click on the button that opened the popup does not
	// reopen it). A modal popup blocks everything below, so nothing is dismissed then.
	if t.modalPopup() == nil {
		closed := false
		for _, root := range t.Roots {
			for _, p := range root.Kids {
				if p.Kind.Floating() && !p.P.Hidden && !p.P.Modal && !p.R.Contains(in.MouseX, in.MouseY) {
					t.ClosePopup(p, true)
					closed = true
				}
			}
		}
		if closed {
			return
		}
	}
	if blocked && len(chain) == 0 {
		return
	}
	var target *Node
	for _, n := range chain {
		if interactive(n) && n.Enabled() {
			target = n
			break
		}
	}
	if target == nil && len(chain) > 0 {
		target = chain[0]
	}
	// focus: the first node in the chain that takes it by click
	var focusNode *Node
	for _, n := range chain {
		if clickFocus(n) && n.Enabled() && uispec.EffFocus(n.Kind, &n.P) != uispec.FocusNone {
			focusNode = n
			break
		}
	}
	t.SetFocus(focusNode)
	if target == nil || !target.Enabled() {
		return
	}
	s.pressed = target
	target.Pressed = true
	t.emit(target, EvPress, 0)
	switch target.Kind {
	case uispec.Slider:
		s.dragSlider = target
		t.sliderTo(target, in.MouseX, in.MouseY)
	case uispec.TabContainer:
		t.pressTabs(target, in)
	case uispec.SpinBox:
		t.pressSpin(target, in)
	case uispec.Menu:
		if i := target.MenuItemAt(in.MouseX, in.MouseY); i >= 0 {
			t.menuActivate(target, i)
		}
	case uispec.TextArea:
		s.dragText = target
		idx := target.areaIndexAt(in.MouseX, in.MouseY)
		if in.Shift {
			target.Caret = idx
		} else {
			target.Caret, target.Anchor = idx, idx
		}
		target.area.hasWant = false
		if t.doubleClick(target, -1, in.Now) {
			target.Anchor, target.Caret = wordBounds(runeSlice(target.P.Text), idx)
		}
		target.ensureCaret()
	case uispec.TextInput:
		s.dragText = target
		idx := t.textIndexAt(target, in.MouseX)
		if in.Shift {
			target.Caret = idx
		} else {
			target.Caret, target.Anchor = idx, idx
		}
		if t.doubleClick(target, -1, in.Now) {
			r := runeSlice(target.P.Text)
			target.Anchor, target.Caret = wordBounds(r, idx)
		}
		target.ensureCaret()
	case uispec.ItemList:
		if i := target.ItemAt(in.MouseX, in.MouseY); i >= 0 {
			if t.Select(target, i) {
				t.emit(target, EvSelect, i)
			}
			if t.doubleClick(target, i, in.Now) || target.owner != nil {
				t.emit(target, EvActivate, i) // the list of a drop-down picks on a single click
			}
		}
	}
	// touch scrolling
	if in.Touch {
		for p := target; p != nil; p = p.Parent {
			if scrolls(p) {
				s.touchScroll = p
				s.touchStartX, s.touchStartY = in.MouseX, in.MouseY
				s.touchOrigX, s.touchOrigY = p.ScrollX, p.ScrollY
				s.touchMoving = false
				break
			}
		}
	}
}

// doubleClick records a click and reports whether it completes a double click
// on the same node (and item).
func (t *Tree) doubleClick(n *Node, idx int, now float64) bool {
	lc := &t.in.lastClick
	dbl := lc.node == n && lc.idx == idx && now-lc.at <= doubleClickSecs && now >= lc.at
	if dbl {
		lc.node = nil
	} else {
		lc.node, lc.idx, lc.at = n, idx, now
	}
	return dbl
}

func (t *Tree) onDrag(in *Input) {
	s := &t.in
	if n := s.dragSlider; n != nil {
		t.sliderTo(n, in.MouseX, in.MouseY)
	}
	if n := s.dragText; n != nil {
		if n.Kind == uispec.TextArea {
			n.Caret = n.areaIndexAt(in.MouseX, in.MouseY)
		} else {
			n.Caret = t.textIndexAt(n, in.MouseX)
		}
		n.ensureCaret()
	}
	if n := s.dragSplit; n != nil {
		t.setSplit(n, in.MouseX, in.MouseY)
	}
	if n := s.dragBar; n != nil {
		t.dragBarTo(n, in.MouseY)
	}
	if n := s.touchScroll; n != nil {
		dy := in.MouseY - s.touchStartY
		dx := in.MouseX - s.touchStartX
		if !s.touchMoving && math.Hypot(dx, dy) > touchSlop*t.scale {
			s.touchMoving = true
			if p := s.pressed; p != nil {
				p.Pressed = false
				s.pressed = nil // a drag is not a click
			}
		}
		if s.touchMoving {
			t.SetScroll(n, s.touchOrigX-dx/t.scale, s.touchOrigY-dy/t.scale)
		}
	}
}

func (t *Tree) onRelease(in *Input, chain []*Node) {
	s := &t.in
	target := s.pressed
	s.dragSlider, s.dragText, s.dragBar, s.dragSplit, s.touchScroll = nil, nil, nil, nil, nil
	if target == nil {
		return
	}
	target.Pressed = false
	s.pressed = nil
	over := false
	for _, n := range chain {
		if n == target {
			over = true
		}
	}
	if !over || !target.Enabled() {
		return
	}
	switch target.Kind {
	case uispec.Slider, uispec.TextInput, uispec.ItemList, uispec.SpinBox, uispec.TextArea, uispec.TabContainer, uispec.Menu:
		return
	}
	t.click(target)
}

// click is the activation of a button-like node.
func (t *Tree) click(n *Node) {
	switch n.Kind {
	case uispec.Button:
		if n.P.Toggle {
			if n.P.Group != "" {
				t.exclusiveCheck(n)
			} else {
				n.P.Checked = !n.P.Checked
				t.emit(n, EvChanged, 0)
			}
		}
	case uispec.CheckBox:
		n.P.Checked = !n.P.Checked
		t.emit(n, EvChanged, 0)
	case uispec.RadioButton:
		t.exclusiveCheck(n)
	case uispec.OptionButton:
		if n.DropdownOpen() {
			t.CloseDropdown(n)
		} else {
			t.OpenDropdown(n)
		}
	}
	t.emit(n, EvClick, 0)
}

// ---- sliders and bars ----

func (t *Tree) sliderTo(n *Node, px, py float64) {
	r := n.R
	var v float64
	if n.P.Vertical {
		half := float64(r.W()) / 2
		lo, hi := float64(r.Y0)+half, float64(r.Y1)-half
		f := 0.0
		if hi > lo {
			f = (hi - py) / (hi - lo)
		}
		v = n.P.Min + (n.P.Max-n.P.Min)*math.Min(math.Max(f, 0), 1)
	} else {
		half := float64(r.H()) / 2
		lo, hi := float64(r.X0)+half, float64(r.X1)-half
		f := 0.0
		if hi > lo {
			f = (px - lo) / (hi - lo)
		}
		v = n.P.Min + (n.P.Max-n.P.Min)*math.Min(math.Max(f, 0), 1)
	}
	t.setSlider(n, v)
}

func (t *Tree) setSlider(n *Node, v float64) {
	v = n.P.Clamp(v)
	if v != n.P.Value {
		n.P.Value = v
		t.emit(n, EvChanged, 0)
	}
}

// SliderFraction is the position of the value in [0, 1].
func (n *Node) SliderFraction() float64 {
	if n.P.Max <= n.P.Min {
		return 0
	}
	return math.Min(math.Max((n.P.Value-n.P.Min)/(n.P.Max-n.P.Min), 0), 1)
}

// thumb returns the device rectangle (y, height) of the scroll bar thumb.
func (n *Node) thumb(t *Tree) (y, h float64) {
	_, my := n.MaxScroll()
	view := float64(n.R.H())
	total := view + my*t.scale
	h = math.Max(view*view/total, 24*t.scale)
	h = math.Min(h, view)
	y = float64(n.R.Y0) + (view-h)*(n.ScrollY/math.Max(my, 1))
	return y, h
}

// Thumb returns the scroll bar thumb of a Scroll or ItemList in device pixels:
// ok is false when the content fits.
func (n *Node) Thumb() (r Rect, ok bool) {
	if _, my := n.MaxScroll(); my <= 0 || n.R.Empty() {
		return Rect{}, false
	}
	y, h := n.thumb(n.tree)
	w := int(math.Max(math.Round(float64(5*n.tree.scale)), 2))
	m := int(math.Round(float64(3 * n.tree.scale)))
	return Rect{n.R.X1 - w - m, int(math.Round(y)), n.R.X1 - m, int(math.Round(y + h))}, true
}

func (t *Tree) dragBarTo(n *Node, py float64) {
	_, my := n.MaxScroll()
	_, h := n.thumb(t)
	view := float64(n.R.H())
	if view-h <= 0 {
		return
	}
	f := (py - t.in.barGrab - float64(n.R.Y0)) / (view - h)
	t.SetScroll(n, n.ScrollX, math.Min(math.Max(f, 0), 1)*my)
}

func (t *Tree) textIndexAt(n *Node, px float64) int {
	pad := n.style().Pad
	x := (px-float64(n.R.X0))/t.scale - pad[0] + n.textScroll
	return n.charAt(x)
}

// ---- wheel ----

func (t *Tree) wheel(in *Input, chain []*Node, res *Result) {
	if in.WheelX == 0 && in.WheelY == 0 {
		return
	}
	if f := t.in.focus; f != nil && f.Kind == uispec.SpinBox && f.Hover && in.WheelY != 0 {
		t.spinStep(f, math.Copysign(1, in.WheelY), 1)
		res.MouseCaptured = true
		return
	}
	for _, c := range chain {
		for p := c; p != nil; p = p.Parent {
			if !scrolls(p) {
				continue
			}
			mx, my := p.MaxScroll()
			if p.Kind == uispec.Scroll && !p.P.ScrollH {
				mx = 0
			}
			if mx == 0 && my == 0 {
				continue
			}
			dx, dy := -in.WheelX*wheelStep, -in.WheelY*wheelStep
			if in.Shift && dx == 0 {
				dx, dy = dy, 0
			}
			if t.SetScroll(p, p.ScrollX+dx, p.ScrollY+dy) {
				res.MouseCaptured = true
			}
			return
		}
	}
}

// ---- cursor and tooltip ----

func (t *Tree) cursor(in *Input, chain []*Node, res *Result) {
	for _, n := range chain {
		switch n.Kind {
		case uispec.HSplit, uispec.VSplit:
			if n.DividerHit(in.MouseX, in.MouseY) || t.in.dragSplit == n {
				res.Cursor = CursorResizeH
				if n.Kind == uispec.VSplit {
					res.Cursor = CursorResizeV
				}
				return
			}
		case uispec.TextInput, uispec.TextArea:
			if n.Enabled() {
				res.Cursor = CursorText
			}
			return
		case uispec.SpinBox:
			if n.Enabled() {
				res.Cursor = CursorText
				if (in.MouseX-float64(n.R.X0))/t.scale >= n.W-n.SpinArrowWidth() {
					res.Cursor = CursorHand
				}
			}
			return
		case uispec.Button, uispec.CheckBox, uispec.Slider, uispec.RadioButton, uispec.OptionButton, uispec.TabContainer:
			if n.Enabled() {
				res.Cursor = CursorHand
			}
			return
		}
	}
}

// Tooltip returns the tooltip to show: the text and the device position of the
// pointer. It appears after the pointer has rested on a node with a tooltip.
func (t *Tree) Tooltip(now float64) (text string, x, y float64, ok bool) {
	s := &t.in
	if s.prevDown || now-s.moveAt < tooltipDelay {
		return "", 0, 0, false
	}
	for _, c := range s.chain {
		for p := c; p != nil; p = p.Parent {
			if p.P.Tooltip != "" {
				return p.P.Tooltip, s.lastX, s.lastY, true
			}
		}
	}
	return "", 0, 0, false
}

// ---- popups ----

// OpenPopup shows a popup and, for a modal one, moves the focus into it.
func (t *Tree) OpenPopup(p *Node) {
	if p.Kind == uispec.Menu {
		t.OpenMenuAt(p, t.in.lastX, t.in.lastY)
		return
	}
	if (p.Kind != uispec.Popup && p.Kind != uispec.Dialog) || !p.P.Hidden {
		return
	}
	t.in.restore[p] = t.in.focus
	p.P.Hidden = false
	p.Touch()
	t.gen++
	t.Layout()
	if f := t.firstFocusable(p); f != nil {
		t.SetFocus(f)
	} else if p.P.Modal {
		t.SetFocus(nil)
	}
}

// ClosePopup hides a popup and gives the focus back (to a node that is still in
// the tree and can take it). byUser makes an EvClose.
func (t *Tree) ClosePopup(p *Node, byUser bool) {
	if !p.Kind.Floating() || p.P.Hidden {
		return
	}
	p.P.Hidden = true
	p.Touch()
	if byUser {
		t.emit(p, EvClose, 0)
	}
	old := t.in.restore[p]
	delete(t.in.restore, p)
	if f := t.in.focus; f != nil && f != old && insideOf(f, p) {
		if old != nil && t.canFocus(old) {
			t.SetFocus(old)
		} else {
			t.SetFocus(nil)
		}
	}
}

// SetHidden shows or hides a node; popups go through OpenPopup and ClosePopup.
func (t *Tree) SetHidden(n *Node, hidden bool) {
	if n.P.Hidden == hidden {
		return
	}
	t.gen++
	if n.Kind.Floating() {
		if hidden {
			t.ClosePopup(n, false)
		} else {
			t.OpenPopup(n)
		}
		return
	}
	n.P.Hidden = hidden
	n.Touch()
}

func insideOf(n, anc *Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p == anc {
			return true
		}
	}
	return false
}

// modalPopup returns the topmost visible modal popup, or nil.
func (t *Tree) modalPopup() *Node {
	for ri := len(t.Roots) - 1; ri >= 0; ri-- {
		root := t.Roots[ri]
		if root.P.Hidden {
			continue
		}
		for ci := len(root.Kids) - 1; ci >= 0; ci-- {
			if p := root.Kids[ci]; p.Kind.Floating() && !p.P.Hidden && p.P.Modal {
				return p
			}
		}
	}
	return nil
}

// topPopup returns the topmost visible popup.
func (t *Tree) topPopup() *Node {
	for ri := len(t.Roots) - 1; ri >= 0; ri-- {
		root := t.Roots[ri]
		if root.P.Hidden {
			continue
		}
		for ci := len(root.Kids) - 1; ci >= 0; ci-- {
			if p := root.Kids[ci]; p.Kind.Floating() && !p.P.Hidden {
				return p
			}
		}
	}
	return nil
}
