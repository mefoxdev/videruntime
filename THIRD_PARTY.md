# Third-party components

These components retain their own licenses; the AGPLv3 grant for ViDe Runtime
does not replace their notices. The Go module dependencies are downloaded
separately rather than vendored in this source repository.

- [`github.com/mefoxdev/vide-formats`](https://github.com/mefoxdev/vide-formats):
  LGPL-3.0-or-later. Its own `LICENSE` and `COPYING` files apply.
- `internal/vtsynth`: the synthesizer of the Vtune editor
  (`github.com/mefoxdev/vtune`, `internal/synth`, commit `0e80ead`), by the
  same author, copied so that games play `.vtune` songs exactly as the editor.
- [Ebitengine](https://github.com/hajimehoshi/ebiten): Apache-2.0; retain its
  `LICENSE` and `NOTICE.md` when distributing binaries.
- [Oto](https://github.com/ebitengine/oto), `hideconsole`, `purego`, and
  `go-mp3`: Apache-2.0. Other Go dependencies have their own licenses.
- The bundled `internal/uifont/fonts/NotoSans-Regular.ttf`: SIL OFL 1.1,
  copyright Google LLC / Google Inc.; its full notice is preserved in
  [`internal/uifont/fonts/OFL.txt`](internal/uifont/fonts/OFL.txt).

Before distributing a statically linked binary, review all pinned dependencies'
license and notice requirements (including LGPL replacement/relinking
requirements for `vide-formats`) and ship the applicable notices and source.
