package runtime

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/mefoxdev/vide-formats/scene"
)

// Server runs a game for its players: the only simulation there is. Players
// are the local one (a game started on this computer, LocalPlayer) and the
// clients that connect over the network. Clients send their keys; after every
// update every client gets what it should draw (net_proto.go).
//
// Update and everything about the world run on one goroutine (the game loop);
// the network goroutines only pass events to it through a queue.
type Server struct {
	Sim  *Sim
	root string // the project folder
	game string // GameHash of the project, computed by Listen
	logf func(string)

	mu      sync.Mutex
	events  []srvEvent
	nextID  int
	ln      net.Listener
	closed  bool
	clients map[int]*srvClient // touched by Update only

	world *World     // the world the clients were last told about
	rec   *recAudio  // the sounds of the game, for the clients
	conns []net.Conn // open connections, closed by Close (under mu)
}

type srvEvent struct {
	kind     int // evJoin, evLeave, evInput
	id       int
	c        *srvClient
	down, up []string
}

const (
	evJoin = iota
	evLeave
	evInput
)

// maxQueuedEvents bounds the events waiting for the game loop.
const maxQueuedEvents = 4096

// LocalPlayer is the id of the player at the computer that runs the server.
const LocalPlayer = 1

type srvClient struct {
	id    int
	conn  net.Conn
	out   chan *netMsg
	sent  map[int]netEntity
	order []int
	reset bool
	gone  bool
}

// NewServer makes the game of w a network game. With local set, the player at
// this computer joins at once as LocalPlayer and sees the world through their
// own camera (a game started from ViDE Studio or vide-run); without it the
// server is dedicated and waits for clients.
func NewServer(w *World, root string, local bool, logf func(string)) (*Server, error) {
	if root == "" {
		return nil, errors.New("no project folder")
	}
	if logf == nil {
		logf = func(string) {}
	}
	s := &Server{Sim: NewSim(w), root: root, logf: logf, clients: map[int]*srvClient{}, world: w}
	if local {
		s.nextID = LocalPlayer // the clients come after the local player
	}
	w.EnablePlayers()
	if local {
		w.AddPlayer(LocalPlayer)
		w.Viewer = LocalPlayer
	}
	m := w.opts.mixer
	s.rec = &recAudio{inner: m.audio}
	m.audio = s.rec
	return s, nil
}

// Listen accepts clients at addr (":7777") until Close.
func (s *Server) Listen(addr string) error {
	// the game files are hashed only for a server that others can join: a
	// game played alone on this computer starts without reading them all
	hash, err := GameHash(s.root)
	if err != nil {
		return fmt.Errorf("cannot read the game: %w", err)
	}
	s.mu.Lock()
	s.game = hash
	s.mu.Unlock()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	s.logf("Сервер игры слушает " + ln.Addr().String())
	go s.accept(ln)
	return nil
}

func (s *Server) gameHash() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.game
}

// Addr is the address the server listens at (nil if it does not).
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return nil
	}
	return s.ln.Addr()
}

// Close stops listening and disconnects every client.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.ln != nil {
		s.ln.Close()
	}
	for _, c := range s.conns {
		c.Close()
	}
	s.conns = nil
}

func (s *Server) accept(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go s.serve(conn)
	}
}

func (s *Server) push(ev srvEvent) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) >= maxQueuedEvents {
		return false
	}
	s.events = append(s.events, ev)
	return true
}

