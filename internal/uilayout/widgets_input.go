package uilayout

import (
	"math"
	"strconv"
	"strings"

	"github.com/mefoxdev/vide-formats/uispec"
)

// Behavior of the version 8 kinds.

// scrolls reports whether the kind has a scroll position and a scroll bar.
func scrolls(n *Node) bool {
	return n.Kind == uispec.Scroll || n.Kind == uispec.ItemList || n.Kind == uispec.TextArea
}

// ---- groups: radio buttons and toggle buttons ----

func (t *Tree) groupPeers(n *Node) []*Node {
	var out []*Node
	member := func(x *Node) bool {
		if x == n || x.Kind != n.Kind && !(isToggle(x) && isToggle(n)) {
			return false
		}
		if n.P.Group != "" {
			return x.P.Group == n.P.Group
		}
		return n.Kind == uispec.RadioButton && x.Kind == uispec.RadioButton && x.Parent == n.Parent && x.P.Group == ""
	}
	walk(n.Canvas(), func(x *Node) {
		if (x.Kind == uispec.RadioButton || isToggle(x)) && member(x) {
			out = append(out, x)
		}
	})
	return out
}

func isToggle(n *Node) bool { return n.Kind == uispec.Button && n.P.Toggle }

func grouped(n *Node) bool {
	return n.Kind == uispec.RadioButton || (isToggle(n) && n.P.Group != "")
}

// exclusiveCheck checks n and unchecks the others of its group, with a
// changed event for each node whose state changed. It reports whether n changed.
func (t *Tree) exclusiveCheck(n *Node) bool {
	if n.P.Checked {
		return false
	}
	n.P.Checked = true
	for _, p := range t.groupPeers(n) {
		if p.P.Checked {
			p.P.Checked = false
			t.emit(p, EvChanged, 0)
		}
	}
	t.emit(n, EvChanged, 0)
	return true
}

// SetChecked sets the checked state from outside (a script) without events;
// checking a member of a group unchecks the others.
func (t *Tree) SetChecked(n *Node, v bool) {
	if v && grouped(n) {
		for _, p := range t.groupPeers(n) {
			p.P.Checked = false
		}
	}
	n.P.Checked = v
}

// ---- OptionButton ----

const dropdownRows = 8

func (t *Tree) ensureDropdown(n *Node) *Node {
	if n.dd != nil {
		return n.dd
	}
	root := n.Canvas()
	if root.Kind != uispec.Canvas {
		return nil
	}
	p := t.NewNode(uispec.Popup, "dropdown")
	p.owner, p.role, p.anchorTo = n, "popup", n
	p.P.Modal, p.P.Variant = false, "dropdown"
	l := t.NewNode(uispec.ItemList, "list")
	l.owner, l.role = n, "list"
	l.P.Variant, l.P.ItemH, l.P.VSep, l.P.HSep = "dropdown", 30, 2, 0
	t.Add(root, p)
	t.Add(p, l)
	n.dd = p
	return p
}

// OpenDropdown opens the list of an OptionButton.
func (t *Tree) OpenDropdown(n *Node) {
	if n.Kind != uispec.OptionButton || !n.Enabled() || len(n.Items) == 0 {
		return
	}
	p := t.ensureDropdown(n)
	if p == nil || !p.P.Hidden {
		return
	}
	l := p.Kids[0]
	l.Items = n.Items
	l.Selected = n.P.Selected - 1
	rows := min(len(n.Items), dropdownRows)
	l.P.MinH = float64(rows)*32 - 2
	l.P.MinW = math.Max(n.W-p.style().Pad[0]-p.style().Pad[2], 0) // as wide as the opener, popup padding included
	l.Touch()
	t.OpenPopup(p)
	t.Layout()
	t.ScrollToItem(l, l.Selected)
}

// CloseDropdown closes the list of an OptionButton.
func (t *Tree) CloseDropdown(n *Node) {
	if n.dd != nil {
		t.ClosePopup(n.dd, false)
	}
}

// DropdownOpen reports whether the list of an OptionButton is shown.
func (n *Node) DropdownOpen() bool { return n.dd != nil && !n.dd.P.Hidden }

func (t *Tree) pick(n *Node, idx int) {
	if idx >= 0 && idx < len(n.Items) && n.P.Selected != idx+1 {
		n.P.Selected = idx + 1
		t.emit(n, EvChanged, idx)
	}
	t.CloseDropdown(n)
}

