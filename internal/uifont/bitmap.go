package uifont

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/mefoxdev/vide-formats/uispec"
)

// BitmapExt is the file name suffix of a pixel font description.
const BitmapExt = ".pxfont.json"

// BitmapSpec is the JSON description of a pixel font (docs/ui.md, section 7):
// a PNG sheet whose cells are CellW x CellH pixels, read left to right, top to
// bottom, holding the glyphs of Chars in order. The glyph pixels should be
// white or any gray on a transparent background: the text color multiplies
// them.
//
//	{"version":1, "image":"assets/fonts/tiny.png", "cell_w":6, "cell_h":8,
//	 "chars":" !\"#$%...", "ascent":7, "spacing":1, "advance":{"i":4,"l":4,"W":7}}
type BitmapSpec struct {
	Version  int            `json:"version"`
	Image    string         `json:"image"`
	CellW    int            `json:"cell_w"`
	CellH    int            `json:"cell_h"`
	Chars    string         `json:"chars"`
	Ascent   int            `json:"ascent,omitempty"`  // baseline row inside a cell (default: CellH)
	Spacing  int            `json:"spacing,omitempty"` // extra pixels between glyphs
	Advance  map[string]int `json:"advance,omitempty"` // per-character advance in pixels (default CellW)
	Fallback string         `json:"fallback,omitempty"`
}

// ParseBitmapSpec reads and validates a pixel font description.
func ParseBitmapSpec(data []byte) (*BitmapSpec, error) {
	if len(data) > uispec.MaxThemeBytes {
		return nil, errors.New("pixel font description is too large")
	}
	var s BitmapSpec
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("invalid pixel font: %w", err)
	}
	if s.Version != 1 {
		return nil, fmt.Errorf("invalid pixel font: version must be 1, got %d", s.Version)
	}
	if !uispec.CleanRel(s.Image) {
		return nil, fmt.Errorf("invalid pixel font: bad image path %q", s.Image)
	}
	if s.CellW < 1 || s.CellH < 1 || s.CellW > 256 || s.CellH > 256 {
		return nil, errors.New("invalid pixel font: cell size must be 1..256")
	}
	if !utf8.ValidString(s.Chars) || s.Chars == "" {
		return nil, errors.New("invalid pixel font: chars must be non-empty valid text")
	}
	if n := utf8.RuneCountInString(s.Chars); n > uispec.MaxBitmapGlyphs {
		return nil, fmt.Errorf("invalid pixel font: more than %d glyphs", uispec.MaxBitmapGlyphs)
	}
	if s.Ascent < 0 || s.Ascent > s.CellH || s.Spacing < 0 || s.Spacing > 32 {
		return nil, errors.New("invalid pixel font: bad ascent or spacing")
	}
	seen := map[rune]bool{}
	for _, r := range s.Chars {
		if seen[r] {
			return nil, fmt.Errorf("invalid pixel font: %q appears twice in chars", r)
		}
		seen[r] = true
	}
	for k, v := range s.Advance {
		if utf8.RuneCountInString(k) != 1 || !seen[[]rune(k)[0]] || v < 0 || v > 256 {
			return nil, fmt.Errorf("invalid pixel font: bad advance entry %q", k)
		}
	}
	if s.Fallback != "" && (utf8.RuneCountInString(s.Fallback) != 1 || !seen[[]rune(s.Fallback)[0]]) {
		return nil, errors.New("invalid pixel font: fallback must be one of the chars")
	}
	return &s, nil
}

// DecodeSheet decodes the PNG of a pixel font, refusing huge images before
// allocating them.
func DecodeSheet(data []byte) (image.Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("pixel font image: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > uispec.MaxBitmapPixels {
		return nil, fmt.Errorf("pixel font image is too large (%dx%d)", cfg.Width, cfg.Height)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("pixel font image: %w", err)
	}
	return img, nil
}

