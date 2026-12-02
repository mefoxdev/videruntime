package runtime

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mefoxdev/vide-formats/phys"
	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/vide-formats/scene"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
)

// Collision bodies (docs/physics.md). A Body node becomes an entity of kind Body
// whose collision shape is the list of primitives of its Collider children
// (offsets relative to the body), or, without colliders, the box of the entity
// (collide.go: its own size or the union of its descendants). Solid bodies block
// the movement of script bodies; trigger bodies report overlaps.
//
// Bodies have an index of their own (a 64 px grid like the tag index of
// collide.go, kept per world): it holds every live body, solid or trigger,
// and is rebuilt after the world changed (collChanged) and kept up to date by
// the moves made through World.Place. Bodies that scripts move (flags script or
// physics) are also looked at once per step, in case something moved them without
// telling the world. Static bodies moved behind the world's back are not noticed.

const (
	contactTol   = flushTol // two solid bodies are "in contact" when this close
	maxKinds     = 4096     // kinds of bodies that get an id; further ones are evaluated without the cache
	maxPairCache = 1 << 16  // verdicts remembered
	floorNormalY = 0.7071   // a contact whose normal points up this much is a floor; down: a ceiling
)

// bodyShape is what all entities made from one Body node share.
type bodyShape struct {
	def    *phys.Body
	rules  *phys.RuleSet
	prims  []phys.Prim // collider shapes relative to the body's position
	has    bool        // there is at least one collider: the shape is prims, not the box
	ruleID int
}

// bodyState is the collision state of one Body entity.
type bodyState struct {
	*bodyShape
	obj                        string // object document the body came from ("" outside objects)
	kind                       int    // interned (obj, tags), -1 if the table is full
	onFloor, onWall, onCeiling bool
	// index
	in             bool
	bord           int
	big            bool
	cx0, cy0       int
	cx1, cy1       int
	dirty, dynamic bool
}

type kindInfo struct {
	obj  string
	tags []string
}

type bodyWorld struct {
	valid  bool
	cells  map[[2]int][]*Entity
	big    []*Entity
	list   []*Entity // every body, scene order
	dirty  []*Entity
	swept  uint64
	stamp  uint64
	shapes map[shapeKey]*bodyShape

	ruleIDs map[string]int
	rules   []*phys.RuleSet
	kindIDs map[string]int
	kinds   []kindInfo
	pair    map[uint64]bool

	bufA       []phys.Prim
	bufB, bufC []phys.Prim // obstacle and own primitives of a query
	outBuf     []*Entity   // result of a query: valid until the next one
	dyn        []*Entity   // bodies with the script or physics flag, scene order
	trigRules  map[string]phys.Rule
	docNames   []string
}

func (b *bodyWorld) invalidate() { b.valid = false }

// shapeKey identifies the data of a Body node. A spawn copies the root node of
// its template, so the key is made of what the copy still shares with the
// original (the body data and the children), never of the node pointer.
type shapeKey struct {
	body *phys.Body
	kids *scene.Node
}

func keyOf(n *scene.Node) (shapeKey, bool) {
	if n.Body == nil {
		return shapeKey{}, false // a hand-built node without body data: not cached
	}
	k := shapeKey{body: n.Body}
	if len(n.Children) > 0 {
		k.kids = n.Children[0]
	}
	return k, true
}

// shapeOf returns the shared shape data of a Body node, building it on first use.
func (w *World) shapeOf(n *scene.Node) (*bodyShape, error) {
	b := &w.bodies
	key, cacheable := keyOf(n)
	if s := b.shapes[key]; cacheable && s != nil {
		return s, nil
	}
	def := n.Body
	if def == nil {
		def = &phys.Body{}
	}
	if b.ruleIDs == nil {
		b.ruleIDs, b.kindIDs, b.pair, b.shapes = map[string]int{}, map[string]int{}, map[uint64]bool{}, map[shapeKey]*bodyShape{}
	}
	rs, err := phys.CompileRules(def.Collide)
	if err != nil {
		return nil, fmt.Errorf("body %q: %w", n.Name, err)
	}
	id, ok := b.ruleIDs[rs.Key()]
	if !ok {
		id = len(b.rules)
		b.ruleIDs[rs.Key()] = id
		b.rules = append(b.rules, rs)
	} else {
		rs = b.rules[id]
	}
	s := &bodyShape{def: def, rules: rs, ruleID: id}
	for _, c := range n.Children {
		if c.Kind != scene.KindCollider || c.Shape == nil {
			continue
		}
		ps, err := c.Shape.Prims()
		if err != nil {
			return nil, fmt.Errorf("body %q: collider %q: %w", n.Name, c.Name, err)
		}
		for _, p := range ps {
			s.prims = append(s.prims, p.Shift(float64(c.X), float64(c.Y)))
		}
		if len(s.prims) > phys.MaxBodyPrims {
			return nil, fmt.Errorf("body %q has more than %d collision rectangles", n.Name, phys.MaxBodyPrims)
		}
		s.has = true
	}
	if cacheable {
		b.shapes[key] = s
	}
	return s, nil
}

