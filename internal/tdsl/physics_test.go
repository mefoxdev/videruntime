package tdsl

import (
	"strings"
	"testing"
)

func TestParseMoveAndSlide(t *testing.T) {
	s := mustParse(t, "when update\n\tmove and slide by speed, vy + 1\n")
	h := s.Items[0].(*Handler)
	ms, ok := h.Body[0].(*MoveSlide)
	if !ok || ms.X.String() != "speed" || !strings.Contains(ms.Y.String(), "vy") {
		t.Fatalf("%#v", h.Body[0])
	}
	for _, src := range []string{
		"when update\n\tmove and slide by 1\n",       // no second number
		"when update\n\tmove and by 1, 2\n",          // no "slide"
		"when update\n\tmove and slide 1, 2\n",       // no "by"
		"when update\n\tmove and slide by 1, 2, 3\n", // too many
	} {
		if _, errs := Parse(src); len(errs) == 0 {
			t.Errorf("accepted: %q", src)
		}
	}
	// plain move and move to are as before
	mustParse(t, "when update\n\tmove right by 2\n\tmove to 1, 2\n")
}

func TestParseWhenCollide(t *testing.T) {
	s := mustParse(t, "when collide \"hero.player\"\n\tprint other.name\n")
	h := s.Items[0].(*Handler)
	if h.Event != EventCollide || h.Arg.String() != `"hero.player"` {
		t.Fatalf("%#v", h)
	}
	if _, errs := Parse("when collide\n\tprint 1\n"); len(errs) == 0 {
		t.Fatal("a handler without a rule parsed")
	}
	// "collide" stays an ordinary name elsewhere
	mustParse(t, "var collide = 1\nwhen update\n\tcollide = collide + 1\n")
}

func TestTabsOnlyStillRequired(t *testing.T) {
	wantError(t, "when collide \"a\"\n  print 1\n", "TD002", 2, 1, 3, "Пробелы в отступе", spaceHint)
	wantError(t, "when update\n  move and slide by 1, 2\n", "TD002", 2, 1, 3, "Пробелы в отступе", spaceHint)
}

func TestCheckCollide(t *testing.T) {
	env := &Env{ObjectDocs: []string{"hero", "coin"}}
	ok := []string{
		"when collide \"all\"\n\tprint other.name\n",
		"when collide \"coin\"\n\tprint 1\n",
		"when collide \"hero.player\"\n\tdestroy other\n",
		"when collide \"all.enemy\"\n\tprint 1\n",
		"var r = \"coin\"\nwhen collide r\n\tprint 1\n",
	}
	for _, src := range ok {
		if errs := checkSrc(t, src, env); len(errs) != 0 {
			t.Errorf("%q: %v", src, errs[0])
		}
	}
	bad := map[string]string{
		"when collide \"a.b.c\"\n\tprint 1\n": "TD306",
		"when collide \"\"\n\tprint 1\n":      "TD306",
		"when collide \"-all\"\n\tprint 1\n":  "TD306",
		"when collide 5\n\tprint 1\n":         "TD205",
		"when update\n\tprint other.name\n":   "TD101",
	}
	for src, code := range bad {
		if got := codes(checkSrc(t, src, env)); got != code {
			t.Errorf("%q: codes %q, want %q", src, got, code)
		}
	}
	// an unknown object is a warning, and only when the project's objects are known
	errs := checkSrc(t, "when collide \"ghost\"\n\tprint 1\n", env)
	if len(errs) != 1 || !errs[0].Warning || !strings.Contains(errs[0].Message, "ghost") {
		t.Fatalf("%v", errs)
	}
	if errs := checkSrc(t, "when collide \"ghost\"\n\tprint 1\n", &Env{}); len(errs) != 0 {
		t.Fatalf("%v", errs)
	}
}

