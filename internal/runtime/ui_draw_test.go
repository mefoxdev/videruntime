package runtime

import (
	"math"
	"testing"
)

// The meshes of rounded rectangles are pure data: check them without a GPU.
func TestRoundedMeshIsWellFormed(t *testing.T) {
	for _, c := range []struct{ w, h, r float64 }{{100, 40, 8}, {10, 10, 5}, {30, 30, 0}, {50, 20, 0.4}, {200, 100, 1000}, {3, 3, 1}, {1, 1, 0.5}} {
		g := buildRR(c.w, c.h, math.Min(c.r, math.Min(c.w, c.h)/2))
		if len(g.idx)%3 != 0 || len(g.idx) == 0 {
			t.Fatalf("%+v: %d indices", c, len(g.idx))
		}
		for _, i := range g.idx {
			if int(i) >= len(g.pts) {
				t.Fatalf("%+v: index %d out of %d vertices", c, i, len(g.pts))
			}
		}
		// the same number of inner and outer points, so the ring closes
		if (len(g.pts)-1)%2 != 0 {
			t.Fatalf("%+v: inner/outer mismatch (%d vertices)", c, len(g.pts))
		}
		inner, outer := 0, 0
		for _, p := range g.pts[1:] {
			if p.ColorA == 1 {
				inner++
			} else {
				outer++
			}
		}
		if inner != outer {
			t.Fatalf("%+v: %d inner, %d outer", c, inner, outer)
		}
		// everything stays within half a pixel of the box
		for _, p := range g.pts {
			if p.DstX < -0.51 || p.DstY < -0.51 || float64(p.DstX) > c.w+0.51 || float64(p.DstY) > c.h+0.51 {
				t.Fatalf("%+v: vertex outside the box: %v %v", c, p.DstX, p.DstY)
			}
		}
	}
}
