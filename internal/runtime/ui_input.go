package runtime

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/mefoxdev/videruntime/internal/uilayout"
)

// The Ebitengine side of the UI input: reading the devices of one frame into a
// uilayout.Input and handing the result back to the game's own input.

type uiKeyMap struct {
	k    ebiten.Key
	ui   uilayout.Key
	name string // the game key it hides ("" none)
}

var uiKeys = []uiKeyMap{
	{ebiten.KeyTab, uilayout.KeyTab, "tab"}, {ebiten.KeyArrowLeft, uilayout.KeyLeft, "left"},
	{ebiten.KeyArrowRight, uilayout.KeyRight, "right"}, {ebiten.KeyArrowUp, uilayout.KeyUp, "up"},
	{ebiten.KeyArrowDown, uilayout.KeyDown, "down"}, {ebiten.KeyEnter, uilayout.KeyEnter, "enter"},
	{ebiten.KeyNumpadEnter, uilayout.KeyEnter, "enter"}, {ebiten.KeySpace, uilayout.KeySpace, "space"},
	{ebiten.KeyEscape, uilayout.KeyEscape, "escape"}, {ebiten.KeyBackspace, uilayout.KeyBackspace, "backspace"},
	{ebiten.KeyDelete, uilayout.KeyDelete, ""}, {ebiten.KeyHome, uilayout.KeyHome, ""}, {ebiten.KeyEnd, uilayout.KeyEnd, ""},
	{ebiten.KeyPageUp, uilayout.KeyPageUp, ""}, {ebiten.KeyPageDown, uilayout.KeyPageDown, ""},
	{ebiten.KeyA, uilayout.KeyA, ""}, {ebiten.KeyC, uilayout.KeyC, ""}, {ebiten.KeyV, uilayout.KeyV, ""}, {ebiten.KeyX, uilayout.KeyX, ""},
}

var gamepadKeys = []struct {
	b  ebiten.StandardGamepadButton
	ui uilayout.Key
}{
	{ebiten.StandardGamepadButtonLeftTop, uilayout.KeyUp}, {ebiten.StandardGamepadButtonLeftBottom, uilayout.KeyDown},
	{ebiten.StandardGamepadButtonLeftLeft, uilayout.KeyLeft}, {ebiten.StandardGamepadButtonLeftRight, uilayout.KeyRight},
	{ebiten.StandardGamepadButtonRightBottom, uilayout.KeyEnter}, {ebiten.StandardGamepadButtonRightRight, uilayout.KeyEscape},
}

const (
	keyRepeatDelay = 24 // frames before a held key repeats
	keyRepeatEvery = 4
)

// readUIInput reads the real devices.
func (g *Game) readUIInput(ui *UI) *uilayout.Input {
	in := &uilayout.Input{Now: time.Since(g.t0).Seconds()}
	x, y := ebiten.CursorPosition()
	in.MouseDown = ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
	in.RightDown = ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight)
	if ids := ebiten.AppendTouchIDs(nil); len(ids) > 0 {
		x, y = ebiten.TouchPosition(ids[0])
		in.MouseDown, in.Touch = true, true
	}
	in.MouseX, in.MouseY = float64(x), float64(y)
	in.WheelX, in.WheelY = ebiten.Wheel()
	in.Shift = ebiten.IsKeyPressed(ebiten.KeyShift)
	in.Ctrl = ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	for _, km := range uiKeys {
		d := inpututil.KeyPressDuration(km.k)
		if d == 1 || (d > keyRepeatDelay && (d-keyRepeatDelay)%keyRepeatEvery == 0 && km.k != ebiten.KeyEscape) {
			in.Keys = append(in.Keys, km.ui)
		}
	}
	for _, id := range ebiten.AppendGamepadIDs(nil) {
		if !ebiten.IsStandardGamepadLayoutAvailable(id) {
			continue
		}
		for _, b := range gamepadKeys {
			if inpututil.IsStandardGamepadButtonJustPressed(id, b.b) {
				in.Keys = append(in.Keys, b.ui)
			}
		}
	}
	if !in.Ctrl {
		in.Text = string(ebiten.AppendInputChars(nil))
	}
	in.Paste = ui.Clipboard()
	return in
}

// updateUI feeds a frame of input to the UI and applies what it says to the
// game's own input state.
func (g *Game) updateUI(ui *UI) uilayout.Result {
	ui.SetWindow(g.scrW, g.scrH, g.scale)
	in := g.readUIInput(ui)
	res := ui.Update(in)
	if in.MouseDown && !g.uiPrev {
		g.uiOwns = res.MouseCaptured
	}
	if !in.MouseDown {
		g.uiOwns = false
	}
	g.uiPrev = in.MouseDown
	if res.SetClipboard {
		ui.SetClipboard(res.Clipboard)
	}
	for _, km := range uiKeys {
		if km.name != "" && res.KeyUsed[km.ui] {
			g.uiMasked[km.name] = true
		}
	}
	switch res.Cursor {
	case uilayout.CursorText:
		ebiten.SetCursorShape(ebiten.CursorShapeText)
	case uilayout.CursorHand:
		ebiten.SetCursorShape(ebiten.CursorShapePointer)
	case uilayout.CursorResizeH:
		ebiten.SetCursorShape(ebiten.CursorShapeEWResize)
	case uilayout.CursorResizeV:
		ebiten.SetCursorShape(ebiten.CursorShapeNSResize)
	default:
		ebiten.SetCursorShape(ebiten.CursorShapeDefault)
	}
	return res
}
