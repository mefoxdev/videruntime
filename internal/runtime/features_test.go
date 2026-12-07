package runtime

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mefoxdev/vide-formats/vimg"
)

// animVimg writes assets/hero.vimg: 4 frames, animations "idle" (frames 0, 1)
// and "walk" (frames 2, 3), 100 ms a frame.
func animVimg(t *testing.T, root string) {
	t.Helper()
	d, err := vimg.New(4, 4)
	if err != nil {
		t.Fatal(err)
	}
	for len(d.Frames) < 4 {
		f := &vimg.Frame{Name: "f", Layers: []*vimg.Layer{{Name: "l", Visible: true, Opacity: 255, Pix: make([]byte, 16)}}}
		d.Frames = append(d.Frames, f)
	}
	for i, f := range d.Frames {
		f.Name = "f" + string(rune('0'+i))
		for j := range f.Layers[0].Pix {
			f.Layers[0].Pix[j] = byte(i + 1)
		}
	}
	d.Anims = []vimg.Anim{{Name: "idle", DurationMs: 100, Frames: []int{0, 1}}, {Name: "walk", DurationMs: 100, Frames: []int{2, 3}}}
	data, err := vimg.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "assets/hero.vimg", string(data))
}

func loadProject(t *testing.T, root string, kids ...string) (*World, *InputState, *logSink) {
	t.Helper()
	write(t, root, "project.vide.json", doc("scene", `"tick_rate":60,`, strings.Join(kids, ",")))
	in, sink := NewInputState(), &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Input: in, Log: sink.log, Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	return w, in, sink
}

func TestVimgAnimationPlaysAndSwitches(t *testing.T) {
	root := t.TempDir()
	animVimg(t, root)
	write(t, root, "scripts/hero.tdsl", "when key right held\n\tanimation = \"walk\"\nwhen key right released\n\tanimation = \"idle\"\nwhen key x pressed\n\tanimation = \"fly\"\n")
	w, in, sink := loadProject(t, root, sprite("hero", 0, 0, `,"texture":"assets/hero.vimg","script":"scripts/hero.tdsl"`))
	hero := find(w, "hero")
	if hero.Anim != "idle" {
		t.Fatalf("default animation %q", hero.Anim)
	}
	frames := func(n int) []int {
		var out []int
		for range n {
			steps(t, w, 6) // 100 ms at 60 Hz
			out = append(out, hero.Frame)
		}
		return out
	}
	if got := frames(4); got[0] != 1 || got[1] != 0 || got[2] != 1 {
		t.Fatalf("idle frames %v", got)
	}
	in.Press("right") // walk starts in the next step: after 6 steps 83 ms have passed
	if got := frames(3); got[0] != 2 || got[1] != 3 || got[2] != 2 {
		t.Fatalf("walk frames %v", got)
	}
	// assigning the same animation every step does not restart it
	if hero.Anim != "walk" {
		t.Fatal(hero.Anim)
	}
	in.Release("right")
	steps(t, w, 1)
	if hero.Anim != "idle" {
		t.Fatal(hero.Anim)
	}
	in.Press("x")
	steps(t, w, 1)
	if sink.count("нет анимации «fly»") != 1 || sink.count("idle, walk") != 1 {
		t.Fatalf("log: %s", sink.all())
	}
}

func TestLightProperties(t *testing.T) {
	root := t.TempDir()
	write(t, root, "scripts/torch.tdsl", "when start\n\tlight = 48\n\tlight_color = \"orange\"\n\tset_darkness(0.8, \"#000010\")\n\tprint darkness()\n\tprint light\nwhen key b pressed\n\tlight = -1\n")
	w, in, sink := loadProject(t, root, sprite("torch", 0, 0, `,"script":"scripts/torch.tdsl"`))
	steps(t, w, 1)
	torch := find(w, "torch")
	if torch.Light != 48 || torch.LightColor.R != 0xff || torch.LightColor.G != 0x8c || w.Light.Darkness != 0.8 || w.Light.DarkColor.B != 0x10 {
		t.Fatalf("%v %v %+v\n%s", torch.Light, torch.LightColor, w.Light, sink.all())
	}
	if sink.count("0.8") != 1 || sink.count("48") != 1 {
		t.Fatalf("log: %s", sink.all())
	}
	if a := w.Light.Ambient(); a.R != 51 || a.B != 64 {
		t.Fatalf("ambient %v", a)
	}
	in.Press("b")
	steps(t, w, 1)
	if torch.Light != 48 || sink.count("Радиус света") != 1 {
		t.Fatalf("bad radius accepted: %v\n%s", torch.Light, sink.all())
	}
}

func TestCameraFollow(t *testing.T) {
	root := t.TempDir()
	write(t, root, "scripts/hero.tdsl", "when start\n\tcamera_follow(self)\nwhen update\n\tmove right by 60 per second\nwhen key c pressed\n\tcamera_to(1000, 500)\n")
	w, in, _ := loadProject(t, root, sprite("hero", 100, 50, `,"script":"scripts/hero.tdsl"`))
	steps(t, w, 60)
	hero := find(w, "hero")
	// view 320x180 centered on the hero (16x16)
	if wantX := int(hero.X+8) - 160; w.CamX != wantX || w.CamY != 50+8-90 {
		t.Fatalf("camera %d,%d hero %v,%v", w.CamX, w.CamY, hero.X, hero.Y)
	}
	in.Press("c")
	steps(t, w, 2)
	if w.CamX != 1000-160 || w.CamY != 500-90 {
		t.Fatalf("camera %d,%d", w.CamX, w.CamY)
	}
}

