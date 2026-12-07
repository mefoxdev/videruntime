package runtime

import (
	"bytes"
	"image/color"
	"io"
	"log"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/mefoxdev/vide-formats/scene"
	"github.com/mefoxdev/videruntime/internal/uilayout"
)

// Game is the Ebitengine front end: it feeds real elapsed time to the
// simulation in Update and draws the world in Draw. It holds no game rules.
type Game struct {
	Sim *Sim
	*renderer
	view  *ebiten.Image // offscreen, ViewW x ViewH
	last  time.Time
	scale float64 // device scale factor, for Layout
	scrW  int     // size of the window in layout pixels, as of the last Layout
	scrH  int

	uiR      *UIRenderer
	uiPrev   bool            // the pointer was down in the previous frame
	uiOwns   bool            // the current press belongs to the UI: the game does not see it
	uiMasked map[string]bool // game keys the UI used and that stay hidden until released
	t0       time.Time

	// server is the game server when the game runs as one (NewHostGame)
	server *Server

	// the drive tool (drive.go); nil in a normal run
	drive       *Driver
	shotsDir    string
	pendingShot string
	driveErr    error
}

// NewGame prepares a game for a loaded world.
func NewGame(w *World, src *Source) *Game {
	return &Game{
		Sim: NewSim(w), renderer: newRenderer(src), scale: 1,
		uiR: NewUIRenderer(), uiMasked: map[string]bool{}, t0: time.Now(),
	}
}

// NewHostGame runs the game as a server on this computer: the player at the
// keyboard joins it as LocalPlayer, and others can join over the network once
// Listen is called (see Server). root is the project folder.
func NewHostGame(w *World, src *Source, root string, logf func(string)) (*Game, error) {
	s, err := NewServer(w, root, true, logf)
	if err != nil {
		return nil, err
	}
	g := NewGame(w, src)
	g.Sim, g.server = s.Sim, s
	return g, nil
}

// Server is the game server of a game made by NewHostGame, nil otherwise.
func (g *Game) Server() *Server { return g.server }

// localInput is where the keyboard and mouse of this computer go: the input
// of the local player in a game with players, the world's input otherwise.
func (g *Game) localInput() (*InputState, bool) {
	w := g.Sim.World
	if w.players != nil {
		in := w.PlayerInput(w.Viewer)
		return in, in != nil
	}
	in, ok := w.Input.(*InputState)
	return in, ok
}

// renderer draws entities: the part of drawing that a local game and the
// client of a network game share. It is presentation only.
type renderer struct {
	images  *Images
	tex     map[string]*ebiten.Image
	face    *text.GoTextFaceSource
	faces   map[int]*text.GoTextFace
	drawBuf []*Entity
	lights  lightPass
}

func newRenderer(src *Source) *renderer {
	face, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		log.Fatal(err)
	}
	return &renderer{images: NewImages(src), tex: map[string]*ebiten.Image{}, face: face, faces: map[int]*text.GoTextFace{}}
}

// Run opens the window and runs the game until it is closed.
func (g *Game) Run() error {
	w := g.Sim.World
	k := max(1, min(1280/w.ViewW, 720/w.ViewH))
	ebiten.SetWindowTitle(w.Name + " - ViDe2D")
	ebiten.SetWindowSize(w.ViewW*k, w.ViewH*k)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetTPS(ebiten.SyncWithFPS) // Update once per frame; the Clock makes the steps fixed
	err := ebiten.RunGame(g)
	if cerr := g.Close(); cerr != nil {
		log.Printf("memory of the game was not saved: %v", cerr)
	}
	return err
}

