package runtime

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mefoxdev/vide-formats/scene"
)

// objDoc is an object document whose root is a Body.
func objDoc(root string, kids ...string) string {
	return fmt.Sprintf(`{"version":6,"type":"object","scene":%s}`, strings.Replace(root, "CHILDREN", strings.Join(kids, ","), 1))
}

func bodyRoot(flags, extra string) string {
	return fmt.Sprintf(`{"name":"Root","kind":"Body","body":{%s}%s,"children":[CHILDREN]}`, flags, extra)
}

const hero6 = "game/objects/hero.vide.json"

func TestInstanceOfABodyObjectIsThatBody(t *testing.T) {
	w, _, sink := (&physProj{
		files: map[string]string{
			hero6: objDoc(bodyRoot(`"script":true,"physics":true`, `,"script":"scripts/hero.tdsl","tag":"player"`), colRect("c", 0, 0, 10, 10)),
		},
		kids: []string{
			inst("h", 0, 0, hero6),
			bodyN("floor", -100, 50, ``, ``, colRect("c", 0, 0, 400, 20)),
			bodyN("wall", 60, 0, ``, ``, colRect("c", 0, 0, 10, 50)),
		},
		scripts: map[string]string{"hero": `var onf = no
var onw = no
when update
	move and slide by 3, 4
	onf = on_floor
	onw = on_wall
`},
	}).load(t)
	h := find(w, "h")
	if h.Kind != scene.KindBody || h.body == nil || !h.body.def.Script || !h.body.def.Physics || h.body.obj != "hero" {
		t.Fatalf("the instance is not a body: kind %v body %+v", h.Kind, h.body)
	}
	if !h.HasTag("player") {
		t.Fatalf("the root's tag is lost: %v", h.Tags)
	}
	steps(t, w, 40)
	if h.X != 50 || h.Y != 40 {
		t.Fatalf("hero at %v,%v, want 50,40 (stopped by the wall and the floor)", h.X, h.Y)
	}
	if !varOf(t, h, "onf").IsTrue() || !varOf(t, h, "onw").IsTrue() {
		t.Fatal("on_floor / on_wall not set on the instance")
	}
	mustNoErrors(t, sink)
}

func TestBodyObjectRulesByObjectAndTag(t *testing.T) {
	wall := func(tag string) string {
		return objDoc(bodyRoot(``, fmt.Sprintf(`,"tag":%q`, tag)), colRect("c", 0, 0, 10, 10))
	}
	heroDoc := func(rules string) string {
		return objDoc(bodyRoot(`"script":true`+rules, `,"script":"scripts/hero.tdsl"`), colRect("c", 0, 0, 10, 10))
	}
	run := func(rules string) (float64, *logSink) {
		w, _, sink := (&physProj{
			files: map[string]string{
				hero6:                         heroDoc(rules),
				"game/objects/wall.vide.json": wall("solid"),
				"game/objects/rock.vide.json": wall("soft"),
			},
			kids: []string{
				inst("h", 0, 0, hero6),
				inst("w1", 40, 0, "game/objects/wall.vide.json"),
				inst("r1", 80, 0, "game/objects/rock.vide.json"),
			},
			scripts: map[string]string{"hero": "when update\n\tmove right by 5\nwhen collide \"wall.solid\"\n\tprint \"hit {other.name}\"\n"},
		}).load(t)
		steps(t, w, 60)
		return find(w, "h").X, sink
	}
	// no rules: stopped by the first body
	if x, sink := run(``); x != 30 || sink.join("") != "hit w1" {
		t.Fatalf("x=%v %q", x, sink.join(""))
	}
	// <object>.<tag>: only the walls with the tag stop it; rock passes ... and is stopped by nothing else
	if x, _ := run(`,"collide":["-wall"]`); x != 70 {
		t.Fatalf("-wall: x=%v, want 70 (stopped by the rock)", x)
	}
	if x, _ := run(`,"collide":["-wall.solid"]`); x != 70 {
		t.Fatalf("-wall.solid: x=%v, want 70", x)
	}
	if x, _ := run(`,"collide":["-wall.soft"]`); x != 30 {
		t.Fatalf("-wall.soft must not match the solid wall: x=%v", x)
	}
	if x, _ := run(`,"collide":["rock"]`); x != 70 {
		t.Fatalf("only rock allowed: x=%v", x)
	}
}

