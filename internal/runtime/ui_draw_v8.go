package runtime

import (
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

// Drawing of the version 8 kinds.

type spinEntry struct {
	val         float64
	prefix, suf string
	step        float64
	out         string
}

// spinText is the text a SpinBox shows when it is not being edited (cached).
func (r *UIRenderer) spinText(n *uilayout.Node) string {
	e, ok := r.spin[n]
	if ok && e.val == n.P.Value && e.prefix == n.P.Prefix && e.suf == n.P.Suffix && e.step == n.P.Step {
		return e.out
	}
	if len(r.spin) > 256 {
		clear(r.spin)
	}
	e = spinEntry{n.P.Value, n.P.Prefix, n.P.Suffix, n.P.Step, n.P.Prefix + n.FormatSpin() + n.P.Suffix}
	r.spin[n] = e
	return e.out
}

func fade(c color.RGBA, a float64) color.RGBA {
	c.A = uint8(math.Min(float64(c.A)*a, 255))
	return c
}

func (r *UIRenderer) drawSeparator(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, textCol func(string) color.RGBA) {
	b := c.box("Separator", n.P.Variant, "normal")
	col := b.Bg
	if n.P.Color != nil {
		col = *n.P.Color
	}
	th := math.Max(math.Round(math.Max(b.BorderW, 1)*sc), 1)
	rc := inset(n.R, b.Pad, sc)
	if n.P.Vertical {
		x := float64(n.R.X0) + math.Floor((float64(n.R.W())-th)/2)
		r.fillRR(dst, x, float64(n.R.Y0), th, float64(n.R.H()), 0, col)
		return
	}
	y := float64(n.R.Y0) + math.Floor((float64(n.R.H())-th)/2)
	r.fillRR(dst, float64(rc.X0), y, float64(rc.W()), th, 0, col)
}

func (r *UIRenderer) drawColorRect(dst *ebiten.Image, n *uilayout.Node) {
	c1 := color.RGBA{0x4f, 0x9d, 0xff, 0xff}
	if n.P.Color != nil {
		c1 = *n.P.Color
	}
	x0, y0, x1, y1 := float32(n.R.X0), float32(n.R.Y0), float32(n.R.X1), float32(n.R.Y1)
	if n.P.Color2 == nil {
		r.fillRR(dst, float64(x0), float64(y0), float64(x1-x0), float64(y1-y0), 0, c1)
		return
	}
	c2 := *n.P.Color2
	cv := func(c color.RGBA) (float32, float32, float32, float32) {
		return float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255, float32(c.A) / 255
	}
	var colA, colB [4]float32
	colA[0], colA[1], colA[2], colA[3] = cv(c1)
	colB[0], colB[1], colB[2], colB[3] = cv(c2)
	// vertex colors: horizontal gradient left->right, vertical top->bottom
	pick := func(right, bottom bool) [4]float32 {
		if (n.P.Vertical && bottom) || (!n.P.Vertical && right) {
			return colB
		}
		return colA
	}
	mk := func(x, y float32, col [4]float32) ebiten.Vertex {
		return ebiten.Vertex{DstX: x, DstY: y, SrcX: 1, SrcY: 1, ColorR: col[0], ColorG: col[1], ColorB: col[2], ColorA: col[3]}
	}
	vs := []ebiten.Vertex{mk(x0, y0, pick(false, false)), mk(x1, y0, pick(true, false)), mk(x0, y1, pick(false, true)), mk(x1, y1, pick(true, true))}
	dst.DrawTriangles(vs, []uint16{0, 1, 2, 1, 3, 2}, r.whiteImage(), &ebiten.DrawTrianglesOptions{})
}

func (r *UIRenderer) drawRadio(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, part string, focus bool, textCol func(string) color.RGBA) {
	side := math.Round(checkSide * sc)
	x := float64(n.R.X0)
	y := float64(n.R.Y0) + math.Floor((float64(n.R.H())-side)/2)
	box := uilayout.Rect{X0: int(x), Y0: int(y), X1: int(x + side), Y1: int(y + side)}
	p := part
	if n.P.Checked && part != "disabled" {
		p = "on"
	}
	b := c.box("RadioButton", n.P.Variant, p)
	b.Radius = side / 2 / sc
	r.drawBox(dst, box, b, sc)
	if n.P.Checked {
		dot := side * 0.5
		col := b.Text
		if col.A == 0 {
			col = color.RGBA{0x4f, 0x9d, 0xff, 0xff}
		}
		r.fillRR(dst, x+(side-dot)/2, y+(side-dot)/2, dot, dot, dot/2, col)
	}
	if focus {
		fb := c.box("RadioButton", n.P.Variant, "focus")
		fb.Radius = side / 2 / sc
		r.ring(dst, box, fb, sc)
	}
	pad := n.Style().Pad
	tc := textCol("normal")
	if part == "disabled" {
		tc = textCol("disabled")
	}
	r.drawTextIn(dst, n, n.P.Text, inset(n.R, [4]float64{pad[0], 0, pad[2], 0}, sc), tc)
}

func (r *UIRenderer) chevron(dst *ebiten.Image, cx, cy, size float64, up bool, w float32, col color.RGBA) {
	d := float32(size)
	dy := d
	if up {
		dy = -dy
	}
	fx, fy := float32(cx), float32(cy)
	vector.StrokeLine(dst, fx-d, fy-dy/2, fx, fy+dy/2, w, col, true)
	vector.StrokeLine(dst, fx, fy+dy/2, fx+d, fy-dy/2, w, col, true)
}

func (r *UIRenderer) drawOption(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, part string, focus, disabled bool) {
	v := n.P.Variant
	if n.DropdownOpen() && !disabled {
		part = "pressed"
	}
	b := c.box("OptionButton", v, part)
	r.drawBox(dst, n.R, b, sc)
	text, col := "", c.themes.TextColor("OptionButton", v, part)
	if n.P.Color != nil {
		col = *n.P.Color
	}
	if i := n.P.Selected - 1; i >= 0 && i < len(n.Items) {
		text = n.Items[i].Title
	} else {
		text = n.P.Placeholder
		if ph := c.box("OptionButton", v, "title").Text; ph.A != 0 {
			col = ph
		}
	}
	r.drawTextIn(dst, n, text, inset(n.R, n.Style().Pad, sc), col)
	ac := c.box("OptionButton", v, "title").Text
	if ac.A == 0 {
		ac = col
	}
	r.chevron(dst, float64(n.R.X1)-17*sc, float64(n.R.Y0+n.R.Y1)/2, 4.5*sc, false, float32(math.Max(1.6*sc, 1.2)), ac)
	if focus {
		r.ring(dst, n.R, c.box("OptionButton", v, "focus"), sc)
	}
}

func (r *UIRenderer) drawTabs(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, focus, disabled bool) {
	v := n.P.Variant
	r.drawBox(dst, n.R, c.box("TabContainer", v, "normal"), sc)
	barH := math.Round(n.TabBarHeight() * sc)
	bar := c.box("TabContainer", v, "bar")
	if bar.Border.A != 0 && bar.BorderW > 0 {
		th := math.Max(math.Round(bar.BorderW*sc), 1)
		r.fillRR(dst, float64(n.R.X0), float64(n.R.Y0)+barH-th, float64(n.R.W()), th, 0, bar.Border)
	}
	face := r.face(n)
	cur := n.P.Selected - 1
	for i := range n.Kids {
		x0, x1 := n.TabExtent(i)
		rc := uilayout.Rect{X0: n.R.X0 + int(math.Round(x0*sc)), Y0: n.R.Y0, X1: n.R.X0 + int(math.Round(x1*sc)), Y1: n.R.Y0 + int(barH)}
		part := "tab"
		switch {
		case i == cur:
			part = "tab_selected"
		case n.Hover && n.HoverItem() == i && !disabled:
			part = "tab_hover"
		}
		b := c.box("TabContainer", v, part)
		line := b.BorderW
		b.BorderW = 0
		rc2 := rc
		if i == cur && line > 0 {
			rc2.Y1 -= int(math.Round(line * sc))
		}
		r.drawBox(dst, rc2, b, sc)
		if i == cur && line > 0 && b.Border.A != 0 {
			th := math.Max(math.Round(line*sc), 1)
			r.fillRR(dst, float64(rc.X0), float64(rc.Y1)-th, float64(rc.W()), th, 0, b.Border)
		}
		tc := b.Text
		if disabled {
			tc = c.themes.TextColor("TabContainer", v, "disabled")
		}
		lh := face.LineHeight()
		face.Draw(dst, n.TabTitle(i), float64(rc.X0)+(float64(rc.W())-face.Width(n.TabTitle(i)))/2, float64(rc.Y0)+(float64(rc.H())-lh)/2, tc)
		if focus && i == cur {
			r.ring(dst, rc, c.box("TabContainer", v, "focus"), sc)
		}
	}
}

func (r *UIRenderer) drawSpinArrows(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, disabled bool) {
	v := n.P.Variant
	aw := math.Round(n.SpinArrowWidth() * sc)
	m := math.Round(3 * sc)
	x0 := float64(n.R.X1) - aw - m + 1
	h := float64(n.R.H()) - 2*m
	px, py := r.u.Tree.Pointer()
	for i := 0; i < 2; i++ {
		y0 := float64(n.R.Y0) + m + float64(i)*h/2
		rc := uilayout.Rect{X0: int(x0), Y0: int(math.Round(y0)) + 1, X1: int(x0 + aw), Y1: int(math.Round(y0 + h/2))}
		in := px >= float64(rc.X0) && px < float64(rc.X1) && py >= float64(rc.Y0) && py < float64(rc.Y1)
		part := "button"
		switch {
		case disabled:
		case in && n.Pressed:
			part = "button_pressed"
		case in && n.Hover:
			part = "button_hover"
		}
		b := c.box("SpinBox", v, part)
		r.drawBox(dst, rc, b, sc)
		col := b.Text
		if col.A == 0 {
			col = color.RGBA{0xaa, 0xb2, 0xc4, 0xff}
		}
		r.chevron(dst, float64(rc.X0+rc.X1)/2, float64(rc.Y0+rc.Y1)/2, 3*sc, i == 0, float32(math.Max(1.5*sc, 1.2)), col)
	}
}

func (r *UIRenderer) drawArea(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, part string, focus, disabled bool) {
	v := n.P.Variant
	boxPart := part
	if focus && !disabled {
		boxPart = "focus"
	}
	r.drawBox(dst, n.R, c.box("TextArea", v, boxPart), sc)
	content := inset(n.R, n.Style().Pad, sc)
	target := r.clip(dst, content)
	if target == nil {
		return
	}
	face := r.face(n)
	lh := face.LineHeight()
	col := c.themes.TextColor("TextArea", v, boxPart)
	if n.P.Color != nil {
		col = *n.P.Color
	}
	if disabled {
		col = c.themes.TextColor("TextArea", v, "disabled")
	}
	lines := n.AreaLines()
	pad := n.Style().Pad
	top := float64(n.R.Y0) + (pad[1]-n.ScrollY)*sc
	ox := float64(content.X0) - n.TextScroll()*sc
	first := max(int(math.Floor((float64(content.Y0)-top)/lh)), 0)
	if n.P.Text == "" && !focus && n.P.Placeholder != "" {
		ph := c.box("TextArea", v, "title").Text
		if ph.A == 0 {
			ph = color.RGBA{0x8f, 0x99, 0xad, 0xff}
		}
		face.Draw(target, n.P.Placeholder, ox, top, ph)
	}
	for i := first; i < len(lines); i++ {
		y := top + float64(i)*lh
		if y > float64(content.Y1) {
			break
		}
		if focus && !disabled {
			if a, b, ok := n.AreaSelection(i); ok {
				sel := c.box("TextArea", v, "selection")
				x0, x1 := ox+n.AreaX(i, lines[i].A+a)*sc, ox+n.AreaX(i, lines[i].A+b)*sc
				if b == lines[i].B-lines[i].A && lines[i].Hard {
					x1 += 4 * sc // the selected line feed
				}
				r.fillRR(target, math.Round(x0), y, math.Round(x1-x0), lh, 0, sel.Bg)
			}
		}
		face.Draw(target, lines[i].Text, ox, y, col)
	}
	if focus && !disabled && math.Mod(r.now, 1.06) < 0.53 {
		cb := c.box("TextArea", v, "caret").Bg
		if cb.A == 0 {
			cb = col
		}
		line, x := n.AreaCaret()
		r.fillRR(target, math.Round(ox+x*sc), top+float64(line)*lh, math.Max(math.Round(1.5*sc), 1), lh, 0, cb)
	}
	if th, ok := n.Thumb(); ok {
		tb := c.box("Scroll", "", "thumb")
		r.fillRR(dst, float64(th.X0), float64(th.Y0), float64(th.W()), float64(th.H()), float64(th.W())/2, tb.Bg)
	}
}

func (r *UIRenderer) drawSpinner(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64) {
	col := c.themes.TextColor("Spinner", n.P.Variant, "normal")
	if n.P.Color != nil {
		col = *n.P.Color
	}
	cx, cy := float64(n.R.X0+n.R.X1)/2, float64(n.R.Y0+n.R.Y1)/2
	rad := math.Min(float64(n.R.W()), float64(n.R.H()))/2 - 1*sc
	if rad < 2 {
		return
	}
	const spokes = 12
	head := r.u.anim * n.P.Speed * 2 * math.Pi
	w := float32(math.Max(rad/6, 1.5))
	for i := 0; i < spokes; i++ {
		a := head - float64(i)*2*math.Pi/spokes
		cc := fade(col, 1-float64(i)/float64(spokes)*0.9)
		s, co := math.Sincos(a)
		vector.StrokeLine(dst, float32(cx+co*rad*0.55), float32(cy+s*rad*0.55), float32(cx+co*rad), float32(cy+s*rad), w, cc, true)
	}
}

func (r *UIRenderer) drawMenu(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64) {
	v := n.P.Variant
	r.drawBox(dst, n.R, c.box("Menu", v, "normal"), sc)
	face := r.face(n)
	lh := face.LineHeight()
	st := n.Style()
	rows := n.MenuRows()
	item := c.box("Menu", v, "item")
	hov := c.box("Menu", v, "item_hover")
	dis := c.box("Menu", v, "item_disabled")
	sep := c.box("Menu", v, "separator")
	sub := c.box("Menu", v, "title").Text
	if sub.A == 0 {
		sub = color.RGBA{0x8f, 0x99, 0xad, 0xff}
	}
	checkCol := 0.0
	for _, it := range n.Items {
		if it.Check {
			checkCol = lh + 6
			break
		}
	}
	for i, it := range n.Items {
		if i+1 >= len(rows) {
			break
		}
		y0 := float64(n.R.Y0) + math.Round(rows[i]*sc)
		y1 := float64(n.R.Y0) + math.Round(rows[i+1]*sc)
		rc := uilayout.Rect{X0: n.R.X0 + int(math.Round(st.Pad[0]*sc)), Y0: int(y0), X1: n.R.X1 - int(math.Round(st.Pad[2]*sc)), Y1: int(y1)}
		if it.Sep {
			th := math.Max(math.Round(math.Max(sep.BorderW, 1)*sc), 1)
			r.fillRR(dst, float64(rc.X0)+sep.Pad[0]*sc, y0+math.Floor((y1-y0-th)/2), float64(rc.W())-(sep.Pad[0]+sep.Pad[2])*sc, th, 0, sep.Bg)
			continue
		}
		tc := item.Text
		isHover := n.Hover && n.HoverItem() == i || n.HoverItem() == i
		if it.Disabled {
			tc = dis.Text
		} else if isHover {
			r.drawBox(dst, rc, hov, sc)
			if hov.Text.A != 0 {
				tc = hov.Text
			}
		}
		x := float64(rc.X0) + st.Pad2[0]*sc
		ty := y0 + (y1-y0-lh)/2
		if it.Check && it.Checked {
			w := float32(math.Max(1.8*sc, 1.3))
			fx, fy, fs := float32(x), float32(ty), float32(lh)
			vector.StrokeLine(dst, fx+fs*0.15, fy+fs*0.55, fx+fs*0.35, fy+fs*0.75, w, tc, true)
			vector.StrokeLine(dst, fx+fs*0.35, fy+fs*0.75, fx+fs*0.75, fy+fs*0.28, w, tc, true)
		}
		face.Draw(dst, it.Title, x+checkCol*sc, ty, tc)
		if it.Sub != "" {
			sc2 := sub
			if it.Disabled {
				sc2 = dis.Text
			} else if isHover && hov.Text.A != 0 {
				sc2 = fade(hov.Text, 0.8)
			}
			face.Draw(dst, it.Sub, float64(rc.X1)-st.Pad2[2]*sc-face.Width(it.Sub), ty, sc2)
		}
	}
}

func (r *UIRenderer) drawDivider(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64) {
	d := n.Divider()
	if d.Empty() {
		return
	}
	px, py := r.u.Tree.Pointer()
	col := c.box("Separator", "", "normal").Bg
	if n.DividerHit(px, py) {
		col = c.box("Button", "", "on").Bg
	}
	w, h := float64(d.W()), float64(d.H())
	if n.Kind == uispec.HSplit {
		th := math.Max(math.Round(2*sc), 1)
		r.fillRR(dst, float64(d.X0)+math.Floor((w-th)/2), float64(d.Y0), th, h, th/2, col)
		return
	}
	th := math.Max(math.Round(2*sc), 1)
	r.fillRR(dst, float64(d.X0), float64(d.Y0)+math.Floor((h-th)/2), w, th, th/2, col)
}

func (r *UIRenderer) drawToasts(dst *ebiten.Image, u *UI, now float64) {
	texts, alphas := u.ActiveToasts(now)
	if len(texts) == 0 {
		return
	}
	sc := r.scale()
	if r.tip.chain == nil {
		r.tip.chain = &themeChain{themes: uispec.Themes{u.themeForScene(), uispec.DefaultTheme()}, boxes: map[boxKey]uispec.RBox{}}
	}
	c := r.tip.chain
	b0 := c.box(uispec.ToastType, "", "normal")
	size := 14.0
	if _, s := c.themes.FontOf(uispec.ToastType, ""); s > 0 {
		size = s
	}
	face := u.fonts.Default().Face(size * sc)
	win := dst.Bounds()
	lh := face.LineHeight()
	y := float64(win.Max.Y) - 24*sc
	maxW := float64(win.Dx())*0.8 - (b0.Pad[0]+b0.Pad[2])*sc
	for i := len(texts) - 1; i >= 0; i-- {
		a := alphas[i]
		b := b0
		b.Bg, b.Border = fade(b.Bg, a), fade(b.Border, a)
		if b.Shadow != nil {
			s := *b.Shadow
			s.Color = fade(s.Color, a)
			b.Shadow = &s
		}
		text := r.ellipsize(face, texts[i], maxW)
		w := face.Width(text) + (b.Pad[0]+b.Pad[2])*sc
		h := lh + (b.Pad[1]+b.Pad[3])*sc
		x := float64(win.Min.X) + (float64(win.Dx())-w)/2
		y -= h
		rc := uilayout.Rect{X0: int(math.Round(x)), Y0: int(math.Round(y)), X1: int(math.Round(x + w)), Y1: int(math.Round(y + h))}
		r.drawBox(dst, rc, b, sc)
		face.Draw(dst, text, x+b.Pad[0]*sc, y+b.Pad[1]*sc, fade(c.themes.TextColor(uispec.ToastType, "", "normal"), a))
		y -= 8 * sc
	}
}

var _ = uifont.Ellipsis