// attachBody gives the entity of a Body node its collision state.
func (w *World) attachBody(e *Entity, n *scene.Node, obj string) error {
	s, err := w.shapeOf(n)
	if err != nil {
		return err
	}
	e.body = &bodyState{bodyShape: s, obj: obj, dynamic: s.def.Script || s.def.Physics}
	w.refreshKind(e)
	return nil
}

// refreshKind recomputes the interned kind of a body after its tags changed.
func (w *World) refreshKind(e *Entity) {
	if e.body == nil {
		return
	}
	b := &w.bodies
	tags := slices.Clone(e.Tags)
	slices.Sort(tags)
	key := e.body.obj + "\x00" + strconv.Itoa(len(tags)) + "\x00" + strings.Join(tags, "\x00")
	if id, ok := b.kindIDs[key]; ok {
		e.body.kind = id
		return
	}
	if len(b.kinds) >= maxKinds {
		e.body.kind = -1
		return
	}
	id := len(b.kinds)
	b.kinds = append(b.kinds, kindInfo{e.body.obj, tags})
	b.kindIDs[key] = id
	e.body.kind = id
}

// bodyAllows reports whether body a wants to collide with body o.
func (w *World) bodyAllows(a, o *Entity) bool {
	b := &w.bodies
	if o.body.kind < 0 {
		return a.body.rules.Allows(o.body.obj, o.Tags)
	}
	k := uint64(a.body.ruleID)<<32 | uint64(o.body.kind)
	if v, ok := b.pair[k]; ok {
		return v
	}
	ki := b.kinds[o.body.kind]
	v := a.body.rules.Allows(ki.obj, ki.tags)
	if len(b.pair) >= maxPairCache {
		clear(b.pair)
	}
	b.pair[k] = v
	return v
}

// solidPair: both bodies are solid and each wants the other.
func (w *World) solidPair(a, o *Entity) bool {
	return a.body.def.Solid() && o.body.def.Solid() && w.bodyAllows(a, o) && w.bodyAllows(o, a)
}

// triggerPair: at least one is a trigger, and either side wants the other.
func (w *World) triggerPair(a, o *Entity) bool {
	return (a.body.def.Trigger || o.body.def.Trigger) && (w.bodyAllows(a, o) || w.bodyAllows(o, a))
}

// BodyPrims appends the collision primitives of the body entity e in world
// coordinates to buf: its colliders, or its box when it has none. A point (an
// empty box) has none. It is also what the studio draws for "show collisions".
func (w *World) BodyPrims(e *Entity, buf []phys.Prim) []phys.Prim {
	if e.body == nil {
		return buf
	}
	if e.body.has {
		for _, p := range e.body.prims {
			buf = append(buf, p.Shift(e.X, e.Y))
		}
		return buf
	}
	if b := w.boxOf(e); b.x1 > b.x0 && b.y1 > b.y0 {
		buf = append(buf, phys.Rect2(b.x0, b.y0, b.x1, b.y1))
	}
	return buf
}

func primsBox(ps []phys.Prim) (box, bool) {
	var u box
	for i, p := range ps {
		x0, y0, x1, y1 := p.Bounds()
		if i == 0 {
			u = box{x0, y0, x1, y1}
		} else {
			u = u.union(box{x0, y0, x1, y1})
		}
	}
	return u, len(ps) > 0
}

// bodyBox is the bounding box of the shape of e (a point when it has none).
func (w *World) bodyBox(e *Entity) box {
	if !e.body.has {
		return w.boxOf(e)
	}
	b, _ := primsBox(e.body.prims)
	dx, dy := e.X, e.Y
	return box{float64(b.x0 + dx), float64(b.y0 + dy), float64(b.x1 + dx), float64(b.y1 + dy)}
}

// ---- index ----

func (w *World) bodyCells(e *Entity) (x0, y0, x1, y1 int, ok bool) {
	return cellRange(w.bodyBox(e))
}

