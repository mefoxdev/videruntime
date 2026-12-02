package uifont

import (
	"bytes"
	_ "embed"
	"fmt"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"

	"github.com/mefoxdev/vide-formats/uispec"
)

// DefaultTTF is the built-in font: Noto Sans Regular (SIL Open Font License
// 1.1, see fonts/OFL.txt), about 500 KB, with Latin, Cyrillic and Greek.
//
//go:embed fonts/NotoSans-Regular.ttf
var DefaultTTF []byte

// VectorFont is a TTF/OTF font that can make faces of any size.
type VectorFont struct {
	src   *text.GoTextFaceSource
	faces map[float64]*vectorFace
}

// NewVector parses a TTF/OTF (or a collection's first font). Untrusted data:
// the size is limited and a parser panic becomes an error.
func NewVector(data []byte) (f *VectorFont, err error) {
	if len(data) == 0 || len(data) > uispec.MaxFontBytes {
		return nil, fmt.Errorf("font file must be between 1 byte and %d bytes", uispec.MaxFontBytes)
	}
	defer func() {
		if r := recover(); r != nil {
			f, err = nil, fmt.Errorf("not a usable font file (%v)", r)
		}
	}()
	src, err := text.NewGoTextFaceSource(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("not a usable font file: %w", err)
	}
	return &VectorFont{src: src, faces: map[float64]*vectorFace{}}, nil
}

// Face returns the font at a size in device pixels (4..2048; other values are
// clamped). Faces are cached per size.
func (f *VectorFont) Face(px float64) Face {
	if math.IsNaN(px) {
		px = 12
	}
	px = math.Min(math.Max(px, 2), 2048)
	if v, ok := f.faces[px]; ok {
		return v
	}
	if len(f.faces) > 64 { // sizes come from scripts: do not grow forever
		clear(f.faces)
	}
	g := &text.GoTextFace{Source: f.src, Size: px}
	m := g.Metrics()
	v := &vectorFace{face: g, asc: m.HAscent, lh: m.HAscent + m.HDescent + m.HLineGap, cache: map[string]float64{}}
	f.faces[px] = v
	return v
}

type vectorFace struct {
	face   *text.GoTextFace
	asc    float64
	lh     float64
	cache  map[string]float64
	bytes  int // total length of the cached keys
	scratc text.DrawOptions
}

// The width cache is bounded by entries and by the total size of its keys, so a
// 100 KB text measured by prefixes cannot fill the memory.
const (
	maxWidthCache      = 8192
	maxWidthCacheBytes = 1 << 20
)

func (v *vectorFace) LineHeight() float64 { return v.lh }
func (v *vectorFace) Ascent() float64     { return v.asc }

func (v *vectorFace) Width(s string) float64 {
	if s == "" {
		return 0
	}
	if w, ok := v.cache[s]; ok {
		return w
	}
	w := text.Advance(s, v.face)
	if len(s) > 4096 {
		return w // too long to be worth remembering
	}
	if len(v.cache) >= maxWidthCache || v.bytes+len(s) > maxWidthCacheBytes {
		clear(v.cache)
		v.bytes = 0
	}
	v.cache[s] = w
	v.bytes += len(s)
	return w
}

func (v *vectorFace) Draw(dst *ebiten.Image, s string, x, y float64, c color.Color) {
	if s == "" {
		return
	}
	op := &v.scratc
	*op = text.DrawOptions{}
	op.GeoM.Translate(math.Round(x), math.Round(y))
	op.ColorScale.ScaleWithColor(c)
	text.Draw(dst, s, v.face, op)
}
