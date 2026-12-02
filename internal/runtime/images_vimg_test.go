package runtime

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/mefoxdev/vide-formats/vimg"
)

func TestImagesVimg(t *testing.T) {
	root := t.TempDir()
	d, _ := vimg.New(3, 2)
	d.Frames[0].Layers[0].Pix[1*3+2] = 5
	d.Palette[5] = color.NRGBA{9, 8, 7, 255}
	data, err := vimg.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "assets", "hero.vimg"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	im := NewImages(NewSource(root))
	img, err := im.Get("assets/hero.vimg")
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 3 || b.Dy() != 2 {
		t.Fatalf("bounds %v", b)
	}
	if r, g, b, _ := img.At(2, 1).RGBA(); r>>8 != 9 || g>>8 != 8 || b>>8 != 7 {
		t.Fatal("pixel")
	}
	if _, err := im.Get("../hero.vimg"); err == nil {
		t.Fatal("escape accepted")
	}
}
