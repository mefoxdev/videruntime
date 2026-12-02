// Command vide-run runs a ViDe2D game in its own process.
//
//	vide-run [-root dir] [-seed n] [-saves dir] <project.vide.json | scene file>
//
// TrueDSL scripts run; "print" output and script errors go to stderr. Escape
// is an ordinary key for the scripts; quit with Ctrl+Q or by closing the window.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/videruntime/internal/runtime"
)

func main() {
	root := flag.String("root", "", "project root; must contain the scene file (default: the scene file's folder)")
	seed := flag.Uint64("seed", 0, "random seed for scripts, 0 is a valid seed (default: taken from the clock and printed, so a game can be replayed)")
	drive := flag.String("drive", "", "development tool: run the steps file (synthetic mouse and keyboard input, screenshots); see docs/ui.md")
	shots := flag.String("shots", "", "with -drive: an existing directory for the screenshots of the game's own frame")
	saves := flag.String("saves", "", "folder for the memory of games (remember/recall); default: <user config dir>/vide2d/saves")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: vide-run [-root dir] [-seed n] [-saves dir] [-drive steps.json -shots dir] <project.vide.json | scene file>")
		flag.PrintDefaults()
		fmt.Fprintln(os.Stderr, "quit: Ctrl+Q or close the window (Escape is passed to the scripts)")
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if *root == "" {
		// Without -root the scene's folder is the root. For a scene inside
		// game/scenes that would silently give a project without its objects:
		// refuse with a clear message instead.
		if msg := projfs.NestedHint(flag.Arg(0)); msg != "" {
			fmt.Fprintln(os.Stderr, "vide-run:", msg)
			os.Exit(2)
		}
	}
	seedGiven := false
	flag.Visit(func(f *flag.Flag) { seedGiven = seedGiven || f.Name == "seed" })
	if !seedGiven {
		// The clock is read here, at the edge, never inside the script engine.
		*seed = uint64(time.Now().UnixNano())
		fmt.Fprintln(os.Stderr, "vide-run: random seed", *seed)
	}
	projectRoot, _, err := projfs.OpenRoot(flag.Arg(0), *root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vide-run:", err)
		os.Exit(1)
	}
	opts := runtime.Options{
		Scripts: true,
		Seed:    *seed,
		Log:     func(msg string) { fmt.Fprintln(os.Stderr, msg) },
	}.WithDevices(projectRoot, *saves)
	w, src, err := runtime.Load(flag.Arg(0), *root, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vide-run:", err)
		os.Exit(1)
	}
	game := runtime.NewGame(w, src)
	if *drive != "" {
		// Development tool, explicit flag only: scripted input and screenshots.
		data, err := runtime.ReadSteps(*drive)
		if err == nil {
			var steps []runtime.Step
			if steps, err = runtime.ParseSteps(data); err == nil {
				err = game.EnableDrive(steps, *shots)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "vide-run:", err)
			os.Exit(2)
		}
	} else if *shots != "" {
		fmt.Fprintln(os.Stderr, "vide-run: -shots needs -drive")
		os.Exit(2)
	}
	if err := game.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "vide-run:", err)
		os.Exit(1)
	}
}
