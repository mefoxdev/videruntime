package uilayout

import (
	"math"

	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/vide-formats/uispec"
)

const (
	checkSize    = 18.0 // side of the check box indicator, logical pixels
	sliderThick  = 18.0 // thickness of a slider (room for the handle)
	progressThin = 10.0
	inputMinW    = 120.0
	listMinW     = 100.0
	popupMargin  = 16.0  // a popup keeps this far from the window edges
	scrollMinW   = 120.0 // default minimum size of a Scroll (min_size can only raise it)
	scrollMinH   = 80.0
)

// Layout recomputes sizes and positions if anything changed since the last
// call. It reports whether it did any work.
func (t *Tree) Layout() (did bool) {
	if !t.dirty {
		return false
	}
	if t.backoff > 0 { // a layout failed a moment ago: do not repeat the panic every frame
		t.backoff--
		return false
	}
	defer func() {
		if r := recover(); r != nil {
			t.dirty = true // never leave a half-done layout looking clean
			t.fails++
			t.backoff = min(1<<min(t.fails, 9), 300)
			t.reportPanic("layout", r)
			did = false
		}
	}()
	t.dirty = false
	t.gen++
	t.Layouts++
	lw, lh := t.LogicalSize()
	for pass := 0; pass < 3; pass++ {
		t.relayout = false
		for _, root := range t.Roots {
			t.layoutRoot(root, lw, lh)
		}
		if !t.relayout {
			break
		}
	}
	t.clampAll()
	t.fails = 0
	return true
}

func (t *Tree) layoutRoot(root *Node, lw, lh float64) {
	if root.P.Hidden {
		return
	}
	t.anchorPlace(root, 0, 0, lw, lh)
	t.placeFloating(root)
}

// placeFloating places the pop-ups, dialogs and menus of a canvas.
func (t *Tree) placeFloating(root *Node) {
	for _, c := range root.Kids {
		if c.Kind.Floating() && !c.P.Hidden {
			t.placePopup(c, root.X, root.Y, root.W, root.H)
		}
	}
}

// placePopup centers a popup in the box (x, y, w, h).
func (t *Tree) placePopup(p *Node, x, y, w, h float64) {
	mw, mh := t.minSize(p)
	pw := math.Min(mw, math.Max(w-2*popupMargin, 1))
	ph := math.Min(mh, math.Max(h-2*popupMargin, 1))
	switch {
	case p.anchorTo != nil: // a drop-down: under its opener, as wide as it, above it if there is no room
		a := p.anchorTo
		pw = math.Min(math.Max(mw, a.W), math.Max(w-2*popupMargin, 1))
		px := math.Min(math.Max(a.X, x+4), x+w-pw-4)
		py := a.Y + a.H + 2
		below := y + h - 4 - py
		above := a.Y - 2 - (y + 4)
		if mh > below && above > below { // more room above: open upwards
			ph = math.Min(mh, above)
			py = a.Y - 2 - ph
		} else {
			ph = math.Min(mh, math.Max(below, 1)) // never taller than the room: the list scrolls
		}
		t.setRect(p, px, py, pw, ph)
		return
	case p.Kind == uispec.Menu: // at the pointer (menuAt, logical), kept inside the window
		mx, my := p.menuAt[0], p.menuAt[1]
		mw, mh := t.minSize(p)
		px := math.Min(math.Max(mx, x+2), math.Max(x+w-mw-2, x))
		py := my
		if py+mh > y+h-2 {
			py = math.Max(my-mh, y+2)
		}
		t.setRect(p, px, py, mw, mh)
		return
	}
	// Offsets move the popup off-center (a toast in a corner, a drawer ...).
	px := x + (w-pw)/2 + p.P.Offsets[0]
	py := y + (h-ph)/2 + p.P.Offsets[1]
	t.setRect(p, px, py, pw, ph)
}

// setRect assigns the rectangle of n and arranges its children.
func (t *Tree) setRect(n *Node, x, y, w, h float64) {
	n.X, n.Y, n.W, n.H = x, y, math.Max(w, 0), math.Max(h, 0)
	n.R = Rect{Round(x, t.scale), Round(y, t.scale), Round(float64(x+n.W), t.scale), Round(float64(y+n.H), t.scale)}
	n.placed = true
	t.arrange(n)
}

func (n *Node) visibleKids() []*Node {
	out := make([]*Node, 0, len(n.Kids))
	for _, c := range n.Kids {
		if !c.IsHidden() && !c.Kind.Floating() {
			out = append(out, c)
		}
	}
	return out
}

