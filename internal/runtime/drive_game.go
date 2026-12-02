package runtime

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/mefoxdev/videruntime/internal/uilayout"
)

// The Ebitengine side of the drive tool (see drive.go).

type gameHost struct{ g *Game }

func (h gameHost) Tick() uint64 { return h.g.Sim.World.Tick }
func (h gameHost) UITree() *uilayout.Tree {
	if ui := h.g.Sim.World.UI(); ui != nil {
		return ui.Tree
	}
	return nil
}
func (h gameHost) TickRateHz() int { return h.g.Sim.World.TickRate }

// EnableDrive turns the drive tool on: the game ignores the real mouse and
// keyboard, runs the steps as its input and saves screenshots of its own frame
// into shotsDir (an existing directory; "" if the steps take none). It is only
// called by vide-run when -drive is given; nothing in a project can reach it.
func (g *Game) EnableDrive(steps []Step, shotsDir string) error {
	if NeedsShots(steps) {
		if shotsDir == "" {
			return errors.New("the steps take screenshots: give -shots <existing directory>")
		}
		st, err := os.Stat(shotsDir)
		if err != nil || !st.IsDir() {
			return errors.New("-shots must be an existing directory")
		}
	}
	g.drive, g.shotsDir = NewDriver(steps), shotsDir
	return nil
}

// driveFrameInput runs the driver for one frame and feeds the UI; it returns
// ebiten.Termination when the script is over.
func (g *Game) driveFrameInput() (uilayout.Result, error) {
	f, done := g.drive.Next(gameHost{g})
	if g.drive.Err != nil {
		return uilayout.Result{}, g.drive.Err
	}
	if done {
		return uilayout.Result{}, ebiten.Termination
	}
	g.pendingShot = f.shot
	var res uilayout.Result
	if ui := g.Sim.World.UI(); ui != nil {
		ui.SetWindow(g.scrW, g.scrH, g.scale)
		in := f.in
		res = ui.Update(&in)
	}
	return res, nil
}

// capture saves the finished frame (the game's own screen image, never a capture of the desktop).
func (g *Game) capture(screen *ebiten.Image) {
	name := g.pendingShot
	g.pendingShot = ""
	b := screen.Bounds()
	pix := make([]byte, 4*b.Dx()*b.Dy())
	screen.ReadPixels(pix)
	img := &image.RGBA{Pix: pix, Stride: 4 * b.Dx(), Rect: image.Rect(0, 0, b.Dx(), b.Dy())}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		g.driveErr = err
		return
	}
	if err := WriteShot(g.shotsDir, name, buf.Bytes()); err != nil {
		g.driveErr = err
	}
}