func (w *World) bodyInsert(e *Entity) {
	b := &w.bodies
	s := e.body
	s.in = true
	x0, y0, x1, y1, ok := w.bodyCells(e)
	s.big = !ok
	s.cx0, s.cy0, s.cx1, s.cy1 = x0, y0, x1, y1
	if !ok {
		b.big = append(b.big, e)
		return
	}
	for cy := y0; cy <= y1; cy++ {
		for cx := x0; cx <= x1; cx++ {
			k := [2]int{cx, cy}
			b.cells[k] = append(b.cells[k], e)
		}
	}
}

func (w *World) bodyRemove(e *Entity) {
	b := &w.bodies
	s := e.body
	if s.big {
		b.big = removeEnt(b.big, e)
	} else {
		for cy := s.cy0; cy <= s.cy1; cy++ {
			for cx := s.cx0; cx <= s.cx1; cx++ {
				k := [2]int{cx, cy}
				if l := removeEnt(b.cells[k], e); len(l) == 0 {
					delete(b.cells, k)
				} else {
					b.cells[k] = l
				}
			}
		}
	}
	s.in = false
}

func (w *World) queueBody(e *Entity) {
	if e.body != nil && e.body.in && !e.body.dirty {
		e.body.dirty = true
		w.bodies.dirty = append(w.bodies.dirty, e)
	}
}

func (w *World) bodiesEnsure() {
	b := &w.bodies
	if !b.valid {
		for _, e := range b.list {
			if e.body != nil {
				e.body.in, e.body.dirty = false, false
			}
		}
		b.cells = map[[2]int][]*Entity{}
		b.big, b.dirty, b.list, b.dyn = nil, nil, b.list[:0], b.dyn[:0]
		b.valid, b.swept = true, w.Tick
		w.Each(func(e *Entity) {
			if e.body == nil {
				return
			}
			e.body.bord = len(b.list)
			b.list = append(b.list, e)
			if e.body.dynamic {
				b.dyn = append(b.dyn, e)
			}
			w.bodyInsert(e)
		})
		w.rebuildWork += len(b.list) / 8
		return
	}
	if b.swept != w.Tick {
		b.swept = w.Tick
		for _, e := range b.dyn { // only the bodies scripts move: O(dynamic), not O(all)
			if s := e.body; s.in && !s.dirty {
				if x0, y0, x1, y1, ok := w.bodyCells(e); ok == s.big || x0 != s.cx0 || y0 != s.cy0 || x1 != s.cx1 || y1 != s.cy1 {
					s.dirty = true
					b.dirty = append(b.dirty, e)
				}
			}
		}
		w.bbWork += len(b.dyn) / 16
	}
	for _, e := range b.dirty {
		e.body.dirty = false
		if e.body.in && !e.Dead {
			w.bodyRemove(e)
			w.bodyInsert(e)
		}
	}
	b.dirty = b.dirty[:0]
}

// forBodies calls fn for every body other than self whose cells touch region.
// Each body is visited once. The work counter grows by the number visited.
func (w *World) forBodies(self *Entity, region box, fn func(o *Entity)) {
	w.bodiesEnsure()
	b := &w.bodies
	b.stamp++
	visit := func(o *Entity) {
		if o == self || o.Dead || o.pending || o.pendingDestroy {
			return
		}
		w.bbWork++
		fn(o)
	}
	fx0, fy0 := math.Floor(region.x0/cellSize), math.Floor(region.y0/cellSize)
	fx1, fy1 := math.Floor(region.x1/cellSize), math.Floor(region.y1/cellSize)
	span := (fx1 - fx0 + 1) * (fy1 - fy0 + 1)
	if math.IsNaN(span) || span > maxQueryCells || math.Abs(fx0) > 1e9 || math.Abs(fy0) > 1e9 || math.Abs(fx1) > 1e9 || math.Abs(fy1) > 1e9 {
		for _, o := range b.list {
			visit(o)
		}
		return
	}
	for _, o := range b.big {
		o.bstamp = b.stamp
		visit(o)
	}
	for cy := int(fy0); cy <= int(fy1); cy++ {
		for cx := int(fx0); cx <= int(fx1); cx++ {
			for _, o := range b.cells[[2]int{cx, cy}] {
				if o.bstamp == b.stamp {
					continue
				}
				o.bstamp = b.stamp
				visit(o)
			}
		}
	}
}

// ---- movement ----

// bodyHit is the contact that stopped a move.
type bodyHit struct {
	ok     bool
	other  *Entity
	hit    phys.Hit
	remain float64
}

