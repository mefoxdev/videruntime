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

const (
	checkSide  = 18.0
	trackThick = 6.0
)

func (r *UIRenderer) drawCheckBox(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, part string, focus bool, textCol func(string) color.RGBA) {
	side := math.Round(checkSide * sc)
	x := float64(n.R.X0)
	y := float64(n.R.Y0) + math.Floor((float64(n.R.H())-side)/2)
	box := uilayout.Rect{X0: int(x), Y0: int(y), X1: int(x + side), Y1: int(y + side)}
	p := part
	if n.P.Checked && part != "disabled" {
		p = "on"
	}
	b := c.box("CheckBox", n.P.Variant, p)
	r.drawBox(dst, box, b, sc)
	if n.P.Checked {
		w := float32(math.Max(2*sc, 1.5))
		m := b.Text
		if m.A == 0 {
			m = color.RGBA{255, 255, 255, 255}
		}
		fx, fy, fs := float32(x), float32(y), float32(side)
		vector.StrokeLine(dst, fx+fs*0.24, fy+fs*0.52, fx+fs*0.43, fy+fs*0.70, w, m, true)
		vector.StrokeLine(dst, fx+fs*0.43, fy+fs*0.70, fx+fs*0.76, fy+fs*0.30, w, m, true)
	}
	if focus {
		r.ring(dst, box, c.box("CheckBox", n.P.Variant, "focus"), sc)
	}
	pad := n.Style().Pad
	text := inset(n.R, [4]float64{pad[0], 0, pad[2], 0}, sc)
	tc := textCol("normal")
	if part == "disabled" {
		tc = textCol("disabled")
	}
	r.drawTextIn(dst, n, n.P.Text, text, tc)
}

func (r *UIRenderer) drawSlider(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, focus, disabled bool) {
	v := n.P.Variant
	rc := n.R
	horiz := !n.P.Vertical
	thick := math.Min(float64(rc.H()), math.Round(checkSide*sc))
	if !horiz {
		thick = math.Min(float64(rc.W()), math.Round(checkSide*sc))
	}
	tt := math.Max(math.Round(trackThick*sc), 2)
	frac := n.SliderFraction()
	trackPart := "track"
	if disabled {
		trackPart = "disabled"
	}
	track, fill := c.box("Slider", v, trackPart), c.box("Slider", v, "fill")
	hp := "handle"
	switch {
	case disabled:
	case n.Pressed:
		hp = "handle_pressed"
	case n.Hover:
		hp = "handle_hover"
	}
	handle := c.box("Slider", v, hp)
	var hx, hy float64
	var tr, fr uilayout.Rect
	if horiz {
		cy := float64(rc.Y0) + float64(rc.H())/2
		half := thick / 2
		hx = float64(rc.X0) + half + frac*(float64(rc.W())-thick)
		hy = cy
		tr = uilayout.Rect{X0: rc.X0, Y0: int(math.Round(cy - tt/2)), X1: rc.X1, Y1: int(math.Round(cy + tt/2))}
		fr = uilayout.Rect{X0: rc.X0, Y0: tr.Y0, X1: int(math.Round(hx)), Y1: tr.Y1}
	} else {
		cx := float64(rc.X0) + float64(rc.W())/2
		half := thick / 2
		hy = float64(rc.Y1) - half - frac*(float64(rc.H())-thick)
		hx = cx
		tr = uilayout.Rect{X0: int(math.Round(cx - tt/2)), Y0: rc.Y0, X1: int(math.Round(cx + tt/2)), Y1: rc.Y1}
		fr = uilayout.Rect{X0: tr.X0, Y0: int(math.Round(hy)), X1: tr.X1, Y1: rc.Y1}
	}
	r.drawBox(dst, tr, track, sc)
	if !disabled && !fr.Empty() {
		r.drawBox(dst, fr, fill, sc)
	}
	d := thick - 2*sc
	hr := uilayout.Rect{X0: int(math.Round(hx - d/2)), Y0: int(math.Round(hy - d/2)), X1: int(math.Round(hx + d/2)), Y1: int(math.Round(hy + d/2))}
	handle.Radius = float64(hr.W()) / 2 / sc
	r.drawBox(dst, hr, handle, sc)
	if focus {
		rr := uilayout.Rect{X0: hr.X0 - 2, Y0: hr.Y0 - 2, X1: hr.X1 + 2, Y1: hr.Y1 + 2}
		fb := c.box("Slider", v, "focus")
		fb.Radius = float64(rr.W()) / 2 / sc
		r.ring(dst, rr, fb, sc)
	}
}

