package runtime

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mefoxdev/vide-formats/phys"
)

// ---- helpers: projects with bodies ----

// bodyN is a Body node. flags is the inside of the "body" object, e.g.
// `"script":true`; extra is more node fields (`,"tag":"x"`).
func bodyN(name string, x, y int, flags, extra string, kids ...string) string {
	return fmt.Sprintf(`{"name":%q,"kind":"Body","x":%d,"y":%d,"body":{%s}%s,"children":[%s]}`, name, x, y, flags, extra, strings.Join(kids, ","))
}

func colRect(name string, x, y, w, h int) string {
	return fmt.Sprintf(`{"name":%q,"kind":"Collider","x":%d,"y":%d,"shape":{"type":"rect","w":%d,"h":%d}}`, name, x, y, w, h)
}

func colCircle(name string, x, y, r int) string {
	return fmt.Sprintf(`{"name":%q,"kind":"Collider","x":%d,"y":%d,"shape":{"type":"circle","r":%d}}`, name, x, y, r)
}

func colMask(t *testing.T, name string, x, y int, rows ...string) string {
	t.Helper()
	var pix []byte
	for _, r := range rows {
		for _, c := range r {
			pix = append(pix, map[bool]byte{true: 1, false: 0}[c == '#'])
		}
	}
	w, h := len(rows[0]), len(rows)
	enc, err := phys.EncodeMask(pix, w, h)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"name":%q,"kind":"Collider","x":%d,"y":%d,"shape":{"type":"mask","w":%d,"h":%d,"mask":%q}}`, name, x, y, w, h, enc)
}

func scrAt(name string) string { return fmt.Sprintf(`,"script":"scripts/%s.tdsl"`, name) }

type physProj struct {
	rate    int
	kids    []string
	scripts map[string]string
	files   map[string]string
}

func (p *physProj) load(t *testing.T) (*World, *InputState, *logSink) {
	t.Helper()
	root := t.TempDir()
	for n, src := range p.scripts {
		write(t, root, "scripts/"+n+".tdsl", src)
	}
	for rel, c := range p.files {
		write(t, root, rel, c)
	}
	rate := p.rate
	if rate == 0 {
		rate = 60
	}
	write(t, root, "project.vide.json", doc("scene", fmt.Sprintf(`"tick_rate":%d,`, rate), strings.Join(p.kids, ",")))
	in, sink := NewInputState(), &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Input: in, Log: sink.log, Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	return w, in, sink
}

const kin = `"script":true`

// ---- stage 2 movement ----

func TestSolidBlocksMove(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("wall", 50, -20, ``, ``, colRect("c", 0, 0, 8, 60)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\n"},
	}).load(t)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 40 || h.Y != 0 {
		t.Fatalf("hero at %v,%v, want 40,0", h.X, h.Y)
	}
	mustNoErrors(t, sink)
}

func TestNoTunnelingAtAnySpeed(t *testing.T) {
	for _, speed := range []int{7, 99, 1000, 123456, 90000000} {
		w, _, sink := (&physProj{
			kids: []string{
				bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
				bodyN("thin", 300, -50, ``, ``, colRect("c", 0, 0, 1, 200)),
			},
			scripts: map[string]string{"hero": fmt.Sprintf("when update\n\tmove right by %d\n", speed)},
		}).load(t)
		steps(t, w, 300/speed+3)
		if h := find(w, "hero"); h.X != 290 {
			t.Fatalf("speed %d: hero at %v, want 290 (stopped flush against the thin wall)", speed, h.X)
		}
		mustNoErrors(t, sink)
	}
}

func TestSlideAndOnFloor(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("floor", -100, 50, ``, ``, colRect("c", 0, 0, 400, 20)),
			bodyN("wall", 60, 0, ``, ``, colRect("c", 0, 0, 10, 50)),
		},
		scripts: map[string]string{"hero": `var onf = no
var onw = no
var onc = no
when update
	move and slide by 3, 4
	onf = on_floor
	onw = on_wall
	onc = on_ceiling
