package runtime

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
)

// Cameras. The view shows the world from CamX, CamY (its top-left corner).
// Scripts move it with camera_follow(obj) and camera_to(x, y). In a network
// game every player has a camera of their own: camera_follow(obj) moves the
// camera of the player that owns obj, so `camera_follow(self)` in hero.tdsl
// makes every player's view follow their own hero. Camera 0 is the view of
// objects nobody owns and of a game without players. Chunks are loaded around
// every camera.

type camState struct {
	follow int     // entity id to keep centered, 0 = fixed
	cx, cy float64 // the center of the view when fixed
	x, y   int     // top-left corner of the view now
}

func (w *World) cam(player int) *camState {
	if w.cams == nil {
		w.cams = map[int]*camState{}
	}
	c := w.cams[player]
	if c == nil {
		c = &camState{x: w.CamX, y: w.CamY}
		w.cams[player] = c
	}
	return c
}

// CameraFollow implements vm.Camera.
func (h *scriptHost) CameraFollow(self, obj vm.ObjID) error {
	e, err := h.ent(obj)
	if err != nil {
		return err
	}
	p := entityOwner(e)
	if p == 0 {
		if s := h.w.byID[int(self)]; s != nil {
			p = entityOwner(s)
		}
	}
	c := h.w.cam(p)
	c.follow = e.ID
	h.w.placeCam(c, e)
	h.w.applyViewer()
	return nil
}

// CameraTo implements vm.Camera.
func (h *scriptHost) CameraTo(self vm.ObjID, x, y float64) error {
	p := 0
	if s := h.w.byID[int(self)]; s != nil {
		p = entityOwner(s)
	}
	c := h.w.cam(p)
	c.follow, c.cx, c.cy = 0, x, y
	c.x, c.y = h.w.cornerFor(x, y)
	h.w.applyViewer()
	return nil
}

func (w *World) cornerFor(cx, cy float64) (int, int) {
	return int(math.Round(cx - float64(w.ViewW)/2)), int(math.Round(cy - float64(w.ViewH)/2))
}

func (w *World) placeCam(c *camState, e *Entity) {
	c.x, c.y = w.cornerFor(e.X+e.W/2, e.Y+e.H/2)
}

// updateCameras moves the following cameras after a step.
func (w *World) updateCameras() {
	if len(w.cams) == 0 {
		return
	}
	for _, c := range w.cams {
		if c.follow != 0 {
			if e := w.byID[c.follow]; e != nil {
				w.placeCam(c, e)
			}
		}
	}
	w.applyViewer()
}

// applyViewer shows the viewer's camera (or camera 0) in CamX, CamY.
func (w *World) applyViewer() {
	c := w.cams[w.Viewer]
	if c == nil {
		c = w.cams[0]
	}
	if c != nil {
		w.CamX, w.CamY = c.x, c.y
	}
}

// CameraOf is the top-left corner of the view of the player.
func (w *World) CameraOf(player int) (int, int) {
	if c := w.cams[player]; c != nil {
		return c.x, c.y
	}
	if c := w.cams[0]; c != nil {
		return c.x, c.y
	}
	return w.CamX, w.CamY
}

// viewCorners lists the top-left corners of every view chunks load around.
func (w *World) viewCorners() [][2]int {
	out := [][2]int{{w.CamX, w.CamY}}
	for _, c := range w.cams {
		out = append(out, [2]int{c.x, c.y})
	}
	return out
}

func (w *World) camSignature() string {
	if len(w.cams) == 0 {
		return ""
	}
	keys := make([]int, 0, len(w.cams))
	for k := range w.cams {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var b strings.Builder
	for _, k := range keys {
		c := w.cams[k]
		b.WriteString(strconv.Itoa(c.x))
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(c.y))
		b.WriteByte(';')
	}
	return b.String()
}
