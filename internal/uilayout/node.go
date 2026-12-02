// Package uilayout is the retained UI tree of ViDe2D (docs/ui.md): nodes,
// the measure and arrange passes, hit testing, focus navigation, widget
// behavior (buttons, sliders, text editing, lists, popups) and the events they
// produce. It is pure Go: no window, no drawing, no fonts of its own (text is
// measured through the Env), so all of it runs and is tested headless.
//
// Units. Layout runs in logical pixels (float64); a Tree has a Scale of device
// pixels per logical pixel, and every node gets an integer device rectangle
// computed at the end from the rounded edges, so neighbors never leave gaps.
// Mouse positions given to Update are device pixels.
package uilayout

import (
	"math"
	"runtime/debug"

	"github.com/mefoxdev/vide-formats/uispec"
)

// Face measures text in logical pixels.
type Face interface {
	LineHeight() float64
	Ascent() float64
	Width(s string) float64
}

// Style is what layout needs to know about the look of a node.
type Style struct {
	Face Face
	// Pad is the padding of the node's box: left, top, right, bottom. For a
	// Button, Label-like and input nodes it surrounds the content; for a Panel
	// and a Popup it is the inset of the children; for a CheckBox the left
	// value is the room of the indicator and the gap.
	Pad [4]float64
	// Pad2 is the padding of the secondary box: a tab of a TabContainer, an item
	// of a Menu.
	Pad2 [4]float64
	// Thick is the border width of the normal box in logical pixels (the thickness
	// of a Separator line).
	Thick float64
}

// Env is what the tree needs from its surroundings.
type Env interface {
	// Style resolves the style of a node (theme, variant, font, size).
	Style(n *Node) Style
	// ImageSize returns the natural size of an image in logical pixels.
	ImageSize(path string) (w, h float64, ok bool)
}

// Rect is a rectangle in device pixels: X1 and Y1 are exclusive.
type Rect struct{ X0, Y0, X1, Y1 int }

// W and H are the size of the rectangle.
func (r Rect) W() int { return r.X1 - r.X0 }
func (r Rect) H() int { return r.Y1 - r.Y0 }

// Contains reports whether the point is inside the rectangle.
func (r Rect) Contains(x, y float64) bool {
	return x >= float64(r.X0) && x < float64(r.X1) && y >= float64(r.Y0) && y < float64(r.Y1)
}

// Empty reports whether the rectangle has no area.
func (r Rect) Empty() bool { return r.X1 <= r.X0 || r.Y1 <= r.Y0 }

// Intersect returns the common part of two rectangles.
func (r Rect) Intersect(o Rect) Rect {
	r.X0, r.Y0 = max(r.X0, o.X0), max(r.Y0, o.Y0)
	r.X1, r.Y1 = min(r.X1, o.X1), min(r.Y1, o.Y1)
	if r.Empty() {
		return Rect{}
	}
	return r
}

// Item is one entry of an ItemList.
type Item struct {
	Title, Sub, Icon string
	// Menu entries only:
	Sep, Check, Checked, Disabled bool
}

// Node is one node of the UI tree.
type Node struct {
	ID   int
	Kind uispec.Kind
	Name string
	// P are the live properties: scripts and widgets change them. After
	// changing a field that affects size, call Touch.
	P uispec.Props
	// Data is for the owner of the tree (the runtime keeps its entity here).
	Data any

	Parent *Node
	Kids   []*Node

	// Layout results. X, Y, W, H are logical pixels in window coordinates;
	// R is the same rectangle in device pixels.
	X, Y, W, H float64
	R          Rect
	// ContentW and ContentH are the size of the content of a Scroll or ItemList.
	ContentW, ContentH float64
	ScrollX, ScrollY   float64

	// Interaction state (read-only for outsiders).
	Hover, Pressed bool
	Items          []Item // ItemList
	Selected       int    // ItemList: index of the selected item, -1 none
	Caret, Anchor  int    // TextInput: caret and selection anchor, in characters
	textScroll     float64
	hoverItem      int

	// Widget state of the version 8 kinds.
	off      bool   // an inactive page of a TabContainer
	owner    *Node  // an internal node: its events belong to the owner
	role     string // internal nodes: "ok", "cancel", "list", "title"
	anchorTo *Node  // a floating node placed under this node (drop-down)
	dd       *Node  // OptionButton: the drop-down popup
	divider  Rect   // HSplit, VSplit: the divider, device pixels
	menuAt   [2]float64
	area     areaState

	tree         *Tree
	minW, minH   float64
	minOK        bool
	st           Style
	stOK         bool
	wrapW        float64 // width a wrapping text was last laid out at
	placed       bool
	valueDragOff float64
}

