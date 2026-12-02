package tdsl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkSrc(t *testing.T, src string, env *Env) []*Error {
	t.Helper()
	s, perrs := Parse(src)
	if len(perrs) > 0 {
		t.Fatalf("синтаксическая ошибка в тесте: %v\n%s", perrs[0], src)
	}
	return Check(s, env)
}

func codes(errs []*Error) string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Code)
	}
	return strings.Join(out, ",")
}

// TestCheckExamples: все программы из testdata корректны и проходят без ошибок.
func TestCheckExamples(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.tdsl")
	if len(files) == 0 {
		t.Fatal("нет файлов testdata")
	}
	for _, f := range files {
		src, _ := os.ReadFile(f)
		s, perrs := Parse(string(src))
		if len(perrs) > 0 {
			t.Fatalf("%s: %v", f, perrs[0])
		}
		for _, e := range Check(s, nil) {
			t.Errorf("%s: %s", f, e.Format(string(src)))
		}
	}
}

var projEnv = &Env{
	Objects:        []string{"Hero", "Coin", "Door"},
	Assets:         []string{"hero.png", "jump.wav", "theme.ogg"},
	Scripts:        []string{"helpers.tdsl"},
	Templates:      []string{"Star"},
	Scenes:         []string{"menu", "level2"},
	SharedDeclared: map[string]string{"lives": "game.tdsl"},
}

