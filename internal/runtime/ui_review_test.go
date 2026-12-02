package runtime

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mefoxdev/vide-formats/project"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
	"github.com/mefoxdev/videruntime/internal/uilayout"
	"github.com/mefoxdev/vide-formats/uispec"
)

func pngBytes(w, h int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func plainUI(t *testing.T, fsys uispec.FS, extra string) (*UI, *[]string) {
	t.Helper()
	sc, err := project.Unmarshal([]byte(uiDoc(canvas(uiNode("Label", "L", `"text":"x"`, "")), extra)))
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	u := NewUI(sc, fsys, func(m string) { log = append(log, m) })
	u.BuildScene(sc.Root)
	return u, &log
}

func TestEveryPanicKindIsLoggedWithAStack(t *testing.T) {
	u, log := plainUI(t, nil, "")
	// 2000 broken images and 300 broken themes must not use up the budget of panic reports
	for i := 0; i < 2000; i++ {
		u.warnOnce(fmt.Sprintf("image a%d.png", i), "bad image %d", i)
	}
	for i := 0; i < 300; i++ {
		u.warnOnce(fmt.Sprintf("theme t%d", i), "bad theme %d", i)
	}
	before := len(*log)
	if before > 20+20+4+4 { // a category logs its first 20 messages, then every 10th, 100th ...
		t.Fatalf("%d lines for 2300 warnings", before)
	}
	u.reportPanic("draw", "boom A", []byte("STACK-A"))
	u.reportPanic("layout", "boom B", []byte("STACK-B"))
	u.reportPanic("update", fmt.Errorf("boom C"), []byte("STACK-C"))
	got := strings.Join((*log)[before:], "\n")
	for _, want := range []string{"boom A", "STACK-A", "boom B", "STACK-B", "boom C", "STACK-C"} {
		if !strings.Contains(got, want) {
			t.Fatalf("panic report lacks %q:\n%s", want, got)
		}
	}
	// repeats of the same panic are not logged again
	n := len(*log)
	for i := 0; i < 100; i++ {
		u.reportPanic("draw", "boom A", []byte("STACK-A"))
	}
	if len(*log) != n {
		t.Fatal("the same panic logged repeatedly")
	}
}

func TestMoreThan200DistinctWarnings(t *testing.T) {
	u, log := plainUI(t, nil, "")
	for i := 0; i < 1000; i++ {
		u.warnOnce(fmt.Sprintf("image x%d", i), "m%d", i)
	}
	if len(*log) < 20 || len(*log) > 40 {
		t.Fatalf("%d lines", len(*log))
	}
	// after the dedupe set was reset, a late warning of another category still gets through
	u.warnOnce("font late", "late font warning")
	if !strings.Contains((*log)[len(*log)-1], "late font warning") {
		t.Fatal("another category was starved")
	}
}

func TestTreePanicIsReportedByTheUI(t *testing.T) {
	u, log := plainUI(t, nil, "")
	u.Tree.Layout()
	// a node with a nil child makes the hit test panic
	root := u.Tree.Roots[0]
	root.Kids = append(root.Kids, nil)
	u.Tree.Update(nilInput())
	if !strings.Contains(strings.Join(*log, "\n"), "Паника в интерфейсе (update)") {
		t.Fatalf("log: %v", *log)
	}
}

func TestMoreThan1024ImagesAndBoundedBytes(t *testing.T) {
	m := fstest.MapFS{}
	for i := 0; i < 1100; i++ {
		m[fmt.Sprintf("assets/i%d.png", i)] = &fstest.MapFile{Data: pngBytes(2, 2)}
	}
	reads := 0
	u, _ := plainUI(t, countFS{uispec.FromIOFS(m), &reads}, "")
	for i := 0; i < 1100; i++ {
		if _, err := u.Image(fmt.Sprintf("assets/i%d.png", i)); err != nil {
			t.Fatal(err)
		}
	}
	after := reads
	for i := 0; i < 1100; i++ {
		u.Image(fmt.Sprintf("assets/i%d.png", i))
	}
	if reads != after {
		t.Fatalf("%d images were decoded again although they fit in the budget", reads-after)
	}
	// a small byte budget evicts the least recently used images
	u.maxImgBytes = 100 * 16 // 100 images of 2x2x4 bytes
	u.imgs = map[string]*uiImage{}
	u.imgBytes = 0
	for i := 0; i < 300; i++ {
		u.Image(fmt.Sprintf("assets/i%d.png", i))
		u.Image("assets/i0.png") // always in use: must survive
	}
	if u.imgBytes > u.maxImgBytes || len(u.imgs) > 100 {
		t.Fatalf("bytes %d images %d", u.imgBytes, len(u.imgs))
	}
	if _, ok := u.imgs["assets/i0.png"]; !ok {
		t.Fatal("the hot image was evicted")
	}
}

type countFS struct {
	uispec.FS
	n *int
}

func (c countFS) ReadFile(rel string, max int64) ([]byte, error) {
	*c.n++
	return c.FS.ReadFile(rel, max)
}

func TestFailedImagesAndThemesAreRetried(t *testing.T) {
	m := fstest.MapFS{}
	u, _ := plainUI(t, uispec.FromIOFS(m), "")
	now := time.Unix(1000, 0)
	u.clock = func() time.Time { return now }
	if _, err := u.Image("assets/late.png"); err == nil {
		t.Fatal("missing image loaded")
	}
	m["assets/late.png"] = &fstest.MapFile{Data: pngBytes(3, 3)}
	if _, err := u.Image("assets/late.png"); err == nil {
		t.Fatal("failure was not remembered")
	}
	now = now.Add(retryAfter + time.Second)
	if _, err := u.Image("assets/late.png"); err != nil {
		t.Fatalf("image added later is not picked up: %v", err)
	}
	// the same for a theme
	if th := u.Theme("game/themes/x.vide.json"); th != nil {
		t.Fatal("missing theme loaded")
	}
	m["game/themes/x.vide.json"] = &fstest.MapFile{Data: uispec.DefaultThemeJSON()}
	if u.Theme("game/themes/x.vide.json") != nil {
		t.Fatal("theme failure not remembered")
	}
	now = now.Add(retryAfter + time.Second)
	if u.Theme("game/themes/x.vide.json") == nil {
		t.Fatal("theme added later is not picked up")
	}
	// failures are bounded
	for i := 0; i < 3000; i++ {
		u.Image(fmt.Sprintf("assets/none%d.png", i))
	}
	if len(u.imgFail) > maxImageFailures {
		t.Fatalf("%d failures kept", len(u.imgFail))
	}
}

func TestThemesBeyondTheLimitAreNotRereadEveryCall(t *testing.T) {
	m := fstest.MapFS{}
	for i := 0; i < maxThemes+10; i++ {
		m[fmt.Sprintf("game/themes/t%d.vide.json", i)] = &fstest.MapFile{Data: uispec.DefaultThemeJSON()}
	}
	reads := 0
	u, _ := plainUI(t, countFS{uispec.FromIOFS(m), &reads}, "")
	for i := 0; i < maxThemes+10; i++ {
		u.Theme(fmt.Sprintf("game/themes/t%d.vide.json", i))
	}
	before := reads
	last := fmt.Sprintf("game/themes/t%d.vide.json", maxThemes+9)
	for i := 0; i < 50; i++ {
		if u.Theme(last) == nil {
			t.Fatal("theme lost")
		}
	}
	if reads != before {
		t.Fatalf("the 74th theme was read %d more times", reads-before)
	}
	if len(u.themes) > maxThemes {
		t.Fatalf("%d themes", len(u.themes))
	}
}

func TestFaceKeyIncludesPixelScale(t *testing.T) {
	var sheet bytes.Buffer
	png.Encode(&sheet, image.NewNRGBA(image.Rect(0, 0, 8, 4)))
	fsys := uispec.FromIOFS(fstest.MapFS{
		"game/themes/t.vide.json": {Data: []byte(`{"version":7,"type":"theme","theme":{"fonts":{"p1":{"file":"f.pxfont.json","scale":1},"p3":{"file":"f.pxfont.json","scale":3}}}}`)},
		"f.pxfont.json":           {Data: []byte(`{"version":1,"image":"f.png","cell_w":4,"cell_h":4,"chars":"AB"}`)},
		"f.png":                   {Data: sheet.Bytes()},
	})
	u, _ := plainUI(t, fsys, `"theme":"game/themes/t.vide.json",`)
	l := u.Tree.Find("L")
	l.P.Font = "p1"
	w1 := u.faceFor(l, u.chainOf(l)).Width("AB")
	l.P.Font = "p3"
	w3 := u.faceFor(l, u.chainOf(l)).Width("AB")
	if w1 == w3 || w3 != 3*w1 {
		t.Fatalf("faces with different pixel scales share a cache entry: %v %v", w1, w3)
	}
}

func nilInput() *uilayout.Input { return &uilayout.Input{} }

func scriptsFor(t *testing.T, body string, ui string) (*World, *logSink) {
	t.Helper()
	scene := uiDoc(canvas(ui), "")
	return uiWorld(t, nil, map[string]string{"s": body}, scene)
}

func TestScriptFontSizeAndLimits(t *testing.T) {
	w, sink := scriptsFor(t, "when start\n\tvar l = find(\"L\")\n\tvar before = l.font_size\n\tl.font_size += 5\n\tprint \"fs {before} {l.font_size}\"\n\tl.font_size = 0\n\tprint \"reset {l.font_size}\"\n"+
		"\tl.text = \"ok\"\n", uiNode("Label", "L", `"text":"x"`, `,"script":"scripts/s.tdsl"`))
	steps(t, w, 2)
	if sink.count("fs 15 20") != 1 || sink.count("reset 15") != 1 {
		t.Fatalf("font_size read/write:\n%s", sink.all())
	}
	if find(w, "L").ui.P.FontSize != 0 {
		t.Fatal("0 did not reset the size")
	}
}

func TestScriptTextCaps(t *testing.T) {
	long := strings.Repeat("x", 600)
	w, sink := scriptsFor(t, "when start\n\tvar l = find(\"L\")\n\tl.tooltip = \""+long+"\"\n\tl.placeholder = \"ok\"\n", uiNode("TextInput", "L", "", `,"script":"scripts/s.tdsl"`))
	steps(t, w, 2)
	if !strings.Contains(sink.all(), "TD309") {
		t.Fatalf("tooltip over the limit accepted:\n%s", sink.all())
	}
	if find(w, "L").ui.P.Tooltip != "" {
		t.Fatal("tooltip stored")
	}
}

func TestItemsGetterReturnsFullRows(t *testing.T) {
	w, sink := scriptsFor(t, "var out = \"\"\nwhen start\n\tself.items = [\"plain\", [\"t\", \"s\", \"assets/x.png\"]]\n\tvar back = self.items\n\tadd \"extra\" to back\n\tout = \"{back.length} {self.items.length} {back[2][2]}\"\n\tprint out\n",
		uiNode("ItemList", "L", "", `,"script":"scripts/s.tdsl"`))
	steps(t, w, 2)
	if sink.count("3 2 s") != 1 {
		t.Fatalf("rows or copy semantics:\n%s", sink.all())
	}
	_ = vm.KList
}

func TestScriptCoordinateClamp(t *testing.T) {
	w, sink := scriptsFor(t, "when start\n\tself.x = 900000000\n\tself.width = 900000000\n", uiNode("Panel", "P", "", `,"script":"scripts/s.tdsl"`))
	steps(t, w, 2)
	p := find(w, "P").ui
	for _, o := range p.P.Offsets {
		if o > uispec.MaxCoord || o < -uispec.MaxCoord {
			t.Fatalf("offset %v beyond the format limit", o)
		}
	}
	if p.P.MinW > uispec.MaxCoord {
		t.Fatal("width")
	}
	_ = sink
}

func BenchmarkUIIdleFrame(b *testing.B) {
	sc, _ := project.Unmarshal([]byte(uiDoc(canvas(uiNode("TextInput", "T", `"text":"hello"`, "")), "")))
	u := NewUI(sc, nil, nil)
	u.BuildScene(sc.Root)
	u.SetWindow(800, 600, 1)
	u.Tree.Layout()
	in := nilInput()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		u.Update(in)
	}
}
