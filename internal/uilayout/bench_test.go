package uilayout

import (
	"testing"

	"github.com/mefoxdev/vide-formats/uispec"
)

func bigTree(n int) *Tree {
	tr, cv := newTree(1280, 720, 1)
	root := add(tr, cv, uispec.VBox, "root", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	for i := 0; i < n/10; i++ {
		h := add(tr, root, uispec.HBox, "row", nil)
		for j := 0; j < 9; j++ {
			add(tr, h, uispec.Label, "l", func(p *uispec.Props) { p.Text = "item text" })
		}
	}
	return tr
}

// A full layout of a UI of 5000 nodes (a rare event: resize or style change).
func BenchmarkLayout5000Nodes(b *testing.B) {
	tr := bigTree(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.InvalidateStyles()
		tr.Layout()
	}
}

// An unchanged UI: what every frame costs.
func BenchmarkUnchangedFrame(b *testing.B) {
	tr := bigTree(5000)
	tr.Layout()
	in := &Input{MouseX: 100, MouseY: 100}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		in.Now += 0.016
		tr.Update(in)
	}
}

// A list of 100000 items: layout, scrolling and the visible window.
func BenchmarkBigList(b *testing.B) {
	tr, cv := newTree(1280, 720, 1)
	l := add(tr, cv, uispec.ItemList, "l", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.ItemW, p.ItemH = 150, 100 })
	l.SetItems(make([]Item, 100000))
	tr.Layout()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.SetScroll(l, 0, float64(i%1000)*50)
		g := l.Geom()
		g.Window(l.ScrollY, len(l.Items))
		tr.Update(&Input{MouseX: 200, MouseY: 200, WheelY: -1, Now: float64(i)})
	}
}

func bigText(n int) string {
	var b []byte
	for i := 0; len(b) < n; i++ {
		b = append(b, "lorem ipsum dolor sit amet, consectetur "...)
		if i%7 == 6 {
			b = append(b, '\n')
		}
	}
	return string(b[:n])
}

// A TextArea with 100000 characters: the layout (line breaking) after an edit.
func BenchmarkTextArea100kLayout(b *testing.B) {
	tr, cv := newTree(800, 600, 1)
	ta := add(tr, cv, uispec.TextArea, "ta", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1}; p.MaxLen = uispec.MaxAreaLen })
	tr.SetText(ta, bigText(100_000))
	tr.Layout()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ta.P.Text += "x" // a new text: the lines are broken again
		ta.P.Text = ta.P.Text[:len(ta.P.Text)-1]
		ta.area.ok = false
		ta.Touch()
		tr.Layout()
	}
}

// A focused TextArea at rest: an idle frame costs no allocations.
func BenchmarkTextAreaIdleFrame(b *testing.B) {
	tr, cv := newTree(800, 600, 1)
	ta := add(tr, cv, uispec.TextArea, "ta", func(p *uispec.Props) { p.Anchors = [4]float64{0, 0, 1, 1} })
	tr.SetText(ta, bigText(20_000))
	tr.Layout()
	tr.SetFocus(ta)
	in := &Input{MouseX: 100, MouseY: 100}
	for i := 0; i < 3; i++ {
		tr.Update(in)
		ta.AreaCaret()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		in.Now += 0.016
		tr.Update(in)
		ta.AreaCaret()
		ta.AreaLines()
	}
}

// An OptionButton with 100000 entries: opening the list and scrolling it.
func BenchmarkBigOptionButton(b *testing.B) {
	tr, cv := newTree(800, 600, 1)
	ob := add(tr, cv, uispec.OptionButton, "ob", func(p *uispec.Props) { fixed(p, 100, 100, 200, 30) })
	ob.SetItems(make([]Item, 100_000))
	tr.Layout()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.OpenDropdown(ob)
		tr.Layout()
		l := ob.Dropdown().Kids[0]
		tr.SetScroll(l, 0, float64(i%1000)*30)
		tr.Update(&Input{MouseX: 150, MouseY: 200, WheelY: -1, Now: float64(i)})
		tr.CloseDropdown(ob)
	}
}
