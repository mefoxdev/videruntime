package vm

import (
	"os"
	"strings"
	"testing"

	"github.com/mefoxdev/videruntime/internal/tdsl"
)

func logsOf(t *testing.T, body string) string {
	t.Helper()
	logs, errs := runStart(t, body)
	if len(errs) != 0 {
		t.Fatalf("%q: %v", body, errs)
	}
	return strings.Join(logs, ",")
}

func errOf(t *testing.T, body string) *Error {
	t.Helper()
	_, errs := runStart(t, body)
	if len(errs) != 1 {
		t.Fatalf("%q: want one error, got %v", body, errs)
	}
	return errs[0]
}

func TestHelpers(t *testing.T) {
	for body, want := range map[string]string{
		"print clamp(150, 0, 100)\nprint clamp(-5, 0, 100)\nprint clamp(42, 0, 100)": "100,0,42",
		"print sign(-3)\nprint sign(0)\nprint sign(0.5)":                             "-1,0,1",
		"print lerp(10, 20, 0.25)\nprint lerp(10, 20, 1)":                            "12.5,20",
		"print int(3.9)\nprint int(-3.9)\nprint int(7)":                              "3,-3,7",
	} {
		if got := logsOf(t, body); got != want {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
	if e := errOf(t, "print clamp(5, 10, 0)"); e.Code != CodeWrongType || !strings.Contains(e.Message, "больше верхней") {
		t.Errorf("clamp with swapped bounds: %v", e)
	}
}

func TestBitOperations(t *testing.T) {
	for body, want := range map[string]string{
		"print bit_and(12, 10)\nprint bit_or(12, 10)\nprint bit_xor(12, 10)": "8,14,6",
		"print bit_not(0)\nprint bit_not(4294967295)":                        "4294967295,0",
		"print shift_left(1, 31)\nprint shift_left(3, 31)":                   "2147483648,2147483648",
		"print shift_right(256, 4)\nprint shift_right(1, 1)":                 "16,0",
		"print bit_get(5, 0)\nprint bit_get(5, 1)\nprint bit_get(5, 2)":      "yes,no,yes",
	} {
		if got := logsOf(t, body); got != want {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
	for _, body := range []string{
		"print bit_and(1.5, 1)", "print bit_or(-1, 1)", "print bit_not(4294967296)",
		"print shift_left(1, 32)", "print bit_get(1, -1)", "print shift_right(1, 0.5)",
	} {
		if e := errOf(t, body); e.Code != CodeWrongType {
			t.Errorf("%q: %v", body, e)
		}
	}
}

// portHost is a world with ports and players.
type portHost struct {
	*fakeHost
	ports   map[string]float64
	owners  map[ObjID]int
	ids     []int
	pressed map[int]map[string]bool // held keys by player
}

func newPortHost() *portHost {
	return &portHost{fakeHost: newHost(60), ports: map[string]float64{}, owners: map[ObjID]int{},
		pressed: map[int]map[string]bool{}}
}

func (h *portHost) ReadPort(_ ObjID, name string) (float64, error) { return h.ports[name], nil }
func (h *portHost) WritePort(_ ObjID, name string, v float64) error {
	h.ports[name] = v
	return nil
}
func (h *portHost) Owner(obj ObjID) int { return h.owners[obj] }
func (h *portHost) PlayerKey(p int, name string, st tdsl.KeyState) bool {
	return st == tdsl.KeyHeld && h.pressed[p][name]
}
func (h *portHost) PlayerIDs() []int { return h.ids }

func TestPorts(t *testing.T) {
	h := newPortHost()
	h.ports["in"] = 6
	e := NewEngine(h)
	in := e.NewInstance(compile(t, "when update\n\twrite_port(\"out\", bit_xor(read_port(\"in\"), 3))\n"), 1)
	if errs := step(e, in); len(errs) != 0 {
		t.Fatal(errs)
	}
	if h.ports["out"] != 5 {
		t.Fatalf("out = %v", h.ports["out"])
	}
	// a world without ports says so
	if e := errOf(t, "print read_port(\"a\")"); e.Code != CodeUnsupported || !strings.Contains(e.Message, "нет портов") {
		t.Errorf("%v", e)
	}
}

func TestEachObjectHearsTheKeysOfItsPlayer(t *testing.T) {
	h := newPortHost()
	h.owners[1], h.owners[2] = 1, 2
	h.ids = []int{1, 2}
	h.pressed[2] = map[string]bool{"right": true}
	h.held["right"] = true // the keyboard of the server must not count for owned objects
	e := NewEngine(h)
	p := compile(t, "var moved = 0\nwhen key right held\n\tmoved += 1\nwhen update\n\tif key right is held\n\t\tmoved += 10\n")
	a, b := e.NewInstance(p, 1), e.NewInstance(p, 2)
	e.BeginFrame()
	for _, ph := range []Phase{PhaseInit, PhaseStart, PhaseWake, PhaseInput, PhaseUpdate} {
		for _, in := range []*Instance{a, b} {
			if errs := in.RunPhase(ph); len(errs) != 0 {
				t.Fatal(errs)
			}
		}
	}
	ma, _ := a.Global("moved")
	mb, _ := b.Global("moved")
	if ma.N != 0 || mb.N != 11 {
		t.Fatalf("player 1 object moved %v, player 2 object moved %v", ma.N, mb.N)
	}
	// nobody owns object 3: it hears the keyboard (Host.Key)
	c := e.NewInstance(p, 3)
	e.BeginFrame()
	for _, ph := range []Phase{PhaseInit, PhaseStart, PhaseWake, PhaseInput, PhaseUpdate} {
		c.RunPhase(ph)
	}
	if mc, _ := c.Global("moved"); mc.N != 11 {
		t.Fatalf("unowned object moved %v", mc.N)
	}
}

func TestOwnerAndPlayers(t *testing.T) {
	h := newPortHost()
	h.owners[1] = 7
	h.ids = []int{7, 9}
	e := NewEngine(h)
	in := e.NewInstance(compile(t, "when start\n\tprint owner(self)\n\tprint players()\n\tprint owner(find(\"nobody\"))\n"), 1)
	if errs := step(e, in); len(errs) != 0 {
		t.Fatal(errs)
	}
	if got := strings.Join(h.logs, ","); got != "7,[7, 9],0" {
		t.Fatalf("%s", got)
	}
	// a one-player world: nobody owns anything, the list of players is empty
	if got := logsOf(t, "print owner(self)\nprint players()"); got != "0,[]" {
		t.Fatalf("%s", got)
	}
}

func TestVectors(t *testing.T) {
	for body, want := range map[string]string{
		"print vec(1, 2)\nprint vec(1, 2, 3)":                               "[1, 2, 0],[1, 2, 3]",
		"print vec_add(vec(1, 2, 3), [1, 1])":                               "[2, 3, 3]",
		"print vec_sub(vec(1, 2, 3), vec(1, 1, 1))":                         "[0, 1, 2]",
		"print vec_scale(vec(1, -2, 3), 2)":                                 "[2, -4, 6]",
		"print vec_length(vec(3, 4))\nprint vec_length(vec(2, 3, 6))":       "5,7",
		"print vec_normalize(vec(0, 3, 4))\nprint vec_normalize(vec(0, 0))": "[0, 0.6, 0.8],[0, 0, 0]",
		"print vec_dot(vec(1, 2, 3), vec(4, 5, 6))":                         "32",
		"print vec_cross(vec(1, 0, 0), vec(0, 1, 0))":                       "[0, 0, 1]",
		"print vec_dir(0)\nprint vec_dir(90)\nprint vec_dir(0, 90)":         "[1, 0, 0],[0, 1, 0],[0, 0, 1]",
	} {
		if got := logsOf(t, body); got != want {
			t.Errorf("%q: got %s, want %s", body, got, want)
		}
	}
	for _, body := range []string{"print vec_length([1])", "print vec_add([1, 2], [\"a\", 2])"} {
		if e := errOf(t, body); e.Code != CodeWrongType {
			t.Errorf("%q: %v", body, e)
		}
	}
}

func TestMoveByVector(t *testing.T) {
	h := newHost(60)
	e, in := setup(t, "when update\n\tmove_by(vec_scale(vec(60, 0, 120), 1 / 60))\n", h)
	for range 60 {
		if errs := step(e, in); len(errs) != 0 {
			t.Fatal(errs)
		}
	}
	if d := h.x() - 60; d > 1e-9 || d < -1e-9 || h.props[PropZ].N < 119.999 || h.props[PropZ].N > 120.001 {
		t.Fatalf("x %v z %v", h.x(), h.props[PropZ].N)
	}
	// z is a property like x and y
	if got := logsOf(t, "z = 5\nz += 1\nprint z\nprint self.z"); got != "6,6" {
		t.Fatalf("%s", got)
	}
}

func TestCheckerKnowsTheNewFunctions(t *testing.T) {
	ok := "when start\n\tvar w = bit_and(255, shift_left(1, 3))\n\tvar on = bit_get(w, 3)\n\tvar v = vec_dir(45, 10)\n\tmove_by(v)\n\tprint players()\n"
	if _, errs := CompileSource("t.tdsl", ok, nil); len(errs) != 0 {
		t.Fatalf("%v", errs)
	}
	for _, src := range []string{
		"when start\n\tprint bit_and(\"a\", 1)\n",
		"when start\n\tprint vec_length(5)\n",
		"when start\n\tprint clamp(1, 2)\n",
		"when start\n\tvar players = 3\n",
	} {
		if _, errs := CompileSource("t.tdsl", src, nil); len(errs) == 0 {
			t.Errorf("%q compiled", src)
		}
	}
}

func TestDemoHeroSprintRunsOutOfStamina(t *testing.T) {
	src, err := os.ReadFile("../../../examples/demo/scripts/hero.tdsl")
	if err != nil {
		t.Fatal(err)
	}
	h := newHost(60)
	e, in := setup(t, string(src), h)
	h.held["space"] = true
	for i := range 60 * 12 { // 12 seconds: 10 seconds of sprint, then walking
		if errs := step(e, in); len(errs) != 0 {
			t.Fatal(errs)
		}
		st, _ := in.Global("stamina")
		if st.N < 0 || st.N > 100 {
			t.Fatalf("step %d: stamina %v", i, st.N)
		}
		sp, _ := in.Global("speed")
		if i < 590 && sp.N != 180 {
			t.Fatalf("step %d: speed %v while sprinting", i, sp.N)
		}
	}
	if sp, _ := in.Global("speed"); sp.N != 50 {
		t.Fatalf("speed %v after stamina ran out", sp.N)
	}
}
