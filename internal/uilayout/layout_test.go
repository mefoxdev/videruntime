package uilayout

import (
	"math"
	"testing"

	"github.com/mefoxdev/vide-formats/uispec"
)

// mono: 10 wide characters, 20 high lines, baseline at 16.
type mono struct{}

func (mono) LineHeight() float64 { return 20 }
func (mono) Ascent() float64     { return 16 }
func (mono) Width(s string) float64 {
	n := 0
	for range s {
		n++
	}
	return float64(10 * n)
}

type fakeEnv struct {
	pad    map[uispec.Kind][4]float64
	pad2   map[uispec.Kind][4]float64
	thick  map[uispec.Kind]float64
	images map[string][2]float64
}

func (e *fakeEnv) Style(n *Node) Style {
	return Style{Face: mono{}, Pad: e.pad[n.Kind], Pad2: e.pad2[n.Kind], Thick: e.thick[n.Kind]}
}
func (e *fakeEnv) ImageSize(p string) (float64, float64, bool) {
	s, ok := e.images[p]
	return s[0], s[1], ok
}

func newEnv() *fakeEnv {
	return &fakeEnv{pad: map[uispec.Kind][4]float64{}, pad2: map[uispec.Kind][4]float64{}, thick: map[uispec.Kind]float64{}, images: map[string][2]float64{}}
}

func newTree(w, h int, scale float64) (*Tree, *Node) {
	t := NewTree(newEnv(), w, h, scale)
	cv := t.NewNode(uispec.Canvas, "UI")
	t.Add(nil, cv)
	return t, cv
}

func add(t *Tree, parent *Node, k uispec.Kind, name string, f func(p *uispec.Props)) *Node {
	n := t.NewNode(k, name)
	if f != nil {
		f(&n.P)
	}
	t.Add(parent, n)
	return n
}

type box struct{ x, y, w, h float64 }

func (n *Node) box() box { return box{n.X, n.Y, n.W, n.H} }

func eq(t *testing.T, what string, got, want box) {
	t.Helper()
	const eps = 1e-9
	if math.Abs(got.x-want.x) > eps || math.Abs(got.y-want.y) > eps || math.Abs(got.w-want.w) > eps || math.Abs(got.h-want.h) > eps {
		t.Errorf("%s: got %+v, want %+v", what, got, want)
	}
}

func spacer(t *Tree, parent *Node, name string, w, h float64, f func(p *uispec.Props)) *Node {
	return add(t, parent, uispec.Spacer, name, func(p *uispec.Props) {
		p.MinW, p.MinH = w, h
		if f != nil {
			f(p)
		}
	})
}

func TestAnchors(t *testing.T) {
	tr, cv := newTree(800, 600, 1)
	full := spacer(tr, cv, "full", 0, 0, func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	inset := spacer(tr, cv, "inset", 0, 0, func(p *uispec.Props) {
		p.Anchors = [4]float64{0, 0, 1, 1}
		p.Offsets = [4]float64{10, 20, -30, -40}
	})
	corner := spacer(tr, cv, "br", 0, 0, func(p *uispec.Props) {
		p.Anchors = [4]float64{1, 1, 1, 1}
		p.Offsets = [4]float64{-100, -50, 0, 0} // size comes from the min size below
		p.MinW, p.MinH = 100, 50
	})
	center := spacer(tr, cv, "c", 0, 0, func(p *uispec.Props) {
		p.Anchors = [4]float64{.5, .5, .5, .5}
		p.Offsets = [4]float64{-50, -25, 50, 25}
	})
	half := spacer(tr, cv, "half", 0, 0, func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, .5, 1} })
	tr.Layout()
	eq(t, "full", full.box(), box{0, 0, 800, 600})
	eq(t, "inset", inset.box(), box{10, 20, 760, 540})
	eq(t, "corner", corner.box(), box{700, 550, 100, 50})
	eq(t, "center", center.box(), box{350, 275, 100, 50})
	eq(t, "half", half.box(), box{0, 0, 400, 600})

	// resizing keeps the relations
	tr.SetWindow(1000, 400, 1)
	tr.Layout()
	eq(t, "full after resize", full.box(), box{0, 0, 1000, 400})
	eq(t, "inset after resize", inset.box(), box{10, 20, 960, 340})
	eq(t, "corner after resize", corner.box(), box{900, 350, 100, 50})
	eq(t, "center after resize", center.box(), box{450, 175, 100, 50})
	eq(t, "half after resize", half.box(), box{0, 0, 500, 400})
}

