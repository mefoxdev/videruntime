package uilayout

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/vide-formats/uispec"
)

// Line is one visual line of a TextArea: the characters [A, B) of the text. A
// line that ends at a line feed (or at the end of the text) is Hard; a line cut
// by wrapping is soft, and a caret at its end belongs to the start of the next one.
type Line struct {
	A, B int
	Hard bool
	Text string // the characters of the line (a soft line keeps its trailing space)
}

type areaState struct {
	lines   []Line
	text    string
	w       float64
	face    Face
	wrap    bool
	ok      bool
	wantX   float64 // column (logical px) kept while moving up and down
	hasWant bool
	rows    []float64 // Menu: tops of the rows
}

func (n *Node) areaInner() float64 {
	pad := n.style().Pad
	return n.W - pad[0] - pad[2]
}

// AreaLines returns the visual lines of a TextArea for its current width.
func (n *Node) AreaLines() []Line {
	n.areaRebuild()
	return n.area.lines
}

func (n *Node) areaRebuild() {
	st := n.style()
	inner := n.areaInner()
	a := &n.area
	if a.ok && a.text == n.P.Text && a.w == inner && a.face == st.Face && a.wrap == n.P.Wrap {
		return
	}
	runes := []rune(n.P.Text)
	lines := a.lines[:0]
	pos := 0
	for {
		end := pos
		for end < len(runes) && runes[end] != '\n' {
			end++
		}
		lines = breakPara(st.Face, runes, pos, end, inner, n.P.Wrap, lines)
		if end >= len(runes) {
			break
		}
		pos = end + 1
	}
	a.lines, a.text, a.w, a.face, a.wrap, a.ok = lines, n.P.Text, inner, st.Face, n.P.Wrap, true
}

// breakPara appends the lines of the paragraph runes[start:end].
func breakPara(f Face, runes []rune, start, end int, maxW float64, wrap bool, out []Line) []Line {
	width := func(a, b int) float64 { return f.Width(string(runes[a:b])) }
	if start == end {
		return append(out, Line{A: start, B: end, Hard: true})
	}
	pos := start
	for pos < end {
		j := end
		if wrap && maxW > 0 && width(pos, end) > maxW {
			lo, hi, best := pos+1, end, pos+1
			for lo <= hi {
				mid := (lo + hi) / 2
				if width(pos, mid) <= maxW {
					best, lo = mid, mid+1
				} else {
					hi = mid - 1
				}
			}
			j = best
			for k := j; k > pos; k-- { // break after the last space that fits
				if runes[k-1] == ' ' {
					j = k
					break
				}
			}
		}
		out = append(out, Line{A: pos, B: j, Text: string(runes[pos:j])})
		pos = j
	}
	out[len(out)-1].Hard = true
	return out
}

// areaLineOf returns the index of the visual line the caret at idx is on.
func (n *Node) areaLineOf(idx int) int {
	lines := n.AreaLines()
	for i, l := range lines {
		if idx < l.B || (idx == l.B && l.Hard) {
			return i
		}
	}
	return max(len(lines)-1, 0)
}

// runeByte returns the byte offset of the k-th character of s.
func runeByte(s string, k int) int {
	off := 0
	for i := 0; i < k && off < len(s); i++ {
		_, sz := utf8.DecodeRuneInString(s[off:])
		off += sz
	}
	return off
}

// AreaCaret returns the visual line of the caret and its x offset inside the line
// (logical pixels, no scroll).
func (n *Node) AreaCaret() (line int, x float64) {
	line = n.areaLineOf(n.Caret)
	return line, n.areaX(line, n.Caret)
}

func (n *Node) areaX(line, idx int) float64 {
	lines := n.AreaLines()
	if line < 0 || line >= len(lines) {
		return 0
	}
	l := lines[line]
	return n.style().Face.Width(l.Text[:runeByte(l.Text, min(max(idx-l.A, 0), l.B-l.A))])
}

// AreaX is the x offset of character idx inside its line.
func (n *Node) AreaX(line, idx int) float64 { return n.areaX(line, idx) }