// ---- measure ----

// MinSize returns the minimum size of n in logical pixels (valid after Layout
// or after a call: it measures on demand).
func (t *Tree) MinSize(n *Node) (w, h float64) { return t.minSize(n) }

func (t *Tree) minSize(n *Node) (float64, float64) {
	if n.minOK {
		return n.minW, n.minH
	}
	w, h := t.contentMin(n)
	w, h = math.Max(w, n.P.MinW), math.Max(h, n.P.MinH)
	n.minW, n.minH, n.minOK = w, h, true
	return w, h
}

func (t *Tree) textSize(n *Node, st Style) (w, h float64) {
	s := displayText(n)
	if n.P.Wrap {
		// The width a wrapping text needs is its longest word: it can always shrink to
		// that. Only the height depends on the width it was given (wrapW, 0 = unknown).
		lines := uifont.Wrap(st.Face, s, n.wrapW)
		_, h = uifont.Size(st.Face, lines)
		return longestWord(st.Face, s), h
	}
	lines := uifont.Wrap(st.Face, s, 0)
	return uifont.Size(st.Face, lines)
}

func wrapText(n *Node) bool {
	return (n.P.Wrap && (n.Kind == uispec.Label || n.Kind == uispec.Button)) || n.Kind == uispec.FlowBox
}

// prefWidth is the width a wrapping text would like: its single-line width
// (plus the padding of a button). A box gives it that much if there is room.
func (t *Tree) prefWidth(n *Node) float64 {
	if n.Kind == uispec.FlowBox { // all in one row
		w := 0.0
		kids := n.visibleKids()
		for _, c := range kids {
			cw, _ := t.minSize(c)
			w += cw
		}
		return w + gaps(len(kids), n.P.HSep)
	}
	st := n.style()
	w, _ := uifont.Size(st.Face, uifont.Wrap(st.Face, displayText(n), 0))
	if n.Kind == uispec.Button {
		w += st.Pad[0] + st.Pad[2]
	}
	return w
}

func longestWord(f Face, s string) float64 {
	best := 0.0
	start := 0
	flush := func(end int) {
		if end > start {
			best = math.Max(best, f.Width(s[start:end]))
		}
	}
	for i, r := range s {
		if r == ' ' || r == '\n' {
			flush(i)
			start = i + 1
		}
	}
	flush(len(s))
	return best
}

// displayText is the text a node shows: a password is masked.
func displayText(n *Node) string {
	if n.Kind == uispec.TextInput && n.P.Password {
		return maskOf(n.P.Text)
	}
	return n.P.Text
}

