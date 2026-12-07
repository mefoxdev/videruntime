// Command vide-run runs a ViDe2D game in its own process.
//
//	vide-run [-root dir] [-seed n] [-saves dir] [-host addr] <project.vide.json | scene file>
//	vide-run -join host:port [-root dir] <project.vide.json>
//	vide-run -server addr [-root dir] [-seed n] [-saves dir] <project.vide.json | scene file>
//
// Every game is a network game run by a server; the computer that starts a
// game runs the server itself and plays on it as player 1 (-host also lets
// others join). -join plays on someone else's server: the client only sends
// its keys, the server decides everything. -server runs a server without a
// window or a local player. See docs/network.md.
//
// TrueDSL scripts run; "print" output and script errors go to stderr. Escape
// is an ordinary key for the scripts; quit with Ctrl+Q or by closing the window.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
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
	host := flag.String("host", "", "also let other players join this game over the network at addr (\":7777\")")
	join := flag.String("join", "", "join the game of the server at host:port (the same game must be here)")
	server := flag.String("server", "", "run a server without a window or a local player at addr (\":7777\")")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: vide-run [-root dir] [-seed n] [-saves dir] [-host addr] [-drive steps.json -shots dir] <project.vide.json | scene file>")
		fmt.Fprintln(os.Stderr, "       vide-run -join host:port [-root dir] <project.vide.json>")
		fmt.Fprintln(os.Stderr, "       vide-run -server addr [-root dir] [-seed n] [-saves dir] <project.vide.json | scene file>")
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
	logf := func(msg string) { fmt.Fprintln(os.Stderr, msg) }
	if *join != "" {
		addr := withPort(*join)
		c, err := runtime.Dial(addr, projectRoot)
		if err != nil {
			fmt.Fprintln(os.Stderr, "vide-run:", err)
			os.Exit(1)
		}
		g := runtime.NewClientGame(c, runtime.NewSource(projectRoot), runtime.NewDeviceAudio(logf))
		if err := g.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "vide-run:", err)
			os.Exit(1)
		}
		return
	}
	opts := runtime.Options{
		Scripts: true,
		Seed:    *seed,
		Log:     func(msg string) { fmt.Fprintln(os.Stderr, msg) },
	}.WithDevices(projectRoot, *saves)
	if *server != "" {
		opts.Audio = nil // a server makes no sound
	}
	w, src, err := runtime.Load(flag.Arg(0), *root, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vide-run:", err)
		os.Exit(1)
	}
	if *server != "" {
		s, err := runtime.NewServer(w, projectRoot, false, logf)
		if err == nil {
			err = s.Listen(withPort(*server))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "vide-run:", err)
			os.Exit(1)
		}
		stop := make(chan struct{})
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		go func() { <-sig; close(stop) }()
		if err := s.Serve(stop); err != nil && err != runtime.ErrServerClosed {
			fmt.Fprintln(os.Stderr, "vide-run:", err)
			os.Exit(1)
		}
		return
	}
	game, err := runtime.NewHostGame(w, src, projectRoot, logf)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vide-run:", err)
		os.Exit(1)
	}
	if *host != "" {
		if err := game.Server().Listen(withPort(*host)); err != nil {
			fmt.Fprintln(os.Stderr, "vide-run:", err)
			os.Exit(1)
		}
	}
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

// withPort adds the default port to an address without one ("192.168.1.5"
// -> "192.168.1.5:7777", "" or ":" -> ":7777").
func withPort(addr string) string {
	if addr == "" || addr == ":" {
		return ":" + strconv.Itoa(runtime.DefaultPort)
	}
	if !strings.Contains(addr, ":") || (strings.Count(addr, ":") > 1 && !strings.Contains(addr, "]")) {
		if strings.Count(addr, ":") > 1 {
			return "[" + addr + "]:" + strconv.Itoa(runtime.DefaultPort) // bare IPv6
		}
		return addr + ":" + strconv.Itoa(runtime.DefaultPort)
	}
	return addr
}