// areaIndexAt maps a device point to a character index.
func (n *Node) areaIndexAt(px, py float64) int {
	lines := n.AreaLines()
	if len(lines) == 0 {
		return 0
	}
	s := n.tree.scale
	pad := n.style().Pad
	lh := n.style().Face.LineHeight()
	ly := (py-float64(n.R.Y0))/s - pad[1] + n.ScrollY
	li := min(max(int(math.Floor(ly/lh)), 0), len(lines)-1)
	l := lines[li]
	x := (px-float64(n.R.X0))/s - pad[0] + n.textScroll
	text := l.Text
	if !l.Hard { // a caret may not sit after the space that the wrap left at the end
		text = strings.TrimRight(text, " ")
	}
	k := utf8.RuneCountInString(text[:uifont.IndexAt(n.style().Face, text, x)])
	return l.A + k
}

func (t *Tree) arrangeArea(n *Node) {
	n.areaRebuild()
	st := n.style()
	pad := st.Pad
	n.ContentW = n.W
	n.ContentH = float64(len(n.area.lines))*st.Face.LineHeight() + pad[1] + pad[3]
	n.ScrollX = 0
	n.ScrollY = clampScroll(n.ScrollY, n.ContentH-n.H)
}

// areaEnsureCaret scrolls the text so that the caret is visible.
func (n *Node) areaEnsureCaret() {
	st := n.style()
	pad := st.Pad
	lh := st.Face.LineHeight()
	line, x := n.AreaCaret()
	n.ContentH = float64(len(n.area.lines))*lh + pad[1] + pad[3] // fresh: the layout has not run since the edit
	top := pad[1] + float64(line)*lh
	view := n.H - pad[3]
	switch {
	case top < n.ScrollY+pad[1]:
		n.ScrollY = math.Max(top-pad[1], 0)
	case top+lh > n.ScrollY+view:
		n.ScrollY = top + lh - view
	}
	n.ScrollY = clampScroll(n.ScrollY, n.ContentH-n.H)
	if !n.P.Wrap {
		inner := n.areaInner()
		switch {
		case x-n.textScroll > inner-1:
			n.textScroll = x - inner + 1
		case x-n.textScroll < 0:
			n.textScroll = x
		}
	} else {
		n.textScroll = 0
	}
}

// areaMove moves the caret by lines (dir -1 / +1, by pages if page): it keeps
// the column. It reports false when the caret is already on the first or last line.
func (n *Node) areaMove(dir int, page bool, extend bool) bool {
	lines := n.AreaLines()
	line := n.areaLineOf(n.Caret)
	step := dir
	if page {
		lh := n.style().Face.LineHeight()
		step = dir * max(int((n.H-n.style().Pad[1]-n.style().Pad[3])/lh)-1, 1)
	}
	to := min(max(line+step, 0), len(lines)-1)
	if to == line {
		return false
	}
	if !n.area.hasWant {
		n.area.wantX, n.area.hasWant = n.areaX(line, n.Caret), true
	}
	l := lines[to]
	text := l.Text
	if !l.Hard {
		text = strings.TrimRight(text, " ")
	}
	k := utf8.RuneCountInString(text[:uifont.IndexAt(n.style().Face, text, n.area.wantX)])
	n.Caret = l.A + k
	if !extend {
		n.Anchor = n.Caret
	}
	n.areaEnsureCaret()
	return true
}

// areaHomeEnd moves the caret to the start or the end of its visual line.
func (n *Node) areaHomeEnd(end, extend bool) {
	lines := n.AreaLines()
	l := lines[n.areaLineOf(n.Caret)]
	to := l.A
	if end {
		to = l.B
		if !l.Hard && to > l.A {
			to-- // before the space at the wrap
		}
	}
	n.Caret = to
	if !extend {
		n.Anchor = to
	}
	n.areaEnsureCaret()
}

// AreaSelection returns the part of the selection on a line as character
// offsets inside the line [from, to), or ok=false.
func (n *Node) AreaSelection(line int) (from, to int, ok bool) {
	lines := n.AreaLines()
	if line < 0 || line >= len(lines) {
		return 0, 0, false
	}
	a, b := n.SelectionRange()
	l := lines[line]
	a, b = max(a, l.A), min(b, l.B)
	if a >= b {
		return 0, 0, false
	}
	return a - l.A, b - l.A, true
}

var _ = uispec.TextArea