func TestMinSizeEnforcedInAnchors(t *testing.T) {
	tr, cv := newTree(200, 100, 1)
	// a node anchored to the center that is smaller than its minimum grows around the center
	n := spacer(tr, cv, "n", 60, 40, func(p *uispec.Props) { p.Anchors = [4]float64{.5, .5, .5, .5} })
	tr.Layout()
	eq(t, "grown", n.box(), box{70, 30, 60, 40})
}

func TestHBoxFlags(t *testing.T) {
	tr, cv := newTree(400, 100, 1)
	h := add(tr, cv, uispec.HBox, "h", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.HSep = 10 })
	a := spacer(tr, h, "a", 50, 20, nil)
	b := spacer(tr, h, "b", 30, 20, func(p *uispec.Props) { p.HExpand = true })
	c := spacer(tr, h, "c", 30, 20, func(p *uispec.Props) { p.HExpand, p.Stretch = true, 3 })
	d := spacer(tr, h, "d", 40, 20, func(p *uispec.Props) { p.VAlign = uispec.AlignCenter })
	e := spacer(tr, h, "e", 40, 20, func(p *uispec.Props) { p.VAlign = uispec.AlignEnd })
	tr.Layout()
	// used = 50+30+30+40+40 = 190, gaps 4*10 = 40, free = 400-230 = 170, shared 1:3
	eq(t, "a", a.box(), box{0, 0, 50, 100})
	eq(t, "b", b.box(), box{60, 0, 30 + 42.5, 100})
	eq(t, "c", c.box(), box{60 + 72.5 + 10, 0, 30 + 127.5, 100})
	eq(t, "d", d.box(), box{60 + 72.5 + 10 + 157.5 + 10, 40, 40, 20})
	eq(t, "e", e.box(), box{60 + 72.5 + 10 + 157.5 + 10 + 40 + 10, 80, 40, 20})
	if w, _ := tr.MinSize(h); w != 190+40 {
		t.Errorf("hbox min width %v", w)
	}
}

func TestVBoxNoExpandLeavesSpace(t *testing.T) {
	tr, cv := newTree(100, 300, 1)
	v := add(tr, cv, uispec.VBox, "v", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.VSep = 5 })
	a := spacer(tr, v, "a", 10, 40, func(p *uispec.Props) { p.HAlign = uispec.AlignBegin })
	b := spacer(tr, v, "b", 10, 40, func(p *uispec.Props) { p.HAlign = uispec.AlignCenter })
	c := spacer(tr, v, "c", 10, 40, func(p *uispec.Props) { p.HAlign = uispec.AlignEnd })
	hid := spacer(tr, v, "hidden", 10, 999, func(p *uispec.Props) { p.Hidden = true })
	tr.Layout()
	eq(t, "a", a.box(), box{0, 0, 10, 40})
	eq(t, "b", b.box(), box{45, 45, 10, 40})
	eq(t, "c", c.box(), box{90, 90, 10, 40})
	if hid.placed {
		t.Error("hidden node was placed")
	}
	if _, h := tr.MinSize(v); h != 130 {
		t.Errorf("vbox min height %v (hidden children take no room)", h)
	}
}

func TestOverflowDoesNotShrinkBelowMin(t *testing.T) {
	tr, cv := newTree(100, 100, 1)
	h := add(tr, cv, uispec.HBox, "h", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.HSep = 0 })
	a := spacer(tr, h, "a", 80, 10, func(p *uispec.Props) { p.HExpand = true })
	b := spacer(tr, h, "b", 80, 10, func(p *uispec.Props) { p.HExpand = true })
	tr.Layout()
	eq(t, "a", a.box(), box{0, 0, 80, 100})
	eq(t, "b", b.box(), box{80, 0, 80, 100})
}