func TestCheckCases(t *testing.T) {
	cases := []struct {
		name string
		src  string
		env  *Env
		want string // коды через запятую в порядке позиций
	}{
		// TD101
		{"101 ok", "var hp = 1\nwhen start\n\thp += 1\n\tprint Hero.x\n\tprint lives\n", projEnv, ""},
		{"101 typo", "var coins = 0\nwhen start\n\tCoins += 1\n", projEnv, "TD101"},
		{"101 object typo", "when start\n\tprint Hreo.x\n", projEnv, "TD101"},
		{"101 no env silent", "when start\n\tCoins += 1\n", nil, ""},
		{"101 block scope ok", "when start\n\tif yes\n\t\tvar a = 1\n\t\tprint a\n\tif yes\n\t\tvar a = 2\n\t\tprint a\n", projEnv, ""},
		{"101 block scope end", "when start\n\tif yes\n\t\tvar a = 1\n\tprint a\n", projEnv, "TD101"},
		{"101 use before decl", "when start\n\tprint a\n\tvar a = 1\n", projEnv, "TD101"},
		{"101 param and for", "to f(n)\n\tfor each i in 1 to n\n\t\tprint i\n", projEnv, ""},
		{"101 for var scope", "when start\n\tfor each i in 1 to 3\n\t\tprint i\n\tprint i\n", projEnv, "TD101"},
		{"101 other in touch", "when touch \"coin\"\n\tdestroy other\n", projEnv, ""},
		{"101 other in start", "when start\n\tdestroy other\n", projEnv, "TD101"},
		{"101 value in message", "when message \"hit\"\n\tprint value\n", projEnv, ""},
		{"101 value in start", "when start\n\tprint value\n", projEnv, "TD101"},
		{"101 mouse and props", "when click\n\tx = mouse.x\n\ty = mouse.y\n\tvisible = mouse.held\n", projEnv, ""},
		{"101 unknown call", "when start\n\tfoo(1)\n", nil, "TD101"},
		{"101 unknown call with use", "use \"helpers.tdsl\"\nwhen start\n\tfoo(1)\n", nil, ""},
		{"101 library mode silent", "to heal(a)\n\thp += a\n", projEnv, ""},
		// TD102
		{"102 dup top", "var a = 1\nvar a = 2\nwhen start\n\ta = 3\n", nil, "TD102"},
		{"102 outer block", "when start\n\tvar a = 1\n\tif yes\n\t\tvar a = 2\n", nil, "TD102"},
		{"102 top vs local", "var a = 1\nwhen start\n\tvar a = 2\n", nil, "TD102"},
		{"102 param", "to f(a)\n\tvar a = 1\n", nil, "TD102"},
		{"102 dup action", "to f()\n\tprint 1\nto f()\n\tprint 2\n", nil, "TD102"},
		{"102 sibling ok", "when start\n\tif yes\n\t\tvar a = 1\n\telse\n\t\tvar a = 2\n", nil, ""},
		// TD103
		{"103 prop", "var x = 5\nwhen start\n\tprint x\n", nil, "TD103"},
		{"103 builtin", "var min = 5\n", nil, "TD103"},
		{"103 param", "to f(text)\n\tprint 1\n", nil, "TD103"},
		{"103 action", "to random(a, b)\n\tprint 1\n", nil, "TD103"},
		{"103 mouse", "when start\n\tvar mouse = 1\n", nil, "TD103"},
		{"103 ok", "var speed = 5\n", nil, ""},
		// TD104
		{"104 update wait", "when update\n\twait 1 second\n", nil, "TD104"},
		{"104 held slide nested", "when key space held\n\tif yes\n\t\tslide to 1, 2 in 1 seconds\n", nil, "TD104"},
		{"104 every ok", "when every 1 second\n\twait 1 second\n", nil, ""},
		{"104 pressed ok", "when key space pressed\n\twait 1 second\n\tslide to 1, 2 in 1 seconds\n", nil, ""},
		{"104 transitive", "to a()\n\tb()\nto b()\n\twait 1 second\nwhen update\n\ta()\n", nil, "TD104"},
		{"104 transitive in expr", "to a()\n\twait 1 second\n\treturn 1\nwhen update\n\tvar q = a()\n\tprint q\n", nil, "TD104"},
		{"104 call ok", "to a()\n\tprint 1\nwhen update\n\ta()\n", nil, ""},
		{"104 call from start ok", "to a()\n\twait 1 second\nwhen start\n\ta()\n", nil, ""},
		// TD105
		{"105 twice", "shared coins = 0\nshared coins = 1\n", nil, "TD105"},
		{"105 other script", "shared lives = 3\nwhen start\n\tprint lives\n", projEnv, "TD105"},
		{"105 ok", "shared coins = 0\nwhen start\n\tcoins += 1\n", projEnv, ""},
		// TD107
		{"107 name", "when start\n\tname = \"x\"\n", nil, "TD107"},
		{"107 member name", "when start\n\tHero.name = \"x\"\n", projEnv, "TD107"},
		{"107 mouse", "when start\n\tmouse.x = 1\n", nil, "TD107"},
		{"107 ok", "when start\n\ttext = \"x\"\n\tHero.tag = \"a\"\n", projEnv, ""},
		// TD201
		{"201 bad", "var score = 0\nwhen start\n\tif score is \"10\"\n\t\tprint 1\n", nil, "TD201"},
		{"201 ok", "var score = 0\nwhen start\n\tif score is 10 and name is \"a\"\n\t\tprint 1\n", nil, ""},
		{"201 nothing ok", "when start\n\tif find(\"a\") is nothing\n\t\tprint 1\n", nil, ""},
		{"201 lt", "when start\n\tif x < \"a\"\n\t\tprint 1\n", nil, "TD201"},
		// TD202
		{"202 num", "var score = 1\nwhen start\n\tif score\n\t\tprint 1\n", nil, "TD202"},
		{"202 while text", "when start\n\twhile \"a\"\n\t\tprint 1\n", nil, "TD202"},
		{"202 and", "when start\n\tif x and visible\n\t\tprint 1\n", nil, "TD202"},
		{"202 ok", "when start\n\tif visible and not flip or touching(\"a\")\n\t\tprint 1\n\twhile key space is held\n\t\tprint 2\n", nil, ""},
		// TD203
		{"203 builtin", "when start\n\tprint random(1)\n", nil, "TD203"},
		{"203 touching ok", "when start\n\tprint touching(\"a\")\n\tprint touching(\"a\", down)\n", nil, ""},
		{"203 touching bad", "when start\n\tprint touching()\n\tprint touching(1, 2, 3)\n", nil, "TD203,TD203"},
		{"203 own", "to f(a, b)\n\tprint a\nwhen start\n\tf(1)\n", nil, "TD203"},
		{"203 own ok", "to f(a, b)\n\tprint a\nwhen start\n\tf(1, 2)\n", nil, ""},
		// TD204
		{"204 bad", "var score = 0\nwhen start\n\tprint \"Счёт: \" + score\n", nil, "TD204"},
		{"204 += ", "when start\n\ttext += 5\n", nil, "TD204"},
		{"204 ok", "var score = 0\nwhen start\n\tprint \"Счёт: {score}\" + \"!\"\n\tprint score + 1\n", nil, ""},
		// TD205
		{"205 move", "when start\n\tmove right by \"5\"\n", nil, "TD205"},
		{"205 move dir var", "var heading = 1\nwhen start\n\tmove heading by 5\n", nil, "TD205"},
		{"205 move dir ok", "var heading = left\nwhen start\n\tmove heading by 5\n", nil, ""},
		{"205 builtin arg", "when start\n\tprint abs(\"a\")\n", nil, "TD205"},
		{"205 prop assign", "when start\n\tx = \"a\"\n", nil, "TD205"},
		{"205 minus", "when start\n\tprint \"a\" - 1\n", nil, "TD205"},
		{"205 wait", "when start\n\twait \"a\" seconds\n", nil, "TD205"},
		{"205 unknown silent", "to f(a)\n\tmove right by a\n\twait a seconds\n\tx = a\n", nil, ""},
		{"205 retype var silent", "var a = 0\nwhen start\n\ta = \"x\"\n\tprint a + \"y\"\n", nil, ""},
		{"205 in", "when start\n\tif 5 in \"abc\"\n\t\tprint 1\n", nil, "TD205"},
		{"205 list", "when start\n\tadd 1 to 5\n", nil, "TD205"},
		// TD304 / TD305
		{"304 sound", "when start\n\tplay sound \"no.wav\"\n", projEnv, "TD304"},
		{"304 ok", "when start\n\tplay sound \"jump.wav\"\n\tplay music \"theme\"\n\timage = \"hero.png\"\n", projEnv, ""},
		{"304 no env", "when start\n\tplay sound \"no.wav\"\n", nil, ""},
		{"304 use", "use \"nothere.tdsl\"\n", projEnv, "TD304"},
		{"304 use ok", "use \"helpers.tdsl\"\n", projEnv, ""},
		{"304 spawn", "when start\n\tspawn \"Moon\" at 1, 2\n", projEnv, "TD304"},
		{"304 spawn ok", "when start\n\tspawn \"Star\" at 1, 2\n", projEnv, ""},
		{"305 scene", "when start\n\tgo to scene \"lvl9\"\n", projEnv, "TD305"},
		{"305 ok", "when start\n\tgo to scene \"menu\"\n", projEnv, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := checkSrc(t, tc.src, tc.env)
			if got := codes(errs); got != tc.want {
				for _, e := range errs {
					t.Log(e.Format(tc.src))
				}
				t.Fatalf("коды: получено %q, ожидалось %q", got, tc.want)
			}
			for _, e := range errs {
				if e.Line < 1 || e.Col < 1 || e.EndCol <= e.Col || e.Message == "" {
					t.Errorf("некорректная ошибка: %+v", e)
				}
			}
		})
	}
}