func TestPlayersGetAvatarsAndOwnKeys(t *testing.T) {
	root := t.TempDir()
	write(t, root, "scripts/hero.tdsl", "when key right held\n\tmove right by 60 per second\nwhen start\n\tcamera_follow(self)\n")
	write(t, root, "scripts/door.tdsl", "var opened = 0\nwhen key enter pressed\n\topened += 1\n\tprint \"open {opened} {players()}\"\n")
	w, _, sink := loadProject(t, root,
		sprite("hero", 10, 20, `,"tag":"player","script":"scripts/hero.tdsl"`),
		sprite("door", 200, 0, `,"script":"scripts/door.tdsl"`))
	w.EnablePlayers()
	if find(w, "hero") != nil {
		t.Fatal("a hero nobody plays stayed in the world")
	}
	w.AddPlayer(1)
	w.AddPlayer(2)
	a1, a2 := w.Avatar(1), w.Avatar(2)
	if a1 == nil || a2 == nil || a1 == a2 || a1.X != 10 || a2.X != 10 || a1.Owner != 1 || a2.Owner != 2 {
		t.Fatalf("avatars %+v %+v", a1, a2)
	}
	w.PlayerInput(2).Press("right")
	steps(t, w, 60)
	if a1.X != 10 || a2.X < 69.9 || a2.X > 70.1 {
		t.Fatalf("player 1 hero at %v, player 2 hero at %v", a1.X, a2.X)
	}
	// each player's camera follows their own hero
	if x1, _ := w.CameraOf(1); x1 != 18-160 {
		t.Fatalf("camera 1 at %d", x1)
	}
	if x2, _ := w.CameraOf(2); x2 < int(a2.X)+8-161 || x2 > int(a2.X)+8-159 {
		t.Fatalf("camera 2 at %d, hero 2 at %v", x2, a2.X)
	}
	// an object nobody owns hears every player
	w.PlayerInput(1).Press("enter")
	steps(t, w, 1)
	if sink.count("open 1 [1, 2]") != 1 {
		t.Fatalf("log: %s", sink.all())
	}
	// leaving removes the avatar; joining again makes a new one at the start
	w.RemovePlayer(2)
	if a2.Dead != true || w.Avatar(2) != nil {
		t.Fatal("avatar of a player who left is still there")
	}
	w.AddPlayer(3)
	if a3 := w.Avatar(3); a3 == nil || a3.X != 10 {
		t.Fatalf("avatar 3 %+v", a3)
	}
	steps(t, w, 1)
	if sink.count("Во время игры") != 0 {
		t.Fatalf("log: %s", sink.all())
	}
}

func TestNightExampleRuns(t *testing.T) {
	root, err := filepath.Abs("../../examples/night")
	if err != nil {
		t.Fatal(err)
	}
	sink := &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Log: sink.log})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(w, root, true, sink.log)
	if err != nil {
		t.Fatal(err)
	}
	w.PlayerInput(LocalPlayer).Press("right")
	pump(t, s, 60)
	hero := w.Avatar(LocalPlayer)
	if w.Light.Darkness != 0.85 || hero.Light < 42 || hero.Light > 50 || hero.X < 119 || w.CamX != int(hero.X+8)-160 {
		t.Fatalf("dark %v light %v hero %v cam %d\n%s", w.Light.Darkness, hero.Light, hero.X, w.CamX, sink.all())
	}
	if len(sink.msgs) > 0 {
		t.Fatalf("log:\n%s", sink.all())
	}
}

// The platformer example can be finished: a simple bot runs right and jumps
// at edges, walls and enemies.
func TestPlatformerExampleCanBeFinished(t *testing.T) {
	root, err := filepath.Abs("../../examples/platformer")
	if err != nil {
		t.Fatal(err)
	}
	sink := &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Log: sink.log, Audio: &FakeAudio{}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(w, root, true, sink.log)
	if err != nil {
		t.Fatal(err)
	}
	in := w.PlayerInput(LocalPlayer)
	in.Press("right")
	for step := 0; step < 60*90; step++ {
		hero := w.Avatar(LocalPlayer)
		jump := hero.body.onWall
		ground := false
		w.Each(func(e *Entity) {
			if e.HasTag("enemy") && e.X > hero.X && e.X-hero.X < 30 && e.Y > hero.Y-10 {
				jump = true
			}
			if e.Name == "top" && e.Parent != nil && hero.X+22 >= e.X && hero.X+22 <= e.X+e.W && e.Y >= hero.Y+14 && e.Y <= hero.Y+40 {
				ground = true
			}
		})
		if jump || !ground {
			in.Press("space")
		}
		pump(t, s, 1)
		in.Release("space")
		if v, _ := w.scripts.eng.Shared("finished"); v.IsTrue() {
			// Enter starts the level again
			in.Release("right")
			pump(t, s, 5)
			in.Press("enter")
			pump(t, s, 3)
			if s.Sim.World == w || s.Sim.World.Avatar(LocalPlayer) == nil {
				t.Fatal("Enter did not restart the level")
			}
			if len(sink.msgs) > 0 {
				t.Fatalf("log:\n%s", sink.all())
			}
			return
		}
	}
	t.Fatalf("not finished; hero at %v\n%s", w.Avatar(LocalPlayer).X, sink.all())
}
