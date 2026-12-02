package uilayout

import (
	"math"
	"strconv"

	"github.com/mefoxdev/vide-formats/uispec"
)

// Layout of the version 8 kinds: dialogs, tabs, flow, aspect ratio, splits,
// menus and the line breaking of text areas.

// ---- Dialog ----

func (t *Tree) rawNode(k uispec.Kind, name string, owner *Node) *Node {
	n := t.NewNode(k, name)
	n.owner = owner
	n.Parent = owner
	n.tree = t
	return n
}

// buildDialog gives a Dialog its internal nodes: a title label first and a
// row with the Cancel and OK buttons last; the content goes between them.
func (t *Tree) buildDialog(d *Node) {
	title := t.rawNode(uispec.Label, "title", d)
	title.P.Variant, title.role = "dialogtitle", "title"
	row := t.rawNode(uispec.HBox, "buttons", d)
	row.P.HSep = 10
	gap := t.rawNode(uispec.Spacer, "gap", d)
	gap.P.HExpand = true
	cancel := t.rawNode(uispec.Button, "cancel", d)
	cancel.role = "cancel"
	ok := t.rawNode(uispec.Button, "ok", d)
	ok.P.Variant, ok.role = "primary", "ok"
	for _, c := range []*Node{gap, cancel, ok} {
		c.Parent = row
		row.Kids = append(row.Kids, c)
	}
	d.Kids = []*Node{title, row}
	d.P.VSep = 18
}

func (d *Node) dialogParts() (title, row, cancel, ok *Node) {
	if len(d.Kids) < 2 {
		return
	}
	title, row = d.Kids[0], d.Kids[len(d.Kids)-1]
	if len(row.Kids) == 3 {
		cancel, ok = row.Kids[1], row.Kids[2]
	}
	return
}

// syncDialog copies the title and the button captions into the internal nodes.
func (t *Tree) syncDialog(d *Node) {
	title, _, cancel, ok := d.dialogParts()
	if title == nil || ok == nil {
		return
	}
	set := func(n *Node, text string, hidden bool) {
		if n.P.Text != text || n.P.Hidden != hidden {
			n.P.Text, n.P.Hidden = text, hidden
			n.Touch()
		}
	}
	set(title, d.P.Text, d.P.Text == "")
	set(ok, d.P.OKText, d.P.OKText == "")
	set(cancel, d.P.CancelText, d.P.CancelText == "")
}

// ---- TabContainer ----

func (n *Node) curTab() int {
	if len(n.Kids) == 0 {
		return -1
	}
	return min(max(n.P.Selected-1, 0), len(n.Kids)-1)
}

func (t *Tree) syncPages(n *Node) {
	cur := n.curTab()
	for i, c := range n.Kids {
		c.off = i != cur
	}
}

// TabTitle is the caption of tab i: its entry in items, else the page's name.
func (n *Node) TabTitle(i int) string {
	if i < len(n.Items) && n.Items[i].Title != "" {
		return n.Items[i].Title
	}
	if i < len(n.Kids) {
		return n.Kids[i].Name
	}
	return ""
}

// TabBar returns the height of the tab bar and the horizontal extents of the
// tabs (offsets from the left edge of the node), in logical pixels.
func (n *Node) TabBar() (h float64, x0, x1 []float64) {
	st := n.style()
	x := 0.0
	for i := range n.Kids {
		w := st.Face.Width(n.TabTitle(i)) + st.Pad2[0] + st.Pad2[2]
		x0, x1 = append(x0, x), append(x1, x+w)
		x += w + 4
	}
	return st.Face.LineHeight() + st.Pad2[1] + st.Pad2[3], x0, x1
}

func (t *Tree) tabMin(n *Node, st Style) (float64, float64) {
	t.syncPages(n)
	h, _, x1 := n.TabBar()
	barW := 0.0
	if len(x1) > 0 {
		barW = x1[len(x1)-1]
	}
	pw, ph := 0.0, 0.0
	for _, c := range n.visibleKids() {
		pw, ph = t.minSize(c)
	}
	pad := st.Pad
	return math.Max(barW, pw+pad[0]+pad[2]), h + pad[1] + ph + pad[3]
}

func (t *Tree) arrangeTabs(n *Node) {
	t.syncPages(n)
	h, _, _ := n.TabBar()
	pad := n.style().Pad
	for _, c := range n.visibleKids() {
		t.place(c, n.X+pad[0], n.Y+h+pad[1], n.W-pad[0]-pad[2], n.H-h-pad[1]-pad[3])
	}
}

