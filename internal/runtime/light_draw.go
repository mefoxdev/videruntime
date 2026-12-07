package runtime

import (
	"image"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// lightPass draws the lighting of light.go over a drawn view: a light map is
// filled with the ambient color, every light adds a soft disc to it, and the
// map multiplies the view. Presentation only.
type lightPass struct {
	list []*Entity
	disc *ebiten.Image // a white disc fading to black at its edge
	lmap *ebiten.Image // the light map, the size of the view
}

// lightDisc is the side of the disc texture.
const lightDisc = 256

// multiply is the blend dst = src * dst for the light map.
var multiply = ebiten.Blend{
	BlendFactorSourceRGB:        ebiten.BlendFactorDestinationColor,
	BlendFactorSourceAlpha:      ebiten.BlendFactorZero,
	BlendFactorDestinationRGB:   ebiten.BlendFactorZero,
	BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
	BlendOperationRGB:           ebiten.BlendOperationAdd,
	BlendOperationAlpha:         ebiten.BlendOperationAdd,
}

// collect gathers the visible entities that give light.
func (l *lightPass) collect(each func(func(*Entity))) {
	l.list = l.list[:0]
	each(func(e *Entity) {
		if e.Visible && e.Light > 0 {
			l.list = append(l.list, e)
		}
	})
}

func discImage() *ebiten.Image {
	img := image.NewRGBA(image.Rect(0, 0, lightDisc, lightDisc))
	c := float64(lightDisc) / 2
	for y := 0; y < lightDisc; y++ {
		for x := 0; x < lightDisc; x++ {
			d := math.Hypot(float64(x)+0.5-c, float64(y)+0.5-c) / c
			v := 0.0
			if d < 1 {
				v = 1 - d
				v = v * v * (3 - 2*v) // smoothstep: a soft edge, a bright middle
			}
			b := uint8(math.Round(v * 255))
			img.SetRGBA(x, y, color.RGBA{b, b, b, 0xff})
		}
	}
	return ebiten.NewImageFromImage(img)
}

// drawLights lights dst with l.list as seen from (camX, camY).
func (g *renderer) drawLights(dst *ebiten.Image, lt Lighting, camX, camY, alpha, scale float64) {
	l := &g.lights
	b := dst.Bounds()
	if l.lmap == nil || l.lmap.Bounds() != b {
		if l.lmap != nil {
			l.lmap.Deallocate()
		}
		l.lmap = ebiten.NewImage(b.Dx(), b.Dy())
	}
	if l.disc == nil {
		l.disc = discImage()
	}
	l.lmap.Fill(lt.Ambient())
	vw, vh := float64(b.Dx()), float64(b.Dy())
	for _, e := range l.list {
		x, y := e.Lerp(alpha)
		cx, cy := (x+e.W/2-camX)*scale, (y+e.H/2-camY)*scale
		r := e.Light * scale
		if cx+r < 0 || cy+r < 0 || cx-r > vw || cy-r > vh {
			continue
		}
		op := &ebiten.DrawImageOptions{Blend: ebiten.BlendLighter, Filter: ebiten.FilterLinear}
		k := 2 * r / lightDisc
		op.GeoM.Scale(k, k)
		op.GeoM.Translate(cx-r, cy-r)
		op.ColorScale.ScaleWithColor(e.LightColor)
		l.lmap.DrawImage(l.disc, op)
	}
	dst.DrawImage(l.lmap, &ebiten.DrawImageOptions{Blend: multiply})
}

// textureFrame is texture for frame n of an animated .vimg (frame 0 is the
// texture itself).
func (g *renderer) textureFrame(rel string, n int) *ebiten.Image {
	if n <= 0 {
		return g.texture(rel)
	}
	key := rel + "#" + itoa(n)
	if t, ok := g.tex[key]; ok {
		return t
	}
	var t *ebiten.Image
	if img := g.images.Frame(rel, n); img != nil {
		t = ebiten.NewImageFromImage(img)
	} else {
		t = g.texture(rel)
	}
	g.tex[key] = t
	return t
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
