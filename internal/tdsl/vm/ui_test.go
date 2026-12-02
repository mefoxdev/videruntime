package vm

import (
	"strings"
	"testing"
)

// uiHost is a fakeHost whose object 1 is a UI node and object 2 an ordinary one.
type uiHost struct {
	*fakeHost
	events map[string]bool
	soft   map[Prop]Value
	setLog []Prop
	toasts []string
}

func (h *uiHost) IsUI(id ObjID) bool      { return id == 1 }
func (h *uiHost) Toast(text string) error { h.toasts = append(h.toasts, text); return nil }
func (h *uiHost) UIEvent(id ObjID, name string) bool {
	return id == 1 && h.events[name]
}
func (h *uiHost) GetProp(id ObjID, p Prop) (Value, error) {
	if p.IsSoft() {
		return h.soft[p], nil
	}
	return h.fakeHost.GetProp(id, p)
}
func (h *uiHost) SetProp(id ObjID, p Prop, v Value) error {
	if p.IsSoft() {
		h.soft[p] = v
		h.setLog = append(h.setLog, p)
		return nil
	}
	return h.fakeHost.SetProp(id, p, v)
}
func (h *uiHost) Find(name string) (ObjID, bool) {
	switch name {
	case "ui":
		return 1, true
	case "plain":
		return 2, true
	}
	return 0, false
}

func newUIHost() *uiHost {
	return &uiHost{fakeHost: newHost(60), events: map[string]bool{}, soft: map[Prop]Value{PropValue: Num(3), PropChecked: Bool(false), PropSelected: Num(0)}}
}

func TestUIEventsFireOnce(t *testing.T) {
	h := newUIHost()
	src := "var n = 0\nwhen press\n\tn += 1\nwhen changed\n\tn += 10\nwhen item selected\n\tn += 100\nwhen item activated\n\tn += 1000\nwhen submit\n\tn += 10000\nwhen focus\n\tn += 100000\nwhen blur\n\tn += 1000000\nwhen closed\n\tn += 10000000\n"
	e := NewEngine(h)
	in := e.NewInstance(compile(t, src), 1)
	step(e, in)
	if v, _ := in.Global("n"); v.N != 0 {
		t.Fatalf("handlers ran without events: %v", v.N)
	}
	h.events["changed"], h.events["item_selected"] = true, true
	step(e, in)
	if v, _ := in.Global("n"); v.N != 110 {
		t.Fatalf("n = %v, want 110", v.N)
	}
	h.events = map[string]bool{"press": true, "item_activated": true, "submit": true, "focus": true, "blur": true, "closed": true}
	step(e, in)
	if v, _ := in.Global("n"); v.N != 110+1+1000+10000+100000+1000000+10000000 {
		t.Fatalf("n = %v", v.N)
	}
}

func TestUIEventsNeedAUIHost(t *testing.T) {
	// a world without UI: the handlers simply never run
	h := newHost(60)
	e, in := setup(t, "var n = 0\nwhen changed\n\tn += 1\nwhen item selected\n\tn += 1\n", h)
	step(e, in)
	if v, _ := in.Global("n"); v.N != 0 {
		t.Fatal(v.N)
	}
}

func TestSoftProps(t *testing.T) {
	h := newUIHost()
	src := "var out = 0\nwhen start\n\tself.value = self.value + 2\n\tself.checked = yes\n\tvar p = find(\"plain\")\n\tout = p.selected\n"
	e := NewEngine(h)
	in := e.NewInstance(compile(t, src), 1)
	// object 2 has a script with the variable "value"; the soft property gives way to it
	e.NewInstance(compile(t, "var selected = 41\nvar items = 7\n"), 2).Initialize()
	if errs := step(e, in); len(errs) != 0 {
		t.Fatal(errs[0].Format())
	}
	if h.soft[PropValue].N != 5 || !h.soft[PropChecked].IsTrue() {
		t.Fatalf("soft props not written: %+v", h.soft)
	}
	if v, _ := in.Global("out"); v.N != 41 {
		t.Fatalf("plain.selected = %v, want the variable 41", v.N)
	}
}

func TestSoftPropErrors(t *testing.T) {
	h := newUIHost()
	e := NewEngine(h)
	check := func(body, want string) {
		t.Helper()
		in := e.NewInstance(compile(t, "when start\n"+indent(body)), 1)
		errs := step(e, in)
		if len(errs) == 0 || !strings.Contains(errs[0].Format(), want) {
			t.Fatalf("%q: errors %v, want %q", body, errs, want)
		}
	}
	check("var l = [\"t\"]\nself.value = l[1]", "TD205")
	check("var o = find(\"ui\")\no.hovered = yes", "TD107")
	check("var p = find(\"plain\")\np.checked = yes", "TD106") // not a UI node: the name is a variable of its script
	check("var l = [5]\nself.items = l[1]", "TD205")
}

func TestSoftPropCompound(t *testing.T) {
	h := newUIHost()
	e, in := func() (*Engine, *Instance) {
		e := NewEngine(h)
		return e, e.NewInstance(compile(t, "when start\n\tself.value += 4\n\tself.value *= 2\n"), 1)
	}()
	step(e, in)
	if h.soft[PropValue].N != 14 {
		t.Fatalf("%v", h.soft[PropValue])
	}
}

func TestShowToastCommand(t *testing.T) {
	h := newUIHost()
	e := NewEngine(h)
	in := e.NewInstance(compile(t, "when start\n\tshow toast \"Готово\"\n"), 1)
	if errs := step(e, in); len(errs) != 0 {
		t.Fatal(errs[0].Format())
	}
	if len(h.toasts) != 1 || h.toasts[0] != "Готово" {
		t.Fatalf("%v", h.toasts)
	}
	// a host without UI: a clear error, not a crash
	plain := newHost(60)
	e2, in2 := setup(t, "when start\n\tshow toast \"x\"\n", plain)
	errs := step(e2, in2)
	if len(errs) == 0 || !strings.Contains(errs[0].Format(), "TD308") {
		t.Fatalf("%v", errs)
	}
	// a non-text value is a runtime type error
	e3 := NewEngine(newUIHost())
	in3 := e3.NewInstance(compile(t, "when start\n\tvar l = [1]\n\tshow toast l[1]\n"), 1)
	if errs := step(e3, in3); len(errs) == 0 || !strings.Contains(errs[0].Format(), "TD205") {
		t.Fatalf("%v", errs)
	}
}