// serve talks to one client: the handshake, then its input until it leaves.
func (s *Server) serve(conn net.Conn) {
	r, w := bufio.NewReader(conn), bufio.NewWriter(conn)
	reject := func(why string) {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		writeMsg(w, &netMsg{T: "reject", Why: why})
		conn.Close()
	}
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	hello, err := readMsg(r, maxClientMsg)
	if err != nil || hello.T != "hello" {
		conn.Close()
		return
	}
	switch {
	case hello.V != ProtocolVersion:
		reject(fmt.Sprintf("другая версия ViDE: у сервера протокол %d, у вас %d. Обновите игру.", ProtocolVersion, hello.V))
		return
	case hello.Game != s.gameHash():
		reject("у вас другая версия этой игры (файлы отличаются от файлов сервера)")
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		conn.Close()
		return
	}
	s.nextID++
	id := s.nextID
	s.conns = append(s.conns, conn)
	s.mu.Unlock()

	c := &srvClient{id: id, conn: conn, out: make(chan *netMsg, 32), sent: map[int]netEntity{}, reset: true}
	if !s.push(srvEvent{kind: evJoin, id: id, c: c}) {
		reject("сервер перегружен")
		return
	}
	go func() { // the writer
		for m := range c.out {
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := writeMsg(w, m); err != nil {
				conn.Close()
				for range c.out { // drain until Update closes it
				}
				return
			}
		}
		conn.Close()
	}()
	conn.SetReadDeadline(time.Time{})
	for {
		m, err := readMsg(r, maxClientMsg)
		if err != nil {
			break
		}
		if m.T == "bye" {
			break
		}
		if m.T != "in" || len(m.Down)+len(m.Up) > maxKeyEvents {
			continue
		}
		ok := true
		for _, k := range append(m.Down, m.Up...) {
			ok = ok && validKeyName(k)
		}
		if ok && !s.push(srvEvent{kind: evInput, id: id, down: m.Down, up: m.Up}) {
			break // the game loop does not keep up with this client
		}
	}
	conn.Close()
	for !s.push(srvEvent{kind: evLeave, id: id}) {
		time.Sleep(10 * time.Millisecond)
	}
}

// Update applies what the clients sent, runs the due simulation steps (as
// Sim.Update) and sends every client its picture.
func (s *Server) Update(dt time.Duration) (int, error) {
	s.mu.Lock()
	evs := s.events
	s.events = nil
	s.mu.Unlock()
	w := s.Sim.World
	for _, ev := range evs {
		switch ev.kind {
		case evJoin:
			if !w.AddPlayer(ev.id) {
				ev.c.out <- &netMsg{T: "reject", Why: fmt.Sprintf("в игре уже %d игроков", MaxPlayers)}
				close(ev.c.out)
				ev.c.gone = true
				continue
			}
			s.clients[ev.id] = ev.c
			ev.c.out <- &netMsg{T: "welcome", ID: ev.id, Rate: w.TickRate}
			s.logf(fmt.Sprintf("Игрок %d подключился (%s).", ev.id, ev.c.conn.RemoteAddr()))
		case evLeave:
			if c := s.clients[ev.id]; c != nil {
				delete(s.clients, ev.id)
				close(c.out)
				w.RemovePlayer(ev.id)
				s.logf(fmt.Sprintf("Игрок %d отключился.", ev.id))
			}
		case evInput:
			if in := w.PlayerInput(ev.id); in != nil {
				for _, k := range ev.down {
					in.Press(k)
				}
				for _, k := range ev.up {
					in.Release(k)
				}
			}
		}
	}
	n, err := s.Sim.Update(dt)
	if s.Sim.World != s.world { // "go to scene": the clients start over
		s.world = s.Sim.World
		for _, c := range s.clients {
			c.reset = true
		}
	}
	if n > 0 || len(evs) > 0 {
		s.broadcast()
	}
	return n, err
}

// broadcast sends every client what changed in its view.
func (s *Server) broadcast() {
	w := s.Sim.World
	sounds, music := s.rec.take()
	for _, c := range s.clients {
		snap := s.snapFor(c, w)
		snap.Sounds = sounds
		if music != nil {
			snap.Music = music
		}
		select {
		case c.out <- &netMsg{T: "snap", Snap: snap}:
			s.commit(c, snap)
		default: // the client is slow: it gets the changes with a later snapshot
		}
	}
}

// netMargin is how far outside a player's view things are still sent, so
// that what walks in is already there.
const netMargin = 64