// Tree is a set of UI trees (one per Canvas) laid out in one window.
type Tree struct {
	Env   Env
	Roots []*Node
	// Events produced by Update and by the setters; the owner drains them with
	// TakeEvents.
	events []Event

	scale      float64
	winW, winH int
	dirty      bool
	nextID     int
	relayout   bool
	gen        uint64 // changes whenever layout, scroll or visibility may have changed

	// Layouts counts full layout runs (tests use it to check that an unchanged
	// UI costs nothing).
	Layouts int

	// OnPanic, if set, is told about a panic caught inside Layout or Update (a
	// crafted font or theme can provoke one in the text shaper): where is "layout"
	// or "update", stack is the goroutine stack at the panic. The tree survives: the
	// layout is retried with a growing delay, an Update returns an empty result.
	OnPanic func(where string, v any, stack []byte)
	fails   int // consecutive failed layouts
	backoff int // Layout calls to skip before the next retry

	in inputState
}

// NewTree returns an empty tree for the window of the given size in device
// pixels and scale (device pixels per logical pixel).
func NewTree(env Env, winW, winH int, scale float64) *Tree {
	t := &Tree{Env: env, dirty: true}
	t.SetWindow(winW, winH, scale)
	t.in.init()
	return t
}

// MaxScale bounds the UI scale.
const MaxScale = 8

// SetWindow sets the window size in device pixels and the scale. A change
// makes the next Layout recompute everything.
func (t *Tree) SetWindow(winW, winH int, scale float64) {
	if math.IsNaN(scale) || scale < 0.25 {
		scale = 1
	}
	scale = math.Min(scale, MaxScale)
	winW, winH = max(winW, 1), max(winH, 1)
	if winW == t.winW && winH == t.winH && scale == t.scale {
		return
	}
	scaleChanged := scale != t.scale
	t.winW, t.winH, t.scale = winW, winH, scale
	t.gen++
	if scaleChanged {
		t.InvalidateStyles()
	}
	t.dirty = true
}

// Window returns the window size in device pixels and the scale.
func (t *Tree) Window() (w, h int, scale float64) { return t.winW, t.winH, t.scale }

// LogicalSize is the window size in logical pixels.
func (t *Tree) LogicalSize() (w, h float64) {
	return float64(t.winW) / t.scale, float64(t.winH) / t.scale
}

// InvalidateStyles drops every cached style and size (theme, font or scale
// change); the next Layout recomputes them.
func (t *Tree) InvalidateStyles() {
	for _, r := range t.Roots {
		walk(r, func(n *Node) { n.stOK, n.minOK = false, false })
	}
	t.dirty = true
	t.gen++
}

func walk(n *Node, fn func(*Node)) {
	fn(n)
	for _, c := range n.Kids {
		walk(c, fn)
	}
}

// Walk visits n and its descendants, parents first, in tree order.
func (n *Node) Walk(fn func(*Node)) { walk(n, fn) }