func TestGrid(t *testing.T) {
	tr, cv := newTree(300, 300, 1)
	g := add(tr, cv, uispec.Grid, "g", func(p *uispec.Props) {
		p.Anchors = [4]float64{0, 0, 1, 1}
		p.Columns, p.HSep, p.VSep = 3, 4, 6
	})
	var cells []*Node
	for i, sz := range [][2]float64{{20, 10}, {40, 10}, {20, 30}, {30, 10}, {10, 10}, {10, 10}, {25, 12}} {
		i := i
		cells = append(cells, spacer(tr, g, "c", sz[0], sz[1], func(p *uispec.Props) {
			if i == 1 {
				p.HExpand = true // column 1 expands
			}
			if i == 6 {
				p.VExpand = true // row 2 expands
			}
		}))
	}
	tr.Layout()
	// columns: col0 = max(20,30,25)=30, col1 = max(40,10)=40 (+expand), col2 = max(20,10)=20
	// free width = 300 - (30+40+20) - 8 = 202 goes to column 1 -> 242
	// rows: r0 = max(10,10,30)=30, r1 = max(30...)=... recompute below
	eq(t, "c0", cells[0].box(), box{0, 0, 30, 30})
	eq(t, "c1", cells[1].box(), box{34, 0, 242, 30})
	eq(t, "c2", cells[2].box(), box{34 + 242 + 4, 0, 20, 30})
	eq(t, "c3", cells[3].box(), box{0, 36, 30, 10})
	// row 2 holds one cell with VExpand: it takes the free height
	r2y := 36.0 + 10 + 6
	free := 300 - (30 + 10 + 12) - 12.0
	eq(t, "c6", cells[6].box(), box{0, r2y, 30, 12 + free})
}

