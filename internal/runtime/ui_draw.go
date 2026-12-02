package runtime

import (
	"image"
	"image/color"
	"math"
	"runtime/debug"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

// UIRenderer draws a UI into the window at device resolution (docs/ui.md,
// section 9). It keeps only presentation caches: the GPU textures of the UI
// images, the triangle meshes of rounded rectangles and wrapped text. Nothing
// here changes the UI.
type UIRenderer struct {
	u     *UI
	white *ebiten.Image
	tex   map[string]*ebiten.Image
	geo   map[rrKey]*rrGeom
	scr   []ebiten.Vertex // scratch for DrawTriangles
	text  map[*uilayout.Node]*textLayout
	now   float64
	subs  map[subKey]*ebiten.Image // cached SubImages (clips, nine-patch cells): none are made per frame
	ell   map[ellKey]string
	mask  map[*uilayout.Node]maskEntry
	tip   tipCache
	spin  map[*uilayout.Node]spinEntry
	texKB int // size of the cached textures

	// Stats of the last Draw (tests, profiling).
	Nodes, Items int
}

// NewUIRenderer returns a renderer with empty caches.
func NewUIRenderer() *UIRenderer {
	return &UIRenderer{tex: map[string]*ebiten.Image{}, geo: map[rrKey]*rrGeom{}, text: map[*uilayout.Node]*textLayout{},
		subs: map[subKey]*ebiten.Image{}, ell: map[ellKey]string{}, mask: map[*uilayout.Node]maskEntry{}, spin: map[*uilayout.Node]spinEntry{}}
}

type textLayout struct {
	text  string
	w     float64
	face  uifont.Face
	ell   bool
	lines []string
	one   [1]string
}

type subKey struct {
	parent *ebiten.Image
	r      image.Rectangle
}

type ellKey struct {
	face uifont.Face
	s    string
	w    int
}

type maskEntry struct{ src, masked string }

type tipCache struct {
	text  string
	w     float64
	face  uifont.Face
	lines []string
	tw    float64
	th    float64
	chain *themeChain
}

type rrKey struct{ w, h, r int32 }

type rrGeom struct {
	pts []ebiten.Vertex // local positions, ColorA = coverage (1 inside, 0 on the outer ring)
	idx []uint16
}

func (r *UIRenderer) whiteImage() *ebiten.Image {
	if r.white == nil {
		r.white = ebiten.NewImage(3, 3)
		r.white.Fill(color.White)
	}
	return r.white
}

// Reset forgets the caches that belong to one UI (call when the UI changes).
func (r *UIRenderer) Reset() {
	clear(r.text)
	clear(r.tex)
	clear(r.subs)
	clear(r.ell)
	clear(r.mask)
	clear(r.spin)
	r.tip = tipCache{}
	r.texKB = 0
}

// maxTextureKB bounds the GPU textures of UI images the renderer keeps (256 MB of pixels).
const maxTextureKB = 256 << 10

// sub returns the cached sub-image of img for rect.
func (r *UIRenderer) sub(img *ebiten.Image, rect image.Rectangle) *ebiten.Image {
	k := subKey{img, rect}
	if s, ok := r.subs[k]; ok {
		return s
	}
	if len(r.subs) >= 2048 {
		clear(r.subs)
	}
	s := img.SubImage(rect).(*ebiten.Image)
	r.subs[k] = s
	return s
}

// clip returns dst restricted to rc (dst itself when rc covers it, nil when empty).
func (r *UIRenderer) clip(dst *ebiten.Image, rc uilayout.Rect) *ebiten.Image {
	b := dst.Bounds()
	rr := image.Rect(rc.X0, rc.Y0, rc.X1, rc.Y1).Intersect(b)
	if rr.Empty() {
		return nil
	}
	if rr == b {
		return dst
	}
	return r.sub(dst, rr)
}

// ellipsize is uifont.Ellipsize with a cache (the same strings come every frame).
func (r *UIRenderer) ellipsize(face uifont.Face, s string, w float64) string {
	k := ellKey{face, s, int(w)}
	if e, ok := r.ell[k]; ok {
		return e
	}
	if len(r.ell) >= 4096 {
		clear(r.ell)
	}
	e := uifont.Ellipsize(face, s, float64(k.w))
	r.ell[k] = e
	return e
}

func (r *UIRenderer) texture(rel string) *ebiten.Image {
	if t, ok := r.tex[rel]; ok {
		return t
	}
	var t *ebiten.Image
	if img, err := r.u.Image(rel); err == nil {
		t = ebiten.NewImageFromImage(img)
		b := img.Bounds()
		r.texKB += b.Dx() * b.Dy() * 4 / 1024
	}
	if len(r.tex) >= 1024 || r.texKB > maxTextureKB {
		for _, old := range r.tex { // over the budget: drop everything, the next frames reload what is visible
			if old != nil {
				old.Deallocate()
			}
		}
		clear(r.tex)
		clear(r.subs)
		r.texKB = 0
	}
	r.tex[rel] = t
	return t
}

// ---- shapes ----

func (r *UIRenderer) roundedGeom(w, h, rad float64) *rrGeom {
	rad = math.Min(rad, math.Min(w, h)/2)
	k := rrKey{int32(math.Round(w * 4)), int32(math.Round(h * 4)), int32(math.Round(rad * 4))}
	if g, ok := r.geo[k]; ok {
		return g
	}
	g := buildRR(w, h, rad)
	if len(r.geo) > 1024 {
		clear(r.geo)
	}
	r.geo[k] = g
	return g
}

// buildRR makes the mesh of a rounded rectangle of size w x h with a one pixel
// wide soft edge: an inner polygon inset by half a pixel (coverage 1) and an
// outer ring half a pixel outside it (coverage 0), which smooths the edge
// without multisampling.
func buildRR(w, h, rad float64) *rrGeom {
	if rad < 1 {
		rad = 0
	}
	seg := 1
	if rad > 0.5 {
		seg = min(max(int(math.Ceil(rad/2.5)), 3), 14)
	}
	type p2 struct{ x, y float64 }
	outline := func(inset float64) []p2 {
		x0, y0, x1, y1 := inset, inset, w-inset, h-inset
		rr := math.Max(rad-inset, 0)
		if rad == 0 {
			rr = 0
		}
		cs := []p2{{x1 - rr, y0 + rr}, {x1 - rr, y1 - rr}, {x0 + rr, y1 - rr}, {x0 + rr, y0 + rr}}
		start := []float64{-math.Pi / 2, 0, math.Pi / 2, math.Pi}
		var out []p2
		for c := 0; c < 4; c++ {
			n := seg
			if rr == 0 {
				n = 1
			}
			for i := 0; i <= n; i++ {
				if rr == 0 && i > 0 {
					break
				}
				a := start[c] + float64(i)/float64(max(n, 1))*math.Pi/2
				out = append(out, p2{cs[c].x + rr*math.Cos(a), cs[c].y + rr*math.Sin(a)})
			}
		}
		return out
	}
	in, outr := outline(0.5), outline(-0.5)
	g := &rrGeom{}
	n := len(in)
	cx, cy := float32(w/2), float32(h/2)
	g.pts = append(g.pts, ebiten.Vertex{DstX: cx, DstY: cy, SrcX: 1, SrcY: 1, ColorA: 1})
	for _, p := range in {
		g.pts = append(g.pts, ebiten.Vertex{DstX: float32(p.x), DstY: float32(p.y), SrcX: 1, SrcY: 1, ColorA: 1})
	}
	for _, p := range outr {
		g.pts = append(g.pts, ebiten.Vertex{DstX: float32(p.x), DstY: float32(p.y), SrcX: 1, SrcY: 1, ColorA: 0})
	}
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		a, b := uint16(1+i), uint16(1+j)
		c, d := uint16(1+n+i), uint16(1+n+j)
		g.idx = append(g.idx, 0, a, b, a, c, d, a, d, b)
	}
	return g
}

