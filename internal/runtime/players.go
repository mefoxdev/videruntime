package runtime

import (
	"github.com/mefoxdev/vide-formats/scene"
	"github.com/mefoxdev/videruntime/internal/tdsl"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
)

// Players of a network game. The server runs the only simulation; every
// player sends their input and gets an avatar:
//
//   - an avatar is a copy of the scene's object tagged "player" (the first one
//     in the scene tree): the first player takes the object itself, the others
//     get copies of it in the same place; an avatar of a player who left is
//     removed, and so are "player" objects nobody took;
//   - an object of an avatar (the avatar and everything inside it) hears the
//     keys of its own player (vm.Players); every other object hears the keys of
//     all players together, so "press Enter to play again" works for anyone;
//   - after "go to scene" the avatars of the new scene are handed out the same
//     way.
//
// A game without network players (playerTable nil) behaves as before: nobody
// owns anything and the keys are the local keyboard.

// PlayerTag marks the object that becomes the avatar of a player.
const PlayerTag = "player"

// MaxPlayers bounds the players of one game.
const MaxPlayers = 64

type playerTable struct {
	ids    []int // in the order they joined
	inputs map[int]*InputState
	avatar map[int]int // player -> entity id of the avatar root

	// the avatar object of the scene (copied for every player) and where the
	// scene put it; found once per scene, before anyone moved it
	proto        *scene.Node
	homeX, homeY float64
	found        bool
}

func newPlayerTable() *playerTable {
	return &playerTable{inputs: map[int]*InputState{}, avatar: map[int]int{}}
}

// entityOwner is the player that controls e: the owner of e or of the nearest
// group it is inside.
func entityOwner(e *Entity) int {
	for x := e; x != nil; x = x.Parent {
		if x.Owner != 0 {
			return x.Owner
		}
	}
	return 0
}

// Owner implements vm.Players.
func (h *scriptHost) Owner(obj vm.ObjID) int {
	if e := h.w.byID[int(obj)]; e != nil {
		return entityOwner(e)
	}
	return 0
}

// PlayerKey implements vm.Players.
func (h *scriptHost) PlayerKey(player int, name string, st tdsl.KeyState) bool {
	if h.w.players == nil || h.w.life != nil { // offline objects see no keys
		return false
	}
	in := h.w.players.inputs[player]
	if in == nil {
		return false
	}
	return keyState(in, name, st)
}

// PlayerIDs implements vm.Players.
func (h *scriptHost) PlayerIDs() []int {
	if h.w.players == nil {
		return nil
	}
	return append([]int(nil), h.w.players.ids...)
}

func keyState(in Input, name string, st tdsl.KeyState) bool {
	switch st {
	case tdsl.KeyPressed:
		return in.Pressed(name)
	case tdsl.KeyReleased:
		return in.Released(name)
	}
	return in.Held(name)
}

// anyInput is the Input of objects nobody owns in a network game: a key is
// held (pressed, released) if it is for any player.
type anyInput struct{ t *playerTable }

func (a anyInput) any(f func(in *InputState) bool) bool {
	for _, id := range a.t.ids {
		if in := a.t.inputs[id]; in != nil && f(in) {
			return true
		}
	}
	return false
}

func (a anyInput) Held(k string) bool { return a.any(func(in *InputState) bool { return in.Held(k) }) }
func (a anyInput) Pressed(k string) bool {
	return a.any(func(in *InputState) bool { return in.Pressed(k) })
}
func (a anyInput) Released(k string) bool {
	return a.any(func(in *InputState) bool { return in.Released(k) })
}
func (a anyInput) Advance() {
	for _, in := range a.t.inputs {
		in.Advance()
	}
}

// Mouse implements MouseInput: the mouse is the one of the local player (the
// computer that runs the game); clients send only keys for now.
func (a anyInput) Mouse() (x, y float64, held bool) {
	if in := a.t.inputs[LocalPlayer]; in != nil {
		return in.Mouse()
	}
	return 0, 0, false
}

// MousePressed implements MouseInput.
func (a anyInput) MousePressed() bool {
	if in := a.t.inputs[LocalPlayer]; in != nil {
		return in.MousePressed()
	}
	return false
}