func dirVec(d phys.Dir, dist float64) (float64, float64) {
	switch d {
	case phys.Right:
		return dist, 0
	case phys.Left:
		return -dist, 0
	case phys.Down:
		return 0, dist
	}
	return 0, -dist
}

// sweepBody finds how far the solid body e can go in direction d, up to dist,
// before touching a solid body that both sides want to collide with.
func (w *World) sweepBody(e *Entity, d phys.Dir, dist float64) (float64, bodyHit) {
	b := &w.bodies
	b.bufA = w.BodyPrims(e, b.bufA[:0])
	mover := b.bufA
	best := bodyHit{}
	if len(mover) == 0 {
		return dist, best
	}
	mb, _ := primsBox(mover)
	dx, dy := dirVec(d, dist)
	region := mb.union(box{float64(mb.x0 + dx), float64(mb.y0 + dy), float64(mb.x1 + dx), float64(mb.y1 + dy)})
	limit := dist
	obst := w.bodies.bufB[:0]
	w.forBodies(e, region, func(o *Entity) {
		if related(e, o) || !w.solidPair(e, o) {
			return
		}
		obst = w.BodyPrims(o, obst[:0])
		for _, q := range obst {
			qx0, qy0, qx1, qy1 := q.Bounds()
			for _, p := range mover {
				px0, py0, px1, py1 := p.Bounds()
				w.bbWork++
				// the strip the mover sweeps must reach the obstacle's box
				var sx0, sy0, sx1, sy1 float64 = px0, py0, px1, py1
				switch d {
				case phys.Right:
					sx1 = float64(px1 + limit)
				case phys.Left:
					sx0 = float64(px0 - limit)
				case phys.Down:
					sy1 = float64(py1 + limit)
				default:
					sy0 = float64(py0 - limit)
				}
				if sx0 > qx1 || qx0 > sx1 || sy0 > qy1 || qy0 > sy1 {
					continue
				}
				h, ok := phys.Sweep(p, d, limit, q)
				if !ok {
					continue
				}
				if !best.ok || h.Dist < limit || (h.Dist == limit && o.body.bord < best.other.body.bord) {
					limit = h.Dist
					best = bodyHit{ok: true, other: o, hit: h}
				}
			}
		}
	})
	return limit, best
}

// moveBodyAxis moves the solid body e along one axis, stopping at the first
// contact. It returns the contact, if any.
func (w *World) moveBodyAxis(e *Entity, d phys.Dir, dist float64) bodyHit {
	limit, hit := w.sweepBody(e, d, dist)
	hit.remain = float64(dist - limit)
	if limit > 0 {
		dx, dy := dirVec(d, limit)
		w.Place(e, float64(e.X+dx), float64(e.Y+dy), false)
	}
	return hit
}

// physicsMover reports whether e is moved with collisions: a solid body that scripts move.
func (w *World) physicsMover(e *Entity) bool {
	return w.life == nil && e.body != nil && e.body.def.Script && e.body.def.Solid() && !e.pending
}

// moveBody moves e by (dx, dy), x first and then y, stopping each axis at the
// first contact; with slide it records which kinds of surface stopped it.
func (w *World) moveBody(e *Entity, dx, dy float64, slide bool) error {
	var floor, wall, ceil bool
	note := func(h bodyHit) {
		if !h.ok {
			return
		}
		switch {
		case h.hit.NY <= -floorNormalY:
			floor = true
		case h.hit.NY >= floorNormalY:
			ceil = true
		default:
			wall = true
		}
	}
	if dx != 0 {
		d := phys.Right
		if dx < 0 {
			d = phys.Left
		}
		note(w.moveBodyAxis(e, d, math.Abs(dx)))
	}
	if dy != 0 {
		d := phys.Down
		if dy < 0 {
			d = phys.Up
		}
		note(w.moveBodyAxis(e, d, math.Abs(dy)))
	}
	if err := checkCoord(e.X, e.Y); err != nil {
		return err
	}
	if slide {
		e.body.onFloor, e.body.onWall, e.body.onCeiling = floor, wall, ceil
	}
	return nil
}

// ---- queries ----

