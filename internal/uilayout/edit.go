package uilayout

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/vide-formats/uispec"
)

// maskOf is what a password field shows for text.
func maskOf(s string) string {
	return strings.Repeat("•", utf8.RuneCountInString(s))
}

// cleanInput removes what a single-line field cannot hold: line breaks become
// nothing, other control characters too, invalid UTF-8 is dropped.
func cleanInput(s string) string { return cleanFor(s, false, false) }

// cleanFor cleans typed text: multi keeps line feeds (a TextArea); number keeps
// only what a number is written with (a SpinBox).
func cleanFor(s string, multi, number bool) string {
	if multi {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	return strings.Map(func(r rune) rune {
		switch {
		case number:
			if r == ',' {
				return '.'
			}
			if (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '+' || r == 'e' || r == 'E' {
				return r
			}
			return -1
		case r == '\n' && multi:
			return r
		case r == '\t' && multi:
			return ' '
		case r == utf8.RuneError || unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// SetText sets the text of a TextInput from outside (a script): the caret goes
// to the end, the text is cut to MaxLen, no event is made.
func (t *Tree) SetText(n *Node, s string) {
	s = cleanFor(s, n.Kind == uispec.TextArea, n.Kind == uispec.SpinBox)
	if r := []rune(s); len(r) > n.P.MaxLen {
		s = string(r[:n.P.MaxLen])
	}
	n.P.Text = s
	n.Caret = utf8.RuneCountInString(s)
	n.Anchor = n.Caret
	n.textScroll = 0
	n.Touch()
}

// SelectionRange returns the selected characters [from, to) of a TextInput.
func (n *Node) SelectionRange() (from, to int) {
	if n.Caret < n.Anchor {
		return n.Caret, n.Anchor
	}
	return n.Anchor, n.Caret
}

func runeSlice(s string) []rune { return []rune(s) }

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }

// editReplace replaces the selection with s (cut to MaxLen) and reports
// whether the text changed.
func (t *Tree) editReplace(n *Node, s string) bool {
	s = cleanFor(s, n.Kind == uispec.TextArea, n.Kind == uispec.SpinBox)
	n.area.hasWant = false
	r := runeSlice(n.P.Text)
	from, to := n.SelectionRange()
	from, to = clampInt(from, 0, len(r)), clampInt(to, 0, len(r))
	room := n.P.MaxLen - (len(r) - (to - from))
	ins := []rune(s)
	if room < 0 {
		room = 0
	}
	if len(ins) > room {
		ins = ins[:room]
	}
	if from == to && len(ins) == 0 {
		return false
	}
	out := make([]rune, 0, len(r)-(to-from)+len(ins))
	out = append(out, r[:from]...)
	out = append(out, ins...)
	out = append(out, r[to:]...)
	n.P.Text = string(out)
	n.Caret = from + len(ins)
	n.Anchor = n.Caret
	n.Touch()
	return true
}

func (n *Node) prefixWidth(chars int) float64 {
	if chars <= 0 {
		return 0
	}
	f := n.style().Face
	s := n.P.Text
	if n.Kind == uispec.TextInput && n.P.Password {
		return float64(min(chars, utf8.RuneCountInString(s))) * f.Width("•") // dots: no string is built
	}
	off, i := 0, 0
	for off < len(s) && i < chars {
		_, sz := utf8.DecodeRuneInString(s[off:])
		off += sz
		i++
	}
	return f.Width(s[:off])
}

// textWidth is the width of the whole text a TextInput shows.
func (n *Node) textWidth() float64 {
	f := n.style().Face
	if n.Kind == uispec.TextInput && n.P.Password {
		return float64(utf8.RuneCountInString(n.P.Text)) * f.Width("•")
	}
	return f.Width(n.P.Text)
}

// textInner is the width available for the text inside a TextInput.
func (n *Node) textInner() float64 {
	pad := n.style().Pad
	return n.W - pad[0] - pad[2]
}

// ensureCaret scrolls the text horizontally so the caret is visible.
func (n *Node) ensureCaret() {
	if n.Kind == uispec.TextArea {
		n.areaEnsureCaret()
		return
	}
	inner := n.textInner()
	cx := n.prefixWidth(n.Caret)
	total := n.textWidth()
	switch {
	case cx-n.textScroll > inner-1:
		n.textScroll = cx - inner + 1
	case cx-n.textScroll < 0:
		n.textScroll = cx
	}
	if total-n.textScroll < inner && total > inner { // do not leave empty space at the end
		n.textScroll = total - inner + 1
	}
	if total <= inner || n.textScroll < 0 {
		n.textScroll = 0
	}
}

// TextScroll is how far the text of a TextInput is scrolled to the left,
// logical pixels.
func (n *Node) TextScroll() float64 { return n.textScroll }

// CaretX is the x offset of the caret from the left edge of the text, logical
// pixels, before the horizontal scroll.
func (n *Node) CaretX() float64 { return n.prefixWidth(n.Caret) }

// charAt returns the character index nearest to logical x (relative to the
// start of the text, scroll included).
func (n *Node) charAt(x float64) int {
	s := displayText(n)
	byteIdx := uifont.IndexAt(n.style().Face, s, x)
	return utf8.RuneCountInString(s[:byteIdx])
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// wordBounds returns the word around character index i.
func wordBounds(r []rune, i int) (int, int) {
	i = clampInt(i, 0, len(r))
	if len(r) == 0 {
		return 0, 0
	}
	if i == len(r) {
		i--
	}
	cls := isWordRune(r[i])
	a, b := i, i+1
	for a > 0 && isWordRune(r[a-1]) == cls {
		a--
	}
	for b < len(r) && isWordRune(r[b]) == cls {
		b++
	}
	return a, b
}

func (t *Tree) moveCaret(n *Node, to int, extend bool) {
	n.Caret = clampInt(to, 0, utf8.RuneCountInString(n.P.Text))
	if !extend {
		n.Anchor = n.Caret
	}
	n.ensureCaret()
}

// editKey handles a key in a focused TextInput. It returns whether the key was
// used and whether the text changed.
func (t *Tree) editKey(n *Node, k Key, shift, ctrl bool, clip *string, paste string) (used, changed bool) {
	r := runeSlice(n.P.Text)
	switch k {
	case KeyLeft:
		if ctrl {
			a, _ := wordBounds(r, max(n.Caret-1, 0))
			t.moveCaret(n, a, shift)
		} else if from, to := n.SelectionRange(); from != to && !shift {
			t.moveCaret(n, from, false)
		} else {
			t.moveCaret(n, n.Caret-1, shift)
		}
		return true, false
	case KeyRight:
		if ctrl {
			_, b := wordBounds(r, n.Caret)
			t.moveCaret(n, b, shift)
		} else if from, to := n.SelectionRange(); from != to && !shift {
			t.moveCaret(n, to, false)
		} else {
			t.moveCaret(n, n.Caret+1, shift)
		}
		return true, false
	case KeyHome:
		t.moveCaret(n, 0, shift)
		return true, false
	case KeyEnd:
		t.moveCaret(n, len(r), shift)
		return true, false
	case KeyBackspace:
		if from, to := n.SelectionRange(); from == to && n.Caret > 0 {
			n.Anchor = n.Caret - 1
		}
		changed = t.editReplace(n, "")
		n.ensureCaret()
		return true, changed
	case KeyDelete:
		if from, to := n.SelectionRange(); from == to && n.Caret < len(r) {
			n.Anchor = n.Caret + 1
		}
		changed = t.editReplace(n, "")
		n.ensureCaret()
		return true, changed
	case KeyA:
		if ctrl {
			n.Anchor, n.Caret = 0, len(r)
			n.ensureCaret()
			return true, false
		}
	case KeyC, KeyX:
		if ctrl {
			from, to := n.SelectionRange()
			if from != to && !n.P.Password && clip != nil {
				*clip = string(r[clampInt(from, 0, len(r)):clampInt(to, 0, len(r))])
				if k == KeyX {
					changed = t.editReplace(n, "")
					n.ensureCaret()
				}
			}
			return true, changed
		}
	case KeyV:
		if ctrl {
			changed = t.editReplace(n, paste)
			n.ensureCaret()
			return true, changed
		}
	}
	return false, false
}

// PrefixWidth is the width of the first chars characters of the text a
// TextInput shows (a password shows dots), in logical pixels.
func (n *Node) PrefixWidth(chars int) float64 { return n.prefixWidth(chars) }

// HoverItem is the index of the list item under the pointer, or -1.
func (n *Node) HoverItem() int {
	if !n.Hover && n.Kind != uispec.Menu { // a menu is also driven by the keyboard
		return -1
	}
	return n.hoverItem
}