func (r *UIRenderer) drawProgress(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64) {
	v := n.P.Variant
	r.drawBox(dst, n.R, c.box("ProgressBar", v, "normal"), sc)
	frac := 0.0
	if n.P.Max > n.P.Min {
		frac = math.Min(math.Max((n.P.Value-n.P.Min)/(n.P.Max-n.P.Min), 0), 1)
	}
	fill := c.box("ProgressBar", v, "fill")
	rc := n.R
	if n.P.Vertical {
		h := int(math.Round(float64(rc.H()) * frac))
		if h < 1 {
			return
		}
		rc.Y0 = rc.Y1 - h
	} else {
		w := int(math.Round(float64(rc.W()) * frac))
		if w < 1 {
			return
		}
		rc.X1 = rc.X0 + w
	}
	if n.P.Color != nil {
		fill.Bg = *n.P.Color
	}
	r.drawBox(dst, rc, fill, sc)
}

func (r *UIRenderer) drawImage(dst *ebiten.Image, n *uilayout.Node, sc float64) {
	if n.P.Texture == "" {
		return
	}
	img := r.texture(n.P.Texture)
	tint := color.RGBA{255, 255, 255, 255}
	if n.P.Color != nil {
		tint = *n.P.Color
	}
	rc := n.R
	if img == nil {
		r.fillRR(dst, float64(rc.X0), float64(rc.Y0), float64(rc.W()), float64(rc.H()), 0, color.RGBA{255, 0, 255, 255}) // missing texture
		return
	}
	if n.P.Patch != [4]int{} {
		r.drawPatch(dst, img, rc, n.P.Patch, sc, tint)
		return
	}
	b := img.Bounds()
	iw, ih := float64(b.Dx()), float64(b.Dy())
	bw, bh := float64(rc.W()), float64(rc.H())
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterLinear
	if sc == math.Round(sc) {
		op.Filter = ebiten.FilterNearest
	}
	op.ColorScale.ScaleWithColor(tint)
	target := dst
	switch n.P.Fit {
	case uispec.FitContain, uispec.FitCover:
		k := math.Min(bw/iw, bh/ih)
		if n.P.Fit == uispec.FitCover {
			k = math.Max(bw/iw, bh/ih)
			target = r.clip(dst, rc)
			if target == nil {
				return
			}
		}
		op.GeoM.Scale(k, k)
		op.GeoM.Translate(float64(rc.X0)+(bw-iw*k)/2, float64(rc.Y0)+(bh-ih*k)/2)
		target.DrawImage(img, &op)
	case uispec.FitKeep:
		k := sc
		target = r.clip(dst, rc)
		if target == nil {
			return
		}
		op.GeoM.Scale(k, k)
		op.GeoM.Translate(math.Round(float64(rc.X0)+(bw-iw*k)/2), math.Round(float64(rc.Y0)+(bh-ih*k)/2))
		target.DrawImage(img, &op)
	case uispec.FitTile:
		target = r.clip(dst, rc)
		if target == nil {
			return
		}
		tw, th := iw*sc, ih*sc
		count := 0
		for y := float64(rc.Y0); y < float64(rc.Y1) && count < 4096; y += th {
			for x := float64(rc.X0); x < float64(rc.X1) && count < 4096; x += tw {
				op.GeoM.Reset()
				op.GeoM.Scale(sc, sc)
				op.GeoM.Translate(x, y)
				target.DrawImage(img, &op)
				count++
			}
		}
	default:
		op.GeoM.Scale(bw/iw, bh/ih)
		op.GeoM.Translate(float64(rc.X0), float64(rc.Y0))
		dst.DrawImage(img, &op)
	}
}

