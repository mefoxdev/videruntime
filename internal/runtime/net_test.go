package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// netGame writes a small two-player game and starts a server for it.
func netGame(t *testing.T, local bool) (*Server, string, *logSink) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "scripts/hero.tdsl", "when start\n\tcamera_follow(self)\n\tlight = 30\nwhen key right held\n\tmove right by 60 per second\nwhen key space pressed\n\tplay sound \"beep.wav\"\n")
	write(t, root, "scripts/sky.tdsl", "when start\n\tset_darkness(0.5)\n")
	data, err := os.ReadFile("../../examples/demo/assets/coin.wav")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "assets/beep.wav", string(data))
	write(t, root, "project.vide.json", doc("scene", `"tick_rate":60,`, strings.Join([]string{
		sprite("hero", 10, 20, `,"tag":"player","script":"scripts/hero.tdsl"`),
		sprite("sky", 0, 0, `,"script":"scripts/sky.tdsl"`),
	}, ",")))
	sink := &logSink{}
	fa := &FakeAudio{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Log: sink.log, Audio: fa})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(w, root, local, sink.log)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, root, sink
}

// pump runs the server for n steps, giving the network time between them.
func pump(t *testing.T, s *Server, n int) {
	t.Helper()
	for range n {
		if _, err := s.Update(time.Second/60 + time.Microsecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}

// waitFor pumps the server until cond holds for the mirror.
func waitFor(t *testing.T, s *Server, c *Client, m *mirror, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(t, s, 1)
		for {
			select {
			case snap, ok := <-c.snaps:
				if !ok {
					t.Fatalf("%s: connection lost: %v", what, <-c.errc)
				}
				m.apply(snap)
				continue
			default:
			}
			break
		}
		if cond() {
			return
		}
	}
	t.Fatalf("timeout waiting for %s", what)
}

// dial connects a client while the server runs (the welcome comes from the game loop).
func dial(t *testing.T, s *Server, root string) (*Client, error) {
	t.Helper()
	type res struct {
		c   *Client
		err error
	}
	done := make(chan res, 1)
	go func() {
		c, err := Dial(s.Addr().String(), root)
		done <- res{c, err}
	}()
	for {
		select {
		case r := <-done:
			return r.c, r.err
		default:
			pump(t, s, 1)
		}
	}
}

func TestNetworkGame(t *testing.T) {
	s, root, sink := netGame(t, true)
	w := s.Sim.World
	host := w.Avatar(LocalPlayer)
	if host == nil || host.X != 10 {
		t.Fatalf("local player has no hero: %+v", host)
	}
	c, err := dial(t, s, root)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.ID != 2 {
		t.Fatalf("id %d", c.ID)
	}
	m := newMirror()
	waitFor(t, s, c, m, "first picture", func() bool { return m.ready && len(m.list) >= 3 })
	mine := w.Avatar(c.ID)
	if mine == nil || mine == host || m.ents[mine.ID] == nil || m.ents[host.ID] == nil {
		t.Fatalf("avatars %+v %+v, mirror %v", host, mine, m.ents)
	}
	if m.light.Darkness != 0.5 || m.ents[mine.ID].Light != 30 {
		t.Fatalf("light %+v / %v", m.light, m.ents[mine.ID].Light)
	}
	// the client's keys move only the client's hero
	c.Send([]string{"right"}, nil)
	waitFor(t, s, c, m, "client hero moved", func() bool { return m.ents[mine.ID].X > 40 })
	if host.X != 10 {
		t.Fatalf("the host's hero moved too: %v", host.X)
	}
	// the camera of the client follows the client's hero
	if want := int(mine.X+8) - 160; m.camX < want-2 || m.camX > want+2 {
		t.Fatalf("client camera %d, hero at %v", m.camX, mine.X)
	}
	// a sound of the game reaches the client
	c.Send(nil, []string{"right"})
	c.Send([]string{"space"}, []string{"space"})
	heard := false
	deadline := time.Now().Add(5 * time.Second)
	for !heard && time.Now().Before(deadline) {
		pump(t, s, 1)
		select {
		case snap := <-c.snaps:
			m.apply(snap)
			for _, n := range snap.Sounds {
				heard = heard || n == "assets/beep.wav"
			}
		default:
		}
	}
	if !heard {
		t.Fatal("the client did not hear the sound")
	}
	// leaving removes the hero
	c.Close()
	deadline = time.Now().Add(5 * time.Second)
	for w.Avatar(c.ID) != nil && time.Now().Before(deadline) {
		pump(t, s, 1)
	}
	if w.Avatar(c.ID) != nil || !mine.Dead {
		t.Fatal("the hero of a player who left stayed")
	}
	if sink.count("Во время игры") != 0 {
		t.Fatalf("log: %s", sink.all())
	}
}

func TestNetworkRejectsAnotherGame(t *testing.T) {
	s, _, _ := netGame(t, false)
	other := t.TempDir()
	write(t, other, "project.vide.json", doc("scene", `"tick_rate":60,`, sprite("x", 0, 0, "")))
	_, err := dial(t, s, other)
	if err == nil || !strings.Contains(err.Error(), "другая версия этой игры") {
		t.Fatalf("%v", err)
	}
}

func TestDedicatedServerWaitsForPlayers(t *testing.T) {
	s, root, _ := netGame(t, false)
	w := s.Sim.World
	pump(t, s, 2)
	if find(w, "hero") != nil {
		t.Fatal("a hero without a player")
	}
	c, err := dial(t, s, root)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	m := newMirror()
	waitFor(t, s, c, m, "own hero", func() bool { a := w.Avatar(c.ID); return a != nil && m.ents[a.ID] != nil })
	if a := w.Avatar(c.ID); a.X != 10 || a.Y != 20 {
		t.Fatalf("hero at %v,%v", a.X, a.Y)
	}
}

// The demo project runs as a hosted game the same way as before: the local
// player plays the hero, the scene changes carry the player along.
func TestDemoAsHostedGame(t *testing.T) {
	root, err := filepath.Abs("../../examples/demo")
	if err != nil {
		t.Fatal(err)
	}
	sink, fa := &logSink{}, &FakeAudio{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Log: sink.log, Audio: fa})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(w, root, true, sink.log)
	if err != nil {
		t.Fatal(err)
	}
	hero := w.Avatar(LocalPlayer)
	if hero == nil || hero.Script != "scripts/hero.tdsl" {
		t.Fatalf("hero %+v", hero)
	}
	in := w.PlayerInput(LocalPlayer)
	x0 := hero.X
	in.Press("right")
	pump(t, s, 60)
	if d := hero.X - x0 - 50; d > 1e-9 || d < -1e-9 {
		t.Fatalf("hero moved %v", hero.X-x0)
	}
	in.Release("right")
	// collect every coin, wait for the win and the next scene
	for {
		var c *Entity
		w.Each(func(e *Entity) {
			if c == nil && e.HasTag("coin") && !e.Dead {
				c = e
			}
		})
		if c == nil {
			break
		}
		w.Place(hero, c.X, c.Y, false)
		pump(t, s, 2)
	}
	pump(t, s, 2*60+5)
	w2 := s.Sim.World
	if w2 == w || w2.Name != "Level 2" {
		t.Fatalf("still in %q\n%s", w2.Name, sink.all())
	}
	// Enter from the local player (an object nobody owns hears every player)
	w2.PlayerInput(LocalPlayer).Press("enter")
	pump(t, s, 3)
	w3 := s.Sim.World
	if w3.Name != "Demo" || w3.Avatar(LocalPlayer) == nil {
		t.Fatalf("not back with a hero: %q\n%s", w3.Name, sink.all())
	}
	if sink.count("Во время игры") != 0 {
		t.Errorf("log:\n%s", sink.all())
	}
}
