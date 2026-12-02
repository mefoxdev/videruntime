package uilayout

import (
	"math"

	"github.com/mefoxdev/vide-formats/uispec"
)

// ListGeom is the geometry of an ItemList in logical pixels.
type ListGeom struct {
	Cols, Rows        int
	ItemW, ItemH      float64
	HSep, VSep        float64
	InnerX, InnerY    float64 // top-left of the content area (before scrolling)
	InnerW, InnerH    float64
	PadTop, PadBottom float64
}

// Geom computes the geometry of the list from its rectangle and items.
func (n *Node) Geom() ListGeom {
	pad := n.style().Pad
	g := ListGeom{ItemH: math.Max(n.P.ItemH, 1), HSep: n.P.HSep, VSep: n.P.VSep, PadTop: pad[1], PadBottom: pad[3]}
	g.InnerX, g.InnerY = n.X+pad[0], n.Y+pad[1]
	g.InnerW, g.InnerH = math.Max(n.W-pad[0]-pad[2], 0), math.Max(n.H-pad[1]-pad[3], 0)
	g.Cols = max(n.P.Columns, 1)
	if n.P.ItemW > 0 {
		g.Cols = max(1, int(math.Floor((g.InnerW+g.HSep)/(n.P.ItemW+g.HSep))))
	}
	g.Cols = min(g.Cols, uispec.MaxColumns)
	g.ItemW = math.Max((g.InnerW-float64(g.Cols-1)*g.HSep)/float64(g.Cols), 1)
	g.Rows = (len(n.Items) + g.Cols - 1) / g.Cols
	return g
}

// ContentHeight is the height of all rows plus the padding.
func (g ListGeom) ContentHeight() float64 {
	if g.Rows == 0 {
		return g.PadTop + g.PadBottom
	}
	return g.PadTop + float64(g.Rows)*g.ItemH + float64(g.Rows-1)*g.VSep + g.PadBottom
}

// Window returns the range of item indices [from, to) that intersect the view
// when the list is scrolled by scroll: only those items need a node, a
// layout or a draw call. Rows partly visible count.
func (g ListGeom) Window(scroll float64, n int) (from, to int) {
	if n <= 0 || g.Rows == 0 {
		return 0, 0
	}
	stride := g.ItemH + g.VSep
	r0 := int(math.Floor(math.Max(scroll-g.PadTop, 0) / stride))
	r1 := int(math.Ceil((scroll-g.PadTop+math.Min(g.InnerH, 1e9))/stride)) + 0
	r0 = min(max(r0, 0), g.Rows-1)
	r1 = min(max(r1, r0+1), g.Rows)
	return r0 * g.Cols, min(n, r1*g.Cols)
}

// ItemRect returns the logical rectangle of item i in window coordinates, with
// the scroll applied.
func (n *Node) ItemRect(g ListGeom, i int) (x, y, w, h float64) {
	r, c := i/g.Cols, i%g.Cols
	x = g.InnerX + float64(c)*(g.ItemW+g.HSep) - n.ScrollX
	y = g.InnerY + float64(r)*(g.ItemH+g.VSep) - n.ScrollY
	return x, y, g.ItemW, g.ItemH
}

// ItemAt returns the index of the item at the device point, or -1.
func (n *Node) ItemAt(px, py float64) int {
	s := n.tree.scale
	lx, ly := px/s, py/s
	g := n.Geom()
	if lx < g.InnerX || lx >= g.InnerX+g.InnerW || ly < n.Y || ly >= n.Y+n.H {
		return -1
	}
	col := int(math.Floor((lx - g.InnerX) / (g.ItemW + g.HSep)))
	rel := lx - g.InnerX - float64(col)*(g.ItemW+g.HSep)
	if col < 0 || col >= g.Cols || rel > g.ItemW {
		return -1
	}
	stride := g.ItemH + g.VSep
	y := ly - g.InnerY + n.ScrollY
	if y < 0 {
		return -1
	}
	row := int(math.Floor(y / stride))
	if y-float64(row)*stride > g.ItemH {
		return -1
	}
	i := row*g.Cols + col
	if i < 0 || i >= len(n.Items) {
		return -1
	}
	return i
}

func (t *Tree) arrangeList(n *Node) {
	g := n.Geom()
	n.ContentW, n.ContentH = n.W, g.ContentHeight()
	n.ScrollX = 0
	n.ScrollY = clampScroll(n.ScrollY, n.ContentH-n.H)
}

// SetItems replaces the items of a list. The selection is kept if it is still
// in range, otherwise cleared. At most uispec.MaxRuntimeList items are kept.
func (n *Node) SetItems(items []Item) {
	if len(items) > uispec.MaxRuntimeList {
		items = items[:uispec.MaxRuntimeList]
	}
	n.Items = items
	if n.Selected >= len(items) {
		n.Selected = -1
	}
	n.hoverItem = -1
	n.Touch()
}

// ScrollToItem scrolls the list so that item i is fully visible.
func (t *Tree) ScrollToItem(n *Node, i int) {
	if n.Kind != uispec.ItemList || i < 0 || i >= len(n.Items) {
		return
	}
	t.Layout()
	g := n.Geom()
	top := g.PadTop + float64(i/g.Cols)*(g.ItemH+g.VSep)
	bottom := top + g.ItemH
	view := n.H - g.PadBottom
	switch {
	case top < n.ScrollY+g.PadTop:
		t.SetScroll(n, 0, top-g.PadTop)
	case bottom > n.ScrollY+view:
		t.SetScroll(n, 0, bottom-view)
	}
}

// Select selects item i (-1 clears), scrolling it into view. It reports
// whether the selection changed; it makes no event (the callers do).
func (t *Tree) Select(n *Node, i int) bool {
	if i < -1 || i >= len(n.Items) {
		i = -1
	}
	if n.Selected == i {
		return false
	}
	n.Selected = i
	t.ScrollToItem(n, i)
	return true
}