// fillRR draws a filled rounded rectangle with device-pixel corners.
func (r *UIRenderer) fillRR(dst *ebiten.Image, x, y, w, h, rad float64, c color.RGBA) {
	if c.A == 0 || w <= 0 || h <= 0 {
		return
	}
	if rad < 1 {
		// a plain rectangle: one batched image draw, no mesh
		var op ebiten.DrawImageOptions
		op.GeoM.Scale(w/3, h/3)
		op.GeoM.Translate(x, y)
		op.ColorScale.ScaleWithColor(c)
		dst.DrawImage(r.whiteImage(), &op)
		return
	}
	g := r.roundedGeom(w, h, rad)
	if cap(r.scr) < len(g.pts) {
		r.scr = make([]ebiten.Vertex, len(g.pts))
	}
	vs := r.scr[:len(g.pts)]
	cr, cg, cb, ca := float32(c.R)/255, float32(c.G)/255, float32(c.B)/255, float32(c.A)/255
	for i, p := range g.pts {
		vs[i] = ebiten.Vertex{DstX: p.DstX + float32(x), DstY: p.DstY + float32(y), SrcX: 1, SrcY: 1,
			ColorR: cr, ColorG: cg, ColorB: cb, ColorA: ca * p.ColorA}
	}
	dst.DrawTriangles(vs, g.idx, r.whiteImage(), &ebiten.DrawTrianglesOptions{})
}

