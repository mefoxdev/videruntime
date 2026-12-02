package uifont

import (
	"strings"
	"unicode/utf8"
)

// Ellipsis is the character that marks cut text.
const Ellipsis = "…"

// Wrap breaks text into lines no wider than maxW (device or logical pixels,
// whatever m measures in). Breaks happen at line feeds and at spaces; a word
// wider than maxW is cut between characters. maxW <= 0 means no wrapping
// (only the line feeds break). The result always has at least one line.
// Spaces at a wrap point are dropped; a line feed keeps empty lines.
func Wrap(m Measurer, text string, maxW float64) []string {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if maxW <= 0 || m.Width(para) <= maxW {
			out = append(out, para)
			continue
		}
		out = wrapPara(m, para, maxW, out)
	}
	return out
}

func wrapPara(m Measurer, para string, maxW float64, out []string) []string {
	words := strings.Split(para, " ")
	line := ""
	flush := func() {
		out = append(out, line)
		line = ""
	}
	for _, w := range words {
		cand := w
		if line != "" {
			cand = line + " " + w
		}
		if m.Width(cand) <= maxW {
			line = cand
			continue
		}
		if line != "" {
			flush()
		}
		// the word alone is too wide: cut it by characters
		if m.Width(w) > maxW {
			var last string
			out, last = cutLong(m, w, maxW, out)
			w = last
		}
		line = w
	}
	flush()
	return out
}

// longText is the length (bytes) from which the measuring of prefixes switches
// from exact (the width of every prefix as a whole string) to additive (the sum of
// the widths of the characters, each measured once): exact is quadratic, additive
// is linear. Kerning between characters is ignored in the additive case; the
// result may differ from the exact width by a fraction of a pixel per pair.
const longText = 256

// cutLong splits a word wider than maxW into pieces that fit (at least one
// character each), appends all but the last to out and returns the last. O(n).
func cutLong(m Measurer, w string, maxW float64, out []string) ([]string, string) {
	if len(w) <= longText {
		for m.Width(w) > maxW && utf8.RuneCountInString(w) > 1 {
			cut := fitPrefix(m, w, maxW)
			if cut == 0 {
				cut = len(firstRune(w))
			}
			out = append(out, w[:cut])
			w = w[cut:]
		}
		return out, w
	}
	start, acc := 0, 0.0
	for i, r := range w {
		rw := m.Width(string(r))
		if acc+rw > maxW && i > start {
			out = append(out, w[start:i])
			start, acc = i, 0
		}
		acc += rw
	}
	return out, w[start:]
}

func firstRune(s string) string {
	_, n := utf8.DecodeRuneInString(s)
	return s[:n]
}

// fitPrefix returns the byte length of the longest prefix of s (on a
// character boundary) that is at most maxW wide.
func fitPrefix(m Measurer, s string, maxW float64) int {
	if len(s) > longText { // additive: one pass, each character measured once
		acc, last := 0.0, 0
		for i, r := range s {
			acc += m.Width(string(r))
			if acc > maxW {
				return last
			}
			last = i + utf8.RuneLen(r)
			if r == utf8.RuneError {
				last = i + 1
			}
		}
		return len(s)
	}
	// exact: binary search over character boundaries
	idx := make([]int, 0, len(s)+1)
	for i := range s {
		idx = append(idx, i)
	}
	idx = append(idx, len(s))
	lo, hi := 0, len(idx)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if m.Width(s[:idx[mid]]) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return idx[lo]
}

// Ellipsize cuts a single line to fit maxW, ending with an ellipsis when it
// had to be cut. If even the ellipsis does not fit it returns "".
func Ellipsize(m Measurer, s string, maxW float64) string {
	if m.Width(s) <= maxW {
		return s
	}
	ew := m.Width(Ellipsis)
	if ew > maxW {
		return ""
	}
	n := fitPrefix(m, s, maxW-ew)
	return strings.TrimRight(s[:n], " ") + Ellipsis
}

// IndexAt returns the byte index of the caret position nearest to x in the
// line s (x measured from the line's left edge): 0..len(s), on character
// boundaries. Long lines are measured additively (linear time, see longText).
func IndexAt(m Measurer, s string, x float64) int {
	if x <= 0 {
		return 0
	}
	if len(s) > longText {
		prev, acc := 0, 0.0
		for i, r := range s {
			w := m.Width(string(r))
			if acc+w >= x {
				if x-acc < acc+w-x {
					return prev
				}
				return i + len(string(r))
			}
			acc += w
			prev = i + len(string(r))
		}
		return len(s)
	}
	prev, prevW := 0, 0.0
	for i := range s {
		if i == 0 {
			continue
		}
		w := m.Width(s[:i])
		if w >= x {
			if x-prevW < w-x {
				return prev
			}
			return i
		}
		prev, prevW = i, w
	}
	if x-prevW < m.Width(s)-x {
		return prev
	}
	return len(s)
}

// Size returns the size of the wrapped text: the widest line and the height of
// all lines.
func Size(m Measurer, lines []string) (w, h float64) {
	for _, l := range lines {
		w = max(w, m.Width(l))
	}
	return w, float64(len(lines)) * m.LineHeight()
}

// Mask is what a password field shows for text: one dot per character.
func Mask(s string) string { return strings.Repeat("•", utf8.RuneCountInString(s)) }