func TestCheckHints(t *testing.T) {
	errs := checkSrc(t, "var coins = 0\nwhen start\n\tCoins += 1\n", projEnv)
	if len(errs) != 1 || !strings.Contains(errs[0].Hint, "coins") || errs[0].Line != 3 {
		t.Fatalf("%v", errs)
	}
	errs = checkSrc(t, "when start\n\tplay sound \"jump.wva\"\n", projEnv)
	if len(errs) != 1 || !strings.Contains(errs[0].Hint, "jump.wav") {
		t.Fatalf("%v", errs)
	}
	errs = checkSrc(t, "var score = 0\nwhen start\n\tprint \"Счёт: \" + score\n", nil)
	if len(errs) != 1 || !strings.Contains(errs[0].Hint, "{") {
		t.Fatalf("%v", errs)
	}
}

func TestCheckRecursion(t *testing.T) {
	src := "to a()\n\tb()\nto b()\n\ta()\nto c()\n\tc()\n\twait 1 second\nwhen update\n\ta()\n\tc()\n"
	errs := checkSrc(t, src, nil)
	if codes(errs) != "TD104" {
		t.Fatalf("ожидался один TD104 (только c), получено %s", codes(errs))
	}
	if errs[0].Line != 10 {
		t.Fatalf("строка %d", errs[0].Line)
	}
}

func TestCheckLimitAndOrder(t *testing.T) {
	var b strings.Builder
	b.WriteString("when start\n")
	for i := 0; i < 80; i++ {
		b.WriteString("\tprint nope" + strings.Repeat("x", 1) + "\n")
	}
	errs := checkSrc(t, b.String(), &Env{Objects: []string{}})
	if len(errs) != 50 {
		t.Fatalf("ошибок %d", len(errs))
	}
	for i := 1; i < len(errs); i++ {
		if errs[i].Line < errs[i-1].Line {
			t.Fatal("не отсортированы")
		}
	}
}

func FuzzCheck(f *testing.F) {
	files, _ := filepath.Glob("testdata/*.tdsl")
	for _, name := range files {
		if src, err := os.ReadFile(name); err == nil {
			f.Add(string(src))
		}
	}
	for _, seed := range []string{
		"when update\n\twait 1 second\n", "to a()\n\ta()\n\twait 1 seconds\n", "var x = 1\nvar x = 2\n",
		"when touch other\n\tother = 1\n", "when start\n\tprint \"a\" + 1 < [1]\n", "shared a = a\n",
	} {
		f.Add(seed)
	}
	env := &Env{Objects: []string{"Hero"}, Assets: []string{"a.png"}, Scripts: []string{"h.tdsl"},
		Templates: []string{"S"}, Scenes: []string{"menu"}, SharedDeclared: map[string]string{"q": "f"}}
	f.Fuzz(func(t *testing.T, src string) {
		s, _ := Parse(src)
		for _, e := range []*Env{nil, env} {
			errs := Check(s, e)
			if len(errs) > maxCheckErrors {
				t.Fatal("слишком много ошибок")
			}
			for _, er := range errs {
				if er.Line < 1 || er.Col < 1 || er.EndCol <= er.Col || er.Code == "" || er.Message == "" {
					t.Fatalf("некорректная ошибка: %+v", er)
				}
				_ = er.Format(src)
			}
		}
	})
}