`},
	}).load(t)
	h := find(w, "hero")
	steps(t, w, 1)
	if varOf(t, h, "onf").IsTrue() {
		t.Fatal("on the floor after one step in the air")
	}
	steps(t, w, 40)
	if h.Y != 40 { // the floor is at y 50, the hero is 10 tall
		t.Fatalf("hero y = %v, want 40", h.Y)
	}
	if h.X != 50 { // stopped by the wall at x 60
		t.Fatalf("hero x = %v, want 50 (the wall)", h.X)
	}
	if !varOf(t, h, "onf").IsTrue() || !varOf(t, h, "onw").IsTrue() || varOf(t, h, "onc").IsTrue() {
		t.Fatalf("floor/wall/ceiling = %v %v %v", varOf(t, h, "onf"), varOf(t, h, "onw"), varOf(t, h, "onc"))
	}
	mustNoErrors(t, sink)
}

func TestSlideAlongFloor(t *testing.T) {
	// moving diagonally into the floor keeps the horizontal speed
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 38, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("floor", -100, 48, ``, ``, colRect("c", 0, 0, 800, 20)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove and slide by 2, 3\n"},
	}).load(t)
	steps(t, w, 50)
	if h := find(w, "hero"); h.X != 100 || h.Y != 38 {
		t.Fatalf("hero at %v,%v, want 100,38", h.X, h.Y)
	}
	mustNoErrors(t, sink)
}

func TestCeilingAndLeftWall(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 20, 20, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("ceil", 0, 0, ``, ``, colRect("c", 0, 0, 100, 10)),
			bodyN("wall", 0, 0, ``, ``, colRect("c", 0, 0, 10, 100)),
		},
		scripts: map[string]string{"hero": `var c = no
var w = no
var f = no
when update
	move and slide by -3, -3
	c = on_ceiling
	w = on_wall
	f = on_floor