// drawBox draws a themed box: shadow, border, fill, or an image.
func (r *UIRenderer) drawBox(dst *ebiten.Image, rc uilayout.Rect, b uispec.RBox, scale float64) {
	x, y, w, h := float64(rc.X0), float64(rc.Y0), float64(rc.W()), float64(rc.H())
	if w <= 0 || h <= 0 {
		return
	}
	rad := b.Radius * scale
	if s := b.Shadow; s != nil {
		layers := min(max(int(math.Ceil(s.Blur*scale/2)), 1), 10)
		for i := layers - 1; i >= 0; i-- {
			grow := (s.Spread + s.Blur*float64(i+1)/float64(layers)) * scale
			c := s.Color
			c.A = uint8(math.Min(float64(c.A)/float64(layers)*1.6, 255))
			r.fillRR(dst, x+s.DX*scale-grow, y+s.DY*scale-grow, w+2*grow, h+2*grow, rad+grow, c)
		}
	}
	if b.Image != "" {
		if img := r.texture(b.Image); img != nil {
			r.drawPatch(dst, img, rc, b.Patch, scale, color.RGBA{255, 255, 255, 255})
			return
		}
	}
	bw := math.Round(b.BorderW * scale)
	if b.BorderW > 0 && bw < 1 {
		bw = 1
	}
	if bw > 0 && b.Border.A > 0 {
		r.fillRR(dst, x, y, w, h, rad, b.Border)
		r.fillRR(dst, x+bw, y+bw, w-2*bw, h-2*bw, math.Max(rad-bw, 0), b.Bg)
		return
	}
	r.fillRR(dst, x, y, w, h, rad, b.Bg)
}

// ring draws only the border of a box over what is under it (focus ring).
func (r *UIRenderer) ring(dst *ebiten.Image, rc uilayout.Rect, b uispec.RBox, scale float64) {
	bw := math.Max(math.Round(b.BorderW*scale), 1)
	if b.Border.A == 0 {
		return
	}
	x, y, w, h := float64(rc.X0), float64(rc.Y0), float64(rc.W()), float64(rc.H())
	rad := b.Radius * scale
	// four bars cannot follow the corners; draw the outer shape and cut the inside with the
	// transparent-blend trick is not available, so draw the border as a rounded frame of thin bars
	r.fillRR(dst, x, y, w, bw, math.Min(rad, bw), b.Border)
	r.fillRR(dst, x, y+h-bw, w, bw, math.Min(rad, bw), b.Border)
	r.fillRR(dst, x, y+bw, bw, h-2*bw, 0, b.Border)
	r.fillRR(dst, x+w-bw, y+bw, bw, h-2*bw, 0, b.Border)
}