// collidingWith lists the bodies in solid contact with e (gap at most
// contactTol) that match rule, in scene order.
func (w *World) collidingWith(e *Entity, rule phys.Rule) []*Entity {
	if e.body == nil || !e.body.def.Solid() {
		return nil
	}
	mine := w.BodyPrims(e, w.bodies.bufC[:0])
	w.bodies.bufC = mine
	mb, ok := primsBox(mine)
	if !ok {
		return nil
	}
	region := box{mb.x0 - contactTol, mb.y0 - contactTol, mb.x1 + contactTol, mb.y1 + contactTol}
	out := w.bodies.outBuf[:0]
	obst := w.bodies.bufB[:0]
	w.forBodies(e, region, func(o *Entity) {
		if o.pendingDestroy || related(e, o) || !w.solidPair(e, o) || !rule.Match(o.body.obj, o.Tags) {
			return
		}
		obst = w.BodyPrims(o, obst[:0])
		for _, q := range obst {
			for _, p := range mine {
				w.bbWork++
				if phys.Near(p, q, contactTol) {
					out = append(out, o)
					return
				}
			}
		}
	})
	slices.SortFunc(out, func(a, c *Entity) int { return a.body.bord - c.body.bord })
	w.bodies.outBuf, w.bodies.bufB = out, obst
	return out
}

// overlapsOf lists the bodies that overlap the trigger body e and are meant by
// rule, in scene order.
func (w *World) overlapsOf(e *Entity, rule phys.Rule) []*Entity {
	mine := w.BodyPrims(e, w.bodies.bufC[:0])
	w.bodies.bufC = mine
	mb, ok := primsBox(mine)
	if !ok {
		return nil
	}
	region := box{mb.x0 - boxEps, mb.y0 - boxEps, mb.x1 + boxEps, mb.y1 + boxEps}
	out := w.bodies.outBuf[:0]
	obst := w.bodies.bufB[:0]
	w.forBodies(e, region, func(o *Entity) {
		if o.pendingDestroy || related(e, o) || !w.triggerPair(e, o) || !rule.Match(o.body.obj, o.Tags) {
			return
		}
		obst = w.BodyPrims(o, obst[:0])
		for _, q := range obst {
			for _, p := range mine {
				w.bbWork++
				if phys.Overlap(p, q) {
					out = append(out, o)
					return
				}
			}
		}
	})
	slices.SortFunc(out, func(a, c *Entity) int { return a.body.bord - c.body.bord })
	w.bodies.outBuf, w.bodies.bufB = out, obst
	return out
}

// parseTriggerRule parses (and remembers) the rule of a "when touch" of a
// trigger body or the rule of a "when collide". Only allowing rules make sense there.
func (w *World) parseHandlerRule(s string, emptyIsAll bool) (phys.Rule, error) {
	if s == "" && emptyIsAll {
		s = "all"
	}
	b := &w.bodies
	if r, ok := b.trigRules[s]; ok {
		return r, nil
	}
	r, err := phys.ParseRule(s)
	if err == nil && r.Not {
		err = fmt.Errorf("rule %q: a handler takes an allowing rule (without the leading -)", s)
	}
	if err != nil {
		return r, &vm.HostError{Code: "TD306", Message: "Неверное правило столкновений: " + err.Error(),
			Hint: "Формы: all, all.метка, объект, объект.метка (объект — имя документа из game/objects без .vide.json)."}
	}
	if b.trigRules == nil || len(b.trigRules) >= 1024 {
		b.trigRules = map[string]phys.Rule{}
	}
	b.trigRules[s] = r
	return r, nil
}

// objectDocNames lists the object documents of the project by their rule names
// (phys.ObjectName), sorted. The scan is made once.
func (w *World) objectDocNames() []string {
	b := &w.bodies
	if b.docNames != nil {
		return b.docNames
	}
	b.docNames = []string{}
	top, _ := projfs.Scan(w.src.Root)
	set := map[string]bool{}
	for _, f := range projfs.Files(top, projfs.KindObject) {
		set[phys.ObjectName(f.Path)] = true
	}
	for n := range set {
		b.docNames = append(b.docNames, n)
	}
	sort.Strings(b.docNames)
	return b.docNames
}

// warnBodyRules logs, once per name, the object names in collision rules that
// no object document of the project has (the rule then never matches).
func (w *World) warnBodyRules() {
	known := map[string]bool{}
	for _, n := range w.objectDocNames() {
		known[n] = true
	}
	warned := map[string]bool{}
	for _, n := range w.allNodes() {
		if n.Kind != scene.KindBody || n.Body == nil {
			continue
		}
		for _, o := range phys.Objects(n.Body.Collide) {
			if !known[o] && !warned[o] {
				warned[o] = true
				w.logf("Предупреждение: в правилах столкновений тела «%s» есть объект «%s», но такого объекта в game/objects нет: правило не сработает.", n.Name, o)
			}
		}
	}
}