// TabAt returns the tab under the device point, or -1 (only the bar counts).
func (n *Node) TabAt(px, py float64) int {
	s := n.tree.scale
	lx, ly := px/s-n.X, py/s-n.Y
	h, x0, x1 := n.TabBar()
	if ly < 0 || ly >= h {
		return -1
	}
	for i := range x0 {
		if lx >= x0[i] && lx < x1[i] {
			return i
		}
	}
	return -1
}

// ---- FlowBox ----

// flowRows lays the children out in rows no wider than width. If place is not
// nil it is called with the position (relative to the box) and the cell of each
// child. It returns the total height.
func (t *Tree) flowRows(n *Node, width float64, place func(c *Node, x, y, w, rowH float64)) float64 {
	kids := n.visibleKids()
	hs, vs := n.P.HSep, n.P.VSep
	y := 0.0
	for i := 0; i < len(kids); {
		x, rowH, j := 0.0, 0.0, i
		for j < len(kids) {
			cw, ch := t.minSize(kids[j])
			if j > i && x+cw > width {
				break
			}
			x += cw + hs
			rowH = math.Max(rowH, ch)
			j++
		}
		if place != nil {
			x = 0
			for k := i; k < j; k++ {
				cw, _ := t.minSize(kids[k])
				place(kids[k], x, y, cw, rowH)
				x += cw + hs
			}
		}
		y += rowH + vs
		i = j
	}
	if len(kids) > 0 {
		y -= vs
	}
	return y
}

func (t *Tree) flowMin(n *Node) (float64, float64) {
	w := 0.0
	for _, c := range n.visibleKids() {
		cw, _ := t.minSize(c)
		w = math.Max(w, cw)
	}
	width := n.wrapW
	if width <= 0 {
		width = t.prefWidth(n)
	}
	return w, t.flowRows(n, math.Max(width, w), nil)
}

func (t *Tree) arrangeFlow(n *Node) {
	t.wrapFix(n, n.W) // the height depends on the width: tell the next pass
	t.flowRows(n, n.W, func(c *Node, x, y, w, rowH float64) {
		t.place(c, n.X+x, n.Y+y, w, rowH)
	})
}

// ---- AspectRatio ----

func (t *Tree) arrangeAspect(n *Node) {
	r := math.Max(n.P.Ratio, 0.05)
	for _, c := range n.visibleKids() {
		w, h := n.W, n.H
		if h > 0 && w/h > r {
			w = h * r
		} else {
			h = w / r
		}
		t.setRect(c, n.X+(n.W-w)/2, n.Y+(n.H-h)/2, w, h)
	}
}

// ---- splits ----

func (t *Tree) splitMin(n *Node) (float64, float64) {
	horiz := n.Kind == uispec.HSplit
	sep := n.P.VSep
	if horiz {
		sep = n.P.HSep
	}
	kids := n.visibleKids()
	var main, cross float64
	for _, c := range kids {
		cw, ch := t.minSize(c)
		if horiz {
			main += cw
			cross = math.Max(cross, ch)
		} else {
			main += ch
			cross = math.Max(cross, cw)
		}
	}
	if len(kids) == 2 {
		main += sep
	}
	if horiz {
		return main, cross
	}
	return cross, main
}

func (t *Tree) arrangeSplit(n *Node) {
	horiz := n.Kind == uispec.HSplit
	sep := n.P.VSep
	if horiz {
		sep = n.P.HSep
	}
	kids := n.visibleKids()
	n.divider = Rect{}
	switch len(kids) {
	case 0:
		return
	case 1:
		t.place(kids[0], n.X, n.Y, n.W, n.H)
		return
	}
	a, b := kids[0], kids[1]
	aw, ah := t.minSize(a)
	bw, bh := t.minSize(b)
	total, minA, minB := n.H-sep, ah, bh
	if horiz {
		total, minA, minB = n.W-sep, aw, bw
	}
	first := math.Min(math.Max(total*n.P.Split, minA), math.Max(total-minB, minA))
	second := math.Max(total-first, 0)
	if horiz {
		t.place(a, n.X, n.Y, first, n.H)
		t.place(b, n.X+first+sep, n.Y, second, n.H)
		n.divider = Rect{Round(n.X+first, t.scale), Round(n.Y, t.scale), Round(n.X+first+sep, t.scale), Round(n.Y+n.H, t.scale)}
	} else {
		t.place(a, n.X, n.Y, n.W, first)
		t.place(b, n.X, n.Y+first+sep, n.W, second)
		n.divider = Rect{Round(n.X, t.scale), Round(n.Y+first, t.scale), Round(n.X+n.W, t.scale), Round(n.Y+first+sep, t.scale)}
	}
}