`},
	}).load(t)
	steps(t, w, 20)
	h := find(w, "hero")
	if h.X != 10 || h.Y != 10 || !varOf(t, h, "c").IsTrue() || !varOf(t, h, "w").IsTrue() || varOf(t, h, "f").IsTrue() {
		t.Fatalf("hero %v,%v c=%v w=%v f=%v", h.X, h.Y, varOf(t, h, "c"), varOf(t, h, "w"), varOf(t, h, "f"))
	}
	mustNoErrors(t, sink)
}

func TestCirclesAndMasks(t *testing.T) {
	// circle hero rolls into a rect wall; rect hero walks into a circle; a mask
	// with a notch lets a small hero in at the notch and stops a big one
	cases := []struct {
		name  string
		hero  string
		wall  string
		wantX float64
	}{
		{"circle->rect", colCircle("c", 5, 5, 5), colRect("c", 0, 0, 10, 100), 50 - 10},
		{"rect->circle", colRect("c", 0, 0, 10, 10), colCircle("c", 5, 5, 5), 50 - 10},
		{"circle->circle", colCircle("c", 5, 5, 5), colCircle("c", 5, 5, 5), 40},
		{"mask->rect", colMask(t, "c", 0, 0, "####", "####", "####", "####"), colRect("c", 0, 0, 10, 100), 50 - 4},
		{"rect->mask", colRect("c", 0, 0, 10, 10), colMask(t, "c", 0, 0, "#...", "####", "#..."), 50 - 10},
		{"mask->mask", colMask(t, "c", 0, 0, "##", "##"), colMask(t, "c", 0, 0, ".##", ".##"), 50 + 1 - 2},
	}
	for _, tc := range cases {
		w, _, sink := (&physProj{
			kids: []string{
				bodyN("hero", 0, 0, kin, scrAt("hero"), tc.hero),
				bodyN("wall", 50, 0, ``, ``, tc.wall),
			},
			scripts: map[string]string{"hero": "when update\n\tmove right by 3\n"},
		}).load(t)
		steps(t, w, 40)
		if h := find(w, "hero"); h.X != tc.wantX {
			t.Errorf("%s: hero stopped at %v, want %v", tc.name, h.X, tc.wantX)
		}
		mustNoErrors(t, sink)
	}
}

func TestMaskNotch(t *testing.T) {
	// the wall is a mask with a gap in the middle row: a 2px hero passes at the
	// gap's height, the same hero one row higher is stopped
	wall := colMask(t, "c", 0, 0, "#", "#", ".", ".", "#", "#")
	mk := func(y int) float64 {
		w, _, _ := (&physProj{
			kids: []string{
				bodyN("hero", 0, y, kin, scrAt("hero"), colRect("c", 0, 0, 2, 2)),
				bodyN("wall", 20, 0, ``, ``, wall),
			},
			scripts: map[string]string{"hero": "when update\n\tmove right by 3\n"},
		}).load(t)
		steps(t, w, 20)
		return find(w, "hero").X
	}
	if x := mk(2); x != 60 {
		t.Fatalf("hero in the gap stopped at %v, want 60", x)
	}
	if x := mk(1); x != 18 {
		t.Fatalf("hero above the gap stopped at %v, want 18", x)
	}
}

func TestBodyWithoutColliderUsesSpriteBox(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), sprite("look", 0, 0, ``)),
			bodyN("wall", 60, 0, ``, ``, sprite("look", 0, 0, ``)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\n"},
	}).load(t)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 44 {
		t.Fatalf("hero at %v, want 44 (box 16 wide against the wall at 60)", h.X)
	}
	mustNoErrors(t, sink)
}

func TestPlainSpriteStillMovesFreely(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			sprite("hero", 0, 0, scrAt("hero")),
			bodyN("wall", 30, 0, ``, ``, colRect("c", 0, 0, 10, 40)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\n"},
	}).load(t)
	steps(t, w, 20)
	if h := find(w, "hero"); h.X != 100 {
		t.Fatalf("hero at %v: a sprite that is not a body must not collide", h.X)
	}
	mustNoErrors(t, sink)
}

func TestColliderOffsetFollowsBody(t *testing.T) {
	// the body sits at x=0 but its collider is offset by 30: the hero stops at 20
	w, _, _ := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("wall", 0, 0, ``, ``, colRect("c", 50, 0, 10, 10)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\n"},
	}).load(t)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 40 {
		t.Fatalf("hero at %v", h.X)
	}
	// moving the wall body moves its collider
	wl := find(w, "wall")
	w.Place(wl, 100, 0, true)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 140 {
		t.Fatalf("hero at %v after the wall moved, want 140", h.X)
	}
}

func TestMovingHeroCarriesNothingElseButItsSprite(t *testing.T) {
	w, _, _ := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10), sprite("look", 0, 0, ``)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\n"},
	}).load(t)
	steps(t, w, 4)
	if l := find(w, "look"); l.X != 20 {
		t.Fatalf("sprite of the body at %v", l.X)
	}
}

func TestTriggersDoNotBlockAndScriptFlagNeeded(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("zone", 30, 0, `"trigger":true`, ``, colRect("c", 0, 0, 10, 10)),
			bodyN("rock", 0, 100, ``, scrAt("rock"), colRect("c", 0, 0, 10, 10)), // static: no script flag
			bodyN("wall", 60, 100, ``, ``, colRect("c", 0, 0, 10, 10)),
		},
		scripts: map[string]string{
			"hero": "when update\n\tmove right by 5\n",
			"rock": "when update\n\tmove right by 5\n",
		},
	}).load(t)
	steps(t, w, 20)
	if h := find(w, "hero"); h.X != 100 {
		t.Fatalf("hero blocked by a trigger: %v", h.X)
	}
	if r := find(w, "rock"); r.X != 100 {
		t.Fatalf("a body without the script flag is moved freely: %v", r.X)
	}
	mustNoErrors(t, sink)
}

func TestMoveAndSlideNeedsAScriptBody(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			sprite("a", 0, 0, scrAt("s")),
			bodyN("b", 0, 40, ``, scrAt("s"), colRect("c", 0, 0, 4, 4)),
		},
		scripts: map[string]string{"s": "when update\n\tmove and slide by 1, 0\n"},
	}).load(t)
	steps(t, w, 2)
	if sink.count("Body") == 0 || sink.count("script") == 0 {
		t.Fatalf("expected errors about Body and script:\n%s", sink.all())
	}
	if find(w, "a").X != 0 {
		t.Fatal("moved")
	}
}

// ---- events ----

func TestWhenCollideAndTouchTrigger(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("wall", 50, 0, ``, `,"tag":"brick"`, colRect("c", 0, 0, 10, 10)),
			bodyN("zone", 20, 0, `"trigger":true`, scrAt("zone"), colRect("c", 0, 0, 10, 10)),
		},
		scripts: map[string]string{
			"hero": "when update\n\tmove right by 5\nwhen collide \"all.brick\"\n\tprint \"hit {other.name}\"\n",
			"zone": "when touch \"all\"\n\tprint \"zone {other.name}\"\nwhen stop touching \"all\"\n\tprint \"zone out {other.name}\"\n",
		},
	}).load(t)
	steps(t, w, 30)
	if got := sink.join(""); got != "zone hero|zone out hero|hit wall" {
		t.Fatalf("got %q\n%s", got, sink.all())
	}
}

func TestCollideRuleNotMatching(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("wall", 50, 0, ``, `,"tag":"brick"`, colRect("c", 0, 0, 10, 10)),
		},
		scripts: map[string]string{
			"hero": "when update\n\tmove right by 5\nwhen collide \"all.stone\"\n\tprint \"stone\"\nwhen collide \"nothing_here\"\n\tprint \"obj\"\n",
		},
	}).load(t)
	steps(t, w, 30)
	if got := sink.join(""); got != "" && !strings.Contains(got, "nothing_here") {
		t.Fatalf("got %q", got)
	}
	if sink.count("nothing_here") != 1 { // an unknown object is a warning, the script runs
		t.Fatalf("expected one warning:\n%s", sink.all())
	}
	// an invalid rule is an error at run time, with the TD code
	w2, _, sink2 := (&physProj{
		kids:    []string{bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10))},
		scripts: map[string]string{"hero": "when collide \"a.b.c\"\n\tprint \"x\"\n"},
	}).load(t)
	steps(t, w2, 2)
	if sink2.count("TD306") == 0 && sink2.count("a.b.c") == 0 {
		t.Fatalf("expected a rule error: %s", sink2.all())
	}
}

// Rules need both sides for solid contact and either side for triggers.
func TestRulesSolidMutualTriggerEither(t *testing.T) {
	type c struct {
		name         string
		heroRules    string
		otherRules   string
		otherTrigger bool
		heroBlocked  bool
		overlapSeen  bool
	}
	cases := []c{
		{"default both solid", ``, ``, false, true, false},
		{"hero refuses by tag", `,"collide":["-all.brick"]`, ``, false, false, false},
		{"wall refuses by object-less all.tag of hero", ``, `,"collide":["-all.player"]`, false, false, false},
		{"wall allows only others", ``, `,"collide":["all.other"]`, false, false, false},
		{"wall allows player", ``, `,"collide":["all.player"]`, false, true, false},
		{"both allow explicitly", `,"collide":["all.brick"]`, `,"collide":["all.player"]`, false, true, false},
		{"minus beats allow", `,"collide":["all","-all.brick"]`, ``, false, false, false},
		{"trigger: hero refuses, area allows", `,"collide":["-all"]`, ``, true, false, true},
		{"trigger: both refuse", `,"collide":["-all"]`, `,"collide":["-all"]`, true, false, false},
		{"trigger: area refuses, hero allows", ``, `,"collide":["-all"]`, true, false, true},
	}
	for _, tc := range cases {
		flags := ``
		scr := ``
		if tc.otherTrigger {
			flags = `"trigger":true`
			scr = scrAt("zone")
		}
		hero := `"script":true`
		if tc.heroRules != "" {
			hero += `,` + strings.TrimPrefix(tc.heroRules, ",")
		}
		other := flags
		if tc.otherRules != "" {
			if other != "" {
				other += ","
			}
			other += strings.TrimPrefix(tc.otherRules, ",")
		}
		w, _, sink := (&physProj{
			kids: []string{
				bodyN("hero", 0, 0, hero, scrAt("hero")+`,"tag":"player"`, colRect("c", 0, 0, 10, 10)),
				bodyN("other", 50, 0, other, `,"tag":"brick"`+scr, colRect("c", 0, 0, 10, 10)),
			},
			scripts: map[string]string{
				"hero": "when update\n\tmove right by 5\n",
				"zone": "when touch \"all\"\n\tprint \"overlap\"\n",
			},
		}).load(t)
		steps(t, w, 30)
		blocked := find(w, "hero").X == 40
		if blocked != tc.heroBlocked {
			t.Errorf("%s: blocked = %v, want %v (hero x=%v)", tc.name, blocked, tc.heroBlocked, find(w, "hero").X)
		}
		if seen := sink.count("overlap") > 0; seen != tc.overlapSeen {
			t.Errorf("%s: overlap seen = %v, want %v\n%s", tc.name, seen, tc.overlapSeen, sink.all())
		}
		mustNoErrors(t, sink)
	}
}

func TestRulesByObjectName(t *testing.T) {
	obj := func(extra string) string {
		return doc6obj(bodyN("b", 0, 0, extra, ``, colRect("c", 0, 0, 10, 10)))
	}
	w, _, sink := (&physProj{
		files: map[string]string{
			"game/objects/rock.vide.json":  obj(``),
			"game/objects/water.vide.json": obj(``),
		},
		kids: []string{
			bodyN("hero", 0, 0, `"script":true,"collide":["-water","rock"]`, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			inst("w1", 30, 0, "game/objects/water.vide.json"),
			inst("r1", 100, 0, "game/objects/rock.vide.json"),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\nwhen collide \"rock\"\n\tprint \"rock {other.name}\"\n"},
	}).load(t)
	steps(t, w, 40)
	// water is refused by the hero: passes; rock is allowed: stops
	if h := find(w, "hero"); h.X != 90 {
		t.Fatalf("hero at %v, want 90", h.X)
	}
	if sink.join("") != "rock b" {
		t.Fatalf("got %q", sink.join(""))
	}
	mustNoErrors(t, sink)
}

func doc6obj(kids string) string { return doc("object", "", kids) }

func TestUnknownObjectInRuleWarns(t *testing.T) {
	_, _, sink := (&physProj{
		kids: []string{bodyN("hero", 0, 0, `"collide":["-ghost.x"]`, ``, colRect("c", 0, 0, 10, 10))},
	}).load(t)
	if sink.count("ghost") != 1 {
		t.Fatalf("expected one warning about ghost:\n%s", sink.all())
	}
}

// ---- determinism ----

func physRun(t *testing.T, rate int) string {
	t.Helper()
	w, in, sink := (&physProj{
		rate: rate,
		kids: []string{
			bodyN("hero", 5, 0, kin, scrAt("hero"), colCircle("c", 6, 6, 6)),
			bodyN("floor", -50, 120, ``, ``, colRect("c", 0, 0, 600, 10)),
			bodyN("step", 150, 100, ``, ``, colRect("c", 0, 0, 30, 20)),
			bodyN("ball", 260, 60, ``, ``, colCircle("c", 10, 10, 10)),
			bodyN("m", 330, 90, ``, ``, colMask(t, "c", 0, 0, "#####", "##...", "##...")),
		},
		scripts: map[string]string{"hero": `var vy = 0