// Close ends the game: it saves the memory of the game (and waits until it is
// on disk), silences the sounds and stops the store's background writer. Call
// it when the game is left, whoever runs it: Run does it itself, a shell that
// runs the game inside its own window (Game used as an ebiten.Game without
// Run) must call it. It is safe to call more than once.
func (g *Game) Close() error {
	if g.server != nil {
		g.server.Close()
	}
	w := g.Sim.World
	err := w.Flush()
	w.StopSound()
	if c, ok := w.opts.Store.(io.Closer); ok {
		if cerr := c.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

// Update runs the due simulation steps. Wall-clock time is read only here, at
// the edge, and handed to the Clock as a duration.
func (g *Game) Update() error {
	// Escape belongs to the scripts; Ctrl+Q (or closing the window) quits.
	if ebiten.IsKeyPressed(ebiten.KeyControl) && ebiten.IsKeyPressed(ebiten.KeyQ) {
		return ebiten.Termination
	}
	w := g.Sim.World
	var res uilayout.Result
	if g.drive != nil { // scripted input instead of the real devices
		if g.driveErr != nil {
			return g.driveErr
		}
		var err error
		if res, err = g.driveFrameInput(); err != nil {
			return err
		}
	} else if ui := w.UI(); ui != nil {
		res = g.updateUI(ui)
	}
	if in, ok := g.localInput(); ok && g.drive == nil {
		if res.WantsText {
			releaseKeys(in) // a text field is typing: the game's keys stay still
		} else {
			pollKeys(in, g.uiMasked)
		}
		pollMouse(in, Fit(g.scrW, g.scrH, w.ViewW, w.ViewH, w.ImageMode), g.uiOwns)
	}
	now := time.Now()
	dt := time.Duration(0)
	if !g.last.IsZero() {
		dt = now.Sub(g.last)
	}
	g.last = now
	if g.server != nil {
		_, err := g.server.Update(dt)
		return err
	}
	_, err := g.Sim.Update(dt)
	return err
}

// Layout gives the window's size in device pixels, so that the integer scale
// of pixel mode is a whole number of real screen pixels.
func (g *Game) Layout(w, h int) (int, int) { g.scrW, g.scrH = w, h; return w, h }

// LayoutF is Layout in device-independent units; see Layout.
func (g *Game) LayoutF(w, h float64) (float64, float64) {
	if s := ebiten.Monitor().DeviceScaleFactor(); s > 0 {
		g.scale = s
	}
	sw, sh := math.Ceil(w*g.scale), math.Ceil(h*g.scale)
	g.scrW, g.scrH = int(sw), int(sh)
	return sw, sh
}

// Draw renders the world into the view image and scales it into the window.
func (g *Game) Draw(screen *ebiten.Image) {
	w := g.Sim.World
	if g.view == nil || g.view.Bounds().Dx() != w.ViewW || g.view.Bounds().Dy() != w.ViewH {
		// the first frame, or a new scene with another view size: the window keeps its size
		if g.view != nil {
			g.view.Deallocate()
		}
		g.view = ebiten.NewImage(w.ViewW, w.ViewH)
	}
	g.view.Fill(color.RGBA{0x10, 0x11, 0x14, 0xff})
	g.drawWorld(g.view, g.Sim.Clock.Alpha())
	defer func() {
		if ui := w.UI(); ui != nil {
			now := time.Since(g.t0).Seconds()
			if g.drive != nil {
				now = g.drive.Clock()
			}
			g.uiR.Draw(screen, ui, now)
		}
		if g.pendingShot != "" {
			g.capture(screen)
		}
	}()

	screen.Fill(color.Black) // letterbox bars
	b := screen.Bounds()
	p := Fit(b.Dx(), b.Dy(), w.ViewW, w.ViewH, w.ImageMode)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	if w.ImageMode == scene.ImageNormal {
		op.Filter = ebiten.FilterLinear
	}
	op.GeoM.Scale(p.Scale, p.Scale)
	op.GeoM.Translate(p.X, p.Y)
	screen.DrawImage(g.view, op)
}

func (g *Game) drawWorld(dst *ebiten.Image, alpha float64) {
	w := g.Sim.World
	g.drawBuf = w.DrawList(g.drawBuf)
	camX, camY := w.ViewPos(alpha)
	g.drawEntities(dst, g.drawBuf, camX, camY, alpha, w.ImageMode != scene.ImageNormal)
	if w.Light.Darkness > 0 {
		g.lights.collect(w.Each)
		g.drawLights(dst, w.Light, camX, camY, alpha)
	}
}

// drawEntities draws list (in draw order) into dst seen from camera (camX, camY).
func (g *renderer) drawEntities(dst *ebiten.Image, list []*Entity, camX, camY, alpha float64, pixel bool) {
	filter := ebiten.FilterLinear
	if pixel {
		filter = ebiten.FilterNearest
	}
	for _, e := range list {
		x, y := e.Lerp(alpha)
		x, y = x-camX, y-camY
		if pixel {
			x, y = math.Round(x), math.Round(y) // whole-pixel placement
		}
		switch e.Kind {
		case scene.KindSprite:
			g.drawSprite(dst, e, x, y, filter)
		case scene.KindText:
			g.drawText(dst, e, x, y)
		}
	}
}

func (g *renderer) drawSprite(dst *ebiten.Image, e *Entity, x, y float64, filter ebiten.Filter) {
	if e.W <= 0 || e.H <= 0 {
		return
	}
	col := e.Color
	if e.Texture != "" {
		if img := g.textureFrame(e.Texture, e.Frame); img != nil {
			b := img.Bounds()
			op := &ebiten.DrawImageOptions{Filter: filter} // pixel mode: nearest sampling, rotated too
			op.GeoM = drawGeoFlip(float64(b.Dx()), float64(b.Dy()), e.W, e.H, x, y, e.Angle, e.Flip)
			dst.DrawImage(img, op)
			return
		}
		col = color.RGBA{0xff, 0x00, 0xff, 0xff} // missing texture
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM = drawGeo(1, 1, e.W, e.H, x, y, e.Angle) // a plain rectangle looks the same mirrored
	op.ColorScale.ScaleWithColor(col)
	dst.DrawImage(pixelImage(), op)
}

var white *ebiten.Image

func pixelImage() *ebiten.Image {
	if white == nil {
		white = ebiten.NewImage(1, 1)
		white.Fill(color.White)
	}
	return white
}

func (g *renderer) drawText(dst *ebiten.Image, e *Entity, x, y float64) {
	size := min(max(e.FontSize, 1), 256) // the cache key is the clamped size
	f := g.faces[size]
	if f == nil {
		f = &text.GoTextFace{Source: g.face, Size: float64(size)}
		g.faces[size] = f
	}
	op := &text.DrawOptions{}
	// the text is turned around the center of its box (width and height of the object)
	if e.W > 0 && e.H > 0 {
		op.GeoM = drawGeo(e.W, e.H, e.W, e.H, x, y, e.Angle)
	} else {
		op.GeoM.Translate(x, y)
	}
	op.ColorScale.ScaleWithColor(e.Color)
	text.Draw(dst, e.Text, f, op)
}

// texture returns the GPU image for rel, or nil if it cannot be loaded.
func (g *renderer) texture(rel string) *ebiten.Image {
	if t, ok := g.tex[rel]; ok {
		return t
	}
	var t *ebiten.Image
	if img, err := g.images.Get(rel); err != nil {
		log.Printf("texture %s: %v", rel, err)
	} else {
		t = ebiten.NewImageFromImage(img)
	}
	g.tex[rel] = t
	return t
}
