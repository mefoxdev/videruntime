package uifont

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"

	"github.com/mefoxdev/vide-formats/uispec"
)

// mono is a fake font: every character is 10 wide, lines are 20 high.
type mono struct{}

func (mono) LineHeight() float64 { return 20 }
func (mono) Width(s string) float64 {
	return float64(10 * utf8.RuneCountInString(s))
}

func TestWrapFake(t *testing.T) {
	cases := []struct {
		in   string
		w    float64
		want []string
	}{
		{"hello world", 0, []string{"hello world"}},
		{"hello world", 200, []string{"hello world"}},
		{"hello world", 100, []string{"hello", "world"}},
		{"a b c d e", 30, []string{"a b", "c d", "e"}},
		{"abcdefghij", 40, []string{"abcd", "efgh", "ij"}},
		{"ab\n\ncd", 100, []string{"ab", "", "cd"}},
		{"Привет мир", 60, []string{"Привет", "мир"}},
		{"", 50, []string{""}},
		{"xx", 5, []string{"x", "x"}}, // narrower than a character: one per line
	}
	for _, c := range cases {
		got := Wrap(mono{}, c.in, c.w)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("Wrap(%q,%v) = %q, want %q", c.in, c.w, got, c.want)
		}
	}
}

func TestEllipsizeFake(t *testing.T) {
	if got := Ellipsize(mono{}, "hello", 50); got != "hello" {
		t.Fatal(got)
	}
	if got := Ellipsize(mono{}, "hello world", 60); got != "hello…" { // 5 chars + the ellipsis = 60
		t.Fatalf("%q", got)
	}
	if got := Ellipsize(mono{}, "hello world", 5); got != "" {
		t.Fatalf("%q", got)
	}
	if got := Ellipsize(mono{}, "привет мир", 40); got != "при…" {
		t.Fatalf("%q", got)
	}
}

func TestIndexAt(t *testing.T) {
	s := "abcd"
	for x, want := range map[float64]int{-5: 0, 0: 0, 4: 0, 6: 1, 14: 1, 16: 2, 39: 4, 100: 4} {
		if got := IndexAt(mono{}, s, x); got != want {
			t.Errorf("IndexAt(%v) = %d want %d", x, got, want)
		}
	}
	if got := IndexAt(mono{}, "яз", 14); got != 2 { // byte index after the first Cyrillic letter
		t.Errorf("cyrillic index %d", got)
	}
}

func TestRealFontMeasures(t *testing.T) {
	r := NewRegistry(nil)
	f := r.Default().Face(16)
	if f.LineHeight() < 16 || f.LineHeight() > 40 {
		t.Fatalf("line height %v", f.LineHeight())
	}
	w1, w2 := f.Width("Hello"), f.Width("Hello, world")
	if w1 <= 0 || w2 <= w1 {
		t.Fatalf("widths %v %v", w1, w2)
	}
	cy := f.Width("Привет, мир")
	if cy <= 0 {
		t.Fatal("cyrillic has no width")
	}
	// the bundled font has Cyrillic glyphs: the width is not the width of 11 missing-glyph boxes
	// of "?" (a missing glyph and a real one differ in width for most letters)
	if f.Width("Ж") == f.Width("͸") {
		t.Fatal("Cyrillic letter measures like an unassigned code point")
	}
	big := r.Default().Face(32)
	if d := big.Width("Hello") / w1; d < 1.9 || d > 2.1 {
		t.Fatalf("width scales with size: ratio %v", d)
	}
	lines := Wrap(f, "Привет мир, это длинный текст для проверки переноса", 120)
	if len(lines) < 3 {
		t.Fatalf("wrap produced %d lines: %q", len(lines), lines)
	}
	for _, l := range lines {
		if f.Width(l) > 120+0.01 {
			t.Fatalf("line %q is %v wide", l, f.Width(l))
		}
	}
	if e := Ellipsize(f, "Очень длинное название игры", 100); !strings.HasSuffix(e, "…") || f.Width(e) > 100 {
		t.Fatalf("ellipsis %q (%v)", e, f.Width(e))
	}
	if f.Width("") != 0 {
		t.Fatal("empty text has width")
	}
}

