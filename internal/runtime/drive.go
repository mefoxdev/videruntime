package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

// The drive tool (docs/ui.md, "Инструмент drive"): a development aid that feeds a
// scripted sequence of synthetic inputs to the UI and takes screenshots of the
// game's own frame buffer. It is enabled only by the explicit flags of vide-run
// (-drive, -shots); a project cannot turn it on, and without the flags none of
// this code runs.

// Limits of a steps file.
const (
	MaxDriveSteps   = 1000
	MaxDriveBytes   = 1 << 20
	maxDriveFrames  = 100_000
	maxDriveSeconds = 600
	maxDriveText    = 10_000
	maxDriveNode    = 200
)

// Step is one step of a steps file. Op is wait, click, move, type, key, scroll,
// shot or quit.
type Step struct {
	Op string `json:"op"`

	// wait: Frames (display frames) or Seconds (of game time).
	Frames  int     `json:"frames,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`

	// click, move, scroll: a node (name or "A/B/C" path) with an optional item or
	// tab number (1-based), or a point in window pixels.
	Node   string   `json:"node,omitempty"`
	Item   int      `json:"item,omitempty"`
	Tab    int      `json:"tab,omitempty"`
	X      *float64 `json:"x,omitempty"`
	Y      *float64 `json:"y,omitempty"`
	Button string   `json:"button,omitempty"` // click: left (default) or right

	Text string `json:"text,omitempty"` // type

	Key   string   `json:"key,omitempty"`   // key: a name from DriveKeys, or shift / ctrl
	State string   `json:"state,omitempty"` // key: tap (default), press or release (hold a modifier)
	Mods  []string `json:"mods,omitempty"`  // key: modifiers held during a tap: shift, ctrl

	DX float64 `json:"dx,omitempty"` // scroll: wheel notches
	DY float64 `json:"dy,omitempty"`

	File string `json:"file,omitempty"` // shot: the file name, a plain "name.png"
}

var driveKeys = map[string]uilayout.Key{
	"tab": uilayout.KeyTab, "left": uilayout.KeyLeft, "right": uilayout.KeyRight, "up": uilayout.KeyUp, "down": uilayout.KeyDown,
	"enter": uilayout.KeyEnter, "space": uilayout.KeySpace, "escape": uilayout.KeyEscape, "backspace": uilayout.KeyBackspace,
	"delete": uilayout.KeyDelete, "home": uilayout.KeyHome, "end": uilayout.KeyEnd, "pageup": uilayout.KeyPageUp,
	"pagedown": uilayout.KeyPageDown, "a": uilayout.KeyA, "c": uilayout.KeyC, "v": uilayout.KeyV, "x": uilayout.KeyX,
}

// DriveKeys lists the key names a steps file may use (besides shift and ctrl).
func DriveKeys() []string {
	var out []string
	for k := range driveKeys {
		out = append(out, k)
	}
	return out
}