func TestMarginAndCenter(t *testing.T) {
	tr, cv := newTree(200, 100, 1)
	m := add(tr, cv, uispec.Margin, "m", func(p *uispec.Props) {
		p.Anchors = [4]float64{0, 0, 1, 1}
		p.Margin = [4]float64{10, 5, 20, 15}
	})
	in := spacer(tr, m, "in", 10, 10, nil)
	tr.Layout()
	eq(t, "margin child", in.box(), box{10, 5, 170, 80})

	tr2, cv2 := newTree(200, 100, 1)
	c := add(tr2, cv2, uispec.Center, "c", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	x := spacer(tr2, c, "x", 40, 20, nil)
	tr2.Layout()
	eq(t, "centered", x.box(), box{80, 40, 40, 20})
	x.P.HExpand = true
	x.Touch()
	tr2.Layout()
	eq(t, "centered, expand fills the axis", x.box(), box{0, 40, 200, 20})
}

func TestScroll(t *testing.T) {
	tr, cv := newTree(200, 100, 1)
	s := add(tr, cv, uispec.Scroll, "s", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	v := add(tr, s, uispec.VBox, "v", func(p *uispec.Props) { p.VSep = 0 })
	var rows []*Node
	for i := 0; i < 10; i++ {
		rows = append(rows, spacer(tr, v, "r", 10, 30, nil))
	}
	tr.Layout()
	if s.ContentH != 300 || s.ContentW != 200 {
		t.Fatalf("content %vx%v", s.ContentW, s.ContentH)
	}
	eq(t, "row 0", rows[0].box(), box{0, 0, 200, 30})
	if !tr.SetScroll(s, 0, 50) {
		t.Fatal("no scroll")
	}
	eq(t, "row 0 scrolled", rows[0].box(), box{0, -50, 200, 30})
	eq(t, "row 9 scrolled", rows[9].box(), box{0, 220, 200, 30})
	// clamp: at most content - view = 200
	tr.SetScroll(s, 0, 9999)
	if s.ScrollY != 200 {
		t.Fatalf("clamped to %v", s.ScrollY)
	}
	tr.SetScroll(s, 0, -5)
	if s.ScrollY != 0 {
		t.Fatalf("clamped low to %v", s.ScrollY)
	}
	// shrinking the content clamps the position
	tr.SetScroll(s, 0, 200)
	for _, r := range rows[5:] {
		r.P.Hidden = true
	}
	v.Touch()
	tr.Layout()
	if s.ScrollY != 50 {
		t.Fatalf("scroll after content shrank: %v", s.ScrollY)
	}
	// NaN does not poison the position
	tr.SetScroll(s, math.NaN(), math.NaN())
	if math.IsNaN(s.ScrollY) || math.IsNaN(s.ScrollX) {
		t.Fatal("NaN scroll")
	}
}

func TestScrollHorizontal(t *testing.T) {
	tr, cv := newTree(100, 100, 1)
	s := add(tr, cv, uispec.Scroll, "s", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.ScrollH, p.ScrollV = true, false })
	h := add(tr, s, uispec.HBox, "h", func(p *uispec.Props) { p.HSep = 0 })
	spacer(tr, h, "a", 150, 10, nil)
	spacer(tr, h, "b", 150, 10, nil)
	tr.Layout()
	if s.ContentW != 300 || s.ContentH != 100 {
		t.Fatalf("content %vx%v", s.ContentW, s.ContentH)
	}
	tr.SetScroll(s, 1000, 1000)
	if s.ScrollX != 200 || s.ScrollY != 0 {
		t.Fatalf("scroll %v,%v", s.ScrollX, s.ScrollY)
	}
}

func TestPanelPaddingAndMin(t *testing.T) {
	tr, cv := newTree(300, 200, 1)
	tr.Env.(*fakeEnv).pad[uispec.Panel] = [4]float64{10, 8, 10, 8}
	p := add(tr, cv, uispec.Panel, "p", func(p *uispec.Props) {
		p.Anchors = [4]float64{0, 0, 0, 0}
		p.HAlign, p.VAlign = uispec.AlignBegin, uispec.AlignBegin
	})
	in := spacer(tr, p, "in", 50, 30, func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	tr.Layout()
	// the panel is as large as its content needs: 50 + 20, 30 + 16
	eq(t, "panel", p.box(), box{0, 0, 70, 46})
	eq(t, "child inside the padding", in.box(), box{10, 8, 50, 30})
}

func TestLabelMinAndWrap(t *testing.T) {
	tr, cv := newTree(200, 400, 1)
	v := add(tr, cv, uispec.VBox, "v", func(p *uispec.Props) {
		p.Anchors = [4]float64{0, 0, 0, 1}
		p.Offsets = [4]float64{0, 0, 100, 0}
		p.VSep = 0
	})
	one := add(tr, v, uispec.Label, "one", func(p *uispec.Props) { p.Text = "hello" })
	wrap := add(tr, v, uispec.Label, "wrap", func(p *uispec.Props) { p.Text = "aaa bbb ccc ddd eee"; p.Wrap = true })
	below := spacer(tr, v, "below", 1, 1, nil)
	tr.Layout()
	if w, h := tr.MinSize(one); w != 50 || h != 20 {
		t.Fatalf("one-line label min %vx%v", w, h)
	}
	// the box is 100 wide: "aaa bbb ccc" is 110 -> 2 words per line: 3 lines
	eq(t, "wrapping label height follows its width", wrap.box(), box{0, 20, 100, 60})
	eq(t, "node below is pushed down", below.box(), box{0, 80, 100, 1})
	// a wider box needs fewer lines
	v.P.Offsets[2] = 200
	v.Touch()
	tr.Layout()
	eq(t, "wider", wrap.box(), box{0, 20, 200, 20}) // 19 chars = 190 fit on one line
}

func TestButtonMinFromText(t *testing.T) {
	tr, cv := newTree(300, 100, 1)
	tr.Env.(*fakeEnv).pad[uispec.Button] = [4]float64{12, 6, 12, 6}
	b := add(tr, cv, uispec.Button, "b", func(p *uispec.Props) {
		p.Text = "OK"
		p.Anchors = [4]float64{0, 0, 0, 0}
		p.HAlign, p.VAlign = uispec.AlignBegin, uispec.AlignBegin
	})
	tr.Layout()
	eq(t, "button", b.box(), box{0, 0, 20 + 24, 20 + 12})
	b.P.Text = "A longer caption"
	b.Touch()
	tr.Layout()
	if b.W != 160+24 {
		t.Fatalf("width after the text changed: %v", b.W)
	}
}

func TestPopupCentered(t *testing.T) {
	tr, cv := newTree(400, 300, 1)
	tr.Env.(*fakeEnv).pad[uispec.Popup] = [4]float64{10, 10, 10, 10}
	p := add(tr, cv, uispec.Popup, "p", nil)
	spacer(tr, p, "x", 100, 60, nil)
	tr.Layout()
	if p.placed {
		t.Fatal("hidden popup was placed")
	}
	tr.OpenPopup(p)
	tr.Layout()
	eq(t, "popup", p.box(), box{140, 110, 120, 80})
	// larger than the window: it keeps a margin
	p.Kids[0].P.MinW = 5000
	p.Kids[0].Touch()
	tr.Layout()
	if p.W != 400-2*popupMargin {
		t.Fatalf("popup width %v", p.W)
	}
}

func TestDevicePixelRounding(t *testing.T) {
	// 3 equal columns in 100 logical px at scale 1.5 (150 device px): edges are rounded,
	// neighbors touch, the sum is exact
	tr, cv := newTree(150, 30, 1.5)
	h := add(tr, cv, uispec.HBox, "h", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.HSep = 0 })
	var cols []*Node
	for i := 0; i < 3; i++ {
		cols = append(cols, spacer(tr, h, "c", 0, 0, func(p *uispec.Props) { p.HExpand = true }))
	}
	tr.Layout()
	if cols[0].R.X0 != 0 || cols[2].R.X1 != 150 {
		t.Fatalf("outer edges %v %v", cols[0].R, cols[2].R)
	}
	for i := 0; i < 2; i++ {
		if cols[i].R.X1 != cols[i+1].R.X0 {
			t.Fatalf("gap between columns %d and %d: %v %v", i, i+1, cols[i].R, cols[i+1].R)
		}
	}
	tr2, cv2 := newTree(101, 101, 1.25)
	s := spacer(tr2, cv2, "s", 0, 0, func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 0, 0}; p.Offsets = [4]float64{1, 1, 11, 11} })
	tr2.Layout()
	// 1 * 1.25 = 1.25 -> 1; 11 * 1.25 = 13.75 -> 14
	if s.R != (Rect{1, 1, 14, 14}) {
		t.Fatalf("rect %v", s.R)
	}
	if Round(0.5, 1) != 1 || Round(-0.5, 1) != -1 || Round(2.5, 1) != 3 {
		t.Fatal("rounding must be half away from zero")
	}
}

