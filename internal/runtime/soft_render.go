package runtime

import (
	"image"
	"image/color"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/mefoxdev/vide-formats/scene"
)

// Software rendering: a picture of the world without a GPU or a window, for
// tools that look at the game (the agent and MCP: playtest screenshots,
// headless servers). It draws what the GPU renderer draws (sprites with their
// images and frames, flip and rotation, rectangles, text, light) in game
// pixels, scaled up by an integer factor; the interface layer (UI nodes) is not
// part of it. It is meant to be faithful, not fast.

// MaxSnapshotScale bounds the scale of a snapshot.
const MaxSnapshotScale = 8

var (
	softFontOnce sync.Once
	softFont     *opentype.Font
)

// Snapshot draws the world as the viewer sees it now: view-sized, scale
// screen pixels per game pixel (1..MaxSnapshotScale).
func (w *World) Snapshot(scale int) *image.NRGBA {
	scale = max(1, min(scale, MaxSnapshotScale))
	vw, vh := w.ViewW, w.ViewH
	img := image.NewNRGBA(image.Rect(0, 0, vw*scale, vh*scale))
	fillRect(img, img.Bounds(), color.NRGBA{0x10, 0x11, 0x14, 0xff})
	camX, camY := w.ViewPos(1)
	images := NewImages(w.src)
	k := float64(scale)
	for _, e := range w.DrawList(nil) {
		x, y := (e.X-camX)*k, (e.Y-camY)*k
		if w.TruePixel {
			x, y = math.Round(e.X-camX)*k, math.Round(e.Y-camY)*k
		}
		switch e.Kind {
		case scene.KindSprite:
			softSprite(img, images, e, x, y, k)
		case scene.KindText:
			softText(img, e, x, y, k)
		}
	}
	if w.Light.Darkness > 0 {
		var lights []*Entity
		w.Each(func(e *Entity) {
			if e.Visible && e.Light > 0 {
				lights = append(lights, e)
			}
		})
		softLight(img, w.Light, lights, camX, camY, k)
	}
	return img
}

func fillRect(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

// blend draws c over the pixel at (x, y).
func blend(img *image.NRGBA, x, y int, c color.NRGBA) {
	if c.A == 0 || !(image.Point{x, y}).In(img.Bounds()) {
		return
	}
	if c.A == 0xff {
		img.SetNRGBA(x, y, c)
		return
	}
	d := img.NRGBAAt(x, y)
	a := float64(c.A) / 255
	mix := func(s, t uint8) uint8 { return uint8(math.Round(float64(s)*a + float64(t)*(1-a))) }
	img.SetNRGBA(x, y, color.NRGBA{mix(c.R, d.R), mix(c.G, d.G), mix(c.B, d.B), max(d.A, c.A)})
}

// softSprite draws a sprite whose top-left corner is at (x, y) in img, k
// image pixels per game pixel: each covered pixel samples the source by
// nearest neighbour through the inverse of flip and rotation.
func softSprite(img *image.NRGBA, images *Images, e *Entity, x, y, k float64) {
	w, h := e.W*k, e.H*k
	if w <= 0 || h <= 0 {
		return
	}
	var src image.Image
	if e.Texture != "" {
		if e.Frame > 0 {
			src = images.Frame(e.Texture, e.Frame)
		}
		if src == nil {
			if s, err := images.Get(e.Texture); err == nil {
				src = s
			} else {
				src = image.NewUniform(color.NRGBA{0xff, 0x00, 0xff, 0xff}) // missing texture
			}
		}
	}
	col := color.NRGBAModel.Convert(e.Color).(color.NRGBA)
	a := math.Mod(e.Angle, 360) * math.Pi / 180
	sin, cos := math.Sin(a), math.Cos(a)
	cx, cy := x+w/2, y+h/2
	// bounding box of the turned rectangle
	r := math.Hypot(w, h) / 2
	x0, y0 := int(math.Floor(cx-r)), int(math.Floor(cy-r))
	x1, y1 := int(math.Ceil(cx+r)), int(math.Ceil(cy+r))
	b := img.Bounds()
	x0, y0, x1, y1 = max(x0, b.Min.X), max(y0, b.Min.Y), min(x1, b.Max.X), min(y1, b.Max.Y)
	var sb image.Rectangle
	if src != nil {
		sb = src.Bounds()
	}
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			// back from the screen into the box (center origin, unturned)
			dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
			u, v := dx*cos+dy*sin+w/2, -dx*sin+dy*cos+h/2
			if u < 0 || v < 0 || u >= w || v >= h {
				continue
			}
			if src == nil {
				blend(img, px, py, col)
				continue
			}
			if e.Flip {
				u = w - u
			}
			sx := sb.Min.X + min(int(u/w*float64(sb.Dx())), sb.Dx()-1)
			sy := sb.Min.Y + min(int(v/h*float64(sb.Dy())), sb.Dy()-1)
			blend(img, px, py, color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA))
		}
	}
}

func softText(img *image.NRGBA, e *Entity, x, y, k float64) {
	if e.Text == "" {
		return
	}
	softFontOnce.Do(func() { softFont, _ = opentype.Parse(goregular.TTF) })
	if softFont == nil {
		return
	}
	size := float64(min(max(e.FontSize, 1), 256)) * k
	face, err := opentype.NewFace(softFont, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return
	}
	defer face.Close()
	col := color.NRGBAModel.Convert(e.Color).(color.NRGBA)
	d := &font.Drawer{Dst: img, Src: image.NewUniform(col), Face: face}
	asc := face.Metrics().Ascent
	line := face.Metrics().Height
	py := fixed.I(int(y)) + asc
	for _, s := range splitLines(e.Text) {
		d.Dot = fixed.Point26_6{X: fixed.I(int(x)), Y: py}
		d.DrawString(s)
		py += line
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// softLight multiplies img by the light map of light.go.
func softLight(img *image.NRGBA, lt Lighting, lights []*Entity, camX, camY, k float64) {
	amb := lt.Ambient()
	b := img.Bounds()
	for py := b.Min.Y; py < b.Max.Y; py++ {
		for px := b.Min.X; px < b.Max.X; px++ {
			r, g, bl := float64(amb.R)/255, float64(amb.G)/255, float64(amb.B)/255
			for _, e := range lights {
				cx, cy := (e.X+e.W/2-camX)*k, (e.Y+e.H/2-camY)*k
				d := math.Hypot(float64(px)+0.5-cx, float64(py)+0.5-cy) / (e.Light * k)
				if d >= 1 {
					continue
				}
				v := 1 - d
				v = v * v * (3 - 2*v)
				r += v * float64(e.LightColor.R) / 255
				g += v * float64(e.LightColor.G) / 255
				bl += v * float64(e.LightColor.B) / 255
			}
			c := img.NRGBAAt(px, py)
			mul := func(c uint8, f float64) uint8 { return uint8(math.Round(float64(c) * math.Min(1, f))) }
			img.SetNRGBA(px, py, color.NRGBA{mul(c.R, r), mul(c.G, g), mul(c.B, bl), c.A})
		}
	}
}