// BitmapFont is a pixel font. Its faces draw the glyphs at an integer
// magnification with nearest-neighbour sampling.
type BitmapFont struct {
	spec   *BitmapSpec
	img    image.Image
	sheet  *ebiten.Image         // made on first draw
	subs   map[int]*ebiten.Image // glyph sub-images, made once
	cols   int
	index  map[rune]int
	faces  map[int]*bitmapFace
	cellsY int
}

// NewBitmap builds a pixel font from its description and decoded sheet.
func NewBitmap(spec *BitmapSpec, img image.Image) (*BitmapFont, error) {
	b := img.Bounds()
	cols, rows := b.Dx()/spec.CellW, b.Dy()/spec.CellH
	n := utf8.RuneCountInString(spec.Chars)
	if cols < 1 || rows < 1 || cols*rows < n {
		return nil, fmt.Errorf("pixel font image %dx%d holds %d cells of %dx%d but chars has %d glyphs", b.Dx(), b.Dy(), cols*rows, spec.CellW, spec.CellH, n)
	}
	f := &BitmapFont{spec: spec, cols: cols, cellsY: rows, index: map[rune]int{}, faces: map[int]*bitmapFace{}}
	i := 0
	for _, r := range spec.Chars {
		f.index[r] = i
		i++
	}
	f.img = img
	return f, nil
}

// Face returns the font at the integer magnification closest to px/CellH
// (at least 1): pixel fonts only scale by whole numbers.
func (f *BitmapFont) Face(px float64) Face {
	k := 1
	if !math.IsNaN(px) && px > 0 {
		k = int(math.Round(px / float64(f.spec.CellH)))
	}
	k = min(max(k, 1), 16)
	return f.Scale(k)
}

// Scale returns the face magnified by k (1..16).
func (f *BitmapFont) Scale(k int) Face {
	if v, ok := f.faces[k]; ok {
		return v
	}
	v := &bitmapFace{f: f, k: k}
	f.faces[k] = v
	return v
}

type bitmapFace struct {
	f *BitmapFont
	k int
}

func (b *bitmapFace) LineHeight() float64 { return float64(b.f.spec.CellH * b.k) }
func (b *bitmapFace) Ascent() float64 {
	a := b.f.spec.Ascent
	if a == 0 {
		a = b.f.spec.CellH
	}
	return float64(a * b.k)
}

func (b *bitmapFace) glyph(r rune) (int, bool) {
	if i, ok := b.f.index[r]; ok {
		return i, true
	}
	if fb := b.f.spec.Fallback; fb != "" {
		i, ok := b.f.index[[]rune(fb)[0]]
		return i, ok
	}
	return 0, false
}

func (b *bitmapFace) advance(r rune) int {
	s := b.f.spec
	if a, ok := s.Advance[string(r)]; ok {
		return a + s.Spacing
	}
	return s.CellW + s.Spacing
}

func (b *bitmapFace) Width(s string) float64 {
	w := 0
	for _, r := range s {
		w += b.advance(r)
	}
	return float64(w * b.k)
}

func (b *bitmapFace) Draw(dst *ebiten.Image, s string, x, y float64, c color.Color) {
	spec := b.f.spec
	if b.f.sheet == nil {
		b.f.sheet = ebiten.NewImageFromImage(b.f.img)
	}
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterNearest
	cx := math.Round(x)
	cy := math.Round(y)
	for _, r := range s {
		if i, ok := b.glyph(r); ok && r != ' ' {
			sx, sy := (i%b.f.cols)*spec.CellW, (i/b.f.cols)*spec.CellH
			sub := b.f.subs[i]
			if sub == nil {
				if b.f.subs == nil {
					b.f.subs = map[int]*ebiten.Image{}
				}
				sub = b.f.sheet.SubImage(image.Rect(sx, sy, sx+spec.CellW, sy+spec.CellH)).(*ebiten.Image)
				b.f.subs[i] = sub
			}
			op.GeoM.Reset()
			op.GeoM.Scale(float64(b.k), float64(b.k))
			op.GeoM.Translate(cx, cy)
			op.ColorScale.Reset()
			op.ColorScale.ScaleWithColor(c)
			dst.DrawImage(sub, &op)
		}
		cx += float64(b.advance(r) * b.k)
	}
}