var shotName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}\.png$`)

// ValidShotName reports whether name is a plain file name for a screenshot: no
// path parts, a .png extension, a short set of safe characters.
func ValidShotName(name string) bool {
	return shotName.MatchString(name) && !strings.Contains(name, "..")
}

func cleanNodeSpec(s string) error {
	if s == "" || utf8.RuneCountInString(s) > maxDriveNode || !utf8.ValidString(s) {
		return fmt.Errorf("node name must be 1..%d characters", maxDriveNode)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "" {
			return fmt.Errorf("node %q has an empty path segment", s)
		}
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("node %q has a control character", s)
		}
	}
	return nil
}

// ParseSteps reads and validates a steps file: a JSON array of steps (or an
// object {"steps": [...]}).
func ParseSteps(data []byte) ([]Step, error) {
	if len(data) > MaxDriveBytes {
		return nil, fmt.Errorf("steps file is larger than %d bytes", MaxDriveBytes)
	}
	data = bytes.TrimSpace(data)
	var steps []Step
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > 0 && data[0] == '{' {
		var w struct {
			Steps []Step `json:"steps"`
		}
		if err := dec.Decode(&w); err != nil {
			return nil, fmt.Errorf("steps file: %w", err)
		}
		steps = w.Steps
	} else if err := dec.Decode(&steps); err != nil {
		return nil, fmt.Errorf("steps file: %w", err)
	}
	if len(steps) == 0 {
		return nil, errors.New("steps file: no steps")
	}
	if len(steps) > MaxDriveSteps {
		return nil, fmt.Errorf("steps file: more than %d steps", MaxDriveSteps)
	}
	for i := range steps {
		if err := steps[i].validate(); err != nil {
			return nil, fmt.Errorf("step %d (%s): %w", i+1, steps[i].Op, err)
		}
	}
	return steps, nil
}

func (s *Step) validate() error {
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	point := func(required bool) error {
		if (s.X == nil) != (s.Y == nil) {
			return errors.New("x and y go together")
		}
		hasNode, hasPt := s.Node != "", s.X != nil
		if hasNode && hasPt {
			return errors.New("give a node or x,y, not both")
		}
		if required && !hasNode && !hasPt {
			return errors.New("needs a node or x,y")
		}
		if hasNode {
			if err := cleanNodeSpec(s.Node); err != nil {
				return err
			}
		}
		if hasPt && (!finite(*s.X) || !finite(*s.Y) || math.Abs(*s.X) > 1e6 || math.Abs(*s.Y) > 1e6) {
			return errors.New("x,y out of range")
		}
		if s.Item < 0 || s.Tab < 0 || s.Item > uispec.MaxRuntimeList || s.Tab > uispec.MaxTabs || (s.Item > 0 && s.Tab > 0) {
			return errors.New("bad item or tab number")
		}
		if (s.Item > 0 || s.Tab > 0) && !hasNode {
			return errors.New("item and tab need a node")
		}
		return nil
	}
	switch s.Op {
	case "wait":
		if (s.Frames > 0) == (s.Seconds > 0) {
			return errors.New("give frames or seconds (one of them, positive)")
		}
		if s.Frames < 0 || s.Frames > maxDriveFrames || !finite(s.Seconds) || s.Seconds < 0 || s.Seconds > maxDriveSeconds {
			return errors.New("wait out of range")
		}
	case "click":
		if s.Button != "" && s.Button != "left" && s.Button != "right" {
			return errors.New(`button is "left" or "right"`)
		}
		return point(true)
	case "move":
		return point(true)
	case "scroll":
		if !finite(s.DX) || !finite(s.DY) || math.Abs(s.DX) > 1000 || math.Abs(s.DY) > 1000 || (s.DX == 0 && s.DY == 0) {
			return errors.New("dx, dy: a nonzero number of notches (at most 1000)")
		}
		return point(false)
	case "type":
		if s.Text == "" || utf8.RuneCountInString(s.Text) > maxDriveText || !utf8.ValidString(s.Text) {
			return fmt.Errorf("text must be 1..%d characters", maxDriveText)
		}
	case "key":
		k := strings.ToLower(s.Key)
		_, known := driveKeys[k]
		mod := k == "shift" || k == "ctrl"
		if !known && !mod {
			return fmt.Errorf("unknown key %q", s.Key)
		}
		switch s.State {
		case "", "tap":
			if mod {
				return errors.New("shift and ctrl are held: state press, then release")
			}
		case "press", "release":
			if !mod {
				return errors.New("only shift and ctrl can be pressed and released; other keys are tapped")
			}
		default:
			return errors.New(`state is "tap", "press" or "release"`)
		}
		for _, m := range s.Mods {
			if m != "shift" && m != "ctrl" {
				return fmt.Errorf("unknown modifier %q", m)
			}
		}
	case "shot":
		if !ValidShotName(s.File) {
			return fmt.Errorf("file %q: a plain name like \"main.png\" (letters, digits, . _ -; no path)", s.File)
		}
	case "quit":
	default:
		return fmt.Errorf("unknown op %q", s.Op)
	}
	return nil
}

// NeedsShots reports whether the steps contain a screenshot.
func NeedsShots(steps []Step) bool {
	for _, s := range steps {
		if s.Op == "shot" {
			return true
		}
	}
	return false
}

// ---- finding nodes ----

// ResolveNode finds the node named by spec: a plain name (the first node of that
// name in tree order) or a path "A/B/C" (A is found by name, each next name is a
// child of the previous one; an OptionButton also has "dropdown" and "list"; a
// Dialog has its "ok", "cancel" and "title"). item (1-based) picks an entry of a
// list, a drop-down list or a menu, tab (1-based) a tab of a TabContainer.
// It returns the centre in window pixels. The node must be visible.
func ResolveNode(t *uilayout.Tree, spec string, item, tab int) (x, y float64, err error) {
	if err := cleanNodeSpec(spec); err != nil {
		return 0, 0, err
	}
	t.Layout()
	segs := strings.Split(spec, "/")
	n := t.Find(segs[0])
	if n == nil {
		return 0, 0, fmt.Errorf("no node named %q", segs[0])
	}
	for _, s := range segs[1:] {
		var next *uilayout.Node
		switch {
		case n.Kind == uispec.OptionButton && s == "dropdown":
			next = n.Dropdown()
		case n.Kind == uispec.OptionButton && s == "list" && n.Dropdown() != nil && len(n.Dropdown().Kids) > 0:
			next = n.Dropdown().Kids[0]
		case n.Kind == uispec.Dialog && n.DialogPart(s) != nil:
			next = n.DialogPart(s)
		default:
			for _, c := range n.Kids {
				if c.Name == s {
					next = c
					break
				}
			}
		}
		if next == nil {
			return 0, 0, fmt.Errorf("%q: no child %q", n.Name, s)
		}
		n = next
	}
	if !n.Visible() || n.R.Empty() {
		return 0, 0, fmt.Errorf("node %q is not visible (hidden, in an inactive tab, or not laid out)", spec)
	}
	sc := t.Scale()
	switch {
	case item > 0:
		switch n.Kind {
		case uispec.ItemList:
			if item > len(n.Items) {
				return 0, 0, fmt.Errorf("%q has %d items, not %d", spec, len(n.Items), item)
			}
			t.ScrollToItem(n, item-1)
			g := n.Geom()
			ix, iy, iw, ih := n.ItemRect(g, item-1)
			return (ix + iw/2) * sc, (iy + ih/2) * sc, nil
		case uispec.Menu:
			rows := n.MenuRows()
			if item > len(n.Items) || item+0 >= len(rows) {
				return 0, 0, fmt.Errorf("%q has %d entries, not %d", spec, len(n.Items), item)
			}
			return (n.X + n.W/2) * sc, (n.Y + (rows[item-1]+rows[item])/2) * sc, nil
		}
		return 0, 0, fmt.Errorf("%q is not a list or a menu: item does not apply", spec)
	case tab > 0:
		if n.Kind != uispec.TabContainer || tab > len(n.Kids) {
			return 0, 0, fmt.Errorf("%q has no tab %d", spec, tab)
		}
		x0, x1 := n.TabExtent(tab - 1)
		return (n.X + (x0+x1)/2) * sc, (n.Y + n.TabBarHeight()/2) * sc, nil
	}
	return float64(n.R.X0+n.R.X1) / 2, float64(n.R.Y0+n.R.Y1) / 2, nil
}

// ---- the driver ----

// driveHost is what the driver needs from the game.
type driveHost interface {
	Tick() uint64
	UITree() *uilayout.Tree
}

type driveFrame struct {
	in   uilayout.Input
	shot string // take a screenshot after this frame is drawn
	quit bool
}

// Driver runs a steps file: every call of Next gives the input of one display frame.
type Driver struct {
	steps   []Step
	idx     int
	queue   []driveFrame
	frames  int // frames to wait
	untilT  uint64
	waiting bool

	x, y        float64
	down, rdown bool
	shift, ctrl bool
	clock       float64 // virtual seconds: 60 frames per second
	Err         error
	started     bool
}

// NewDriver returns a driver for validated steps.
func NewDriver(steps []Step) *Driver { return &Driver{steps: steps} }

// Clock is the virtual time of the last frame, seconds (the drive uses its own
// clock so that screenshots do not depend on how fast the machine is).
func (d *Driver) Clock() float64 { return d.clock }

func (d *Driver) base() uilayout.Input {
	return uilayout.Input{MouseX: d.x, MouseY: d.y, MouseDown: d.down, RightDown: d.rdown, Shift: d.shift, Ctrl: d.ctrl, Now: d.clock}
}

func (d *Driver) push(f driveFrame) { d.queue = append(d.queue, f) }

// Next returns the input of the next frame. done is true when the script is over
// (the game should quit).
func (d *Driver) Next(h driveHost) (f driveFrame, done bool) {
	d.clock += 1.0 / 60
	for {
		if len(d.queue) > 0 {
			f, d.queue = d.queue[0], d.queue[1:]
			f.in.Now = d.clock
			d.applyState(&f)
			return f, f.quit
		}
		if d.frames > 0 {
			d.frames--
			return driveFrame{in: d.base()}, false
		}
		if d.waiting {
			if h.Tick() < d.untilT {
				return driveFrame{in: d.base()}, false
			}
			d.waiting = false
		}
		if d.idx >= len(d.steps) {
			return driveFrame{quit: true}, true
		}
		s := d.steps[d.idx]
		d.idx++
		if err := d.run(&s, h); err != nil {
			d.Err = fmt.Errorf("step %d (%s): %w", d.idx, s.Op, err)
			return driveFrame{quit: true}, true
		}
	}
}

// applyState keeps the pointer state in step with the frame about to be returned.
func (d *Driver) applyState(f *driveFrame) {
	d.x, d.y = f.in.MouseX, f.in.MouseY
	d.down, d.rdown = f.in.MouseDown, f.in.RightDown
}

func (d *Driver) point(s *Step, h driveHost) (float64, float64, error) {
	if s.X != nil {
		return *s.X, *s.Y, nil
	}
	t := h.UITree()
	if t == nil {
		return 0, 0, errors.New("this game has no UI")
	}
	return ResolveNode(t, s.Node, s.Item, s.Tab)
}

func (d *Driver) run(s *Step, h driveHost) error {
	switch s.Op {
	case "wait":
		if s.Frames > 0 {
			d.frames = s.Frames
		} else {
			d.waiting = true
			d.untilT = h.Tick() + uint64(math.Ceil(s.Seconds*float64(driveTickRate(h))))
		}
	case "move":
		x, y, err := d.point(s, h)
		if err != nil {
			return err
		}
		in := d.base()
		in.MouseX, in.MouseY = x, y
		d.push(driveFrame{in: in})
	case "click":
		x, y, err := d.point(s, h)
		if err != nil {
			return err
		}
		right := s.Button == "right"
		for _, press := range []bool{false, true, false} {
			in := d.base()
			in.MouseX, in.MouseY = x, y
			in.MouseDown, in.RightDown = press && !right, press && right
			d.push(driveFrame{in: in})
		}
		d.push(driveFrame{in: func() uilayout.Input { in := d.base(); in.MouseX, in.MouseY = x, y; return in }()}) // settle
	case "scroll":
		in := d.base()
		if s.Node != "" || s.X != nil {
			x, y, err := d.point(s, h)
			if err != nil {
				return err
			}
			in.MouseX, in.MouseY = x, y
			d.push(driveFrame{in: in}) // hover first: the wheel goes to what is under the pointer
		}
		in = d.base()
		if s.Node != "" || s.X != nil {
			x, y, _ := d.point(s, h)
			in.MouseX, in.MouseY = x, y
		}
		in.WheelX, in.WheelY = s.DX, s.DY
		d.push(driveFrame{in: in})
	case "type":
		in := d.base()
		in.Text = s.Text
		d.push(driveFrame{in: in})
	case "key":
		k := strings.ToLower(s.Key)
		if k == "shift" || k == "ctrl" {
			on := s.State == "press"
			if k == "shift" {
				d.shift = on
			} else {
				d.ctrl = on
			}
			return nil
		}
		in := d.base()
		for _, m := range s.Mods {
			if m == "shift" {
				in.Shift = true
			} else {
				in.Ctrl = true
			}
		}
		in.Keys = []uilayout.Key{driveKeys[k]}
		d.push(driveFrame{in: in})
	case "shot":
		d.push(driveFrame{in: d.base(), shot: s.File})
	case "quit":
		d.push(driveFrame{in: d.base(), quit: true})
	}
	return nil
}

func driveTickRate(h driveHost) int {
	if r, ok := h.(interface{ TickRateHz() int }); ok && r.TickRateHz() > 0 {
		return r.TickRateHz()
	}
	return 60
}

// WriteShot writes a screenshot (PNG bytes) as dir/name atomically: a temporary
// file in dir, then a rename. dir must be an existing directory; name must pass
// ValidShotName (no path parts). The write goes through os.Root, so a link inside
// dir cannot lead it elsewhere.
func WriteShot(dir, name string, data []byte) error {
	if !ValidShotName(name) {
		return fmt.Errorf("bad screenshot name %q", name)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := fmt.Sprintf(".%s.tmp%d", name, os.Getpid())
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		root.Remove(tmp)
		return errors.Join(werr, cerr)
	}
	if err := root.Rename(tmp, name); err != nil {
		root.Remove(tmp)
		return err
	}
	return nil
}

// ReadSteps reads a steps file, refusing one larger than MaxDriveBytes without
// reading all of it.
func ReadSteps(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxDriveBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxDriveBytes {
		return nil, fmt.Errorf("steps file is larger than %d bytes", MaxDriveBytes)
	}
	return data, nil
}
