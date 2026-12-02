package runtime

import (
	"bytes"
	"fmt"
	"image"
	_ "image/png" // registered for image.Decode
	"math"
	"strings"
	"time"

	"github.com/mefoxdev/vide-formats/assets"
	"github.com/mefoxdev/videruntime/internal/uifont"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
	"github.com/mefoxdev/vide-formats/vimg"
)

// scaledFace measures in logical pixels a font that really lives in device
// pixels: layout works in logical units, drawing in device pixels.
type scaledFace struct {
	dev   uifont.Face
	scale float64
}

func (f *scaledFace) LineHeight() float64    { return f.dev.LineHeight() / f.scale }
func (f *scaledFace) Ascent() float64        { return f.dev.Ascent() / f.scale }
func (f *scaledFace) Width(s string) float64 { return f.dev.Width(s) / f.scale }

// Device returns the face in device pixels, for drawing.
func (f *scaledFace) Device() uifont.Face { return f.dev }

type faceKey struct {
	file   string
	size   uint64
	scale  uint64
	pixelK int // the pixel font's own magnification (FontDef.Scale)
}

type themeChain struct {
	themes uispec.Themes
	boxes  map[boxKey]uispec.RBox
}

type boxKey struct{ kind, variant, part string }

func (c *themeChain) box(kind, variant, part string) uispec.RBox {
	k := boxKey{kind, variant, part}
	if b, ok := c.boxes[k]; ok {
		return b
	}
	b := c.themes.Box(kind, variant, part)
	if len(c.boxes) > 4096 { // variants come from scripts: keep it bounded
		clear(c.boxes)
	}
	c.boxes[k] = b
	return b
}

const defaultFontSize = 15.0

// Style implements uilayout.Env.
func (u *UI) Style(n *uilayout.Node) uilayout.Style {
	c := u.chainOf(n)
	kind := string(n.Kind)
	nb := c.box(kind, n.P.Variant, "normal")
	st := uilayout.Style{Pad: nb.Pad, Thick: nb.BorderW}
	switch n.Kind {
	case uispec.TabContainer:
		st.Pad2 = c.box(kind, n.P.Variant, "tab").Pad
	case uispec.Menu:
		st.Pad2 = c.box(kind, n.P.Variant, "item").Pad
	}
	st.Face = u.faceFor(n, c)
	return st
}

// chainOf returns the themes in force for n: the nearest ancestor's own theme,
// the scene's theme, the built-in one.
func (u *UI) chainOf(n *uilayout.Node) *themeChain {
	path := ""
	for p := n; p != nil; p = p.Parent {
		if p.P.Theme != "" {
			path = p.P.Theme
			break
		}
	}
	if c, ok := u.chains[path]; ok {
		return c
	}
	var list uispec.Themes
	if path != "" {
		if th := u.Theme(path); th != nil {
			list = append(list, th)
		}
	}
	if st := u.sc.Theme; st != "" && st != path {
		if th := u.Theme(st); th != nil {
			list = append(list, th)
		}
	}
	list = append(list, uispec.DefaultTheme())
	c := &themeChain{themes: list, boxes: map[boxKey]uispec.RBox{}}
	if len(u.chains) > 64 {
		clear(u.chains)
	}
	u.chains[path] = c
	return c
}

// retryAfter is how long a failed theme or image is remembered before the file is
// tried again (a file that was added or fixed while the game runs gets picked up).
const retryAfter = 5 * time.Second

// maxThemes bounds the themes kept in memory; the least recently used goes first.
const maxThemes = 64

type themeEntry struct {
	th   *uispec.Theme // nil: failed
	at   time.Time
	used uint64
}

// Theme loads (once) the theme document at the project path rel; a missing or
// invalid theme is reported in the log and counts as not there for a few seconds,
// then it is tried again.
func (u *UI) Theme(rel string) *uispec.Theme {
	u.tick++
	if e, ok := u.themes[rel]; ok && (e.th != nil || u.clock().Sub(e.at) < retryAfter) {
		e.used = u.tick
		return e.th
	}
	var th *uispec.Theme
	if u.fs == nil {
		u.warnOnce("theme "+rel, "Тема %s не загружена: нет проекта.", rel)
	} else if data, err := u.fs.ReadFile(rel, uispec.MaxThemeBytes); err != nil {
		u.warnOnce("theme "+rel, "Тема %s не загружена: %v. Используется стандартная.", rel, err)
	} else if t, err := uispec.ParseTheme(data); err != nil {
		u.warnOnce("theme "+rel, "Тема %s не загружена: %v. Используется стандартная.", rel, err)
	} else {
		th = t
	}
	if _, ok := u.themes[rel]; !ok && len(u.themes) >= maxThemes {
		var oldest string
		var min uint64 = ^uint64(0)
		for k, e := range u.themes {
			if e.used < min {
				oldest, min = k, e.used
			}
		}
		delete(u.themes, oldest)
	}
	u.themes[rel] = &themeEntry{th: th, at: u.clock(), used: u.tick}
	return th
}