// internalEvent handles the events of nodes that a widget made for itself and
// reports them: nothing of them reaches scripts except what the owner chooses to say.
func (t *Tree) internalEvent(n *Node, k EventKind, idx int) {
	o := n.owner
	switch o.Kind {
	case uispec.OptionButton:
		if n.role == "list" && k == EvActivate {
			t.pick(o, idx)
		}
	case uispec.Dialog:
		if k == EvClick {
			switch n.role {
			case "ok":
				t.emit(o, EvConfirm, 0)
				t.ClosePopup(o, true)
			case "cancel":
				t.ClosePopup(o, true)
			}
		}
	}
}

// ---- TabContainer ----

func (t *Tree) tabSelect(n *Node, i int) {
	if i < 0 || i >= len(n.Kids) || i == n.curTab() {
		return
	}
	n.P.Selected = i + 1
	n.Touch()
	t.emit(n, EvChanged, i)
}

// SetTab selects tab i (0-based) from outside, without an event.
func (t *Tree) SetTab(n *Node, i int) {
	if i >= 0 && i < len(n.Kids) {
		n.P.Selected = i + 1
		n.Touch()
	}
}

// ---- SpinBox ----

func (n *Node) spinStepSize() float64 {
	if n.P.Step > 0 {
		return n.P.Step
	}
	return (n.P.Max - n.P.Min) / 100
}

func (t *Tree) spinSet(n *Node, v float64) {
	v = n.P.Clamp(v)
	if v != n.P.Value {
		n.P.Value = v
		t.emit(n, EvChanged, 0)
	}
	if t.in.focus == n {
		t.spinBegin(n)
	}
}

func (t *Tree) spinStep(n *Node, dir, mult float64) {
	t.spinSet(n, n.P.Value+dir*mult*n.spinStepSize())
}

func (t *Tree) spinBegin(n *Node) {
	n.P.Text = n.FormatSpin()
	n.Caret = len([]rune(n.P.Text))
	n.Anchor = n.Caret
	n.textScroll = 0
	n.Touch()
}

func (t *Tree) spinCommit(n *Node) {
	if v, err := strconv.ParseFloat(strings.TrimSpace(n.P.Text), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		t.spinSet(n, v)
	}
	n.P.Text = ""
	n.Touch()
}

// SetSpin sets the value of a SpinBox from outside, without an event.
func (t *Tree) SetSpin(n *Node, v float64) {
	n.P.Value = n.P.Clamp(v)
	if t.in.focus == n {
		t.spinBegin(n)
	}
}

// SpinArrowWidth is the width of the arrow buttons of a SpinBox, logical pixels.
func (n *Node) SpinArrowWidth() float64 { return n.style().Face.LineHeight() * 1.4 }

// onFocusChange is called with the node that lost and the node that got the focus.
func (t *Tree) onFocusChange(old, now *Node) {
	if old != nil && old.Kind == uispec.SpinBox {
		t.spinCommit(old)
	}
	if now != nil && now.Kind == uispec.SpinBox {
		t.spinBegin(now)
	}
}

// ---- menus ----

// OpenMenuAt shows a menu with its top-left corner at the device point.
func (t *Tree) OpenMenuAt(m *Node, devX, devY float64) {
	if m.Kind != uispec.Menu {
		return
	}
	m.menuAt = [2]float64{devX / t.scale, devY / t.scale}
	m.hoverItem = -1
	if m.P.Hidden {
		m.P.Hidden = false
	}
	m.Touch()
	t.gen++
	t.Layout()
}

func (t *Tree) topMenu() *Node {
	var top *Node
	for _, r := range t.Roots {
		for _, c := range r.Kids {
			if c.Kind == uispec.Menu && !c.P.Hidden {
				top = c
			}
		}
	}
	return top
}

func (t *Tree) menuActivate(m *Node, i int) {
	if i < 0 || i >= len(m.Items) {
		return
	}
	it := &m.Items[i]
	if it.Sep || it.Disabled {
		return
	}
	if it.Check {
		it.Checked = !it.Checked
	}
	m.Selected = i
	t.emit(m, EvActivate, i)
	t.ClosePopup(m, false)
}

