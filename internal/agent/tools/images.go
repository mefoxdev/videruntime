package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"

	"github.com/mefoxdev/vide-formats/vimg"
)

// Vimg pictures: palette-indexed pixels in frames of layers, plus animations.
// The agent paints with a grid of characters and a legend, or with shapes, and
// sees the result as a PNG (vision) or as a grid of characters (text only).

const (
	maxViewSide  = 512 // image_view scales the picture up to about this size
	maxGridSide  = 128 // the text grid is shown only for pictures this small
	gridSymbols  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@$%&*+=?!~^<>"
	transparentC = '.'
)

func (b *Box) vimgTools() []Tool {
	path := [3]string{"path", "string", "the .vimg file"}
	frame := [3]string{"frame", "integer", "frame number from 0, default 0"}
	layer := [3]string{"layer", "integer", "layer number from 0 (bottom), default 0"}
	return []Tool{
		{
			Name: "image_info", Kind: Read,
			Description: "Describe a .vimg picture: size, palette (index: color), frames with their layers, animations.",
			Schema:      schema([]string{"path"}, path),
			Run:         b.imageInfo,
		},
		{
			Name: "image_view", Kind: Read,
			Description: `Look at a .vimg picture (or a .png). mode "png" returns an enlarged image of the frame (needs a model that sees images); mode "grid" returns the pixels as text, one character per pixel ('.' is transparent) with a legend of colors. Default: both.`,
			Schema:      schema([]string{"path"}, path, frame, [3]string{"layer", "integer", "show only this layer (default: the whole frame)"}, [3]string{"mode", "string", "png, grid or both"}),
			Run:         b.imageView,
		},
		{
			Name: "image_new", Kind: Write,
			Description: "Create a new transparent .vimg picture of w x h pixels (one frame, one layer, the default palette). Fails if the file exists.",
			Schema:      schema([]string{"path", "w", "h"}, path, [3]string{"w", "integer", "width, 1..4096"}, [3]string{"h", "integer", "height, 1..4096"}),
			Run:         b.imageNew,
		},
		{
			Name: "image_paint", Kind: Write,
			Description: `Paint pixels from a grid of characters. rows are strings, one per pixel row from (x, y) down; each character is one pixel. legend maps characters to colors ("#rrggbb", "#rrggbbaa", or "clear"); '.' always means clear and ' ' leaves the pixel as it is. New colors are added to the palette. Example: legend {"k":"#000000","y":"#ffd800"}, rows [" kkk ","kyyyk"," kkk "].`,
			Schema: schemaObj([]string{"path", "rows", "legend"}, path, frame, layer,
				[3]string{"x", "integer", "left column, default 0"}, [3]string{"y", "integer", "top row, default 0"},
				[3]string{"rows", "array:string", "the rows of characters"}, [3]string{"legend", "object", "character -> color"}),
			Run: b.imagePaint,
		},
		{
			Name: "image_draw", Kind: Write,
			Description: `Draw shapes. ops is a list of objects:
  {"op":"pixel","x":1,"y":2,"color":"#ff0000"}
  {"op":"line","x":0,"y":0,"x2":7,"y2":7,"color":"#000000"}
  {"op":"rect","x":0,"y":0,"w":8,"h":4,"color":"#00ff00","fill":true}
  {"op":"ellipse","x":0,"y":0,"w":8,"h":8,"color":"#ffffff","fill":false}
  {"op":"fill","x":3,"y":3,"color":"#0000ff"}   flood fill of the area of one color
  {"op":"replace","from":"#ff0000","color":"#00ff00"}   recolor every pixel of the layer
  {"op":"clear"}   make the whole layer transparent
color "clear" erases.`,
			Schema: schemaObj([]string{"path", "ops"}, path, frame, layer, [3]string{"ops", "array", "the shapes, drawn in order"}),
			Run:    b.imageDraw,
		},
		{
			Name: "image_edit", Kind: Write,
			Description: `Change the structure of a picture. ops is a list of objects:
  {"op":"add_frame","name":"run2","copy":0}   add a frame (a copy of frame "copy", or empty)
  {"op":"remove_frame","frame":2}
  {"op":"rename_frame","frame":1,"name":"jump"}
  {"op":"add_layer","frame":0,"name":"eyes"}   (on top)
  {"op":"remove_layer","frame":0,"layer":1}
  {"op":"layer","frame":0,"layer":1,"visible":true,"opacity":200,"name":"shadow"}
  {"op":"anim","name":"run","frames":[1,2,3,2],"ms":100}   create or replace an animation
  {"op":"remove_anim","name":"run"}
  {"op":"palette","index":5,"color":"#123456"}   change a palette color (recolors every pixel using it)
  {"op":"resize","w":32,"h":32}   change the canvas size, keeping the top left`,
			Schema: schemaObj([]string{"path", "ops"}, path, [3]string{"ops", "array", "the changes, in order"}),
			Run:    b.imageEdit,
		},
	}
}

