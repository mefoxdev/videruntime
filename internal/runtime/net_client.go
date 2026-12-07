package runtime

import (
	"bufio"
	"errors"
	"fmt"
	"image/color"
	"math"
	"net"
	"sort"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/mefoxdev/vide-formats/scene"
)

// Client is the connection of a player to a game server.
type Client struct {
	ID   int
	Rate int

	conn  net.Conn
	w     *bufio.Writer
	snaps chan *netSnap
	errc  chan error
	out   chan *netMsg
}

// Dial connects to the game server at addr with the game in the project
// folder root (the client must have the same game files as the server).
func Dial(addr, root string) (*Client, error) {
	hash, err := GameHash(root)
	if err != nil {
		return nil, fmt.Errorf("cannot read the game: %w", err)
	}
	conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return nil, err
	}
	r, w := bufio.NewReader(conn), bufio.NewWriter(conn)
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := writeMsg(w, &netMsg{T: "hello", V: ProtocolVersion, Game: hash}); err != nil {
		conn.Close()
		return nil, err
	}
	m, err := readMsg(r, maxServerMsg)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("the server did not answer: %w", err)
	}
	if m.T == "reject" {
		conn.Close()
		return nil, fmt.Errorf("сервер не пустил: %s", m.Why)
	}
	if m.T != "welcome" || m.ID <= 0 {
		conn.Close()
		return nil, errors.New("the server answered something strange")
	}
	conn.SetDeadline(time.Time{})
	c := &Client{ID: m.ID, Rate: m.Rate, conn: conn, w: w, snaps: make(chan *netSnap, 256),
		errc: make(chan error, 1), out: make(chan *netMsg, 64)}
	go func() { // reader
		for {
			m, err := readMsg(r, maxServerMsg)
			if err != nil {
				c.errc <- fmt.Errorf("связь с сервером потеряна: %w", err)
				close(c.snaps)
				return
			}
			switch m.T {
			case "snap":
				if m.Snap != nil {
					c.snaps <- m.Snap
				}
			case "reject":
				c.errc <- fmt.Errorf("сервер отключил: %s", m.Why)
				close(c.snaps)
				return
			}
		}
	}()
	go func() { // writer
		for m := range c.out {
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if writeMsg(w, m) != nil {
				conn.Close()
				return
			}
		}
	}()
	return c, nil
}

// Send queues the keys that went down and up.
func (c *Client) Send(down, up []string) {
	if len(down)+len(up) == 0 {
		return
	}
	select {
	case c.out <- &netMsg{T: "in", Down: down, Up: up}:
	default: // the network is stuck; the next change goes out later
	}
}

// Close leaves the game.
func (c *Client) Close() {
	select {
	case c.out <- &netMsg{T: "bye"}:
	default:
	}
	time.Sleep(50 * time.Millisecond) // let "bye" go out
	c.conn.Close()
}

// mirror is a client's copy of what it shows: the entities the server sent.
type mirror struct {
	ents         map[int]*Entity
	order        []int
	list         []*Entity
	camX, camY   int
	prevCX       int
	prevCY       int
	light        Lighting
	title        string
	viewW, viewH int
	pixel        bool
	rate         int
	tick         uint64
	ready        bool
}

func newMirror() *mirror { return &mirror{ents: map[int]*Entity{}, viewW: 320, viewH: 180, rate: 60} }

// apply takes in one snapshot. The previous positions stay for interpolation.
func (m *mirror) apply(s *netSnap) {
	if s.Reset {
		clear(m.ents)
		m.order = nil
		m.title, m.pixel = s.Scene, s.Pixel
		if s.ViewW > 0 && s.ViewH > 0 {
			m.viewW, m.viewH = s.ViewW, s.ViewH
		}
		if s.Rate > 0 {
			m.rate = s.Rate
		}
		m.ready = true
	}
	for _, e := range m.ents {
		e.PrevX, e.PrevY = e.X, e.Y
	}
	m.prevCX, m.prevCY = m.camX, m.camY
	if s.Reset {
		m.prevCX, m.prevCY = s.CamX, s.CamY
	}
	m.camX, m.camY, m.tick = s.CamX, s.CamY, s.Tick
	m.light = Lighting{Darkness: s.Dark, DarkColor: color.RGBA{s.DarkC[0], s.DarkC[1], s.DarkC[2], 0xff}}
	for _, id := range s.Gone {
		delete(m.ents, id)
	}
	for _, n := range s.Ents {
		e := m.ents[n.ID]
		fresh := e == nil
		if fresh {
			e = &Entity{}
			m.ents[n.ID] = e
		}
		n.apply(e)
		if fresh {
			e.PrevX, e.PrevY = e.X, e.Y
		}
	}
	if s.Order != nil {
		m.order = s.Order
	}
	m.list = m.list[:0]
	for _, id := range m.order {
		if e := m.ents[id]; e != nil {
			m.list = append(m.list, e)
		}
	}
}

// ClientGame is the window of a player connected to a server: it sends the
// keyboard and draws what the server sends.
type ClientGame struct {
	*renderer
	c      *Client
	m      *mirror
	in     *InputState
	sounds *Sounds
	audio  Audio
	view   *ebiten.Image
	last   time.Time // when the last snapshot came
	scrW   int
	scrH   int
	scale  float64
	err    error
	titled string
}