func (r *UIRenderer) drawTextInput(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, part string, focus, disabled bool) {
	v := n.P.Variant
	kind := string(n.Kind)
	boxPart := part
	if focus && !disabled {
		boxPart = "focus"
	}
	b := c.box(kind, v, boxPart)
	r.drawBox(dst, n.R, b, sc)
	pad := n.Style().Pad
	content := inset(n.R, pad, sc)
	if n.Kind == uispec.SpinBox {
		r.drawSpinArrows(dst, n, c, sc, disabled)
		content.X1 -= int(math.Round(n.SpinArrowWidth() * sc))
	}
	if content.Empty() {
		return
	}
	face := r.face(n)
	target := r.clip(dst, content)
	if target == nil {
		return
	}
	text := n.P.Text
	if n.Kind == uispec.SpinBox && !focus {
		text = r.spinText(n)
	}
	if n.P.Password {
		me, ok := r.mask[n]
		if !ok || me.src != text {
			me = maskEntry{text, uifont.Mask(text)}
			if len(r.mask) > 256 {
				clear(r.mask)
			}
			r.mask[n] = me
		}
		text = me.masked
	}
	lh := face.LineHeight()
	ty := float64(content.Y0) + (float64(content.H())-lh)/2
	ox := float64(content.X0) - n.TextScroll()*sc
	col := c.themes.TextColor(kind, v, boxPart)
	if n.P.Color != nil {
		col = *n.P.Color
	}
	if disabled {
		col = c.themes.TextColor(kind, v, "disabled")
	}
	if focus && !disabled {
		if from, to := n.SelectionRange(); from != to {
			sel := c.box(kind, v, "selection")
			x0, x1 := ox+n.PrefixWidth(from)*sc, ox+n.PrefixWidth(to)*sc
			r.fillRR(target, math.Round(x0), ty, math.Round(x1-x0), lh, 0, sel.Bg)
		}
	}
	if text == "" && !focus && n.P.Placeholder != "" {
		ph := c.box(kind, v, "title").Text
		if ph.A == 0 {
			ph = color.RGBA{0x8f, 0x99, 0xad, 0xff}
		}
		face.Draw(target, n.P.Placeholder, ox, ty, ph)
	} else {
		face.Draw(target, text, ox, ty, col)
	}
	if focus && !disabled && math.Mod(r.now, 1.06) < 0.53 {
		cb := c.box(kind, v, "caret").Bg
		if cb.A == 0 {
			cb = col
		}
		cx := math.Round(ox + n.CaretX()*sc)
		r.fillRR(target, cx, ty, math.Max(math.Round(1.5*sc), 1), lh, 0, cb)
	}
}

