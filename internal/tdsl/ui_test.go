package tdsl

import (
	"strings"
	"testing"
)

func parseOK(t *testing.T, src string) *Script {
	t.Helper()
	sc, errs := Parse(src)
	if len(errs) > 0 {
		t.Fatalf("parse: %v\n%s", errs[0], src)
	}
	return sc
}

func TestParseUIEvents(t *testing.T) {
	src := "when press\n\tprint \"a\"\nwhen changed\n\tprint \"b\"\nwhen focus\n\tprint \"c\"\nwhen blur\n\tprint \"d\"\n" +
		"when submit\n\tprint \"e\"\nwhen closed\n\tprint \"f\"\nwhen item selected\n\tprint \"g\"\nwhen item activated\n\tprint \"h\"\nwhen confirmed\n\tprint \"j\"\nwhen context\n\tprint \"k\"\nwhen click\n\tprint \"i\"\n"
	sc := parseOK(t, src)
	var names []string
	for _, it := range sc.Items {
		if h, ok := it.(*Handler); ok {
			if h.Event == EventUI {
				names = append(names, h.Name)
			} else if h.Event != EventClick {
				t.Fatalf("event %v", h.Event)
			}
		}
	}
	if strings.Join(names, ",") != strings.Join(UIEventNames, ",") {
		t.Fatalf("names %v want %v", names, UIEventNames)
	}
}

func TestParseUIEventErrors(t *testing.T) {
	for _, src := range []string{
		"when item\n\tprint 1\n",
		"when item picked\n\tprint 1\n",
		"when pressed2\n\tprint 1\n",
		"when changed 5\n\tprint 1\n",
	} {
		if _, errs := Parse(src); len(errs) == 0 {
			t.Errorf("accepted %q", src)
		}
	}
}

func TestUIWordsAreNotReserved(t *testing.T) {
	// the names of UI events and properties stay free for variables
	src := "var focus = 1\nvar changed = 2\nvar items = []\nvar selected = 0\nvar checked = no\nvar scroll = 0\nvar theme = \"x\"\nvar variant = 1\nvar tooltip = \"\"\nvar press = 0\nvar blur = 0\n" +
		"when start\n\tprint focus + changed + selected\n"
	sc := parseOK(t, src)
	if errs := Check(sc, &Env{}); len(errs) > 0 {
		t.Fatalf("%v", errs[0])
	}
}

func TestCheckUIProperties(t *testing.T) {
	src := "when changed\n\tself.value = 5\n\tself.checked = yes\n\tvar l = find(\"List\")\n\tl.items = [\"a\", \"b\"]\n\tl.selected = 2\n\tl.scroll_to = 3\n\tl.disabled = no\n\tprint self.focused\n"
	sc := parseOK(t, src)
	if errs := Check(sc, &Env{Objects: []string{"List"}}); len(errs) > 0 {
		t.Fatalf("%v", errs[0])
	}
}

func TestHighlightUIEvents(t *testing.T) {
	for _, line := range []string{"when press", "when item selected", "when changed"} {
		spans := HighlightLine(line)
		if len(spans) < 2 {
			t.Fatalf("%q: %v", line, spans)
		}
		if spans[1].Kind != KindEvent {
			t.Errorf("%q: the event word is %v, want an event", line, spans[1].Kind)
		}
	}
}

func TestCompleteUIEvents(t *testing.T) {
	labels := cmLabels("when |", cmEnv, t)
	if !cmHas(labels, "press", "changed", "focus", "blur", "submit", "closed", "item selected", "item activated") {
		t.Fatalf("%v", labels)
	}
	labels = cmLabels("when start\n\tself.|", cmEnv, t)
	_ = labels
	text, l, c := cmAt(t, "when click\n\tHero.|")
	var out []string
	for _, x := range Complete(text, l, c, cmEnv) {
		out = append(out, x.Label)
	}
	if !cmHas(out, "value", "checked", "items", "selected", "scroll_to", "x", "text") {
		t.Fatalf("%v", out)
	}
}

func TestCheckSoftPropertyTypes(t *testing.T) {
	env := &Env{Objects: []string{"List", "Door"}, UINodes: []string{"List"}}
	bad := map[string]string{
		"text to number":   "when changed\n\tself.value = \"x\"\n",
		"number to bool":   "when changed\n\tself.checked = 5\n",
		"read-only":        "when changed\n\tself.hovered = yes\n",
		"number to list":   "when changed\n\tself.items = 3\n",
		"on a UI node":     "when start\n\tList.selected = \"a\"\n",
		"bad compound":     "when changed\n\tself.value += \"a\"\n",
		"bool to text":     "when changed\n\tself.tooltip = yes\n",
		"read-only on ref": "when start\n\tList.hovered = no\n",
	}
	for name, src := range bad {
		sc := parseOK(t, src)
		if errs := Check(sc, env); len(errs) == 0 {
			t.Errorf("%s: no diagnostic", name)
		}
	}
	good := map[string]string{
		"matching types":    "when changed\n\tself.value = 5\n\tself.checked = yes\n\tself.items = [\"a\"]\n\tself.tooltip = \"t\"\n",
		"other object":      "when start\n\tDoor.items = 5\n\tDoor.value = \"x\"\n", // may be variables of Door's script
		"own variable":      "var items = 0\nwhen start\n\tself.items = 5\n",
		"reading":           "when changed\n\tvar n = self.value + 1\n\tprint \"{self.selected}\"\n",
		"nothing is a hole": "when changed\n\tself.value = nothing\n",
	}
	for name, src := range good {
		sc := parseOK(t, src)
		if errs := Check(sc, env); len(errs) != 0 {
			t.Errorf("%s: %v", name, errs[0])
		}
	}
}

func TestParseShowToast(t *testing.T) {
	sc := parseOK(t, "when start\n\tshow toast \"Сохранено\"\n\tshow toast \"a\" + \"b\"\n\tshow\n")
	h := sc.Items[0].(*Handler)
	if len(h.Body) != 3 {
		t.Fatalf("%d statements", len(h.Body))
	}
	if _, ok := h.Body[0].(*Toast); !ok {
		t.Fatalf("%T", h.Body[0])
	}
	if _, ok := h.Body[2].(*Show); !ok {
		t.Fatalf("plain show: %T", h.Body[2])
	}
	if errs := Check(sc, &Env{}); len(errs) != 0 {
		t.Fatal(errs[0])
	}
	bad := parseOK(t, "when start\n\tshow toast 5\n")
	if errs := Check(bad, &Env{}); len(errs) == 0 {
		t.Fatal("a number as the text of a toast accepted")
	}
	if _, errs := Parse("when start\n\tshow toast\n"); len(errs) == 0 {
		t.Fatal("toast without text accepted")
	}
	// the new events and soft properties
	good := parseOK(t, "when confirmed\n\tself.current = 2\n\tself.prefix = \"$\"\n\tself.split = 0.3\n\tself.group = \"g\"\n")
	if errs := Check(good, &Env{}); len(errs) != 0 {
		t.Fatal(errs[0])
	}
}