// NewClientGame prepares the window of a connected client. src is the local
// copy of the game, for images and sounds.
func NewClientGame(c *Client, src *Source, audio Audio) *ClientGame {
	if audio == nil {
		audio = NullAudio{}
	}
	return &ClientGame{renderer: newRenderer(src), c: c, m: newMirror(), in: NewInputState(),
		sounds: NewSounds(src), audio: audio, scale: 1}
}

// Run opens the window and plays until it is closed or the server is gone.
func (g *ClientGame) Run() error {
	deadline := time.Now().Add(10 * time.Second)
	for !g.m.ready && time.Now().Before(deadline) { // the first picture gives the size of the view
		select {
		case s, ok := <-g.c.snaps:
			if !ok {
				return <-g.c.errc
			}
			g.take(s)
		case <-time.After(100 * time.Millisecond):
		}
	}
	k := max(1, min(1280/g.m.viewW, 720/g.m.viewH))
	ebiten.SetWindowTitle(g.m.title + " - ViDE")
	ebiten.SetWindowSize(g.m.viewW*k, g.m.viewH*k)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	err := ebiten.RunGame(g)
	g.c.Close()
	g.audio.StopAll()
	if g.err != nil {
		return g.err
	}
	return err
}

func (g *ClientGame) take(s *netSnap) {
	g.m.apply(s)
	g.last = time.Now()
	for _, name := range s.Sounds {
		if c, err := g.sounds.Get(name); err == nil {
			g.audio.PlaySound(c)
		}
	}
	if s.Music != nil {
		if *s.Music == "" {
			g.audio.StopMusic()
		} else if c, err := g.sounds.Get(*s.Music); err == nil {
			g.audio.PlayMusic(c)
		}
	}
}

// Update sends the keyboard and takes the snapshots that came.
func (g *ClientGame) Update() error {
	if ebiten.IsKeyPressed(ebiten.KeyControl) && ebiten.IsKeyPressed(ebiten.KeyQ) {
		return ebiten.Termination
	}
	pollKeys(g.in, nil)
	down, up := g.in.Edges()
	g.c.Send(down, up)
	g.in.Advance()
	for {
		select {
		case s, ok := <-g.c.snaps:
			if !ok {
				g.err = <-g.c.errc
				return ebiten.Termination
			}
			g.take(s)
			continue
		default:
		}
		break
	}
	if g.m.title != g.titled {
		g.titled = g.m.title
		ebiten.SetWindowTitle(g.m.title + " - ViDE")
	}
	return nil
}

// Layout implements ebiten.Game.
func (g *ClientGame) Layout(w, h int) (int, int) { g.scrW, g.scrH = w, h; return w, h }

// LayoutF implements ebiten.LayoutFer.
func (g *ClientGame) LayoutF(w, h float64) (float64, float64) {
	if s := ebiten.Monitor().DeviceScaleFactor(); s > 0 {
		g.scale = s
	}
	sw, sh := math.Ceil(w*g.scale), math.Ceil(h*g.scale)
	g.scrW, g.scrH = int(sw), int(sh)
	return sw, sh
}

// Draw draws the mirror, between the last two snapshots.
func (g *ClientGame) Draw(screen *ebiten.Image) {
	m := g.m
	if g.view == nil || g.view.Bounds().Dx() != m.viewW || g.view.Bounds().Dy() != m.viewH {
		if g.view != nil {
			g.view.Deallocate()
		}
		g.view = ebiten.NewImage(m.viewW, m.viewH)
	}
	alpha := 1.0
	if m.rate > 0 && !g.last.IsZero() {
		alpha = min(1, time.Since(g.last).Seconds()*float64(m.rate))
	}
	camX := int(math.Round(float64(m.prevCX) + float64(m.camX-m.prevCX)*alpha))
	camY := int(math.Round(float64(m.prevCY) + float64(m.camY-m.prevCY)*alpha))
	g.view.Fill(color.RGBA{0x10, 0x11, 0x14, 0xff})
	g.drawEntities(g.view, m.list, camX, camY, alpha, m.pixel)
	if m.light.Darkness > 0 {
		g.lights.collect(func(f func(*Entity)) {
			ids := make([]int, 0, len(m.ents))
			for id := range m.ents {
				ids = append(ids, id)
			}
			sort.Ints(ids)
			for _, id := range ids {
				f(m.ents[id])
			}
		})
		g.drawLights(g.view, m.light, camX, camY, alpha)
	}
	screen.Fill(color.Black)
	b := screen.Bounds()
	mode := scene.ImagePixel
	if !m.pixel {
		mode = scene.ImageNormal
	}
	p := Fit(b.Dx(), b.Dy(), m.viewW, m.viewH, mode)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	if !m.pixel {
		op.Filter = ebiten.FilterLinear
	}
	op.GeoM.Scale(p.Scale, p.Scale)
	op.GeoM.Translate(p.X, p.Y)
	screen.DrawImage(g.view, op)
}