// drawPatch draws img into rc: a nine-patch when patch has margins, else
// stretched. Margins are image pixels magnified by a whole factor.
func (r *UIRenderer) drawPatch(dst *ebiten.Image, img *ebiten.Image, rc uilayout.Rect, patch [4]int, scale float64, tint color.RGBA) {
	b := img.Bounds()
	iw, ih := b.Dx(), b.Dy()
	filter := ebiten.FilterNearest
	if patch == [4]int{} {
		var op ebiten.DrawImageOptions
		op.Filter = filter
		op.GeoM.Scale(float64(rc.W())/float64(iw), float64(rc.H())/float64(ih))
		op.GeoM.Translate(float64(rc.X0), float64(rc.Y0))
		op.ColorScale.ScaleWithColor(tint)
		dst.DrawImage(img, &op)
		return
	}
	k := math.Max(math.Round(scale), 1)
	l, t, rr, bb := patch[0], patch[1], patch[2], patch[3]
	l, rr = min(l, iw), min(rr, iw-min(l, iw))
	t, bb = min(t, ih), min(bb, ih-min(t, ih))
	xs := [4]float64{float64(rc.X0), float64(rc.X0) + float64(l)*k, float64(rc.X1) - float64(rr)*k, float64(rc.X1)}
	ys := [4]float64{float64(rc.Y0), float64(rc.Y0) + float64(t)*k, float64(rc.Y1) - float64(bb)*k, float64(rc.Y1)}
	if xs[1] > xs[2] { // the box is smaller than the margins: shrink them evenly
		m := (xs[1] + xs[2]) / 2
		xs[1], xs[2] = m, m
	}
	if ys[1] > ys[2] {
		m := (ys[1] + ys[2]) / 2
		ys[1], ys[2] = m, m
	}
	sx := [4]int{b.Min.X, b.Min.X + l, b.Max.X - rr, b.Max.X}
	sy := [4]int{b.Min.Y, b.Min.Y + t, b.Max.Y - bb, b.Max.Y}
	for j := 0; j < 3; j++ {
		for i := 0; i < 3; i++ {
			sw, sh := sx[i+1]-sx[i], sy[j+1]-sy[j]
			dw, dh := xs[i+1]-xs[i], ys[j+1]-ys[j]
			if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
				continue
			}
			var op ebiten.DrawImageOptions
			op.Filter = filter
			op.GeoM.Scale(dw/float64(sw), dh/float64(sh))
			op.GeoM.Translate(xs[i], ys[j])
			op.ColorScale.ScaleWithColor(tint)
			dst.DrawImage(img.SubImage(image.Rect(sx[i], sy[j], sx[i+1], sy[j+1])).(*ebiten.Image), &op)
		}
	}
}

// ---- text ----

func (r *UIRenderer) face(n *uilayout.Node) uifont.Face {
	return n.Style().Face.(*scaledFace).Device()
}

func (r *UIRenderer) lines(n *uilayout.Node, face uifont.Face, text string, w float64, ell bool) []string {
	tl := r.text[n]
	if tl != nil && tl.text == text && tl.w == w && tl.face == face && tl.ell == ell {
		return tl.lines
	}
	if tl == nil {
		if len(r.text) > 20000 {
			clear(r.text)
		}
		tl = &textLayout{}
		r.text[n] = tl
	}
	if ell { // one line, cut to w
		first := uifont.Wrap(face, text, 0)[0]
		tl.one[0] = uifont.Ellipsize(face, first, w)
		tl.lines = tl.one[:]
	} else {
		tl.lines = uifont.Wrap(face, text, w)
	}
	tl.text, tl.w, tl.face, tl.ell = text, w, face, ell
	return tl.lines
}

// drawTextIn draws the text of n inside rc (device pixels) with the node's
// alignment, wrapping and overflow.
func (r *UIRenderer) drawTextIn(dst *ebiten.Image, n *uilayout.Node, text string, rc uilayout.Rect, col color.RGBA) {
	if text == "" || rc.Empty() || col.A == 0 {
		return
	}
	face := r.face(n)
	maxW := float64(rc.W())
	var lines []string
	if n.P.Wrap {
		lines = r.lines(n, face, text, maxW, false)
	} else if n.P.Overflow == uispec.OverflowEllipsis {
		lines = r.lines(n, face, text, maxW, true)
	} else {
		lines = r.lines(n, face, text, 0, false)
	}
	lh := face.LineHeight()
	total := lh * float64(len(lines))
	y := float64(rc.Y0)
	switch n.P.TextVAlign {
	case "middle":
		y += (float64(rc.H()) - total) / 2
	case "bottom":
		y += float64(rc.H()) - total
	}
	target := dst
	if n.P.Overflow != uispec.OverflowVisible {
		wide := false
		for _, l := range lines {
			wide = wide || face.Width(l) > maxW
		}
		if wide || total > float64(rc.H())+1 {
			target = r.clip(dst, rc)
			if target == nil {
				return
			}
		}
	}
	for _, l := range lines {
		x := float64(rc.X0)
		switch n.P.TextAlign {
		case "center":
			x += (maxW - face.Width(l)) / 2
		case "right":
			x += maxW - face.Width(l)
		}
		face.Draw(target, l, x, y, col)
		y += lh
	}
}

