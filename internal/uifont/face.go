// Package uifont loads and measures the fonts of the ViDe2D UI (docs/ui.md,
// section 7): vector fonts (TTF/OTF through Ebitengine's text/v2) and pixel
// fonts (a PNG sheet plus a JSON glyph table), text wrapping, ellipsis and
// caret math. Measuring needs no window or GPU, so layout can be tested
// headless; only Draw needs an *ebiten.Image.
package uifont

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
)

// Face is a font at one size, measured and drawn in device pixels.
type Face interface {
	// LineHeight is the distance between two lines.
	LineHeight() float64
	// Ascent is the distance from the top of a line to its baseline.
	Ascent() float64
	// Width is the width of one line of text (no line breaks).
	Width(s string) float64
	// Draw draws one line with its top-left corner at (x, y).
	Draw(dst *ebiten.Image, s string, x, y float64, c color.Color)
}

// Measurer is the part of a Face that layout needs.
type Measurer interface {
	LineHeight() float64
	Width(s string) float64
}
