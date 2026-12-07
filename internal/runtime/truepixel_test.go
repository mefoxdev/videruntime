package runtime

import (
	"path/filepath"
	"testing"
)

func TestTruePixelSetting(t *testing.T) {
	load := func(main, other string) (*World, *World) {
		t.Helper()
		root := t.TempDir()
		write(t, root, "project.vide.json", main)
		write(t, root, "game/scenes/two.vide.json", other)
		w, src, err := Load(filepath.Join(root, "project.vide.json"), root, Options{})
		if err != nil {
			t.Fatal(err)
		}
		sc, err := src.Doc("game/scenes/two.vide.json")
		if err != nil {
			t.Fatal(err)
		}
		w2, err := NewWorld(src, sc, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return w, w2
	}
	scn := func(extra string) string {
		return `{"version":9,"type":"scene","image_mode":"pixel",` + extra + `"scene":{"name":"S","kind":"Node"}}`
	}
	// default: pixel images are drawn in true pixel, normal ones are not
	if w, _ := load(scn(""), scn("")); !w.TruePixel {
		t.Error("pixel scene without settings: want true pixel")
	}
	if w, _ := load(`{"version":5,"type":"scene","image_mode":"normal","scene":{"name":"S","kind":"Node"}}`, scn("")); w.TruePixel {
		t.Error("normal scene without settings: want smooth")
	}
	// the project's setting (in the main scene) applies to every scene ...
	w, w2 := load(scn(`"project":{"true_pixel":false},`), scn(""))
	if w.TruePixel || w2.TruePixel {
		t.Errorf("project off: main %v, other %v", w.TruePixel, w2.TruePixel)
	}
	// ... unless a scene has its own
	_, w2 = load(scn(`"project":{"true_pixel":false},`), scn(`"true_pixel":true,`))
	if !w2.TruePixel {
		t.Error("the scene's own setting must win")
	}
}