func TestCheckMoveSlideAndProps(t *testing.T) {
	ok := "var vy = 0\nwhen update\n\tmove and slide by 2, vy\n\tif on_floor\n\t\tvy = 0\n\tif on_wall or on_ceiling\n\t\tprint 1\n\tprint self.on_floor\n"
	if errs := checkSrc(t, ok, nil); len(errs) != 0 {
		t.Fatal(errs[0])
	}
	for src, code := range map[string]string{
		"when update\n\tmove and slide by \"a\", 1\n": "TD205",
		"when update\n\tmove and slide by 1, yes\n":   "TD205",
		"when update\n\ton_floor = yes\n":             "TD107",
		"when update\n\tself.on_wall = no\n":          "TD107",
		"var on_ceiling = 1\n":                        "TD103",
	} {
		if got := codes(checkSrc(t, src, nil)); got != code {
			t.Errorf("%q: codes %q, want %q", src, got, code)
		}
	}
}

func TestCompletePhysics(t *testing.T) {
	env := &CompleteEnv{Tags: []string{"enemy"}, ObjectDocs: []string{"hero", "coin"}, Objects: []string{"Hero"}}
	cases := []struct {
		src string
		has []string
		not []string
	}{
		{"when |", []string{"collide"}, nil},
		{"when collide |", []string{"all", "all.enemy", "hero", "coin"}, []string{"-all"}},
		{"when collide \"|", []string{"all", "all.enemy", "hero", "coin"}, nil},
		{"when collide \"all\"\n\tprint |", []string{"other", "on_floor"}, nil},
		{"when update\n\tmove |", []string{"and"}, nil},
		{"when update\n\tmove and |", []string{"slide"}, nil},
		{"when update\n\tmove and slide |", []string{"by"}, nil},
		{"when update\n\tmo|", []string{"move and slide"}, nil},
	}
	for _, c := range cases {
		got := cmLabels(c.src, env, t)
		if !cmHas(got, c.has...) {
			t.Errorf("%q: no %v in %v", c.src, c.has, got)
		}
		for _, n := range c.not {
			if cmHas(got, n) {
				t.Errorf("%q: extra %q in %v", c.src, n, got)
			}
		}
	}
	text, l, col := cmAt(t, "when collide |")
	for _, x := range Complete(text, l, col, env) {
		if x.Label == "all.enemy" && x.Insert != `"all.enemy"` {
			t.Fatalf("rule must be inserted with quotes: %q", x.Insert)
		}
	}
}

func TestCheckTouchRuleOnTriggers(t *testing.T) {
	env := &Env{ObjectDocs: []string{"hero"}, Tags: []string{"enemy", "hero"}, TouchIsRule: true}
	for _, src := range []string{
		"when touch \"\"\n\tprint 1\n", // empty means all
		"when touch \"all\"\n\tprint 1\n",
		"when touch \"hero\"\n\tprint 1\n",
		"when touch \"all.enemy\"\n\tprint 1\n",
		"when stop touching \"hero.x\"\n\tprint 1\n",
	} {
		if errs := checkSrc(t, src, env); len(errs) != 0 {
			t.Errorf("%q: %v", src, errs[0])
		}
	}
	cases := map[string]string{
		"when touch \"a.b.c\"\n\tprint 1\n":        "TD306",
		"when touch \"-hero\"\n\tprint 1\n":        "TD306",
		"when stop touching \"-all\"\n\tprint 1\n": "TD306",
		"when touch \"enemy\"\n\tprint 1\n":        "TD304", // a tag, not an object
	}
	for src, code := range cases {
		errs := checkSrc(t, src, env)
		if len(errs) != 1 || errs[0].Code != code || !errs[0].Warning {
			t.Errorf("%q: %v", src, errs)
		}
	}
	errs := checkSrc(t, "when touch \"enemy\"\n\tprint 1\n", env)
	if !strings.Contains(errs[0].Hint, "all.enemy") {
		t.Errorf("hint %q", errs[0].Hint)
	}
	// without project knowledge, or in a script that is not a trigger's, nothing is guessed
	for _, e := range []*Env{{}, {ObjectDocs: []string{"hero"}, Tags: []string{"enemy"}}} {
		for _, src := range []string{"when touch \"enemy\"\n\tprint 1\n", "when touch \"a.b.c\"\n\tprint 1\n", "when touch \"-x\"\n\tprint 1\n"} {
			if errs := checkSrc(t, src, e); len(errs) != 0 {
				t.Error(errs[0])
			}
		}
	}
}