func TestDirtyFlagsAndNoWork(t *testing.T) {
	tr, cv := newTree(200, 100, 1)
	add(tr, cv, uispec.Label, "l", nil)
	if !tr.Layout() || tr.Layouts != 1 {
		t.Fatal("first layout")
	}
	for i := 0; i < 100; i++ {
		if tr.Layout() {
			t.Fatal("unchanged UI was laid out again")
		}
	}
	tr.SetWindow(200, 100, 1) // same values: nothing
	if tr.Dirty() {
		t.Fatal("same window marked dirty")
	}
	tr.SetWindow(300, 100, 1)
	if !tr.Layout() {
		t.Fatal("resize did not lay out")
	}
	tr.SetWindow(300, 100, 2)
	if !tr.Layout() {
		t.Fatal("scale change did not lay out")
	}
	if tr.Layouts != 3 {
		t.Fatalf("layouts %d", tr.Layouts)
	}
}

func TestInsaneWindowAndScale(t *testing.T) {
	tr, cv := newTree(0, -5, 0)
	spacer(tr, cv, "s", 10, 10, nil)
	tr.Layout()
	w, h, s := tr.Window()
	if w < 1 || h < 1 || s != 1 {
		t.Fatalf("window %d %d %v", w, h, s)
	}
	tr.SetWindow(100, 100, math.NaN())
	tr.SetWindow(100, 100, 1e9)
	_, _, s = tr.Window()
	if s > MaxScale {
		t.Fatalf("scale %v", s)
	}
	tr.Layout()
}

func TestDeepTreeLayout(t *testing.T) {
	tr, cv := newTree(100, 100, 1)
	p := cv
	for i := 0; i < uispec.MaxDepth; i++ {
		p = add(tr, p, uispec.VBox, "d", func(pp *uispec.Props) { pp.Anchors = [4]float64{0, 0, 1, 1} })
	}
	spacer(tr, p, "leaf", 5, 5, nil)
	tr.Layout() // must not blow up or loop
}

func TestRemove(t *testing.T) {
	tr, cv := newTree(100, 100, 1)
	b := add(tr, cv, uispec.Button, "b", nil)
	tr.SetFocus(b) // not laid out yet: refused
	tr.Layout()
	if !tr.SetFocus(b) {
		t.Fatal("cannot focus a button")
	}
	tr.Remove(b)
	if tr.Focus() != nil {
		t.Fatal("focus kept a removed node")
	}
	tr.Layout()
}
