package runtime

// Release frees the GPU images the renderer holds (the cached textures of UI
// images and the 3×3 white image) and empties its caches. Reset only forgets
// them, which is right while the same game goes on; an editor that makes a new
// renderer for every preview calls Release on the old one first. The renderer
// can still be used afterwards (it builds what it needs again).
func (r *UIRenderer) Release() {
	for _, img := range r.tex {
		if img != nil {
			img.Deallocate()
		}
	}
	if r.white != nil {
		r.white.Deallocate()
		r.white = nil
	}
	r.Reset()
}