func (t *Tree) contentMin(n *Node) (float64, float64) {
	st := n.style()
	pad := st.Pad
	padW, padH := pad[0]+pad[2], pad[1]+pad[3]
	switch n.Kind {
	case uispec.Label:
		w, h := t.textSize(n, st)
		return w, h
	case uispec.Button:
		w, h := t.textSize(n, st)
		if n.P.Icon != "" {
			if iw, ih, ok := t.Env.ImageSize(n.P.Icon); ok {
				gap := 0.0
				if n.P.Text != "" {
					gap = 6
				}
				w, h = w+iw+gap, math.Max(h, ih)
			}
		}
		return w + padW, h + padH
	case uispec.CheckBox:
		w, h := t.textSize(n, st)
		return math.Max(w, 0) + pad[0] + pad[2], math.Max(h, checkSize) + padH
	case uispec.Slider:
		if n.P.Vertical {
			return sliderThick, 100
		}
		return 100, sliderThick
	case uispec.ProgressBar:
		if n.P.Vertical {
			return progressThin, 60
		}
		return 60, progressThin
	case uispec.Image:
		if n.P.Texture == "" {
			return float64(n.P.Patch[0] + n.P.Patch[2]), float64(n.P.Patch[1] + n.P.Patch[3])
		}
		iw, ih, _ := t.Env.ImageSize(n.P.Texture)
		if n.P.Patch != [4]int{} {
			return float64(n.P.Patch[0] + n.P.Patch[2]), float64(n.P.Patch[1] + n.P.Patch[3])
		}
		if n.P.Fit == uispec.FitKeep || n.P.Fit == uispec.FitContain || n.P.Fit == uispec.FitStretch {
			return iw, ih
		}
		return 0, 0
	case uispec.TextInput:
		return inputMinW + padW, st.Face.LineHeight() + padH
	case uispec.ItemList:
		w := n.P.ItemW
		if w <= 0 {
			w = listMinW
		}
		return w + padW, n.P.ItemH + padH
	case uispec.HBox, uispec.VBox:
		return t.boxMin(n)
	case uispec.Grid:
		cols, rows := t.gridMetrics(n)
		return sum(cols) + gaps(len(cols), n.P.HSep), sum(rows) + gaps(len(rows), n.P.VSep)
	case uispec.Margin:
		w, h := childMin(t, n)
		return w + n.P.Margin[0] + n.P.Margin[2], h + n.P.Margin[1] + n.P.Margin[3]
	case uispec.Center:
		return childMin(t, n)
	case uispec.Popup:
		w, h := childMin(t, n)
		if kids := n.visibleKids(); len(kids) == 1 && kids[0].Kind == uispec.Scroll {
			// a Scroll has no content size of its own: as the content of a popup it gets a
			// default minimum, or the popup would collapse to nothing
			w, h = math.Max(w, scrollMinW), math.Max(h, scrollMinH)
		}
		return w + padW, h + padH
	case uispec.Scroll, uispec.Spacer, uispec.ColorRect:
		return 0, 0
	case uispec.Separator:
		th := math.Max(st.Thick, 1)
		if n.P.Vertical {
			return th + padW, 0
		}
		return 0, th + padH
	case uispec.RadioButton:
		w, h := t.textSize(n, st)
		return math.Max(w, 0) + pad[0] + pad[2], math.Max(h, checkSize) + padH
	case uispec.OptionButton:
		w := 0.0
		for _, it := range n.Items {
			w = math.Max(w, st.Face.Width(it.Title))
		}
		w = math.Max(w, st.Face.Width(n.P.Placeholder))
		return w + padW, st.Face.LineHeight() + padH
	case uispec.SpinBox:
		w := st.Face.Width(n.P.Prefix+formatSpin(n.P.Max, n.P)+n.P.Suffix) + st.Face.LineHeight()*1.4
		return math.Max(w, 60) + padW, st.Face.LineHeight() + padH
	case uispec.TextArea:
		return inputMinW + padW, st.Face.LineHeight()*3 + padH
	case uispec.Spinner:
		return 24, 24
	case uispec.TabContainer:
		return t.tabMin(n, st)
	case uispec.FlowBox:
		return t.flowMin(n)
	case uispec.AspectRatio:
		return childMin(t, n)
	case uispec.HSplit, uispec.VSplit:
		return t.splitMin(n)
	case uispec.Menu:
		return t.menuMin(n, st)
	case uispec.Dialog:
		t.syncDialog(n)
		w, h := t.stackMin(n, false, n.P.VSep)
		return w + padW, h + padH
	case uispec.Panel, uispec.Canvas:
		return t.anchoredMin(n, pad)
	}
	return 0, 0
}

func childMin(t *Tree, n *Node) (float64, float64) {
	for _, c := range n.visibleKids() {
		return t.minSize(c)
	}
	return 0, 0
}

func sum(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s
}

func gaps(n int, sep float64) float64 {
	if n <= 1 {
		return 0
	}
	return float64(n-1) * sep
}

// anchoredMin is the minimum size of a node whose children are placed by
// anchors: what its children need, given how they are anchored.
func (t *Tree) anchoredMin(n *Node, pad [4]float64) (float64, float64) {
	var w, h float64
	for _, c := range n.visibleKids() {
		cw, ch := t.minSize(c)
		w = math.Max(w, needed(c.P.Anchors[0], c.P.Anchors[2], c.P.Offsets[0], c.P.Offsets[2], cw))
		h = math.Max(h, needed(c.P.Anchors[1], c.P.Anchors[3], c.P.Offsets[1], c.P.Offsets[3], ch))
	}
	if n.Kind == uispec.Canvas {
		return 0, 0 // the window decides
	}
	return w + pad[0] + pad[2], h + pad[1] + pad[3]
}

// needed is how large the parent must be, along one axis, for a child with the
// given anchors and offsets to get at least min. A child spanning the parent
// (anchors apart) needs the parent to be min minus its fixed part, divided by
// the span; a child on a single anchor point decides its own size.
func needed(a0, a1, o0, o1, min float64) float64 {
	if span := a1 - a0; span > 1e-9 {
		return math.Max(0, (min-(o1-o0))/span)
	}
	if a0 == 0 { // a point on the begin side: the parent must reach the child's far edge
		return math.Max(0, o0+math.Max(o1-o0, min))
	}
	return 0
}