// warnOnce logs a warning once per key. The key starts with a category word
// ("theme", "font", "image", "panic" ...): every category has its own budget (the
// first 20 distinct messages, then every 10th, 100th ... one), so a project with a
// thousand broken images cannot silence a panic report or a bad theme.
func (u *UI) warnOnce(key, format string, args ...any) {
	cat, _, _ := strings.Cut(key, " ")
	c := u.cats[cat]
	if c == nil {
		if len(u.cats) >= 32 {
			cat = "other"
			if c = u.cats[cat]; c == nil {
				c = &warnCat{seen: map[string]bool{}}
				u.cats[cat] = c
			}
		} else {
			c = &warnCat{seen: map[string]bool{}}
			u.cats[cat] = c
		}
	}
	if c.seen[key] {
		return
	}
	if len(c.seen) >= 256 {
		clear(c.seen) // remember the recent ones only; the counter below keeps the log short
	}
	c.seen[key] = true
	c.n++
	if u.log != nil && (c.n <= 20 || isPow10(c.n)) {
		msg := fmt.Sprintf(format, args...)
		if c.n > 20 {
			msg += fmt.Sprintf(" (всего сообщений этого вида: %d)", c.n)
		}
		u.log(msg)
	}
}

type warnCat struct {
	seen map[string]bool
	n    int
}

func isPow10(n int) bool {
	for n >= 10 && n%10 == 0 {
		n /= 10
	}
	return n == 1
}

// reportPanic logs a panic caught in layout, input or drawing, with the stack.
// Panics are never rate limited away entirely: each distinct one is logged, and
// repeats follow the category budget.
func (u *UI) reportPanic(where string, v any, stack []byte) {
	u.warnOnce(fmt.Sprintf("panic %s %v", where, v), "Паника в интерфейсе (%s): %v. Интерфейс продолжает работать без этого кадра.\n%s", where, v, stack)
}

// resolveFont finds the font definition and the size (logical pixels) of a node:
// its own font and size, else the style's, else the theme's default.
func (u *UI) resolveFont(n *uilayout.Node, c *themeChain) (uispec.FontDef, float64) {
	kind := string(n.Kind)
	name := n.P.Font
	styleName, styleSize := c.themes.FontOf(kind, n.P.Variant)
	if name == "" {
		name = styleName
	}
	if name == "" {
		name = "default"
	}
	def, ok := c.themes.Font(name)
	if !ok {
		def = uispec.FontDef{}
		if name != "default" {
			if uispec.CleanRel(name) && strings.Contains(name, ".") { // a font file named directly
				def.File = name
			} else {
				u.warnOnce("font "+name, "Шрифт «%s» не найден в теме: используется шрифт по умолчанию.", name)
			}
		}
	}
	size := n.P.FontSize
	if size == 0 {
		size = styleSize
	}
	if size == 0 {
		size = def.Size
	}
	if size == 0 {
		size = defaultFontSize
	}
	return def, size
}

// FontSize is the size of the font of n in logical pixels, as resolved now.
func (u *UI) FontSize(n *uilayout.Node) float64 {
	_, size := u.resolveFont(n, u.chainOf(n))
	return size
}

func (u *UI) faceFor(n *uilayout.Node, c *themeChain) *scaledFace {
	def, size := u.resolveFont(n, c)
	scale := u.Scale()
	key := faceKey{def.File, math.Float64bits(size), math.Float64bits(scale), def.Scale}
	if f, ok := u.faces[key]; ok {
		return f
	}
	font, err := u.fonts.Load(def.File)
	if err != nil {
		u.warnOnce("fontfile "+def.File, "%v. Используется шрифт по умолчанию.", err)
		font = u.fonts.Default()
	}
	var dev uifont.Face
	if bf, ok := font.(*uifont.BitmapFont); ok {
		k := max(def.Scale, 1) * max(1, int(math.Round(scale)))
		dev = bf.Scale(min(k, 16))
	} else {
		dev = font.Face(size * scale)
	}
	f := &scaledFace{dev: dev, scale: scale}
	if len(u.faces) > 256 {
		clear(u.faces)
	}
	u.faces[key] = f
	return f
}