func TestBadFontData(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not a font"), bytes.Repeat([]byte{0}, 1000), DefaultTTF[:200], append([]byte("OTTO"), make([]byte, 100)...)} {
		if _, err := NewVector(data); err == nil {
			t.Errorf("accepted %d bytes of junk", len(data))
		}
	}
	// a truncated real font must not panic
	for _, n := range []int{1000, 5000, 100000} {
		_, _ = NewVector(DefaultTTF[:n])
	}
	if _, err := NewVector(make([]byte, uispec.MaxFontBytes+1)); err == nil {
		t.Error("oversize font accepted")
	}
}

func sheet(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, 0, color.White)
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestBitmapSpec(t *testing.T) {
	good := `{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":"AB c","ascent":7,"spacing":1,"advance":{"B":4},"fallback":"c"}`
	s, err := ParseBitmapSpec([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	f, err := NewBitmap(s, mustDecode(t, sheet(12, 16)))
	if err != nil {
		t.Fatal(err)
	}
	face := f.Scale(2)
	if face.LineHeight() != 16 || face.Ascent() != 14 {
		t.Fatalf("metrics %v %v", face.LineHeight(), face.Ascent())
	}
	// A: 6+1, B: 4+1, unknown char falls back to the cell width: (7+5+7)*2
	if w := face.Width("ABz"); w != 38 {
		t.Fatalf("width %v", w)
	}
	if f.Face(17).LineHeight() != 16 { // 17/8 rounds to 2
		t.Fatal("magnification")
	}
	// the sheet is too small for the glyph count
	if _, err := NewBitmap(s, mustDecode(t, sheet(6, 8))); err == nil {
		t.Fatal("small sheet accepted")
	}
	for name, doc := range map[string]string{
		"version": `{"version":2,"image":"a.png","cell_w":6,"cell_h":8,"chars":"A"}`,
		"path":    `{"version":1,"image":"../a.png","cell_w":6,"cell_h":8,"chars":"A"}`,
		"cell":    `{"version":1,"image":"a.png","cell_w":0,"cell_h":8,"chars":"A"}`,
		"chars":   `{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":""}`,
		"dup":     `{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":"AA"}`,
		"adv":     `{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":"A","advance":{"Z":1}}`,
		"adv2":    `{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":"A","advance":{"A":-1}}`,
		"fb":      `{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":"A","fallback":"Z"}`,
		"junk":    `{`,
	} {
		if _, err := ParseBitmapSpec([]byte(doc)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func mustDecode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := DecodeSheet(data)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestDecodeSheetLimits(t *testing.T) {
	// a PNG header that claims a huge image must be refused before allocating
	big := sheet(4, 4)
	if _, err := DecodeSheet(big); err != nil {
		t.Fatal(err)
	}
	huge := image.NewGray(image.Rect(0, 0, 5000, 5000))
	var b bytes.Buffer
	png.Encode(&b, huge)
	if _, err := DecodeSheet(b.Bytes()); err == nil {
		t.Fatal("25M pixel sheet accepted")
	}
	for _, junk := range [][]byte{nil, []byte("x"), big[:20], big[:len(big)-8]} {
		if _, err := DecodeSheet(junk); err == nil {
			t.Error("truncated sheet accepted")
		}
	}
}

func TestRegistry(t *testing.T) {
	fsys := fstest.MapFS{
		"assets/f.ttf":             {Data: DefaultTTF},
		"assets/bad.ttf":           {Data: []byte("junk")},
		"assets/x.pxfont.json":     {Data: []byte(`{"version":1,"image":"assets/x.png","cell_w":2,"cell_h":2,"chars":"AB"}`)},
		"assets/x.png":             {Data: sheet(4, 2)},
		"assets/big.ttf":           {Data: make([]byte, 100)},
		"assets/readme.txt":        {Data: []byte("x")},
		"assets/nopng.pxfont.json": {Data: []byte(`{"version":1,"image":"assets/none.png","cell_w":2,"cell_h":2,"chars":"AB"}`)},
	}
	r := NewRegistry(uispec.FromIOFS(fsys))
	if f, err := r.Load("assets/f.ttf"); err != nil || f.Face(14).Width("abc") <= 0 {
		t.Fatalf("ttf: %v", err)
	}
	if f, err := r.Load("assets/x.pxfont.json"); err != nil || f.Face(2).Width("AB") <= 0 {
		t.Fatalf("pxfont: %v", err)
	}
	for _, bad := range []string{"assets/bad.ttf", "assets/missing.ttf", "assets/readme.txt", "../x.ttf", "/etc/passwd", "assets/nopng.pxfont.json", "a\\b.ttf"} {
		if _, err := r.Load(bad); err == nil {
			t.Errorf("%s loaded", bad)
		}
		if _, err := r.Load(bad); err == nil { // cached failure
			t.Errorf("%s loaded the second time", bad)
		}
	}
	if _, err := NewRegistry(nil).Load("a.ttf"); err == nil {
		t.Error("load without a filesystem")
	}
}

func FuzzParseBitmapSpec(f *testing.F) {
	f.Add([]byte(`{"version":1,"image":"a.png","cell_w":6,"cell_h":8,"chars":"AB","advance":{"A":3}}`))
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = ParseBitmapSpec(data) })
}

func FuzzFont(f *testing.F) {
	f.Add(DefaultTTF[:2000])
	f.Fuzz(func(t *testing.T, data []byte) {
		if fo, err := NewVector(data); err == nil {
			fo.Face(12).Width("abc")
		}
	})
}

func TestLongWordsAreLinear(t *testing.T) {
	f := NewRegistry(nil).Default().Face(16)
	word := strings.Repeat("ж", 10000)
	lines := Wrap(f, word, 200)
	if len(lines) < 20 {
		t.Fatalf("%d lines", len(lines))
	}
	total := 0
	for _, l := range lines {
		total += utf8.RuneCountInString(l)
		if f.Width(l) > 200+5 { // additive cutting: within a fraction of a pixel per character pair
			t.Fatalf("line %v wide", f.Width(l))
		}
	}
	if total != 10000 {
		t.Fatalf("characters lost: %d", total)
	}
	if got := IndexAt(f, word, 1e9); got != len(word) {
		t.Fatalf("IndexAt far right: %d", got)
	}
	if e := Ellipsize(f, word, 300); !strings.HasSuffix(e, "…") || f.Width(e) > 305 {
		t.Fatalf("ellipsis %v", f.Width(e))
	}
	// mono: exact results for the additive paths
	long := strings.Repeat("ab", 400)
	ls := Wrap(mono{}, long, 100)
	if len(ls) != 80 || ls[0] != "ababababab" {
		t.Fatalf("%d lines, first %q", len(ls), ls[0])
	}
	if IndexAt(mono{}, long, 25) != 3 && IndexAt(mono{}, long, 25) != 2 {
		t.Fatal(IndexAt(mono{}, long, 25))
	}
}

func BenchmarkWrapLongWord(b *testing.B) {
	f := NewRegistry(nil).Default().Face(16)
	word := strings.Repeat("ж", 10000)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Wrap(f, word, 200)
	}
}

func BenchmarkIndexAtLong(b *testing.B) {
	f := NewRegistry(nil).Default().Face(16)
	word := strings.Repeat("ж", 10000)
	for i := 0; i < b.N; i++ {
		IndexAt(f, word, 20000)
	}
}

func TestWidthCacheIsBoundedByBytes(t *testing.T) {
	f := NewRegistry(nil).Default().Face(16).(*vectorFace)
	for i := 0; i < 3000; i++ {
		f.Width(strings.Repeat("x", 1000) + string(rune('a'+i%26)) + string(rune(0x400+i%200)) + strings.Repeat("y", i%7))
	}
	if f.bytes > maxWidthCacheBytes+1100 {
		t.Fatalf("cache holds %d bytes", f.bytes)
	}
}