// boxMin is the minimum size of an HBox or VBox.
func (t *Tree) boxMin(n *Node) (float64, float64) {
	horiz := n.Kind == uispec.HBox
	sep := n.P.VSep
	if horiz {
		sep = n.P.HSep
	}
	return t.stackMin(n, horiz, sep)
}

func (t *Tree) stackMin(n *Node, horiz bool, sep float64) (float64, float64) {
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
	main += gaps(len(kids), sep)
	if horiz {
		return main, cross
	}
	return cross, main
}

// gridMetrics returns the minimum column widths and row heights of a Grid.
func (t *Tree) gridMetrics(n *Node) (cols, rows []float64) {
	kids := n.visibleKids()
	nc := max(n.P.Columns, 1)
	if len(kids) == 0 {
		return nil, nil
	}
	cols = make([]float64, min(nc, len(kids)))
	rows = make([]float64, (len(kids)+nc-1)/nc)
	for i, c := range kids {
		cw, ch := t.minSize(c)
		cols[i%nc] = math.Max(cols[i%nc], cw)
		rows[i/nc] = math.Max(rows[i/nc], ch)
	}
	return cols, rows
}

// ---- arrange ----

// fitAxis places a child of minimum size min in the cell [c0, c0+cs) by the
// alignment: fill takes the whole cell (never less than min), the others take
// min and sit at the begin, center or end.
func fitAxis(a uispec.Align, c0, cs, min float64) (pos, size float64) {
	switch a {
	case uispec.AlignBegin:
		return c0, min
	case uispec.AlignCenter:
		return c0 + (cs-min)/2, min
	case uispec.AlignEnd:
		return c0 + cs - min, min
	}
	return c0, math.Max(cs, min)
}

// place puts child c into the cell by its size flags.
func (t *Tree) place(c *Node, x, y, w, h float64) {
	mw, mh := t.minSize(c)
	wrap := wrapText(c)
	if wrap && c.P.HAlign != uispec.AlignFill {
		mw = math.Max(mw, math.Min(t.prefWidth(c), w)) // preferred: one line, capped by the room
	}
	px, pw := fitAxis(c.P.HAlign, x, w, mw)
	if wrap {
		t.wrapFix(c, pw)
		_, mh = t.minSize(c)
	}
	py, ph := fitAxis(c.P.VAlign, y, h, mh)
	t.setRect(c, px, py, pw, ph)
}

// anchorPlace puts child c in the parent box (x, y, w, h) by its anchors and
// offsets (the layout of a node whose parent is not a box container).
func (t *Tree) anchorPlace(c *Node, x, y, w, h float64) {
	mw, mh := t.minSize(c)
	px, pw := anchorAxis(c.P.Anchors[0], c.P.Anchors[2], c.P.Offsets[0], c.P.Offsets[2], x, w, mw, c.P.HAlign)
	py, ph := anchorAxis(c.P.Anchors[1], c.P.Anchors[3], c.P.Offsets[1], c.P.Offsets[3], y, h, mh, c.P.VAlign)
	t.setRect(c, px, py, pw, ph)
}

func anchorAxis(a0, a1, o0, o1, p0, ps, min float64, al uispec.Align) (pos, size float64) {
	l := p0 + float64(ps*a0) + o0
	r := p0 + float64(ps*a1) + o1
	size = r - l
	if a1 > a0 && al != uispec.AlignFill && al != "" { // flags matter only when the anchors span a box
		return fitAxis(al, l, size, min)
	}
	if size < min {
		grow := min - size
		if a1 == a0 {
			l -= float64(grow * a0) // a point: grow around it (at the begin edge the node grows to the end ...)
		}
		size = min // ... a span keeps its begin edge and overflows to the end
	}
	return l, size
}