// EnablePlayers turns the world into the world of a network game (no players
// yet). The keys of the local keyboard no longer reach the scripts: every key
// comes from a player.
func (w *World) EnablePlayers() {
	if w.players != nil {
		return
	}
	w.players = newPlayerTable()
	if w.scripts != nil {
		w.Input = anyInput{w.players}
	}
	w.claimAvatars()
}

// adoptPlayers carries the players of the previous scene into w (scene change).
func (w *World) adoptPlayers(old *playerTable) {
	t := newPlayerTable()
	t.ids, t.inputs = old.ids, old.inputs
	w.players = t
	if w.scripts != nil {
		w.Input = anyInput{t}
	}
	w.claimAvatars()
}

// PlayerIDs lists the players in the order they joined.
func (w *World) PlayerIDs() []int {
	if w.players == nil {
		return nil
	}
	return append([]int(nil), w.players.ids...)
}

// PlayerInput is the input of the player (nil if there is no such player).
func (w *World) PlayerInput(id int) *InputState {
	if w.players == nil {
		return nil
	}
	return w.players.inputs[id]
}

// Avatar is the avatar of the player, nil if they have none.
func (w *World) Avatar(id int) *Entity {
	if w.players == nil {
		return nil
	}
	return w.byID[w.players.avatar[id]]
}

// AddPlayer lets a player in: they get an input and an avatar. Call it
// between steps.
func (w *World) AddPlayer(id int) bool {
	if w.players == nil {
		w.EnablePlayers()
	}
	t := w.players
	if _, ok := t.inputs[id]; ok || id <= 0 || len(t.ids) >= MaxPlayers {
		return false
	}
	t.ids = append(t.ids, id)
	t.inputs[id] = NewInputState()
	w.claimAvatars()
	return true
}

// RemovePlayer lets a player out; their avatar is removed. Call it between steps.
func (w *World) RemovePlayer(id int) {
	t := w.players
	if t == nil {
		return
	}
	if _, ok := t.inputs[id]; !ok {
		return
	}
	for i, p := range t.ids {
		if p == id {
			t.ids = append(t.ids[:i], t.ids[i+1:]...)
			break
		}
	}
	delete(t.inputs, id)
	if e := w.byID[t.avatar[id]]; e != nil {
		w.Destroy(e)
		w.flushDestroyed()
	}
	delete(t.avatar, id)
	delete(w.cams, id)
}

// claimAvatars gives every player without an avatar one, and removes "player"
// objects nobody took. It runs between steps.
func (w *World) claimAvatars() {
	t := w.players
	if t == nil {
		return
	}
	taken := map[int]bool{}
	for _, id := range t.avatar {
		taken[id] = true
	}
	// the "player" objects of the scene (outermost only) that are not avatars yet
	var free []*Entity
	for _, e := range w.content {
		if !e.HasTag(PlayerTag) || e.Dead || e.pendingDestroy || (e.Parent != nil && e.Parent.HasTag(PlayerTag)) {
			continue
		}
		if !t.found {
			t.found, t.proto, t.homeX, t.homeY = true, e.node, e.homeX, e.homeY
		}
		if !taken[e.ID] && e.Owner == 0 {
			free = append(free, e)
		}
	}
	t.found = true
	for _, id := range t.ids {
		if w.byID[t.avatar[id]] != nil {
			continue
		}
		var a *Entity
		if len(free) > 0 {
			a, free = free[0], free[1:]
		} else if t.proto != nil {
			a = w.copyAvatar(t.proto, t.homeX, t.homeY)
		}
		if a == nil {
			delete(t.avatar, id)
			continue
		}
		a.Owner = id
		t.avatar[id] = a.ID
	}
	if len(free) > 0 {
		for _, e := range free {
			w.Destroy(e)
		}
		w.flushDestroyed()
	}
}

// copyAvatar makes a copy of the avatar node at (x, y), the place where the
// scene put the original.
func (w *World) copyAvatar(node *scene.Node, x, y float64) *Entity {
	cp := *node
	cp.Template, cp.Parent, cp.X, cp.Y = false, nil, 0, 0
	ents, err := w.expandNode(&cp, 0, 0, nil, 0, nil, scope{})
	if err != nil || len(ents) == 0 {
		w.logf("Не удалось создать героя для игрока: %v", err)
		return nil
	}
	w.Place(ents[0], x, y, true)
	w.content = append(w.content, ents...)
	w.collChanged()
	return ents[0]
}
