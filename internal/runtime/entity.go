package runtime

import (
	"image/color"

	"github.com/mefoxdev/vide-formats/scene"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
	"github.com/mefoxdev/videruntime/internal/uilayout"
)

// Behavior is the hook for per-entity logic: the script VM implements it
// (script.go), tests use small ones. It is attached through Options.Attach or,
// for scripts, by the world itself.
type Behavior interface {
	// Step runs once per simulation step, after Prev positions were saved.
	Step(w *World, e *Entity)
}

// Phase is one part of the frame order of reference.md section 8, in the
// order the phases run. Messages follow Touches: they are delivered after the
// last phase, in send order (World.Step).
type Phase int

// Phases of a simulation step.
const (
	PhaseInit    Phase = iota // variables of objects that have just appeared get their values
	PhaseStart                // "when start" of objects that have just appeared
	PhaseWake                 // handlers that were waiting ("wait", "slide") go on
	PhaseInput                // "when key ...", "when click"
	PhaseUpdate               // "when update"
	PhaseTimers               // "when every ..."
	PhaseTouches              // "when touch ...", "when stop touching ..."
)

// Stateful is a Behavior whose state survives the unloading of its chunk:
// SnapshotState is called when the chunk unloads, RestoreState with that value
// when it loads again.
type Stateful interface {
	SnapshotState() any
	RestoreState(state any)
}

// Phased is a Behavior that takes part in the frame order: World.Step runs
// each phase for all entities (in scene-tree order) before the next phase.
type Phased interface {
	Behavior
	RunPhase(w *World, e *Entity, p Phase)
}

// Entity is one live thing in the world. X and Y are world coordinates in
// pixels (scene.Node.WorldPos semantics: the sum of the offsets of all
// ancestors, instances and chunks included). Scripts see them relative to the
// parent group (reference.md section 4); World.SetPos and the other World
// movement methods keep descendants in step when a parent moves.
type Entity struct {
	ID   int
	Name string
	Kind scene.Kind // Node, Sprite, Text or Instance
	Tags []string
	// Positions are fractional: a script may move an object by 0.5 pixels per
	// step. Pixel mode rounds only when drawing.
	X, Y    float64 // current position
	Z       float64 // height (3D); a 2D world keeps it for scripts and does not draw it
	PrevX   float64 // position at the previous step, for render interpolation
	PrevY   float64
	W, H    float64
	Visible bool
	Flip    bool    // mirrored horizontally
	Angle   float64 // degrees, rotation around the center of the object
	Layer   float64 // draw order: higher is drawn on top (see DrawOrder)
	Color   color.RGBA
	Texture string // project-relative PNG or .vimg path, "" for a plain color rectangle
	// Anim is the animation of a .vimg texture that plays ("" = none: frame 0),
	// started at step AnimTick; Frame is the frame shown in this step (anim.go).
	Anim     string
	AnimTick uint64
	Frame    int
	// Light is the radius of the light the entity gives (0 = none) and
	// LightColor its color (light.go).
	Light      float64
	LightColor color.RGBA
	Text       string
	FontSize   int
	Script     string // project-relative .tdsl path
	Parent     *Entity
	Children   []*Entity // in scene-tree order
	Behavior   Behavior
	ui         *uilayout.Node // the layout node of a UI entity (nil for other kinds)
	// Dead is set when the entity was destroyed at the end of a step.
	Dead bool

	animIdx int         // index of Anim in the .vimg, -1 if none
	node    *scene.Node // the node the entity was made from (copies for network players)
	Owner   int         // the player that controls it (network game), 0 = nobody
	homeX   float64     // where it was created (x)
	homeY   float64     // where it was created (y)

	pendingDestroy bool
	spawned        bool // made by "spawn": counts against the limit of live spawned objects
	// collision index (collide.go)
	bb                 box
	bbOK               bool
	bbTick             uint64
	gListed            bool // in collider.grid
	pending            bool // made by "spawn" in this step, not in the world yet
	ord                int
	qstamp             uint64
	gIn, gDirty, gBig  bool
	body               *bodyState // collision state of a Body entity (bodies.go)
	bstamp             uint64
	gx0, gy0, gx1, gy1 int
	alive              bool         // from the map node: lives on while its chunk is unloaded
	asleep             bool         // kept in memory by the offline simulation (chunk unloaded)
	keepInst           bool         // asleep and ticked: its script instance stays in the engine
	lifeLast           uint64       // step of its last life tick (or of the sleep's start)
	mail               []vm.Message // messages that came while it slept, for its next life tick
	lifeSeq            int          // position among the chunk's alive objects, for the cursor
	fresh              bool         // created and not yet through its first step
	key                string       // stable identity of the map node inside its chunk ("" outside chunks)
	chunk              *chunkUnit   // the chunk the entity belongs to, nil for scene and static map content
}

// HasTag reports whether the entity carries tag.
func (e *Entity) HasTag(tag string) bool {
	for _, t := range e.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// SetPos moves the entity; the previous position stays for interpolation.
func (e *Entity) SetPos(x, y float64) { e.X, e.Y = x, y }

// Teleport moves the entity without interpolation.
func (e *Entity) Teleport(x, y float64) { e.X, e.Y, e.PrevX, e.PrevY = x, y, x, y }

// Lerp returns the position blended between the previous and current step.
func (e *Entity) Lerp(alpha float64) (x, y float64) {
	return e.PrevX + (e.X-e.PrevX)*alpha, e.PrevY + (e.Y-e.PrevY)*alpha
}