// menuKey handles a key for an open menu; it reports whether it was used.
func (t *Tree) menuKey(m *Node, k Key) bool {
	step := func(dir int) {
		i := m.hoverItem
		for n := 0; n < len(m.Items); n++ {
			i += dir
			if i < 0 {
				i = len(m.Items) - 1
			}
			if i >= len(m.Items) {
				i = 0
			}
			if !m.Items[i].Sep && !m.Items[i].Disabled {
				m.hoverItem = i
				return
			}
		}
	}
	switch k {
	case KeyDown:
		step(1)
	case KeyUp:
		step(-1)
	case KeyHome:
		m.hoverItem = -1
		step(1)
	case KeyEnd:
		m.hoverItem = len(m.Items)
		step(-1)
	case KeyEnter, KeySpace:
		t.menuActivate(m, m.hoverItem)
	default:
		return false
	}
	return true
}

// ---- splits ----

func (t *Tree) grabSplit(in *Input, chain []*Node) bool {
	for _, c := range chain {
		if (c.Kind == uispec.HSplit || c.Kind == uispec.VSplit) && c.DividerHit(in.MouseX, in.MouseY) {
			t.in.dragSplit = c
			return true
		}
	}
	return false
}

func (t *Tree) setSplit(n *Node, px, py float64) {
	s := t.scale
	var f float64
	if n.Kind == uispec.HSplit {
		total := n.W - n.P.HSep
		if total > 0 {
			f = ((px/s - n.X) - n.P.HSep/2) / total
		}
	} else {
		total := n.H - n.P.VSep
		if total > 0 {
			f = ((py/s - n.Y) - n.P.VSep/2) / total
		}
	}
	f = math.Min(math.Max(f, 0), 1)
	if f != n.P.Split {
		n.P.Split = f
		n.Touch()
	}
}

// ---- tab bars and spin boxes: pointer ----

func (t *Tree) pressTabs(n *Node, in *Input) {
	if i := n.TabAt(in.MouseX, in.MouseY); i >= 0 {
		t.tabSelect(n, i)
	}
}

// pressSpin handles a press on a SpinBox: the arrows step, the text edits.
func (t *Tree) pressSpin(n *Node, in *Input) {
	s := t.scale
	lx := (in.MouseX-float64(n.R.X0))/s - (n.W - n.SpinArrowWidth())
	if lx >= 0 {
		up := in.MouseY < float64(n.R.Y0+n.R.Y1)/2
		if up {
			t.spinStep(n, 1, 1)
		} else {
			t.spinStep(n, -1, 1)
		}
		t.in.dragText = nil
		return
	}
	t.in.dragText = n
	idx := t.textIndexAt(n, in.MouseX)
	if in.Shift {
		n.Caret = idx
	} else {
		n.Caret, n.Anchor = idx, idx
	}
	n.ensureCaret()
}

// ---- text areas: keys ----

// areaKey handles the keys that move by lines or insert a line feed. It
// returns (used, changed).
func (t *Tree) areaKey(n *Node, k Key, shift, ctrl bool) (bool, bool) {
	switch k {
	case KeyUp:
		return n.areaMove(-1, false, shift), false
	case KeyDown:
		return n.areaMove(1, false, shift), false
	case KeyPageUp:
		return n.areaMove(-1, true, shift), false
	case KeyPageDown:
		return n.areaMove(1, true, shift), false
	case KeyHome:
		n.areaHomeEnd(false, shift)
		return true, false
	case KeyEnd:
		n.areaHomeEnd(true, shift)
		return true, false
	case KeyEnter:
		if ctrl {
			return false, false // Ctrl+Enter submits
		}
		ch := t.editReplace(n, "\n")
		n.ensureCaret()
		return true, ch
	}
	return false, false
}

// Pointer returns the last pointer position in device pixels.
func (t *Tree) Pointer() (x, y float64) { return t.in.lastX, t.in.lastY }

// Anchor returns the drop-down popup of an OptionButton, or nil (for editors
// and tests that look inside).
func (n *Node) Dropdown() *Node { return n.dd }

// Scale is the device pixels per logical pixel.
func (t *Tree) Scale() float64 { return t.scale }

// DialogPart returns an internal node of a Dialog: "title", "ok" or "cancel"
// (nil for anything else), for tools that drive the UI.
func (n *Node) DialogPart(name string) *Node {
	title, _, cancel, ok := n.dialogParts()
	switch name {
	case "title":
		return title
	case "ok":
		return ok
	case "cancel":
		return cancel
	}
	return nil
}