func TestSpawnOfABodyObject(t *testing.T) {
	w, _, sink := (&physProj{
		files: map[string]string{
			"game/objects/brick.vide.json": objDoc(bodyRoot(``, ``), colRect("c", 0, 0, 10, 10)),
		},
		kids: []string{
			bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
			`{"name":"Brick","kind":"Instance","ref":"game/objects/brick.vide.json","template":true}`,
			sprite("maker", 500, 500, scrAt("maker")),
		},
		scripts: map[string]string{
			"hero":  "when update\n\tmove right by 5\n",
			"maker": "when start\n\tspawn \"Brick\" at 60, 0\n",
		},
	}).load(t)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 50 {
		t.Fatalf("hero at %v, want 50 (the spawned object is a body)", h.X)
	}
	mustNoErrors(t, sink)
}

func TestSpriteAndTextRootedObjects(t *testing.T) {
	w, _, sink := (&physProj{
		files: map[string]string{
			"game/objects/coin.vide.json":  `{"version":6,"type":"object","scene":{"name":"Coin","kind":"Sprite","w":8,"h":6,"color":"#f0dc4a","tag":"coin","script":"scripts/coin.tdsl","children":[]}}`,
			"game/objects/label.vide.json": `{"version":6,"type":"object","scene":{"name":"L","kind":"Text","w":50,"h":14,"text":"Hi","font_size":12,"children":[]}}`,
		},
		kids: []string{
			inst("c", 10, 20, "game/objects/coin.vide.json"),
			inst("l", 30, 40, "game/objects/label.vide.json"),
			sprite("hero", 12, 22, `,"script":"scripts/hero.tdsl"`),
		},
		scripts: map[string]string{
			"hero": "when touch \"coin\"\n\tprint \"got {other.name}\"\n",
			"coin": "when start\n\tprint \"coin ready\"\n",
		},
	}).load(t)
	c, l := find(w, "c"), find(w, "l")
	if c.Kind != scene.KindSprite || c.W != 8 || c.H != 6 || c.Color.R != 0xf0 || !c.HasTag("coin") {
		t.Fatalf("coin: %+v", c)
	}
	if l.Kind != scene.KindText || l.Text != "Hi" || l.FontSize != 12 || l.W != 50 {
		t.Fatalf("label: %+v", l)
	}
	steps(t, w, 2)
	if got := sink.join(""); !strings.Contains(got, "got c") || !strings.Contains(got, "coin ready") {
		t.Fatalf("%q", got)
	}
	found := false
	for _, e := range w.DrawList(nil) {
		found = found || e == c
	}
	if !found {
		t.Fatal("the sprite-rooted instance is not drawn")
	}
	mustNoErrors(t, sink)
}

func TestBodyObjectInAChunk(t *testing.T) {
	w, _, sink := chunkProjectFiles(t,
		bodyN("hero", 0, 0, kin, scrAt("hero"), colRect("c", 0, 0, 10, 10)),
		map[ChunkKey]string{{0, 0}: inst("w", 40, 0, "game/objects/wallb.vide.json")},
		map[string]string{"hero": "when update\n\tmove right by 5\n"},
		map[string]string{"game/objects/wallb.vide.json": objDoc(bodyRoot(``, ``), colRect("c", 0, 0, 10, 10))},
	)
	steps(t, w, 30)
	if h := find(w, "hero"); h.X != 30 {
		t.Fatalf("hero at %v, want 30", h.X)
	}
	// unload and load again: still a body
	w.UnloadChunk(0, 0)
	if err := w.LoadChunk(0, 0); err != nil {
		t.Fatal(err)
	}
	if e := find(w, "w"); e == nil || e.body == nil {
		t.Fatal("after a reload the instance is not a body")
	}
	mustNoErrors(t, sink)
}

// chunkProjectFiles is chunkProject with extra project files.
func chunkProjectFiles(t *testing.T, sceneKids string, chunks map[ChunkKey]string, scripts, files map[string]string) (*World, *InputState, *logSink) {
	t.Helper()
	root := t.TempDir()
	for name, src := range scripts {
		write(t, root, "scripts/"+name+".tdsl", src)
	}
	for rel, c := range files {
		write(t, root, rel, c)
	}
	var cs []string
	for _, k := range []ChunkKey{{0, 0}, {1, 0}} {
		if kids, ok := chunks[k]; ok {
			cs = append(cs, chunk(k.X, k.Y, kids))
		}
	}
	write(t, root, "game/maps/m.vide.json", doc("map", "", strings.Join(cs, ",")))
	write(t, root, "project.vide.json", doc("scene", `"map":"game/maps/m.vide.json","view":{"w":320,"h":180},`, sceneKids))
	in, sink := NewInputState(), &logSink{}
	w, _, err := Load(filepath.Join(root, "project.vide.json"), root, Options{Scripts: true, Input: in, Log: sink.log, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return w, in, sink
}
