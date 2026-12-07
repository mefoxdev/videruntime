package runtime

import (
	"image/color"
	"math"

	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
)

// Dynamic 2D light. The scene has a darkness (0 = full daylight, the lighting
// pass is skipped; 1 = pitch black) and a darkness color; any object can give
// light: "light" is the radius in pixels, "light_color" its color. Lights move
// with their objects and change from scripts (a torch flickers with
// `light = 40 + random(0, 6)`), so they are dynamic; there are no shadows.
//
// Everything here is simulation state, sent to the clients of a network game
// like positions; the renderer (light_draw.go) only draws it.

// MaxLight is the largest light radius, in pixels.
const MaxLight = 4096

// defaultLightColor is a warm white.
var defaultLightColor = color.RGBA{0xff, 0xf2, 0xd8, 0xff}

// defaultDarkColor is the color of a dark night.
var defaultDarkColor = color.RGBA{0x06, 0x08, 0x14, 0xff}

// Lighting is the scene-wide part: how dark it is.
type Lighting struct {
	Darkness  float64    // 0..1
	DarkColor color.RGBA // what the unlit world turns into
}

// Ambient is the color the world is multiplied by where no light falls.
func (l Lighting) Ambient() color.RGBA {
	d := math.Max(0, math.Min(1, l.Darkness))
	mix := func(a uint8) uint8 { return uint8(math.Round(255*(1-d) + float64(a)*d)) }
	return color.RGBA{mix(l.DarkColor.R), mix(l.DarkColor.G), mix(l.DarkColor.B), 0xff}
}

// SetDarkness implements vm.Lighting: "set_darkness(amount)" and
// "set_darkness(amount, color)".
func (h *scriptHost) SetDarkness(amount float64, col string) error {
	if math.IsNaN(amount) || amount < 0 || amount > 1 {
		return &vm.HostError{Code: vm.CodeWrongType, Message: "Темнота — число от 0 (день) до 1 (полная тьма).",
			Hint: "Например set_darkness(0.7) — поздний вечер."}
	}
	h.w.Light.Darkness = amount
	if col != "" {
		c, ok := parseColor(col)
		if !ok {
			return &vm.HostError{Code: vm.CodeWrongType, Message: "Не знаю цвет «" + col + "».",
				Hint: "Цвет — имя (blue, purple, ...) или код вроде \"#101830\"."}
		}
		h.w.Light.DarkColor = c
	}
	return nil
}

// Darkness implements vm.Lighting.
func (h *scriptHost) Darkness() float64 { return h.w.Light.Darkness }

func (h *scriptHost) setLight(e *Entity, p vm.Prop, v vm.Value) error {
	if p == vm.PropLightColor {
		c, ok := parseColor(v.S)
		if !ok {
			return &vm.HostError{Code: vm.CodeWrongType, Message: "Не знаю цвет «" + v.S + "».",
				Hint: "Цвет — имя (orange, yellow, cyan, ...) или код вроде \"#ffaa44\"."}
		}
		e.LightColor = c
		return nil
	}
	if v.N < 0 || v.N > MaxLight {
		return &vm.HostError{Code: vm.CodeWrongType, Message: "Радиус света — число от 0 до 4096 пикселей.",
			Hint: "0 — объект не светит; факел — около 48."}
	}
	e.Light = v.N
	return nil
}
