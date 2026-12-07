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
	view    *ebiten.Image // offscreen: the view in game pixels (true pixel) or window pixels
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

// Draw renders the world into the window (see present).
func (g *Game) Draw(screen *ebiten.Image) {
	w := g.Sim.World
	alpha := g.Sim.Clock.Alpha()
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
	camX, camY := w.ViewPos(alpha)
	g.drawBuf = w.DrawList(g.drawBuf)
	var lights func(func(*Entity))
	if w.Light.Darkness > 0 {
		lights = w.Each
	}
	g.present(screen, viewSpec{w: w.ViewW, h: w.ViewH, mode: w.ImageMode, truePixel: w.TruePixel,
		camX: camX, camY: camY, alpha: alpha, light: w.Light}, g.drawBuf, lights)
}

// viewSpec is what present needs to know about the view.
type viewSpec struct {
	w, h       int
	mode       scene.ImageMode
	truePixel  bool
	camX, camY float64
	alpha      float64
	light      Lighting
}

// present draws the world (list, in draw order, and the lights of each) into
// the window. In true pixel the world is drawn into an image of exactly the
// view's size, everything placed on whole pixels, and that image is scaled up:
// one game pixel is always one square of screen pixels. Otherwise the world is
// drawn at the window's resolution: movement, rotation and light are smooth
// (pixel images stay sharp: they are still sampled by nearest neighbour).
func (g *renderer) present(screen *ebiten.Image, v viewSpec, list []*Entity, lights func(func(*Entity))) {
	pixelImages := v.mode != scene.ImageNormal
	screen.Fill(color.Black) // letterbox bars
	b := screen.Bounds()
	p := Fit(b.Dx(), b.Dy(), v.w, v.h, v.mode)
	scale, vw, vh := 1.0, v.w, v.h
	if !v.truePixel {
		scale, vw, vh = p.Scale, max(1, int(math.Ceil(p.W))), max(1, int(math.Ceil(p.H)))
	}
	if g.view == nil || g.view.Bounds().Dx() != vw || g.view.Bounds().Dy() != vh {
		// the first frame, a new scene or a new window size
		if g.view != nil {
			g.view.Deallocate()
		}
		g.view = ebiten.NewImage(vw, vh)
	}
	g.view.Fill(color.RGBA{0x10, 0x11, 0x14, 0xff})
	g.drawEntities(g.view, list, v.camX, v.camY, v.alpha, pixelImages, v.truePixel, scale)
	if lights != nil {
		g.lights.collect(lights)
		g.drawLights(g.view, v.light, v.camX, v.camY, v.alpha, scale)
	}
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	if v.truePixel {
		if !pixelImages {
			op.Filter = ebiten.FilterLinear
		}
		op.GeoM.Scale(p.Scale, p.Scale)
	}
	op.GeoM.Translate(p.X, p.Y)
	screen.DrawImage(g.view, op)
}

// drawEntities draws list (in draw order) into dst seen from camera (camX,
// camY); scale is the size of a game pixel in dst. snap puts every object on
// whole game pixels (true pixel); pixelImages samples images by nearest
// neighbour.
func (g *renderer) drawEntities(dst *ebiten.Image, list []*Entity, camX, camY, alpha float64, pixelImages, snap bool, scale float64) {
	filter := ebiten.FilterLinear
	if pixelImages {
		filter = ebiten.FilterNearest
	}
	for _, e := range list {
		x, y := e.Lerp(alpha)
		x, y = x-camX, y-camY
		if snap {
			x, y = math.Round(x), math.Round(y) // whole-pixel placement
		}
		switch e.Kind {
		case scene.KindSprite:
			g.drawSprite(dst, e, x, y, filter, scale)
		case scene.KindText:
			g.drawText(dst, e, x, y, scale)
		}
	}
}

func (g *renderer) drawSprite(dst *ebiten.Image, e *Entity, x, y float64, filter ebiten.Filter, scale float64) {
	if e.W <= 0 || e.H <= 0 {
		return
	}
	col := e.Color
	if e.Texture != "" {
		if img := g.textureFrame(e.Texture, e.Frame); img != nil {
			b := img.Bounds()
			op := &ebiten.DrawImageOptions{Filter: filter} // pixel mode: nearest sampling, rotated too
			op.GeoM = drawGeoFlip(float64(b.Dx()), float64(b.Dy()), e.W, e.H, x, y, e.Angle, e.Flip)
			op.GeoM.Scale(scale, scale)
			dst.DrawImage(img, op)
			return
		}
		col = color.RGBA{0xff, 0x00, 0xff, 0xff} // missing texture
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM = drawGeo(1, 1, e.W, e.H, x, y, e.Angle) // a plain rectangle looks the same mirrored
	op.GeoM.Scale(scale, scale)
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

func (g *renderer) drawText(dst *ebiten.Image, e *Entity, x, y, scale float64) {
	size := min(max(e.FontSize, 1), 256)
	// at a scale the glyphs are made at the size they appear, so they stay sharp
	px := min(max(int(math.Round(float64(size)*scale)), 1), 2048) // the cache key is the clamped size
	f := g.faces[px]
	if f == nil {
		f = &text.GoTextFace{Source: g.face, Size: float64(px)}
		g.faces[px] = f
	}
	k := float64(px) / float64(size) // glyph pixels per game pixel
	op := &text.DrawOptions{}
	op.GeoM.Scale(1/k, 1/k) // glyph pixels to game pixels
	// the text is turned around the center of its box (width and height of the object)
	if e.W > 0 && e.H > 0 {
		op.GeoM.Concat(drawGeo(e.W, e.H, e.W, e.H, x, y, e.Angle))
	} else {
		op.GeoM.Translate(x, y)
	}
	op.GeoM.Scale(scale, scale)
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