func (b *Box) loadVimg(p string) (string, *vimg.Doc, error) {
	rel, err := relPath(p)
	if err != nil {
		return "", nil, err
	}
	if !strings.HasSuffix(strings.ToLower(rel), vimg.Ext) {
		return rel, nil, fmt.Errorf("%s is not a %s picture", rel, vimg.Ext)
	}
	data, err := b.Root.ReadFile(rel, vimg.MaxFileBytes)
	if err != nil {
		return rel, nil, err
	}
	d, err := vimg.Unmarshal(data)
	return rel, d, err
}

func (b *Box) saveVimg(rel string, d *vimg.Doc) error {
	data, err := vimg.Marshal(d)
	if err != nil {
		return err
	}
	if err := b.Root.WriteFile(rel, data); err != nil {
		return err
	}
	b.wrote(rel)
	return nil
}

func (b *Box) imageInfo(_ context.Context, args json.RawMessage) Result {
	var a struct{ Path string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	_, d, err := b.loadVimg(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	used := make([]bool, len(d.Palette))
	for _, f := range d.Frames {
		for _, l := range f.Layers {
			for _, p := range l.Pix {
				used[p] = true
			}
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%dx%d pixels, %d colors in the palette\nused colors:", d.W, d.H, len(d.Palette))
	for i, c := range d.Palette {
		if used[i] {
			fmt.Fprintf(&sb, " %d:%s", i, colorName(c))
		}
	}
	sb.WriteString("\nframes:\n")
	for i, f := range d.Frames {
		fmt.Fprintf(&sb, "  %d %q:", i, f.Name)
		for k, l := range f.Layers {
			fmt.Fprintf(&sb, " [%d %q", k, l.Name)
			if !l.Visible {
				sb.WriteString(" hidden")
			}
			if l.Opacity != 255 {
				fmt.Fprintf(&sb, " opacity %d", l.Opacity)
			}
			sb.WriteString("]")
		}
		sb.WriteString("\n")
	}
	for _, an := range d.Anims {
		fmt.Fprintf(&sb, "animation %q: frames %v, %d ms each\n", an.Name, an.Frames, an.DurationMs)
	}
	return Text("%s", sb.String())
}

func colorName(c color.NRGBA) string {
	if c.A == 0 {
		return "clear"
	}
	return strings.ToLower(vimg.FormatColor(c))
}

// pngOf returns the picture as an enlarged PNG.
func pngOf(img image.Image) []byte {
	bd := img.Bounds()
	side := max(bd.Dx(), bd.Dy())
	zoom := max(1, maxViewSide/max(side, 1))
	out := image.NewNRGBA(image.Rect(0, 0, bd.Dx()*zoom, bd.Dy()*zoom))
	for y := 0; y < out.Bounds().Dy(); y++ {
		for x := 0; x < out.Bounds().Dx(); x++ {
			c := color.NRGBAModel.Convert(img.At(bd.Min.X+x/zoom, bd.Min.Y+y/zoom)).(color.NRGBA)
			if c.A < 255 { // a checkerboard under transparency
				bg := uint8(200)
				if (x/zoom+y/zoom)%2 == 0 {
					bg = 235
				}
				a := int(c.A)
				c = color.NRGBA{uint8((int(c.R)*a + int(bg)*(255-a)) / 255), uint8((int(c.G)*a + int(bg)*(255-a)) / 255), uint8((int(c.B)*a + int(bg)*(255-a)) / 255), 255}
			}
			out.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, out)
	return buf.Bytes()
}

func (b *Box) imageView(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path         string
		Frame, Layer *int
		Mode         string
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	if strings.HasSuffix(strings.ToLower(a.Path), ".png") {
		rel, err := relPath(a.Path)
		if err != nil {
			return Fail("%v", err)
		}
		data, err := b.Root.ReadFile(rel, 16<<20)
		if err != nil {
			return Fail("%v", err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return Fail("%s: %v", rel, err)
		}
		return Result{Parts: []Part{{Text: fmt.Sprintf("%s, %dx%d", rel, img.Bounds().Dx(), img.Bounds().Dy())}, {PNG: pngOf(img)}}}
	}
	_, d, err := b.loadVimg(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	fi := 0
	if a.Frame != nil {
		fi = *a.Frame
	}
	if fi < 0 || fi >= len(d.Frames) {
		return Fail("no frame %d (there are %d)", fi, len(d.Frames))
	}
	var img *image.NRGBA
	var pix func(x, y int) int
	title := fmt.Sprintf("%dx%d, frame %d %q", d.W, d.H, fi, d.Frames[fi].Name)
	if a.Layer != nil {
		l := d.Layer(fi, *a.Layer)
		if l == nil {
			return Fail("no layer %d in frame %d", *a.Layer, fi)
		}
		title += fmt.Sprintf(", layer %d %q", *a.Layer, l.Name)
		img = image.NewNRGBA(image.Rect(0, 0, d.W, d.H))
		for i, p := range l.Pix {
			img.SetNRGBA(i%d.W, i/d.W, d.Palette[p])
		}
		pix = func(x, y int) int { return int(l.Pix[y*d.W+x]) }
	} else {
		img = d.Flatten(fi)
		// the grid shows the topmost visible opaque index of each pixel
		pix = func(x, y int) int {
			top := -1
			for _, l := range d.Frames[fi].Layers {
				if p := int(l.Pix[y*d.W+x]); l.Visible && d.Palette[p].A > 0 {
					top = p
				}
			}
			return top
		}
	}
	mode := a.Mode
	if mode == "" {
		mode = "both"
	}
	var parts []Part
	text := title
	if mode == "grid" || mode == "both" {
		if d.W > maxGridSide || d.H > maxGridSide {
			text += fmt.Sprintf("\n(the picture is larger than %dx%d; no text grid)", maxGridSide, maxGridSide)
		} else {
			text += "\n" + grid(d, pix)
		}
	}
	parts = append(parts, Part{Text: text})
	if mode == "png" || mode == "both" {
		parts = append(parts, Part{PNG: pngOf(img)})
	}
	return Result{Parts: parts}
}

// grid writes the pixels as characters with a legend.
func grid(d *vimg.Doc, pix func(x, y int) int) string {
	sym := map[int]byte{}
	var legend []string
	next := 0
	var sb strings.Builder
	for y := 0; y < d.H; y++ {
		for x := 0; x < d.W; x++ {
			p := pix(x, y)
			if p < 0 || d.Palette[p].A == 0 {
				sb.WriteByte(transparentC)
				continue
			}
			s, ok := sym[p]
			if !ok {
				if next >= len(gridSymbols) {
					s = '#'
				} else {
					s = gridSymbols[next]
					next++
					legend = append(legend, fmt.Sprintf("%c=%s", s, colorName(d.Palette[p])))
				}
				sym[p] = s
			}
			sb.WriteByte(s)
		}
		sb.WriteByte('\n')
	}
	return "legend: . = clear, " + strings.Join(legend, ", ") + "\n" + sb.String()
}

func (b *Box) imageNew(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path string
		W, H int
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, err := relPath(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	if !strings.HasSuffix(strings.ToLower(rel), vimg.Ext) {
		return Fail("the name must end in %s", vimg.Ext)
	}
	d, err := vimg.New(a.W, a.H)
	if err != nil {
		return Fail("%v", err)
	}
	data, err := vimg.Marshal(d)
	if err != nil {
		return Fail("%v", err)
	}
	if err := b.Root.CreateNew(rel, data); err != nil {
		return Fail("cannot create %s: %v", rel, err)
	}
	b.wrote(rel)
	return Text("created %s, %dx%d, transparent", rel, a.W, a.H)
}

// colorIndex finds or adds a color: "#rrggbb", "#rrggbbaa", "clear", or a palette index.
func colorIndex(d *vimg.Doc, s string) (int, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "clear", "transparent", "none", ".":
		if i := d.TransparentIndex(); i >= 0 {
			return i, nil
		}
		s = "#00000000"
	}
	if i, err := strconv.Atoi(s); err == nil {
		if i < 0 || i >= len(d.Palette) {
			return 0, fmt.Errorf("no palette index %d", i)
		}
		return i, nil
	}
	c, err := vimg.ParseColor(s)
	if err != nil {
		return 0, err
	}
	if c.A == 0 {
		c = color.NRGBA{}
		if i := d.TransparentIndex(); i >= 0 {
			return i, nil
		}
	}
	if i := d.FindColor(c); i >= 0 {
		return i, nil
	}
	if len(d.Palette) >= vimg.MaxPalette {
		return 0, fmt.Errorf("the palette is full (256 colors); reuse a color")
	}
	d.Palette = append(d.Palette, c)
	return len(d.Palette) - 1, nil
}

func pickLayer(d *vimg.Doc, frame, layer *int) (*vimg.Layer, error) {
	fi, li := 0, 0
	if frame != nil {
		fi = *frame
	}
	if layer != nil {
		li = *layer
	}
	l := d.Layer(fi, li)
	if l == nil {
		return nil, fmt.Errorf("no layer %d in frame %d", li, fi)
	}
	return l, nil
}

func (b *Box) imagePaint(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path         string
		Frame, Layer *int
		X, Y         int
		Rows         []string
		Legend       map[string]string
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, d, err := b.loadVimg(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	l, err := pickLayer(d, a.Frame, a.Layer)
	if err != nil {
		return Fail("%v", err)
	}
	legend := map[rune]int{}
	for k, v := range a.Legend {
		r := []rune(k)
		if len(r) != 1 || r[0] == ' ' {
			return Fail("legend key %q must be one character other than space", k)
		}
		i, err := colorIndex(d, v)
		if err != nil {
			return Fail("legend %q: %v", k, err)
		}
		legend[r[0]] = i
	}
	if _, ok := legend[transparentC]; !ok {
		i, _ := colorIndex(d, "clear")
		legend[transparentC] = i
	}
	n, outside := 0, 0
	for ry, row := range a.Rows {
		for rx, ch := range []rune(row) {
			if ch == ' ' {
				continue
			}
			i, ok := legend[ch]
			if !ok {
				return Fail("row %d: character %q is not in the legend", ry, ch)
			}
			x, y := a.X+rx, a.Y+ry
			if x < 0 || y < 0 || x >= d.W || y >= d.H {
				outside++
				continue
			}
			l.Pix[y*d.W+x] = byte(i)
			n++
		}
	}
	if err := b.saveVimg(rel, d); err != nil {
		return Fail("%v", err)
	}
	msg := fmt.Sprintf("painted %d pixels in %s", n, rel)
	if outside > 0 {
		msg += fmt.Sprintf(" (%d were outside the %dx%d canvas)", outside, d.W, d.H)
	}
	return Text("%s", msg)
}

type drawOp struct {
	Op          string
	X, Y        int
	X2, Y2      int
	W, H        int
	Color, From string
	Fill        bool
}

func (b *Box) imageDraw(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path         string
		Frame, Layer *int
		Ops          []drawOp
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, d, err := b.loadVimg(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	l, err := pickLayer(d, a.Frame, a.Layer)
	if err != nil {
		return Fail("%v", err)
	}
	set := func(x, y, c int) {
		if x >= 0 && y >= 0 && x < d.W && y < d.H {
			l.Pix[y*d.W+x] = byte(c)
		}
	}
	for i, op := range a.Ops {
		c := 0
		if op.Op != "clear" {
			if c, err = colorIndex(d, op.Color); err != nil {
				return Fail("op %d: %v", i+1, err)
			}
		} else {
			c, _ = colorIndex(d, "clear")
		}
		switch op.Op {
		case "pixel":
			set(op.X, op.Y, c)
		case "line":
			line(op.X, op.Y, op.X2, op.Y2, func(x, y int) { set(x, y, c) })
		case "rect":
			for y := op.Y; y < op.Y+op.H; y++ {
				for x := op.X; x < op.X+op.W; x++ {
					if op.Fill || y == op.Y || y == op.Y+op.H-1 || x == op.X || x == op.X+op.W-1 {
						set(x, y, c)
					}
				}
			}
		case "ellipse":
			ellipse(op.X, op.Y, op.W, op.H, op.Fill, func(x, y int) { set(x, y, c) })
		case "fill":
			if op.X < 0 || op.Y < 0 || op.X >= d.W || op.Y >= d.H {
				return Fail("op %d: the point is outside the canvas", i+1)
			}
			flood(l.Pix, d.W, d.H, op.X, op.Y, byte(c))
		case "replace":
			from, err := colorIndex(d, op.From)
			if err != nil {
				return Fail("op %d: %v", i+1, err)
			}
			for k, p := range l.Pix {
				if int(p) == from {
					l.Pix[k] = byte(c)
				}
			}
		case "clear":
			for k := range l.Pix {
				l.Pix[k] = byte(c)
			}
		default:
			return Fail("op %d: unknown op %q", i+1, op.Op)
		}
	}
	if err := b.saveVimg(rel, d); err != nil {
		return Fail("%v", err)
	}
	return Text("drew %d shape(s) in %s", len(a.Ops), rel)
}

func line(x0, y0, x1, y1 int, plot func(x, y int)) {
	dx, dy := abs(x1-x0), -abs(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	e := dx + dy
	for n := 0; n < 20000; n++ {
		plot(x0, y0)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * e
		if e2 >= dy {
			e += dy
			x0 += sx
		}
		if e2 <= dx {
			e += dx
			y0 += sy
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ellipse plots the ellipse inscribed in the box (x, y, w, h).
func ellipse(x, y, w, h int, fill bool, plot func(x, y int)) {
	if w <= 0 || h <= 0 {
		return
	}
	cx, cy := float64(w)/2, float64(h)/2
	in := func(px, py int) bool {
		dx, dy := (float64(px)+0.5-cx)/cx, (float64(py)+0.5-cy)/cy
		return dx*dx+dy*dy <= 1
	}
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			if !in(px, py) {
				continue
			}
			if fill || !in(px-1, py) || !in(px+1, py) || !in(px, py-1) || !in(px, py+1) {
				plot(x+px, y+py)
			}
		}
	}
}

func flood(pix []byte, w, h, x, y int, c byte) {
	from := pix[y*w+x]
	if from == c {
		return
	}
	stack := []int{y*w + x}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if pix[i] != from {
			continue
		}
		pix[i] = c
		px, py := i%w, i/w
		if px > 0 {
			stack = append(stack, i-1)
		}
		if px < w-1 {
			stack = append(stack, i+1)
		}
		if py > 0 {
			stack = append(stack, i-w)
		}
		if py < h-1 {
			stack = append(stack, i+w)
		}
	}
}

type editOp struct {
	Op           string
	Name         string
	Frame, Layer int
	Copy         *int
	Visible      *bool
	Opacity      *int
	Frames       []int
	Ms           int
	Index        int
	Color        string
	W, H         int
}

func (b *Box) imageEdit(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path string
		Ops  []editOp
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, d, err := b.loadVimg(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	blank := byte(d.BlankIndex())
	newLayer := func(name string) *vimg.Layer {
		l := &vimg.Layer{Name: name, Visible: true, Opacity: 255, Pix: make([]byte, d.W*d.H)}
		for i := range l.Pix {
			l.Pix[i] = blank
		}
		return l
	}
	frameOK := func(i int) bool { return i >= 0 && i < len(d.Frames) }
	for i, op := range a.Ops {
		bad := func(f string, v ...any) Result { return Fail("op %d (%s): %s", i+1, op.Op, fmt.Sprintf(f, v...)) }
		switch op.Op {
		case "add_frame":
			name := op.Name
			if name == "" {
				name = fmt.Sprintf("Frame %d", len(d.Frames)+1)
			}
			f := &vimg.Frame{Name: name}
			if op.Copy != nil {
				if !frameOK(*op.Copy) {
					return bad("no frame %d", *op.Copy)
				}
				for _, l := range d.Frames[*op.Copy].Layers {
					cp := *l
					cp.Pix = append([]byte(nil), l.Pix...)
					f.Layers = append(f.Layers, &cp)
				}
			} else {
				f.Layers = []*vimg.Layer{newLayer("Layer 1")}
			}
			d.Frames = append(d.Frames, f)
		case "remove_frame":
			if !frameOK(op.Frame) || len(d.Frames) == 1 {
				return bad("cannot remove frame %d", op.Frame)
			}
			d.Frames = append(d.Frames[:op.Frame], d.Frames[op.Frame+1:]...)
			for k := range d.Anims { // animations keep pointing at the same frames
				var fr []int
				for _, f := range d.Anims[k].Frames {
					if f == op.Frame {
						continue
					}
					if f > op.Frame {
						f--
					}
					fr = append(fr, f)
				}
				d.Anims[k].Frames = fr
			}
			kept := d.Anims[:0]
			for _, an := range d.Anims {
				if len(an.Frames) > 0 {
					kept = append(kept, an)
				}
			}
			d.Anims = kept
		case "rename_frame":
			if !frameOK(op.Frame) {
				return bad("no frame %d", op.Frame)
			}
			d.Frames[op.Frame].Name = op.Name
		case "add_layer":
			if !frameOK(op.Frame) {
				return bad("no frame %d", op.Frame)
			}
			name := op.Name
			if name == "" {
				name = fmt.Sprintf("Layer %d", len(d.Frames[op.Frame].Layers)+1)
			}
			d.Frames[op.Frame].Layers = append(d.Frames[op.Frame].Layers, newLayer(name))
		case "remove_layer":
			if d.Layer(op.Frame, op.Layer) == nil || len(d.Frames[op.Frame].Layers) == 1 {
				return bad("cannot remove layer %d of frame %d", op.Layer, op.Frame)
			}
			ls := d.Frames[op.Frame].Layers
			d.Frames[op.Frame].Layers = append(ls[:op.Layer], ls[op.Layer+1:]...)
		case "layer":
			l := d.Layer(op.Frame, op.Layer)
			if l == nil {
				return bad("no layer %d in frame %d", op.Layer, op.Frame)
			}
			if op.Visible != nil {
				l.Visible = *op.Visible
			}
			if op.Opacity != nil {
				l.Opacity = *op.Opacity
			}
			if op.Name != "" {
				l.Name = op.Name
			}
		case "anim":
			ms := op.Ms
			if ms == 0 {
				ms = vimg.DefaultMs
			}
			an := vimg.Anim{Name: op.Name, DurationMs: ms, Frames: op.Frames}
			replaced := false
			for k := range d.Anims {
				if d.Anims[k].Name == op.Name {
					d.Anims[k], replaced = an, true
				}
			}
			if !replaced {
				d.Anims = append(d.Anims, an)
			}
		case "remove_anim":
			kept := d.Anims[:0]
			for _, an := range d.Anims {
				if an.Name != op.Name {
					kept = append(kept, an)
				}
			}
			d.Anims = kept
		case "palette":
			if op.Index < 0 || op.Index >= len(d.Palette) {
				return bad("no palette index %d", op.Index)
			}
			c, err := vimg.ParseColor(op.Color)
			if err != nil {
				return bad("%v", err)
			}
			d.Palette[op.Index] = c
		case "resize":
			if op.W < 1 || op.H < 1 || op.W > vimg.MaxSide || op.H > vimg.MaxSide || op.W*op.H > vimg.MaxPixels {
				return bad("size %dx%d out of limits", op.W, op.H)
			}
			for _, f := range d.Frames {
				for _, l := range f.Layers {
					pix := make([]byte, op.W*op.H)
					for k := range pix {
						pix[k] = blank
					}
					for y := 0; y < min(d.H, op.H); y++ {
						copy(pix[y*op.W:y*op.W+min(d.W, op.W)], l.Pix[y*d.W:])
					}
					l.Pix = pix
				}
			}
			d.W, d.H = op.W, op.H
		default:
			return bad("unknown op")
		}
	}
	if err := b.saveVimg(rel, d); err != nil {
		return Fail("not saved: %v", err)
	}
	return Text("changed %s: %d op(s)", rel, len(a.Ops))
}