func (r *UIRenderer) drawList(dst *ebiten.Image, n *uilayout.Node, c *themeChain, sc float64, focus, disabled bool) {
	v := n.P.Variant
	r.drawBox(dst, n.R, c.box("ItemList", v, "normal"), sc)
	target := r.clip(dst, n.R)
	if target == nil {
		return
	}
	g := n.Geom()
	from, to := g.Window(n.ScrollY, len(n.Items))
	face := r.face(n)
	lh := face.LineHeight()
	titleCol := c.themes.TextColor("ItemList", v, "item")
	subCol := c.box("ItemList", v, "title").Text
	if subCol.A == 0 {
		subCol = color.RGBA{0x8f, 0x99, 0xad, 0xff}
	}
	hover := n.HoverItem()
	rnd := func(f float64) int { return uilayout.Round(f, sc) }
	for i := from; i < to; i++ {
		x, y, w, h := n.ItemRect(g, i)
		rc := uilayout.Rect{X0: rnd(x), Y0: rnd(y), X1: rnd(x + w), Y1: rnd(y + h)}
		part := "item"
		switch {
		case i == n.Selected:
			part = "item_selected"
		case i == hover && !disabled:
			part = "item_hover"
		}
		b := c.box("ItemList", v, part)
		r.drawBox(target, rc, b, sc)
		r.Items++
		it := n.Items[i]
		content := inset(rc, b.Pad, sc)
		card := h >= w
		textX, textW := float64(content.X0), float64(content.W())
		textTop := float64(content.Y0)
		blockH := lh
		if it.Sub != "" {
			blockH += lh
		}
		if it.Icon != "" {
			if img := r.texture(it.Icon); img != nil {
				ib := img.Bounds()
				var side float64
				var ix, iy float64
				if card {
					side = math.Min(float64(content.W()), float64(content.H())-blockH-4*sc)
					ix, iy = float64(content.X0)+(float64(content.W())-side)/2, float64(content.Y0)
					textTop = iy + side + 4*sc
				} else {
					side = float64(content.H())
					ix, iy = float64(content.X0), float64(content.Y0)
					textX += side + 8*sc
					textW -= side + 8*sc
				}
				if side > 0 {
					k := math.Min(side/float64(ib.Dx()), side/float64(ib.Dy()))
					var op ebiten.DrawImageOptions
					op.Filter = ebiten.FilterLinear
					op.GeoM.Scale(k, k)
					op.GeoM.Translate(math.Round(ix+(side-float64(ib.Dx())*k)/2), math.Round(iy+(side-float64(ib.Dy())*k)/2))
					target.DrawImage(img, &op)
				}
			} else {
				_ = it
			}
		}
		if !card || it.Icon == "" {
			textTop = float64(content.Y0) + (float64(content.H())-blockH)/2
		}
		sub := r.clip(target, rc)
		if sub == nil {
			continue
		}
		tc := titleCol
		if b.Text.A != 0 {
			tc = b.Text
		}
		face.Draw(sub, r.ellipsize(face, it.Title, textW), textX, textTop, tc)
		if it.Sub != "" {
			face.Draw(sub, r.ellipsize(face, it.Sub, textW), textX, textTop+lh, subCol)
		}
	}
	if th, ok := n.Thumb(); ok {
		tb := c.box("Scroll", "", "thumb")
		r.fillRR(dst, float64(th.X0), float64(th.Y0), float64(th.W()), float64(th.H()), float64(th.W())/2, tb.Bg)
	}
	if focus {
		r.ring(dst, n.R, c.box("ItemList", v, "focus"), sc)
	}
}

func (r *UIRenderer) drawTooltip(dst *ebiten.Image, u *UI, text string, px, py float64) {
	sc := r.scale()
	if r.tip.chain == nil {
		r.tip.chain = &themeChain{themes: uispec.Themes{u.themeForScene(), uispec.DefaultTheme()}, boxes: map[boxKey]uispec.RBox{}}
	}
	c := r.tip.chain
	b := c.box(uispec.TooltipType, "", "normal")
	size := 13.0
	if _, s := c.themes.FontOf(uispec.TooltipType, ""); s > 0 {
		size = s
	}
	face := u.fonts.Default().Face(size * sc)
	tc := &r.tip
	if tc.text != text || tc.face != face || tc.w != sc {
		tc.text, tc.face, tc.w = text, face, sc
		tc.lines = uifont.Wrap(face, text, 320*sc)
		tc.tw, tc.th = uifont.Size(face, tc.lines)
	}
	lines, w, h := tc.lines, tc.tw, tc.th
	pw, ph := w+(b.Pad[0]+b.Pad[2])*sc, h+(b.Pad[1]+b.Pad[3])*sc
	x, y := px+14*sc, py+18*sc
	win := dst.Bounds()
	if x+pw > float64(win.Max.X) {
		x = float64(win.Max.X) - pw - 2
	}
	if y+ph > float64(win.Max.Y) {
		y = py - ph - 6*sc
	}
	rc := uilayout.Rect{X0: int(math.Round(x)), Y0: int(math.Round(y)), X1: int(math.Round(x + pw)), Y1: int(math.Round(y + ph))}
	r.drawBox(dst, rc, b, sc)
	col := c.themes.TextColor(uispec.TooltipType, "", "normal")
	ty := y + b.Pad[1]*sc
	for _, l := range lines {
		face.Draw(dst, l, x+b.Pad[0]*sc, ty, col)
		ty += face.LineHeight()
	}
}