func (s *Server) snapFor(c *srvClient, w *World) *netSnap {
	cx, cy := w.CameraOf(c.id)
	fx, fy := w.CameraExact(c.id)
	snap := &netSnap{Tick: w.Tick, CamX: fx, CamY: fy, Dark: w.Light.Darkness,
		DarkC: [3]uint8{w.Light.DarkColor.R, w.Light.DarkColor.G, w.Light.DarkColor.B}}
	if c.reset {
		snap.Reset, snap.Scene, snap.ViewW, snap.ViewH, snap.Rate = true, w.Name, w.ViewW, w.ViewH, w.TickRate
		snap.Pixel, snap.TruePixel = w.ImageMode != scene.ImageNormal, w.TruePixel
		cur := s.rec.current // a client that comes in hears the music that plays
		snap.Music = &cur
	}
	x0, y0 := float64(cx-netMargin), float64(cy-netMargin)
	x1, y1 := float64(cx+w.ViewW+netMargin), float64(cy+w.ViewH+netMargin)
	order := make([]int, 0, 64)
	seen := make(map[int]bool, len(c.sent))
	w.Each(func(e *Entity) {
		if !e.Visible {
			return
		}
		draws := e.Kind == scene.KindSprite || e.Kind == scene.KindText
		if !draws && e.Light <= 0 {
			return
		}
		r := e.Light
		if e.X+e.W+r < x0 || e.Y+e.H+r < y0 || e.X-r > x1 || e.Y-r > y1 {
			return
		}
		n := toNet(e)
		seen[e.ID] = true
		if draws {
			order = append(order, e.ID)
		}
		if old, ok := c.sent[e.ID]; c.reset || !ok || old != n {
			snap.Ents = append(snap.Ents, n)
		}
	})
	if !c.reset {
		for id := range c.sent {
			if !seen[id] {
				snap.Gone = append(snap.Gone, id)
			}
		}
	}
	sortDrawOrder(order, w)
	if c.reset || !equalInts(order, c.order) {
		snap.Order = order
		if snap.Order == nil {
			snap.Order = []int{}
		}
	}
	return snap
}

// commit remembers what the client now has.
func (s *Server) commit(c *srvClient, snap *netSnap) {
	if snap.Reset {
		clear(c.sent)
		c.reset = false
	}
	for _, id := range snap.Gone {
		delete(c.sent, id)
	}
	for _, n := range snap.Ents {
		c.sent[n.ID] = n
	}
	if snap.Order != nil {
		c.order = snap.Order
	}
}

// sortDrawOrder puts ids (in scene-tree order) into draw order, as DrawList.
func sortDrawOrder(ids []int, w *World) {
	list := make([]*Entity, len(ids))
	for i, id := range ids {
		list[i] = w.byID[id]
	}
	sortByLayer(list)
	for i, e := range list {
		ids[i] = e.ID
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// recAudio passes the sounds of the game to the local Audio and remembers
// them for the clients.
type recAudio struct {
	inner   Audio
	sounds  []string
	music   *string // a change of the music since the last take
	current string  // the music that plays
}

const maxSoundsPerSnap = 32

func (a *recAudio) PlaySound(c *Clip) error {
	if len(a.sounds) < maxSoundsPerSnap {
		a.sounds = append(a.sounds, c.Name)
	}
	return a.inner.PlaySound(c)
}

func (a *recAudio) PlayMusic(c *Clip) error {
	name := c.Name
	a.music, a.current = &name, name
	return a.inner.PlayMusic(c)
}

func (a *recAudio) StopMusic() {
	empty := ""
	a.music, a.current = &empty, ""
	a.inner.StopMusic()
}

func (a *recAudio) StopAll() {
	empty := ""
	a.music, a.current = &empty, ""
	a.inner.StopAll()
}

func (a *recAudio) Playing() int { return a.inner.Playing() }

func (a *recAudio) take() ([]string, *string) {
	s, m := a.sounds, a.music
	a.sounds, a.music = nil, nil
	return s, m
}

// ErrServerClosed is returned by Serve after Close.
var ErrServerClosed = errors.New("server closed")

// Serve runs a dedicated server (no window, no local player) at its tick
// rate until stop is closed.
func (s *Server) Serve(stop <-chan struct{}) error {
	last := time.Now()
	t := time.NewTicker(time.Second / time.Duration(s.Sim.World.TickRate))
	defer t.Stop()
	for {
		select {
		case <-stop:
			s.Close()
			return ErrServerClosed
		case now := <-t.C:
			dt := now.Sub(last)
			last = now
			if _, err := s.Update(dt); err != nil {
				s.Close()
				return err
			}
		}
	}
}
