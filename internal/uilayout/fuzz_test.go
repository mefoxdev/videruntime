package uilayout

import (
	"math"
	"testing"

	"github.com/mefoxdev/vide-formats/uispec"
)

func fuzzTree() (*Tree, []*Node) {
	tr, cv := newTree(400, 300, 1.5)
	root := add(tr, cv, uispec.VBox, "root", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	var nodes []*Node
	nodes = append(nodes, add(tr, root, uispec.Label, "l", func(p *uispec.Props) { p.Text = "hello world, wrapped text"; p.Wrap = true }))
	nodes = append(nodes, add(tr, root, uispec.Button, "b", nil))
	nodes = append(nodes, add(tr, root, uispec.TextInput, "t", func(p *uispec.Props) { p.MaxLen = 20 }))
	nodes = append(nodes, add(tr, root, uispec.Slider, "s", nil))
	h := add(tr, root, uispec.HBox, "h", nil)
	nodes = append(nodes, add(tr, h, uispec.CheckBox, "c", nil))
	sc := add(tr, root, uispec.Scroll, "sc", func(p *uispec.Props) { p.VExpand = true })
	v := add(tr, sc, uispec.VBox, "v", nil)
	for i := 0; i < 8; i++ {
		nodes = append(nodes, add(tr, v, uispec.Button, "x", func(p *uispec.Props) { p.MinH = 40 }))
	}
	l := add(tr, root, uispec.ItemList, "list", func(p *uispec.Props) { p.VExpand = true; p.ItemH = 20 })
	l.SetItems(make([]Item, 50))
	nodes = append(nodes, l)
	ta := add(tr, root, uispec.TextArea, "area", func(p *uispec.Props) { p.VExpand = true })
	tr.SetText(ta, "hello world\nsecond line of some text")
	nodes = append(nodes, ta, add(tr, root, uispec.SpinBox, "spin", nil))
	ob := add(tr, root, uispec.OptionButton, "opt", nil)
	ob.SetItems(make([]Item, 12))
	nodes = append(nodes, ob)
	tc := add(tr, root, uispec.TabContainer, "tabs", nil)
	add(tr, tc, uispec.Button, "t1", nil)
	add(tr, tc, uispec.Button, "t2", nil)
	nodes = append(nodes, tc)
	m := add(tr, cv, uispec.Menu, "menu", nil)
	m.SetItems([]Item{ParseMenuItem("a"), ParseMenuItem("-"), ParseMenuItem("[x] b")})
	dlg := add(tr, cv, uispec.Dialog, "dlg", nil)
	add(tr, dlg, uispec.TextInput, "dti", nil)
	sp := add(tr, root, uispec.VSplit, "split", nil)
	add(tr, sp, uispec.Spacer, "s1", nil)
	add(tr, sp, uispec.Spacer, "s2", nil)
	nodes = append(nodes, m, dlg, sp)
	pop := add(tr, cv, uispec.Popup, "pop", nil)
	nodes = append(nodes, add(tr, pop, uispec.Button, "pb", nil), pop)
	return tr, nodes
}

func FuzzTreeInput(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	f.Add([]byte("\x00\xff\x10\x20\x30\x40\x50\x60\x70\x80\x90"))
	f.Fuzz(func(t *testing.T, data []byte) {
		tr, nodes := fuzzTree()
		in := &Input{}
		for i := 0; i+4 <= len(data) && i < 400; i += 4 {
			op := data[i] % 9
			a, b := float64(data[i+1])*3, float64(data[i+2])*2
			switch op {
			case 0:
				in.MouseX, in.MouseY = a, b
			case 1:
				in.MouseDown = !in.MouseDown
			case 2:
				in.WheelY = float64(int8(data[i+3])) / 16
			case 3:
				in.Keys = []Key{Key(data[i+3] % byte(numKeys))}
			case 4:
				in.Text = string([]rune{rune(data[i+3]) * 7})
			case 5:
				n := nodes[int(data[i+3])%len(nodes)]
				if n.Kind.Floating() {
					tr.SetHidden(n, data[i+1]%2 == 0)
				} else {
					n.P.Hidden = data[i+1]%4 == 0
					n.Touch()
				}
			case 6:
				tr.SetWindow(int(data[i+1])*4, int(data[i+2])*4, 0.5+float64(data[i+3]%8)/2)
			case 7:
				in.Shift, in.Ctrl = data[i+1]%2 == 0, data[i+2]%2 == 0
			case 8:
				n := nodes[int(data[i+3])%len(nodes)]
				tr.SetFocus(n)
			}
			in.RightDown = data[i+3]%11 == 0
			in.Now += 0.016
			tr.Update(in)
			in.Keys, in.Text, in.WheelY = nil, "", 0
			tr.TakeEvents()
			// invariants
			if fc := tr.Focus(); fc != nil && !fc.Visible() {
				t.Fatalf("focus on an invisible node %s", fc.Name)
			}
			for _, r := range tr.Roots {
				r.Walk(func(n *Node) {
					if math.IsNaN(n.X) || math.IsNaN(n.W) || n.W < 0 || n.H < 0 || math.IsNaN(n.ScrollY) || n.ScrollY < 0 {
						t.Fatalf("bad geometry in %s: %v %v %v %v scroll %v", n.Name, n.X, n.Y, n.W, n.H, n.ScrollY)
					}
					if n.Kind == uispec.TextInput && (n.Caret < 0 || n.Caret > len([]rune(n.P.Text)) || n.Anchor < 0 || n.Anchor > len([]rune(n.P.Text))) {
						t.Fatalf("caret %d anchor %d in %q", n.Caret, n.Anchor, n.P.Text)
					}
					if n.Kind == uispec.TextArea && (n.Caret < 0 || n.Caret > len([]rune(n.P.Text)) || n.ScrollY < 0) {
						t.Fatalf("area caret %d scroll %v", n.Caret, n.ScrollY)
					}
					if n.Kind == uispec.SpinBox && (n.P.Value < n.P.Min || n.P.Value > n.P.Max) {
						t.Fatalf("spin %v", n.P.Value)
					}
					if n.Kind == uispec.Slider && (n.P.Value < n.P.Min || n.P.Value > n.P.Max) {
						t.Fatalf("slider %v", n.P.Value)
					}
				})
			}
		}
	})
}
