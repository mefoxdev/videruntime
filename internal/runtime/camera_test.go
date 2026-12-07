package runtime

import (
	"math"
	"testing"
)

// The camera that follows a moving object must move exactly with it, also
// between steps: then the object stays still on the screen instead of
// shaking by a pixel against the world.
func TestFollowingCameraDoesNotShake(t *testing.T) {
	root := t.TempDir()
	write(t, root, "scripts/hero.tdsl", "when start\n\tcamera_follow(self)\nwhen update\n\tmove right by 47 per second\n")
	w, _, _ := loadProject(t, root, sprite("hero", 100, 50, `,"script":"scripts/hero.tdsl"`))
	steps(t, w, 2)
	hero := find(w, "hero")
	for i := 0; i < 120; i++ {
		steps(t, w, 1)
		for _, alpha := range []float64{0, 0.25, 0.5, 0.9, 1} {
			hx, _ := hero.Lerp(alpha)
			cx, _ := w.ViewPos(alpha)
			// on the screen the hero is at hx - cx: always the middle of the view
			if d := hx - cx - (160 - 8); math.Abs(d) > 1e-9 {
				t.Fatalf("step %d alpha %v: hero drawn %v px off the middle", i, alpha, d)
			}
		}
	}
	// the whole-pixel camera for chunks and the mouse follows too
	if math.Abs(float64(w.CamX)-(hero.X+8-160)) > 0.5 {
		t.Fatalf("CamX %d, hero %v", w.CamX, hero.X)
	}
}