func inset(rc uilayout.Rect, pad [4]float64, scale float64) uilayout.Rect {
	return uilayout.Rect{
		X0: rc.X0 + int(math.Round(pad[0]*scale)), Y0: rc.Y0 + int(math.Round(pad[1]*scale)),
		X1: rc.X1 - int(math.Round(pad[2]*scale)), Y1: rc.Y1 - int(math.Round(pad[3]*scale)),
	}
}

// ---- the tree ----

// Draw draws every Canvas of the UI, then the tooltip, into dst (the window).
func (r *UIRenderer) Draw(dst *ebiten.Image, u *UI, now float64) {
	// A theme or a UI document is untrusted data: a drawing bug it provokes must
	// cost the interface of this frame, not the whole game.
	defer func() {
		if p := recover(); p != nil {
			u.reportPanic("draw", p, debug.Stack())
		}
	}()
	if r.u != u {
		r.u = u
		r.Reset()
	}
	r.now = now
	r.Nodes, r.Items = 0, 0
	u.Tree.Layout()
	for _, root := range u.Tree.Roots {
		if root.P.Hidden {
			continue
		}
		r.drawNode(dst, root, false)
		for _, c := range root.Kids {
			if c.Kind.Floating() && !c.P.Hidden {
				r.drawPopup(dst, root, c)
			}
		}
	}
	if text, x, y, ok := u.Tree.Tooltip(now); ok {
		r.drawTooltip(dst, u, text, x, y)
	}
	r.drawToasts(dst, u, now)
}

func (r *UIRenderer) scale() float64 { _, _, s := r.u.Tree.Window(); return s }

func (r *UIRenderer) chain(n *uilayout.Node) *themeChain { return r.u.chainOf(n) }

func (r *UIRenderer) drawPopup(dst *ebiten.Image, root, p *uilayout.Node) {
	c := r.chain(p)
	if p.P.Modal {
		dim := c.box(string(p.Kind), p.P.Variant, "dim")
		w, h, _ := r.u.Tree.Window()
		r.fillRR(dst, 0, 0, float64(w), float64(h), 0, dim.Bg)
	}
	r.drawNode(dst, p, true)
}

