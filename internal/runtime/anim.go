package runtime

import (
	"strings"

	"github.com/mefoxdev/vide-formats/vimg"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
)

// Animations of .vimg sprites. A sprite whose image is a .vimg with named
// animations plays the first of them from the moment it appears; the script
// property "animation" switches to another one ("" stops on frame 0).
// Assigning the name that already plays does not restart it, so
// `animation = "walk"` may run in every step.
//
// The shown frame is part of the simulation: it is counted in steps (World
// .Tick), not in wall-clock time, so every computer of a network game shows
// the same frame, and it is what the server sends to the clients.

// maxVimgDocs bounds the .vimg documents a Source keeps.
const maxVimgDocs = 256

// Vimg returns the .vimg document at the project-relative path rel (cached),
// or nil if rel is not a .vimg or cannot be read.
func (s *Source) Vimg(rel string) *vimg.Doc {
	if !strings.EqualFold(pathExt(rel), vimg.Ext) {
		return nil
	}
	if d, ok := s.vimgs[rel]; ok {
		return d
	}
	var d *vimg.Doc
	if data, err := s.ReadFile(rel, vimg.MaxFileBytes); err == nil {
		if doc, err := vimg.Unmarshal(data); err == nil {
			d = doc
		}
	}
	if s.vimgs == nil || len(s.vimgs) >= maxVimgDocs {
		s.vimgs = map[string]*vimg.Doc{}
	}
	s.vimgs[rel] = d
	return d
}

func pathExt(p string) string {
	if i := strings.LastIndexByte(p, '.'); i >= 0 && !strings.Contains(p[i:], "/") {
		return p[i:]
	}
	return ""
}

// startDefaultAnim puts a new sprite (or one that got a new image) on the
// first animation of its .vimg, or on frame 0 if it has none.
func (w *World) startDefaultAnim(e *Entity) {
	e.Anim, e.Frame, e.animIdx, e.AnimTick = "", 0, -1, w.Tick
	if d := w.src.Vimg(e.Texture); d != nil && len(d.Anims) > 0 {
		e.Anim, e.animIdx = d.Anims[0].Name, 0
	}
}

// setAnim is "animation = name" of a script.
func (w *World) setAnim(e *Entity, name string) error {
	if name == e.Anim {
		return nil
	}
	if name == "" {
		e.Anim, e.animIdx, e.Frame = "", -1, 0
		return nil
	}
	d := w.src.Vimg(e.Texture)
	if d == nil {
		return &vm.HostError{Code: vm.CodeWrongType, Message: "У «" + e.Name + "» картинка не .vimg: анимаций у неё нет.",
			Hint: "Анимации рисуют в Vimg; поставьте объекту картинку .vimg, например image = \"hero.vimg\"."}
	}
	for i, a := range d.Anims {
		if a.Name == name {
			e.Anim, e.animIdx, e.AnimTick = name, i, w.Tick
			return nil
		}
	}
	names := make([]string, 0, len(d.Anims))
	for _, a := range d.Anims {
		names = append(names, a.Name)
	}
	hint := "В этой картинке анимаций нет: их добавляют в Vimg."
	if len(names) > 0 {
		hint = "Есть анимации: " + strings.Join(names[:min(len(names), 8)], ", ") + "."
	}
	return &vm.HostError{Code: "TD304", Message: "В «" + e.Texture + "» нет анимации «" + name + "».", Hint: hint}
}

// advanceAnims picks the frame every animated sprite shows in this step.
func (w *World) advanceAnims() {
	w.Each(func(e *Entity) {
		if e.animIdx < 0 || e.Anim == "" {
			return
		}
		d := w.src.Vimg(e.Texture)
		if d == nil {
			e.Frame = 0
			return
		}
		ms := int((w.Tick - e.AnimTick) * 1000 / uint64(w.TickRate))
		e.Frame = d.AnimFrame(e.animIdx, ms)
	})
}