when update
	vy += 0.37
	move and slide by 90 per second, vy
	if on_floor
		vy = 0
when key space pressed
	vy = -4
`},
	}).load(t)
	_ = in
	var b bytes.Buffer
	for i := 0; i < rate*3; i++ {
		if i%47 == 10 {
			in.Press("space")
		}
		steps(t, w, 1)
		in.Release("space")
		h := find(w, "hero")
		fmt.Fprintf(&b, "%d %.17g %.17g\n", i, h.X, h.Y)
	}
	mustNoErrors(t, sink)
	return b.String()
}

func TestPhysicsDeterminism(t *testing.T) {
	for _, rate := range []int{60, 90, 120} {
		a, b := physRun(t, rate), physRun(t, rate)
		if a != b {
			t.Fatalf("rate %d: two runs differ", rate)
		}
		if !strings.Contains(a, "\n") {
			t.Fatal("no output")
		}
	}
}

// ---- chunks ----

func TestBodiesOfUnloadedChunksDoNotCollide(t *testing.T) {
	w, _, sink := chunkProject(t,
		bodyN("hero", 5000, 10, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
		map[ChunkKey]string{
			{0, 0}: bodyN("far", 0, 0, ``, ``, colRect("c", 0, 0, 20, 20)),
			{5, 0}: bodyN("near", 50, 0, ``, ``, colRect("c", 0, 0, 20, 20)),
		},
		map[string]string{"hero": "when update\n\tmove left by 3\n"},
	)
	w.CamX = 5 * 1024
	steps(t, w, 2)
	if w.ChunkLoaded(0, 0) {
		t.Fatal("setup: chunk 0 must be unloaded")
	}
	w.bodiesEnsure()
	for _, e := range w.bodies.list {
		if e.Name == "far" {
			t.Fatal("a body of an unloaded chunk is in the index")
		}
	}
	// the hero walks toward chunk 5's body and stops at it (its x is 5*1024+50, width 20)
	w.Place(find(w, "hero"), float64(5*1024+100), 10, true)
	steps(t, w, 60)
	if h := find(w, "hero"); h.X != float64(5*1024+70) {
		t.Fatalf("hero at %v, want %v", h.X, 5*1024+70)
	}
	mustNoErrors(t, sink)
}

func TestSpawnedBodiesCollide(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			bodyN("Brick", 0, 0, `"script":false`, `,"template":true`, colRect("c", 0, 0, 10, 10)),
			sprite("maker", 500, 500, scrAt("maker")),
		},
		scripts: map[string]string{
			"hero":  "when update\n\tmove right by 5\n",
			"maker": "when start\n\tspawn \"Brick\" at 60, 0\n",
		},
	}).load(t)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 50 {
		t.Fatalf("hero at %v, want 50", h.X)
	}
	mustNoErrors(t, sink)
}

// ---- limits ----

func TestWorldRejectsBadBodies(t *testing.T) {
	root := t.TempDir()
	kids := bodyN("b", 0, 0, ``, ``, `{"name":"c","kind":"Collider","shape":{"type":"mask","w":2,"h":2,"mask":"bad"}}`)
	write(t, root, "project.vide.json", doc("scene", "", kids))
	if _, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{}); err == nil {
		t.Fatal("a bad mask loaded")
	}
}

// ---- index and cache ----

func TestBodyIndexMatchesScan(t *testing.T) {
	var kids []string
	for i := 0; i < 120; i++ {
		x, y := (i*53)%900-300, (i*97)%700-300
		kids = append(kids, bodyN(fmt.Sprint("b", i), x, y, kin, ``, colRect("c", 0, 0, 12+i%9, 9+i%11)))
	}
	kids = append(kids, bodyN("big", -500, 0, ``, ``, colRect("c", 0, 0, 5000, 6)))
	w, _, _ := (&physProj{kids: kids}).load(t)
	scan := func(self *Entity, r box) []*Entity {
		var out []*Entity
		for _, o := range w.bodies.list {
			if o == self {
				continue
			}
			if b := w.bodyBox(o); !(b.x1 < r.x0 || r.x1 < b.x0 || b.y1 < r.y0 || r.y1 < b.y0) {
				out = append(out, o)
			}
		}
		return out
	}
	var ents []*Entity
	w.Each(func(e *Entity) {
		if e.body != nil {
			ents = append(ents, e)
		}
	})
	for round := 0; round < 40; round++ {
		for k := 0; k < 15; k++ {
			e := ents[(round*7+k*13)%len(ents)]
			if k%5 == 4 {
				e.X += float64(round*3%50 - 25) // behind the world's back: seen by the once-per-step sweep
			} else {
				w.Place(e, float64((round*31+k*17)%900-300), float64((round*43+k*29)%700-300), false)
			}
		}
		steps(t, w, 1)
		for _, e := range ents[:10] {
			r := w.bodyBox(e)
			r = box{r.x0 - 30, r.y0 - 30, r.x1 + 30, r.y1 + 30}
			seen := map[*Entity]bool{}
			w.forBodies(e, r, func(o *Entity) { seen[o] = true })
			for _, o := range scan(e, r) {
				if !seen[o] {
					t.Fatalf("round %d: %s near %s was not found by the grid", round, o.Name, e.Name)
				}
			}
		}
	}
}

func TestRetagChangesRules(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero")+`,"tag":"solid"`, colRect("c", 0, 0, 10, 10)),
			bodyN("wall", 50, 0, `"collide":["-all.ghost"]`, ``, colRect("c", 0, 0, 10, 10)),
		},
		scripts: map[string]string{"hero": "when update\n\tmove right by 5\nwhen key space pressed\n\ttag = \"ghost\"\n"},
	}).load(t)
	steps(t, w, 5)
	in := w.Input.(*InputState)
	in.Press("space")
	steps(t, w, 1)
	in.Release("space")
	steps(t, w, 30)
	if h := find(w, "hero"); h.X < 100 {
		t.Fatalf("a ghost hero must pass the wall, x=%v", h.X)
	}
	mustNoErrors(t, sink)
}

func TestManyBodiesStayFast(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	var kids []string
	for i := 0; i < 3000; i++ {
		kids = append(kids, bodyN(fmt.Sprint("t", i), (i%60)*16, (i/60)*16+200, ``, ``, colRect("c", 0, 0, 16, 16)))
	}
	for i := 0; i < 60; i++ {
		kids = append(kids, bodyN(fmt.Sprint("m", i), i*16, 0, kin, scrAt("m"), colCircle("c", 6, 6, 6)))
	}
	w, _, sink := (&physProj{kids: kids, scripts: map[string]string{"m": "when update\n\tmove and slide by 1, 5\n"}}).load(t)
	start := time.Now()
	steps(t, w, 120)
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("120 steps took %v", d)
	}
	mustNoErrors(t, sink)
	if m := find(w, "m3"); m.Y != 188 {
		t.Fatalf("m3 at %v, want 188", m.Y)
	}
}

// ---- review fixes ----

func TestKindRefreshedWhenChunkReloads(t *testing.T) {
	w, in, sink := chunkProject(t,
		bodyN("hero", 0, 0, `"collide":["-all.ghost"]`, ``, colRect("c", 0, 0, 10, 10)),
		map[ChunkKey]string{{0, 0}: bodyN("g", 100, 0, ``, scrAt("g"), colRect("c", 0, 0, 10, 10))},
		map[string]string{"g": "when key space pressed\n\ttag = \"ghost\"\n"},
	)
	steps(t, w, 1)
	hero, g := find(w, "hero"), find(w, "g")
	if !w.bodyAllows(hero, g) {
		t.Fatal("setup: a plain body must be allowed")
	}
	in.Press("space")
	steps(t, w, 1)
	in.Release("space")
	if w.bodyAllows(hero, g) {
		t.Fatal("a ghost must be refused after retag")
	}
	if !w.UnloadChunk(0, 0) {
		t.Fatal("unload")
	}
	if err := w.LoadChunk(0, 0); err != nil {
		t.Fatal(err)
	}
	g = find(w, "g")
	if !g.HasTag("ghost") {
		t.Fatalf("tags after reload: %v", g.Tags)
	}
	if w.bodyAllows(hero, g) {
		t.Fatal("the verdict after a reload must follow the restored tags")
	}
	mustNoErrors(t, sink)
}

func TestKindKeyUnambiguousForEmptyTag(t *testing.T) {
	w, _, _ := (&physProj{kids: []string{
		bodyN("a", 0, 0, ``, ``, colRect("c", 0, 0, 4, 4)),
		bodyN("b", 20, 0, ``, ``, colRect("c", 0, 0, 4, 4)),
	}}).load(t)
	a, b := find(w, "a"), find(w, "b")
	a.Tags = []string{""}
	w.refreshKind(a)
	b.Tags = nil
	w.refreshKind(b)
	if a.body.kind == b.body.kind {
		t.Fatal("an empty tag and no tag share a kind")
	}
}

func TestSpawnDoesNotGrowCaches(t *testing.T) {
	w, _, _ := (&physProj{kids: []string{
		bodyN("Brick", 0, 0, `"collide":["-all.x","coin"]`, `,"template":true`, colRect("c", 0, 0, 10, 10)),
		sprite("keep", 500, 500, ``),
	}}).load(t)
	for i := 0; i < 10000; i++ {
		ents, err := w.spawn("Brick", 0, 0, 1<<30)
		if err != nil {
			t.Fatal(err)
		}
		w.discard(ents)
	}
	b := &w.bodies
	if len(b.shapes) > 2 || len(b.rules) > 2 || len(b.kinds) > 2 || len(b.ruleIDs) > 2 {
		t.Fatalf("caches grew: shapes %d rules %d kinds %d", len(b.shapes), len(b.rules), len(b.kinds))
	}
}

func TestOverlappedMoverCannotGoDeeper(t *testing.T) {
	// the hero starts 1 px inside a wall 10 wide: it can leave, it cannot cross
	mk := func(script string) *World {
		w, _, _ := (&physProj{
			kids: []string{
				bodyN("hero", 49, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
				bodyN("wall", 50, -20, ``, ``, colRect("c", 0, 0, 10, 60)),
			},
			scripts: map[string]string{"hero": script},
		}).load(t)
		return w
	}
	w := mk("when update\n\tmove right by 3\n")
	steps(t, w, 20)
	if x := find(w, "hero").X; x != 49 {
		t.Fatalf("hero crossed the wall: x=%v", x)
	}
	w = mk("when update\n\tmove left by 3\n")
	steps(t, w, 20)
	if x := find(w, "hero").X; x >= 40 {
		t.Fatalf("hero could not leave: x=%v", x)
	}
}

func TestPendingDestroyDoesNotBlock(t *testing.T) {
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, kin, ``, colRect("c", 0, 0, 10, 10)),
			bodyN("wall", 20, 0, ``, ``, colRect("c", 0, 0, 10, 10)),
		},
	}).load(t)
	wall := find(w, "wall")
	w.Destroy(wall)
	h := find(w, "hero")
	limit, hit := w.sweepBody(h, 0, 30) // phys.Right
	if hit.ok || limit != 30 {
		t.Fatalf("a body about to be destroyed blocked: %v %+v", limit, hit)
	}
	if got := w.collidingWith(h, mustRule(t, "all")); len(got) != 0 {
		t.Fatal("colliding with a destroyed body")
	}
	_, _ = sink, w
}

func mustRule(t *testing.T, s string) phys.Rule {
	t.Helper()
	r, err := phys.ParseRule(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTiedObstaclesResolveBySceneOrder(t *testing.T) {
	for _, swap := range []bool{false, true} {
		kids := []string{
			bodyN("hero", 0, 0, kin, ``, colRect("c", 0, 0, 10, 10)),
			bodyN("w1", 50, 0, ``, ``, colRect("c", 0, 0, 10, 10)),
			bodyN("w2", 50, 0, ``, ``, colRect("c", 0, 0, 10, 10)),
		}
		if swap {
			kids[1], kids[2] = kids[2], kids[1]
		}
		w, _, _ := (&physProj{kids: kids}).load(t)
		h := find(w, "hero")
		limit, hit := w.sweepBody(h, 0, 100)
		first := w.bodies.list[1]
		if !hit.ok || limit != 40 || hit.other != first {
			t.Fatalf("swap=%v: limit %v, other %v (want %s)", swap, limit, hit.other.Name, first.Name)
		}
	}
}

func TestTriggerTouchEmptyAndMinusRules(t *testing.T) {
	// an empty rule is "all"
	w, _, sink := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, ``, ``, colRect("c", 0, 0, 10, 10)),
			bodyN("zone", 5, 0, `"trigger":true`, scrAt("zone"), colRect("c", 0, 0, 10, 10)),
		},
		scripts: map[string]string{"zone": "when touch \"\"\n\tprint \"saw {other.name}\"\n"},
	}).load(t)
	steps(t, w, 2)
	if sink.join("") != "saw hero" {
		t.Fatalf("got %q\n%s", sink.join(""), sink.all())
	}
	// "-x" on a trigger is rejected (at check time: a warning, and at run time an error)
	w2, _, sink2 := (&physProj{
		kids: []string{
			bodyN("hero", 0, 0, ``, ``, colRect("c", 0, 0, 10, 10)),
			bodyN("zone", 5, 0, `"trigger":true`, scrAt("zone"), colRect("c", 0, 0, 10, 10)),
		},
		scripts: map[string]string{"zone": "when touch \"-hero\"\n\tprint \"x\"\n"},
	}).load(t)
	steps(t, w2, 3)
	if sink2.count("-hero") == 0 || sink2.count("TD306") == 0 {
		t.Fatalf("no diagnostics:\n%s", sink2.all())
	}
}

func TestQueryBuffersAreReused(t *testing.T) {
	w, _, _ := (&physProj{kids: []string{
		bodyN("hero", 0, 0, kin, ``, colRect("c", 0, 0, 10, 10)),
		bodyN("wall", 10, 0, ``, ``, colRect("c", 0, 0, 10, 10)),
	}}).load(t)
	h := find(w, "hero")
	r := mustRule(t, "all")
	w.collidingWith(h, r) // warm up
	if n := testing.AllocsPerRun(50, func() { w.collidingWith(h, r) }); n > 0 {
		t.Fatalf("collidingWith allocates %v times per call", n)
	}
}

func TestDynamicSweepOnlyLooksAtDynamicBodies(t *testing.T) {
	var kids []string
	for i := 0; i < 200; i++ {
		kids = append(kids, bodyN(fmt.Sprint("s", i), i*20, 100, ``, ``, colRect("c", 0, 0, 10, 10)))
	}
	kids = append(kids, bodyN("m", 0, 0, kin, ``, colRect("c", 0, 0, 10, 10)))
	w, _, _ := (&physProj{kids: kids}).load(t)
	w.bodiesEnsure()
	if len(w.bodies.dyn) != 1 || len(w.bodies.list) != 201 {
		t.Fatalf("dyn %d list %d", len(w.bodies.dyn), len(w.bodies.list))
	}
	m := find(w, "m")
	m.X = 400 // behind the world's back: still noticed
	steps(t, w, 1)
	found := false
	w.forBodies(nil, box{395, -5, 415, 15}, func(o *Entity) { found = found || o == m })
	if !found {
		t.Fatal("a moved dynamic body is not found at its new place")
	}
}
