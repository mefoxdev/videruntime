package runtime

import (
	"strings"
	"time"

	"github.com/mefoxdev/vide-formats/scene"
	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

// UI is the retained user interface of a scene (docs/ui.md): the layout tree
// of its Canvas nodes, the themes, fonts and images they use, and the queue of
// events for the scripts. It is headless: drawing is in ui_draw.go.
//
// The same type serves a running World and an editor preview: NewUI +
// BuildScene make a tree from a scene document without any World (the studio
// lays it out in a fake window to show the screen being edited).
type UI struct {
	Tree *uilayout.Tree

	sc      *scene.Scene
	fs      uispec.FS
	log     func(string)
	fonts   *uifont.Registry
	themes  map[string]*themeEntry
	chains  map[string]*themeChain
	faces   map[faceKey]*scaledFace
	imgs    map[string]*uiImage
	imgFail map[string]imgFailure
	cats    map[string]*warnCat
	tick    uint64           // use counter for the least-recently-used caches
	clock   func() time.Time // for retrying failed files only (presentation, not simulation)

	imgBytes    int
	maxImgBytes int // 0: maxImageBytes

	devScale float64 // device scale factor of the monitor
	queue    []uilayout.Event
	cur      map[*uilayout.Node]uint16 // events of the current step, by node, as a bit set
	clip     string                    // the game's own clipboard (Ebitengine has none)

	anim   float64 // game time in seconds, for animations that must follow the game (Spinner)
	now    float64 // the clock of the last Update (toasts)
	toasts []toast
}

type toast struct {
	text string
	at   float64
}

// Toast limits: at most this many are shown together; each stays this long.
const (
	maxToasts    = 5
	toastSeconds = 3.2
	toastFade    = 0.4
)

// Toast shows a short message that disappears by itself and does not block the
// UI. The newest is at the bottom of the stack; more than maxToasts at once push
// the oldest out.
func (u *UI) Toast(text string) {
	if text == "" {
		return
	}
	if r := []rune(text); len(r) > 300 {
		text = string(r[:300])
	}
	u.toasts = append(u.toasts, toast{text, u.now})
	if len(u.toasts) > maxToasts {
		u.toasts = u.toasts[len(u.toasts)-maxToasts:]
	}
}

// ActiveToasts returns the toasts still alive at time now with their opacity
// (0..1, fading out at the end), oldest first; expired ones are dropped.
func (u *UI) ActiveToasts(now float64) (texts []string, alpha []float64) {
	live := u.toasts[:0]
	for _, t := range u.toasts {
		age := now - t.at
		if age >= toastSeconds || age < -1 {
			continue
		}
		live = append(live, t)
		a := 1.0
		if left := toastSeconds - age; left < toastFade {
			a = left / toastFade
		}
		texts, alpha = append(texts, t.text), append(alpha, a)
	}
	u.toasts = live
	return
}

// SetAnimTime sets the game time used by animations.
func (u *UI) SetAnimTime(sec float64) { u.anim = sec }

// DefaultWindow is the window size a UI starts with until SetWindow is called.
const (
	defaultWinW = 1280
	defaultWinH = 720
)

// maxQueue bounds the events waiting for a step.
const maxQueue = 8192

// NewUI makes an empty UI for scene sc, loading assets through fs (nil: only
// the built-in theme and font). log receives warnings (nil: dropped).
func NewUI(sc *scene.Scene, fs uispec.FS, log func(string)) *UI {
	u := &UI{
		sc: sc, fs: fs, log: log, fonts: uifont.NewRegistry(fs),
		themes: map[string]*themeEntry{}, chains: map[string]*themeChain{}, faces: map[faceKey]*scaledFace{},
		imgs: map[string]*uiImage{}, imgFail: map[string]imgFailure{}, cats: map[string]*warnCat{}, clock: time.Now,
		devScale: 1, cur: map[*uilayout.Node]uint16{},
	}
	u.Tree = uilayout.NewTree(u, defaultWinW, defaultWinH, 1)
	u.Tree.OnPanic = u.reportPanic
	return u
}

// Scale is the effective UI scale: the scene's ui_scale if set, else the
// device scale factor.
func (u *UI) Scale() float64 {
	if s := u.sc.UIScale; s > 0 {
		return s
	}
	return u.devScale
}

// SetWindow tells the UI the window size in device pixels and the monitor's
// device scale factor. Cheap when nothing changed.
func (u *UI) SetWindow(wpx, hpx int, deviceScale float64) {
	if deviceScale > 0 && deviceScale != u.devScale {
		u.devScale = deviceScale
	}
	_, _, old := u.Tree.Window()
	u.Tree.SetWindow(wpx, hpx, u.Scale())
	if _, _, now := u.Tree.Window(); now != old {
		u.faces = map[faceKey]*scaledFace{}
		u.Tree.InvalidateStyles()
	}
}

// Fonts returns the font registry (the renderer draws with it).
func (u *UI) Fonts() *uifont.Registry { return u.fonts }

// AddNode creates the UI node for scene node n under parent (nil for a Canvas)
// and returns it. The properties are copied: the document stays unchanged.
func (u *UI) AddNode(parent *uilayout.Node, n *scene.Node) *uilayout.Node {
	k := uispec.Kind(n.Kind)
	un := u.Tree.NewNode(k, n.Name)
	if n.UI != nil {
		un.P = *n.UI
		un.P.Items = nil
	}
	u.Tree.Add(parent, un)
	switch k {
	case uispec.ItemList, uispec.OptionButton, uispec.TabContainer, uispec.Menu:
		if n.UI != nil && len(n.UI.Items) > 0 {
			items := make([]uilayout.Item, len(n.UI.Items))
			for i, s := range n.UI.Items {
				if k == uispec.Menu {
					items[i] = uilayout.ParseMenuItem(s)
				} else {
					items[i] = ParseItem(s)
				}
			}
			un.SetItems(items)
		}
		if k == uispec.ItemList && n.UI != nil && n.UI.Selected > 0 && n.UI.Selected <= len(un.Items) {
			un.Selected = n.UI.Selected - 1
		}
	case uispec.TextInput, uispec.TextArea:
		u.Tree.SetText(un, un.P.Text)
	}
	return un
}

// BuildScene adds every Canvas of the scene (with its subtree) to the tree. It
// is what an editor preview uses; a running World adds nodes one by one while it
// creates the entities.
func (u *UI) BuildScene(root *scene.Node) {
	var build func(n *scene.Node, parent *uilayout.Node)
	build = func(n *scene.Node, parent *uilayout.Node) {
		if n.Template {
			return
		}
		un := parent
		if scene.IsUIKind(n.Kind) {
			un = u.AddNode(parent, n)
		}
		for _, c := range n.Children {
			if scene.IsUIKind(c.Kind) || !scene.IsUIKind(n.Kind) {
				build(c, un)
			}
		}
	}
	build(root, nil)
}

// ParseItem reads an item of an ItemList written as text: the first line is
// the title, the second the subtitle, the third the project path of an icon.
func ParseItem(s string) uilayout.Item {
	parts := strings.SplitN(s, "\n", 3)
	it := uilayout.Item{Title: parts[0]}
	if len(parts) > 1 {
		it.Sub = parts[1]
	}
	if len(parts) > 2 {
		it.Icon = strings.TrimSpace(parts[2])
	}
	return it
}

// ---- events for the scripts ----

// Event names as scripts see them (tdsl.UIEventNames).
var uiEventNames = map[uilayout.EventKind]string{
	uilayout.EvClick: "click", uilayout.EvPress: "press", uilayout.EvChanged: "changed", uilayout.EvFocus: "focus",
	uilayout.EvBlur: "blur", uilayout.EvSubmit: "submit", uilayout.EvClose: "closed",
	uilayout.EvSelect: "item_selected", uilayout.EvActivate: "item_activated",
	uilayout.EvConfirm: "confirmed", uilayout.EvContext: "context",
}

func uiEventBit(name string) uint16 {
	for k, n := range uiEventNames {
		if n == name {
			return 1 << uint(k)
		}
	}
	return 0
}

// Update gives the UI one frame of input and queues the events it made for the
// next simulation step.
func (u *UI) Update(in *uilayout.Input) uilayout.Result {
	u.now = in.Now
	res := u.Tree.Update(in)
	u.collect()
	return res
}

func (u *UI) collect() {
	for _, e := range u.Tree.TakeEvents() {
		if len(u.queue) < maxQueue {
			u.queue = append(u.queue, e)
		}
	}
}

// beginStep makes the queued events the events of the step that starts now.
func (u *UI) beginStep() {
	u.collect()
	clear(u.cur)
	for _, e := range u.queue {
		u.cur[e.Node] |= 1 << uint(e.Kind)
	}
	u.queue = u.queue[:0]
}

// endStep forgets the events of the step: each event is seen by one step only.
func (u *UI) endStep() { clear(u.cur) }

// has reports whether the node had the event in the current step.
func (u *UI) has(n *uilayout.Node, k uilayout.EventKind) bool {
	return u.cur[n]&(1<<uint(k)) != 0
}

// Pending reports whether events wait for a step (tests).
func (u *UI) Pending() int { return len(u.queue) }

// Clipboard is the text of the game's own clipboard.
func (u *UI) Clipboard() string { return u.clip }

// SetClipboard stores text in the game's clipboard.
func (u *UI) SetClipboard(s string) { u.clip = s }

// ---- the world ----

// UI returns the user interface of the world, or nil if the scene has no UI
// nodes.
func (w *World) UI() *UI { return w.ui }

// uiAdd is called by expand for a UI node: it makes the layout node and links
// it with the entity.
func (w *World) uiAdd(e *Entity, n *scene.Node, parent *Entity) {
	if w.ui == nil {
		w.ui = NewUI(w.scene, w.src, w.logMsg)
	}
	var pn *uilayout.Node
	if parent != nil {
		pn = parent.ui
	}
	un := w.ui.AddNode(pn, n)
	un.Data = e
	e.ui = un
	e.Visible = !un.P.Hidden
	// A UI node has no place in the world: it sits far away so that no touch query
	// finds it (tags still work: all("menu_button") lists the nodes of the UI).
	e.X, e.Y, e.PrevX, e.PrevY = uiFarAway, uiFarAway, uiFarAway, uiFarAway
}

// uiFarAway is the world position given to UI entities (see uiAdd).
const uiFarAway = -4e8
