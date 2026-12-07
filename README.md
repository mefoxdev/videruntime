# ViDe Runtime

Go library for running ViDe projects and playing standalone 2D animations.

```sh
go get github.com/mefoxdev/videruntime
```

Import the package as `vide`:

```go
import vide "github.com/mefoxdev/videruntime"
```

## Run a project

`vide.Run()` reads `project.vide.json` from the current working directory, opens the game window, and blocks until it closes. Call it from your main goroutine; Ebitengine requires the main OS thread.

```go
// main.go
package main

import (
	"log"

	vide "github.com/mefoxdev/videruntime"
)

func main() {
	if err := vide.Run(); err != nil {
		log.Fatal(err)
	}
}
```

To select a project file explicitly, use `vide.RunFile(path)`:

```go
// main.go
package main

import (
	"log"

	vide "github.com/mefoxdev/videruntime"
)

func main() {
	if err := vide.RunFile("my-game/project.vide.json"); err != nil {
		log.Fatal(err)
	}
}
```

## Network games

Every game runs on a server; `vide.Run` starts one on this computer and plays on it as player 1.
The server decides everything, a client only sends its keys:

```go
vide.Host("project.vide.json", ":7777")          // play and let others join
vide.Join("192.168.1.5:7777", "project.vide.json") // play on someone else's server
vide.Serve("project.vide.json", ":7777", stop)      // a server without a window
```

The same with `vide-run`: `-host :7777`, `-join 192.168.1.5`, `-server :7777`. The object tagged
`player` becomes each player's hero. See [docs/network.md](docs/network.md); the TrueDSL side
(animations, light, camera, players) is in [docs/truedsl/extensions.md](docs/truedsl/extensions.md).

## AI agent and MCP

`videx` is the AI agent of ViDE for the terminal (any OpenAI-compatible model)
and an MCP server that gives other agents the project's tools: files, scenes
edited node by node, Vimg pictures, Vtune songs, check, headless playtest with
screenshots, and a git history of every save on the branch `vide/autosave`
with a review before anything reaches your branch.

```sh
go install ./cmd/videx
videx setup                          # address, model, key
videx -C examples/platformer ask "make the hero jump higher"
videx -C examples/platformer mcp     # for Claude Code, Cursor, ...
```

See [docs/agent.md](docs/agent.md).

## Play an animation

`vide.Animate2D(path)` plays a standalone `.vimg` animation without a project file. Use `vide.Animate2DWithSound(path, soundPath)` with a separate WAV, MP3 or OGG file (played once while the animation loops):

```go
// main.go
package main

import (
	"log"

	vide "github.com/mefoxdev/videruntime"
)

func main() {
	if err := vide.Animate2D("assets/hero.vimg"); err != nil {
		log.Fatal(err)
	}
	// Alternatively, with sound:
	// if err := vide.Animate2DWithSound("assets/hero.vimg", "assets/theme.wav"); err != nil {
	// 	log.Fatal(err)
	// }
}
```

Go identifiers cannot start with a digit, so `vide.2d.animate` is not valid Go syntax. Use `vide.Animate2D` or `vide.Animate2DWithSound` instead. Each of these entry points returns an `error`; check and handle it as in the examples above.

To embed an animation in an existing Ebitengine game instead of opening a
separate window, use `animation2d.Load(path, animation2d.Options{})`. It returns
an `*animation2d.Player` implementing `ebiten.Game`; you can also call its
`Update` and `Draw` methods from your own game loop. Pass
`animation2d.Options{AudioPath: "assets/theme.wav"}` for sound, and call
`player.Close()` when finished.

## License

ViDe Runtime source code is Copyright © 2026 mefoxdev and licensed under the
[GNU Affero General Public License v3.0 only](LICENSE). It was extracted from
[ViDe2D](https://github.com/mefoxdev/ViDe2D) at commit
`e2dde8c8134241fbd557bacce9aca4606f71962b` (previously GPLv3).
Applications that incorporate the runtime must comply with the AGPLv3; review
its terms before integrating the library into a project.

The bundled Noto Sans font retains its [SIL OFL 1.1 license](internal/uifont/fonts/OFL.txt).
External Go modules retain their own licenses; see [third-party notices](THIRD_PARTY.md).
The provenance and licensing of binary demo assets in `examples/` should be
confirmed before redistributing them separately.
