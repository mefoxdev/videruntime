package uifont

import (
	"fmt"
	"strings"

	"github.com/mefoxdev/vide-formats/uispec"
)

// Font makes faces of a given size in device pixels.
type Font interface {
	Face(px float64) Face
}

// Registry loads the fonts a project names, once each, through a uispec.FS.
// Failures are remembered too, so a broken file is read once. Not safe for
// concurrent use (the UI runs on the game goroutine).
type Registry struct {
	fs     uispec.FS
	def    *VectorFont
	fonts  map[string]Font
	failed map[string]error
}

// NewRegistry returns a registry reading from fs (nil: only the built-in font).
func NewRegistry(fs uispec.FS) *Registry {
	return &Registry{fs: fs, fonts: map[string]Font{}, failed: map[string]error{}}
}

// Default is the built-in font.
func (r *Registry) Default() Font {
	if r.def == nil {
		f, err := NewVector(DefaultTTF)
		if err != nil {
			panic("built-in font: " + err.Error())
		}
		r.def = f
	}
	return r.def
}

// Load returns the font in file ("" = built-in). ".ttf" and ".otf" are vector
// fonts, a name ending in ".pxfont.json" is a pixel font.
func (r *Registry) Load(file string) (Font, error) {
	if file == "" {
		return r.Default(), nil
	}
	if f, ok := r.fonts[file]; ok {
		return f, nil
	}
	if err, bad := r.failed[file]; bad {
		return nil, err
	}
	f, err := r.load(file)
	if err != nil {
		err = fmt.Errorf("font %s: %w", file, err)
		r.failed[file] = err
		return nil, err
	}
	if len(r.fonts) >= uispec.MaxThemeFonts {
		return nil, fmt.Errorf("font %s: more than %d fonts are loaded", file, uispec.MaxThemeFonts)
	}
	r.fonts[file] = f
	return f, nil
}

func (r *Registry) load(file string) (Font, error) {
	if r.fs == nil {
		return nil, fmt.Errorf("no project to load fonts from")
	}
	if !uispec.CleanRel(file) {
		return nil, fmt.Errorf("bad path")
	}
	lower := strings.ToLower(file)
	switch {
	case strings.HasSuffix(lower, BitmapExt):
		data, err := r.fs.ReadFile(file, uispec.MaxThemeBytes)
		if err != nil {
			return nil, err
		}
		spec, err := ParseBitmapSpec(data)
		if err != nil {
			return nil, err
		}
		pngData, err := r.fs.ReadFile(spec.Image, 16<<20)
		if err != nil {
			return nil, err
		}
		img, err := DecodeSheet(pngData)
		if err != nil {
			return nil, err
		}
		return NewBitmap(spec, img)
	case strings.HasSuffix(lower, ".ttf"), strings.HasSuffix(lower, ".otf"):
		data, err := r.fs.ReadFile(file, uispec.MaxFontBytes)
		if err != nil {
			return nil, err
		}
		return NewVector(data)
	}
	return nil, fmt.Errorf("unknown font type (use .ttf, .otf or %s)", BitmapExt)
}