func (t *Tree) arrange(n *Node) {
	switch n.Kind {
	case uispec.HBox, uispec.VBox:
		t.arrangeBox(n)
	case uispec.Grid:
		t.arrangeGrid(n)
	case uispec.Margin:
		for _, c := range n.visibleKids() {
			m := n.P.Margin
			t.place(c, n.X+m[0], n.Y+m[1], n.W-m[0]-m[2], n.H-m[1]-m[3])
		}
	case uispec.Center:
		for _, c := range n.visibleKids() {
			mw, mh := t.minSize(c)
			w, h := mw, mh
			if c.P.HExpand {
				w = math.Max(n.W, mw)
			}
			if c.P.VExpand {
				h = math.Max(n.H, mh)
			}
			t.setRect(c, n.X+(n.W-w)/2, n.Y+(n.H-h)/2, w, h)
		}
	case uispec.Scroll:
		t.arrangeScroll(n)
	case uispec.Popup:
		pad := n.style().Pad
		for _, c := range n.visibleKids() {
			t.place(c, n.X+pad[0], n.Y+pad[1], n.W-pad[0]-pad[2], n.H-pad[1]-pad[3])
		}
	case uispec.Panel, uispec.Canvas:
		pad := [4]float64{}
		if n.Kind == uispec.Panel {
			pad = n.style().Pad
		}
		for _, c := range n.visibleKids() {
			t.anchorPlace(c, n.X+pad[0], n.Y+pad[1], n.W-pad[0]-pad[2], n.H-pad[1]-pad[3])
		}
		if n.Kind == uispec.Canvas {
			t.placeFloating(n)
		}
	case uispec.ItemList:
		t.arrangeList(n)
	case uispec.TextArea:
		t.arrangeArea(n)
	case uispec.TabContainer:
		t.arrangeTabs(n)
	case uispec.FlowBox:
		t.arrangeFlow(n)
	case uispec.AspectRatio:
		t.arrangeAspect(n)
	case uispec.HSplit, uispec.VSplit:
		t.arrangeSplit(n)
	case uispec.Dialog:
		pad := n.style().Pad
		t.arrangeStack(n, n.X+pad[0], n.Y+pad[1], n.W-pad[0]-pad[2], n.H-pad[1]-pad[3], false, n.P.VSep)
	}
}

// wrapFix gives a wrapping text child the width it will get, so that its
// height is right; if that changes its size, the next pass starts over.
func (t *Tree) wrapFix(c *Node, w float64) {
	if !wrapText(c) {
		return
	}
	if math.Abs(c.wrapW-w) > 0.01 {
		c.wrapW = w
		c.Touch()
		t.relayout = true
	}
}

func (t *Tree) arrangeBox(n *Node) {
	horiz := n.Kind == uispec.HBox
	sep := n.P.VSep
	if horiz {
		sep = n.P.HSep
	}
	t.arrangeStack(n, n.X, n.Y, n.W, n.H, horiz, sep)
}

// arrangeStack places the visible children of n in a row (horiz) or a column
// inside the box (bx, by, bw, bh).
func (t *Tree) arrangeStack(n *Node, bx, by, bw, bh float64, horiz bool, sep float64) {
	kids := n.visibleKids()
	if len(kids) == 0 {
		return
	}
	// widths of wrapping texts first: their heights depend on them
	if !horiz {
		for _, c := range kids {
			if c.P.HAlign == uispec.AlignFill {
				t.wrapFix(c, bw)
			}
		}
	}
	avail := bh
	if horiz {
		avail = bw
	}
	avail -= gaps(len(kids), sep)
	var used, stretch float64
	mins := make([]float64, len(kids))
	for i, c := range kids {
		mw, mh := t.minSize(c)
		mins[i] = mh
		exp := c.P.VExpand
		if horiz {
			mins[i], exp = mw, c.P.HExpand
		}
		used += mins[i]
		if exp {
			stretch += c.P.Stretch
		}
	}
	if horiz { // non-expanding wrapping texts take their preferred (one line) width if there is room
		room := avail - used
		for i, c := range kids {
			if room <= 0 {
				break
			}
			if wrapText(c) && !c.P.HExpand {
				if g := math.Min(t.prefWidth(c)-mins[i], room); g > 0 {
					mins[i] += g
					used += g
					room -= g
				}
			}
		}
	}
	extra := math.Max(avail-used, 0)
	pos := by
	if horiz {
		pos = bx
	}
	for i, c := range kids {
		size := mins[i]
		if stretch > 0 && ((horiz && c.P.HExpand) || (!horiz && c.P.VExpand)) {
			size += float64(extra * c.P.Stretch / stretch)
		}
		if horiz {
			t.place(c, pos, by, size, bh)
		} else {
			t.place(c, bx, pos, bw, size)
		}
		pos += size + sep
	}
}