// NewNode creates a detached node of kind k with the defaults of the kind.
func (t *Tree) NewNode(k uispec.Kind, name string) *Node {
	t.nextID++
	n := &Node{ID: t.nextID, Kind: k, Name: name, P: uispec.Defaults(k), tree: t, Selected: -1, hoverItem: -1}
	if k == uispec.ItemList {
		n.Selected = -1
	}
	if k == uispec.Dialog {
		t.buildDialog(n)
	}
	return n
}

// Add makes n the last child of parent (a root if parent is nil).
func (t *Tree) Add(parent, n *Node) {
	n.tree = t
	n.Parent = parent
	if parent == nil {
		t.Roots = append(t.Roots, n)
	} else if parent.Kind == uispec.Dialog && n.owner == nil && len(parent.Kids) > 0 {
		// the content of a dialog goes between its title and its buttons
		last := len(parent.Kids) - 1
		parent.Kids = append(parent.Kids, nil)
		copy(parent.Kids[last+1:], parent.Kids[last:])
		parent.Kids[last] = n
	} else {
		parent.Kids = append(parent.Kids, n)
	}
	n.Touch()
}

// Remove detaches n (with its subtree) from the tree.
func (t *Tree) Remove(n *Node) {
	n.Walk(func(x *Node) {
		if x.dd != nil {
			dd := x.dd
			x.dd = nil
			t.Remove(dd)
		}
	})
	if n.Parent != nil {
		p := n.Parent
		for i, c := range p.Kids {
			if c == n {
				p.Kids = append(p.Kids[:i], p.Kids[i+1:]...)
				break
			}
		}
		p.Touch()
		n.Parent = nil
	} else {
		for i, c := range t.Roots {
			if c == n {
				t.Roots = append(t.Roots[:i], t.Roots[i+1:]...)
				break
			}
		}
		t.dirty = true
	}
	t.gen++
	t.forgetState(n)
}

// Touch tells the tree that something that affects the size of n changed: n
// and its ancestors are measured again and the next Layout runs.
func (n *Node) Touch() {
	for p := n; p != nil; p = p.Parent {
		p.minOK = false
	}
	if n.tree != nil {
		n.tree.dirty = true
		n.tree.gen++
	}
}

// TouchStyle is Touch plus a new style lookup (variant, font or size changed).
func (n *Node) TouchStyle() {
	n.stOK = false
	n.Touch()
}

// Dirty reports whether the next Layout will do work.
func (t *Tree) Dirty() bool { return t.dirty }

// IsHidden reports whether the node itself is hidden: switched off, or an
// inactive page of a TabContainer.
func (n *Node) IsHidden() bool { return n.P.Hidden || n.off }

// Visible reports whether the node and all its ancestors are visible.
func (n *Node) Visible() bool {
	for p := n; p != nil; p = p.Parent {
		if p.IsHidden() {
			return false
		}
	}
	return true
}

func (n *Node) style() Style {
	if !n.stOK {
		n.st = n.tree.Env.Style(n)
		n.stOK = true
	}
	return n.st
}

// Style returns the resolved style of the node (valid after Layout).
func (n *Node) Style() Style { return n.style() }

// Enabled reports whether the node and its ancestors are not disabled.
func (n *Node) Enabled() bool {
	for p := n; p != nil; p = p.Parent {
		if p.P.Disabled {
			return false
		}
	}
	return true
}

// Find returns the first node named name below the roots, or nil.
func (t *Tree) Find(name string) *Node {
	var found *Node
	for _, r := range t.Roots {
		walk(r, func(n *Node) {
			if found == nil && n.Name == name && n.owner == nil {
				found = n
			}
		})
	}
	return found
}

// Canvas returns the root node n belongs to.
func (n *Node) Canvas() *Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

// Round converts a logical coordinate to a device pixel. Halves round away
// from zero, on every platform.
func Round(v, scale float64) int {
	return int(math.Round(float64(v * scale)))
}

func (t *Tree) reportPanic(where string, v any) {
	if t.OnPanic != nil {
		t.OnPanic(where, v, debug.Stack())
	}
}
