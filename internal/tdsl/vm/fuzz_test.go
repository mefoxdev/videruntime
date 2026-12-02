package vm

import (
	"os"
	"testing"

	"github.com/mefoxdev/videruntime/internal/tdsl"
)

// FuzzRun feeds arbitrary text through the parser, the checker, the compiler
// and a few frames of the VM with small limits: whatever the script says,
// nothing may panic or hang.
func FuzzRun(f *testing.F) {
	for _, s := range []string{
		"when start\n\tprint 1 + 2\n",
		"var a = [1, 2, 3]\nwhen update\n\tfor each i in a\n\t\tx += i\n",
		"to f(n)\n\treturn f(n + 1)\nwhen start\n\tprint f(0)\n",
		"when start\n\tvar s = \"a\"\n\trepeat 40 times\n\t\ts = s + s\n",
		"when start\n\tvar l = []\n\twhile yes\n\t\tadd l to l\n",
		"when every 0.1 seconds\n\tx += 1\nwhen key space pressed\n\tdestroy\n",
		"when start\n\tprint [1, 2][3] / 0\n",
		"when start\n\tfor each i in 1 to 1e9\n\t\tnext round\n",
		"shared n = 0\nwhen message \"a\"\n\tn += 1\n\tsend \"a\" with [n]\nwhen start\n\tsend \"a\"\n",
		"when start\n\tslide to 5, 5 in 0.5 seconds\n\twait 1 second\n\tplay sound \"a.wav\"\n\tremember \"k\" as [sin(1), cos(2)]\n\tgo to scene \"x\"\n",
		"to f()\n\twait 1 second\nwhen click\n\tf()\nwhen message \"a\"\n\trepeat forever\n\t\twait 0 seconds\n\t\tsend \"a\"\n",
		"when touch \"t\"\n\tprint other\nwhen stop touching \"t\"\n\tprint other.x\nwhen click\n\tprint mouse.x\n",
		"when update\n\tmove left by 3 avoiding \"w\"\n\tvar o = spawn \"S\" at 1, 2\n\tprint find(\"z\")\n\tprint all(\"a\")\n",
	} {
		f.Add(s)
	}
	for _, p := range []string{"../../../examples/demo/scripts/hero.tdsl", "../../../examples/demo/scripts/score.tdsl"} {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(string(b))
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		s, errs := tdsl.Parse(src)
		if len(errs) > 0 {
			return
		}
		if len(tdsl.Check(s, nil)) > 0 {
			return
		}
		h := newHost(60)
		h.held["space"] = true
		h.pressed["space"] = true
		e := NewEngine(h)
		e.Limits = Limits{FrameSteps: 3000, HandlerSteps: 1000, CallDepth: 16, ListItems: 200, TextChars: 200, SendsPerFrame: 20, Backlog: 50, Objects: 10, Waiting: 20, WaitingPerObj: 4}
		in := e.NewInstance(Compile("fuzz.tdsl", src, s), 1)
		for i := 0; i < 8; i++ {
			for _, er := range step(e, in) {
				_ = er.Format()
			}
		}
	})
}

// BenchmarkLoop measures raw instruction throughput: a counting loop.
func BenchmarkLoop(b *testing.B) {
	h := newHost(60)
	e := NewEngine(h)
	e.Limits.HandlerSteps = 1 << 30
	e.Limits.FrameSteps = 1 << 30
	in := e.NewInstance(compile(b, "var n = 0\nwhen update\n\tvar i = 0\n\twhile i < 1000\n\t\ti += 1\n\t\tn += i % 3\n"), 1)
	step(e, in)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.BeginFrame()
		in.RunPhase(PhaseUpdate)
	}
}