func (t *Tree) arrangeGrid(n *Node) {
	kids := n.visibleKids()
	if len(kids) == 0 {
		return
	}
	nc := max(n.P.Columns, 1)
	cols, rows := t.gridMetrics(n)
	// expanding columns and rows share the free space equally
	colExp := make([]bool, len(cols))
	rowExp := make([]bool, len(rows))
	for i, c := range kids {
		colExp[i%nc] = colExp[i%nc] || c.P.HExpand
		rowExp[i/nc] = rowExp[i/nc] || c.P.VExpand
	}
	share := func(sizes []float64, exp []bool, avail float64) {
		free := avail - sum(sizes)
		cnt := 0
		for _, e := range exp {
			if e {
				cnt++
			}
		}
		if free <= 0 || cnt == 0 {
			return
		}
		for i := range sizes {
			if exp[i] {
				sizes[i] += free / float64(cnt)
			}
		}
	}
	share(cols, colExp, n.W-gaps(len(cols), n.P.HSep))
	share(rows, rowExp, n.H-gaps(len(rows), n.P.VSep))
	for i, c := range kids {
		x, y := n.X, n.Y
		for j := 0; j < i%nc; j++ {
			x += cols[j] + n.P.HSep
		}
		for j := 0; j < i/nc; j++ {
			y += rows[j] + n.P.VSep
		}
		if c.P.HAlign == uispec.AlignFill {
			t.wrapFix(c, cols[i%nc])
		}
		t.place(c, x, y, cols[i%nc], rows[i/nc])
	}
}

func (t *Tree) arrangeScroll(n *Node) {
	kids := n.visibleKids()
	n.ContentW, n.ContentH = n.W, n.H
	if len(kids) == 0 {
		return
	}
	c := kids[0]
	if !n.P.ScrollH {
		t.wrapFix(c, n.W)
	}
	mw, mh := t.minSize(c)
	// On each axis: a scrolled axis is as large as the content needs (at least the
	// view); otherwise the child's size flags apply inside the view, as in any box.
	var cx, cy, cw, ch float64
	if n.P.ScrollH && mw > n.W {
		cw = mw
		n.ScrollX = clampScroll(n.ScrollX, cw-n.W)
		cx = n.X - n.ScrollX
	} else {
		cx, cw = n.X, n.W // content wider than a non-scrolling axis is cut, not scrolled
		if mw <= n.W {
			cx, cw = fitAxis(c.P.HAlign, n.X, n.W, mw)
		}
		n.ScrollX = clampScroll(n.ScrollX, cw-n.W)
	}
	if n.P.ScrollV && mh > n.H {
		ch = mh
		n.ScrollY = clampScroll(n.ScrollY, ch-n.H)
		cy = n.Y - n.ScrollY
	} else {
		cy, ch = n.Y, n.H
		if mh <= n.H {
			cy, ch = fitAxis(c.P.VAlign, n.Y, n.H, mh)
		}
		n.ScrollY = clampScroll(n.ScrollY, ch-n.H)
	}
	n.ContentW, n.ContentH = cw, ch
	t.setRect(c, cx, cy, cw, ch)
}

func clampScroll(v, max float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if max < 0 || math.IsNaN(max) {
		max = 0
	}
	return math.Min(math.Max(v, 0), max)
}

// MaxScroll returns how far a Scroll or ItemList can scroll on each axis.
func (n *Node) MaxScroll() (x, y float64) {
	return math.Max(n.ContentW-n.W, 0), math.Max(n.ContentH-n.H, 0)
}

// SetScroll scrolls a Scroll or ItemList to (x, y), clamped, and re-places the
// content without a full layout. It reports whether the position changed.
func (t *Tree) SetScroll(n *Node, x, y float64) bool {
	if n.Kind != uispec.Scroll && n.Kind != uispec.ItemList {
		return false
	}
	mx, my := n.MaxScroll()
	if !n.P.ScrollH && n.Kind == uispec.Scroll {
		mx = 0
	}
	x, y = clampScroll(x, mx), clampScroll(y, my)
	if x == n.ScrollX && y == n.ScrollY {
		return false
	}
	n.ScrollX, n.ScrollY = x, y
	t.gen++
	if n.Kind == uispec.Scroll && n.placed {
		t.arrangeScroll(n)
	}
	return true
}

func (t *Tree) clampAll() {
	for _, r := range t.Roots {
		walk(r, func(n *Node) {
			if n.Kind == uispec.Scroll || n.Kind == uispec.ItemList {
				mx, my := n.MaxScroll()
				if n.ScrollX > mx || n.ScrollY > my {
					n.ScrollX, n.ScrollY = clampScroll(n.ScrollX, mx), clampScroll(n.ScrollY, my)
					if n.Kind == uispec.Scroll {
						t.arrangeScroll(n)
					}
				}
			}
		})
	}
}