// DividerHit reports whether the device point is on the divider of a split
// (a zone of at least 8 logical pixels around it).
func (n *Node) DividerHit(px, py float64) bool {
	d := n.divider
	if d.Empty() {
		return false
	}
	grow := math.Max(0, (8*n.tree.scale-float64(d.W()))/2)
	if n.Kind == uispec.VSplit {
		grow = math.Max(0, (8*n.tree.scale-float64(d.H()))/2)
		return px >= float64(d.X0) && px < float64(d.X1) && py >= float64(d.Y0)-grow && py < float64(d.Y1)+grow
	}
	return py >= float64(d.Y0) && py < float64(d.Y1) && px >= float64(d.X0)-grow && px < float64(d.X1)+grow
}

// ---- Menu ----

const menuSepH = 9.0 // height of a separator row, logical pixels

// ParseMenuItem reads an entry of a menu: "-" is a separator; a leading "!"
// disables the entry; "[x] " or "[ ] " makes it a check entry; a tab separates
// the title from the shortcut text ("Save\tCtrl+S").
func ParseMenuItem(s string) Item {
	if s == "-" {
		return Item{Sep: true}
	}
	var it Item
	if len(s) > 0 && s[0] == '!' {
		it.Disabled, s = true, s[1:]
	}
	switch {
	case len(s) >= 4 && s[:4] == "[x] ":
		it.Check, it.Checked, s = true, true, s[4:]
	case len(s) >= 4 && s[:4] == "[ ] ":
		it.Check, s = true, s[4:]
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '\t' {
			it.Title, it.Sub = s[:i], s[i+1:]
			return it
		}
	}
	it.Title = s
	return it
}

// MenuText is the inverse of ParseMenuItem.
func (it Item) MenuText() string {
	if it.Sep {
		return "-"
	}
	s := ""
	if it.Disabled {
		s = "!"
	}
	if it.Check {
		if it.Checked {
			s += "[x] "
		} else {
			s += "[ ] "
		}
	}
	s += it.Title
	if it.Sub != "" {
		s += "\t" + it.Sub
	}
	return s
}

// MenuRows are the tops of the rows of a menu relative to its top edge (padding
// included), one more than the entries: the last is the bottom.
func (n *Node) MenuRows() []float64 { return n.area.rows }

func (t *Tree) menuMin(n *Node, st Style) (float64, float64) {
	pad, ip := st.Pad, st.Pad2
	lh := st.Face.LineHeight()
	w, y := 0.0, pad[1]
	check := false
	rows := n.area.rows[:0]
	for _, it := range n.Items {
		rows = append(rows, y)
		if it.Sep {
			y += menuSepH
			continue
		}
		check = check || it.Check
		rw := st.Face.Width(it.Title)
		if it.Sub != "" {
			rw += 28 + st.Face.Width(it.Sub)
		}
		w = math.Max(w, rw)
		y += lh + ip[1] + ip[3]
	}
	rows = append(rows, y)
	n.area.rows = rows
	if check {
		w += lh + 6
	}
	return math.Max(w+ip[0]+ip[2]+pad[0]+pad[2], 120), y + pad[3]
}

// MenuItemAt returns the entry under the device point, or -1.
func (n *Node) MenuItemAt(px, py float64) int {
	s := n.tree.scale
	lx, ly := px/s-n.X, py/s-n.Y
	if lx < 0 || lx >= n.W || len(n.area.rows) < 2 {
		return -1
	}
	for i := 0; i+1 < len(n.area.rows); i++ {
		if ly >= n.area.rows[i] && ly < n.area.rows[i+1] {
			return i
		}
	}
	return -1
}

// ---- SpinBox ----

// formatSpin writes a number with as many decimals as the step has.
func formatSpin(v float64, p uispec.Props) string {
	dec := 0
	if p.Step > 0 {
		for s := p.Step; dec < 6 && math.Abs(s-math.Round(s)) > 1e-9; dec++ {
			s *= 10
		}
	}
	return strconv.FormatFloat(v, 'f', dec, 64)
}

// FormatSpin is the text a SpinBox shows for its value (without prefix and suffix).
func (n *Node) FormatSpin() string { return formatSpin(n.P.Value, n.P) }

// TabBarHeight is the height of the tab bar, logical pixels.
func (n *Node) TabBarHeight() float64 {
	st := n.style()
	return st.Face.LineHeight() + st.Pad2[1] + st.Pad2[3]
}

// TabExtent is the horizontal extent of tab i from the left edge of the node.
func (n *Node) TabExtent(i int) (x0, x1 float64) {
	st := n.style()
	x := 0.0
	for k := 0; k <= i && k < len(n.Kids); k++ {
		w := st.Face.Width(n.TabTitle(k)) + st.Pad2[0] + st.Pad2[2]
		x0, x1 = x, x+w
		x += w + 4
	}
	return
}

// Divider returns the divider of an HSplit or VSplit in device pixels.
func (n *Node) Divider() Rect { return n.divider }