func (r *UIRenderer) drawNode(dst *ebiten.Image, n *uilayout.Node, popup bool) {
	if n.IsHidden() || (n.Kind.Floating() && !popup) {
		return
	}
	if n.R.Empty() && n.Kind != uispec.Canvas {
		return
	}
	if b := dst.Bounds(); !image.Rect(n.R.X0, n.R.Y0, n.R.X1, n.R.Y1).Overlaps(b) && !n.P.Clip && n.Kind != uispec.Canvas {
		// Entirely outside the window or the clip: nothing of it or its children is drawn
		// unless a child sticks out of a non-clipping parent (then it is drawn by its own check).
		if n.Kind == uispec.Scroll || n.Kind == uispec.ItemList || len(n.Kids) == 0 {
			return
		}
	}
	r.Nodes++
	sc := r.scale()
	c := r.chain(n)
	kind := string(n.Kind)
	variant := n.P.Variant
	disabled := !n.Enabled()
	focus := r.u.Tree.Focus() == n
	state := func() string {
		switch {
		case disabled:
			return "disabled"
		case n.Pressed && n.Hover:
			return "pressed"
		case n.Hover:
			return "hover"
		}
		return "normal"
	}
	textCol := func(part string) color.RGBA {
		if n.P.Color != nil {
			return *n.P.Color
		}
		return c.themes.TextColor(kind, variant, part)
	}
	pad := n.Style().Pad

	switch n.Kind {
	case uispec.Panel:
		r.drawBox(dst, n.R, c.box(kind, variant, "normal"), sc)
	case uispec.Label:
		part := "normal"
		if disabled {
			part = "disabled"
		}
		r.drawTextIn(dst, n, n.P.Text, inset(n.R, pad, sc), textCol(part))
	case uispec.Button:
		part := state()
		if n.P.Toggle && n.P.Checked && !disabled && part != "pressed" {
			part = "on"
		}
		r.drawBox(dst, n.R, c.box(kind, variant, part), sc)
		content := inset(n.R, pad, sc)
		if n.P.Icon != "" {
			if img := r.texture(n.P.Icon); img != nil {
				ib := img.Bounds()
				iw, ih := float64(ib.Dx())*sc, float64(ib.Dy())*sc
				ch := float64(content.H())
				if ih > ch {
					iw, ih = iw*ch/ih, ch
				}
				tw := 0.0
				if n.P.Text != "" {
					tw = r.face(n).Width(n.P.Text) + 6*sc
				}
				x0 := float64(content.X0) + (float64(content.W())-iw-tw)/2
				var op ebiten.DrawImageOptions
				op.Filter = ebiten.FilterLinear
				op.GeoM.Scale(iw/float64(ib.Dx()), ih/float64(ib.Dy()))
				op.GeoM.Translate(math.Round(x0), math.Round(float64(content.Y0)+(float64(content.H())-ih)/2))
				if disabled {
					op.ColorScale.ScaleAlpha(0.5)
				}
				dst.DrawImage(img, &op)
				content.X0 = int(math.Round(x0 + iw + 6*sc))
			}
		}
		r.drawTextIn(dst, n, n.P.Text, content, textCol(part))
		if focus {
			r.ring(dst, n.R, c.box(kind, variant, "focus"), sc)
		}
	case uispec.CheckBox:
		r.drawCheckBox(dst, n, c, sc, state(), focus, textCol)
	case uispec.Slider:
		r.drawSlider(dst, n, c, sc, focus, disabled)
	case uispec.ProgressBar:
		r.drawProgress(dst, n, c, sc)
	case uispec.Image:
		r.drawImage(dst, n, sc)
	case uispec.TextInput:
		r.drawTextInput(dst, n, c, sc, state(), focus, disabled)
	case uispec.ItemList:
		r.drawList(dst, n, c, sc, focus, disabled)
	case uispec.Popup, uispec.Dialog:
		r.drawBox(dst, n.R, c.box(kind, variant, "normal"), sc)
	case uispec.Separator:
		r.drawSeparator(dst, n, c, sc, textCol)
	case uispec.ColorRect:
		r.drawColorRect(dst, n)
	case uispec.RadioButton:
		r.drawRadio(dst, n, c, sc, state(), focus, textCol)
	case uispec.OptionButton:
		r.drawOption(dst, n, c, sc, state(), focus, disabled)
	case uispec.TabContainer:
		r.drawTabs(dst, n, c, sc, focus, disabled)
	case uispec.SpinBox:
		r.drawTextInput(dst, n, c, sc, state(), focus, disabled)
	case uispec.TextArea:
		r.drawArea(dst, n, c, sc, state(), focus, disabled)
	case uispec.Spinner:
		r.drawSpinner(dst, n, c, sc)
	case uispec.Menu:
		r.drawMenu(dst, n, c, sc)
	case uispec.HSplit, uispec.VSplit:
		r.drawDivider(dst, n, c, sc)
	}

	// children, clipped when asked
	if len(n.Kids) == 0 {
		return
	}
	target := dst
	if n.P.Clip || n.Kind == uispec.Scroll || n.Kind == uispec.Popup || n.Kind == uispec.Dialog {
		target = r.clip(dst, n.R)
		if target == nil {
			return
		}
	}
	for _, k := range n.Kids {
		if k.Kind.Floating() {
			continue
		}
		r.drawNode(target, k, false)
	}
	if n.Kind == uispec.Scroll {
		r.drawThumb(dst, n, c, sc)
	}
}

func (r *UIRenderer) drawThumb(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64) {
	th, ok := n.Thumb()
	if !ok {
		return
	}
	b := c.box("Scroll", "", "thumb")
	r.fillRR(dst, float64(th.X0), float64(th.Y0), float64(th.W()), float64(th.H()), float64(th.W())/2, b.Bg)
}