// uiImage is a decoded image of the UI and its natural size.
type uiImage struct {
	img   image.Image
	w, h  int
	bytes int
	used  uint64
}

type imgFailure struct {
	err error
	at  time.Time
}

const (
	maxImageBytes    = 256 << 20 // decoded pixels kept in memory (least recently used go first)
	maxImageFailures = 1024
)

func (u *UI) image(rel string) (*uiImage, error) {
	u.tick++
	if im, ok := u.imgs[rel]; ok {
		im.used = u.tick
		return im, nil
	}
	if f, bad := u.imgFail[rel]; bad {
		if u.clock().Sub(f.at) < retryAfter {
			return nil, f.err
		}
		delete(u.imgFail, rel) // try again: the file may have been added or fixed
	}
	img, err := decodeFSImage(u.fs, rel)
	if err != nil {
		if len(u.imgFail) >= maxImageFailures {
			for k := range u.imgFail { // forget an arbitrary one
				delete(u.imgFail, k)
				break
			}
		}
		u.imgFail[rel] = imgFailure{err, u.clock()}
		u.warnOnce("image "+rel, "Картинка %s интерфейса не загружена: %v.", rel, err)
		return nil, err
	}
	b := img.Bounds()
	im := &uiImage{img: img, w: b.Dx(), h: b.Dy(), bytes: b.Dx() * b.Dy() * 4, used: u.tick}
	limit := u.maxImgBytes
	if limit <= 0 {
		limit = maxImageBytes
	}
	for u.imgBytes+im.bytes > limit && len(u.imgs) > 0 {
		var oldest string
		var min uint64 = ^uint64(0)
		for k, e := range u.imgs {
			if e.used < min {
				oldest, min = k, e.used
			}
		}
		u.imgBytes -= u.imgs[oldest].bytes
		delete(u.imgs, oldest)
	}
	u.imgs[rel] = im
	u.imgBytes += im.bytes
	return im, nil
}

// Image returns the decoded image at the project path rel, or an error. Decoded
// images are kept up to 256 MB (least recently used are dropped); a failure is
// remembered for a few seconds, then the file is tried again.
func (u *UI) Image(rel string) (image.Image, error) {
	im, err := u.image(rel)
	if err != nil {
		return nil, err
	}
	return im.img, nil
}

// ImageSize implements uilayout.Env.
func (u *UI) ImageSize(rel string) (float64, float64, bool) {
	if rel == "" {
		return 0, 0, false
	}
	im, err := u.image(rel)
	if err != nil {
		return 0, 0, false
	}
	return float64(im.w), float64(im.h), true
}

// decodeFSImage decodes a PNG or .vimg through the FS with the limits of the
// asset loader (file size, side and pixel count are checked before decoding).
func decodeFSImage(fsys uispec.FS, rel string) (image.Image, error) {
	if fsys == nil {
		return nil, fmt.Errorf("нет проекта")
	}
	if !assets.ValidPath(rel) {
		return nil, fmt.Errorf("плохой путь %q", rel)
	}
	data, err := fsys.ReadFile(rel, assets.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(rel), vimg.Ext) {
		d, err := vimg.Unmarshal(data)
		if err != nil {
			return nil, err
		}
		if d.W > assets.MaxSide || d.H > assets.MaxSide || d.W*d.H > assets.MaxPixels {
			return nil, fmt.Errorf("размер %dx%d вне пределов", d.W, d.H)
		}
		return d.Flatten(0), nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > assets.MaxSide || cfg.Height > assets.MaxSide || cfg.Width*cfg.Height > assets.MaxPixels {
		return nil, fmt.Errorf("размер %dx%d вне пределов", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// themeForScene is the scene's own theme, or nil.
func (u *UI) themeForScene() *uispec.Theme {
	if u.sc.Theme == "" {
		return nil
	}
	return u.Theme(u.sc.Theme)
}
