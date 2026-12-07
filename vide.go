// Package vide provides the public entry points for embedding the ViDe runtime.
//
// Run starts a complete ViDe project. Every game is a network game: Run runs
// the game's server on this computer and plays on it as the first player;
// Host does the same and lets others join; Join plays on someone else's
// server; Serve runs a server without a window. Animate2D and
// Animate2DWithSound play a standalone .vimg without requiring a project file.
package vide

import (
	"fmt"
	"os"
	"time"

	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/videruntime/animation2d"
	"github.com/mefoxdev/videruntime/internal/runtime"
)

// Animate2D opens a .vimg animation in its own window, without sound.
// For an animation inside an existing Ebitengine game, use animation2d.Load.
func Animate2D(path string) error {
	return animation2d.Run(path)
}

// Animate2DWithSound plays a .vimg with an external WAV, MP3 or OGG file.
// The sound plays once while the animation loops.
func Animate2DWithSound(path, soundPath string) error {
	return animation2d.RunWithAudio(path, soundPath)
}

// Run opens project.vide.json in the current directory and runs its game.
// It blocks until the window closes. For a project in another location use
// RunFile. Run must be called on the main OS thread, as required by Ebitengine.
func Run() error {
	return RunFile(projfs.ProjectFile)
}

// RunFile opens a ViDe project file or scene and runs it in a window. A scene
// in a nested directory needs RunFileWithRoot to locate its project assets.
func RunFile(file string) error {
	return RunFileWithRoot(file, "")
}

// RunFileWithRoot runs a project or scene using the specified project root.
// An empty root uses the directory containing file.
func RunFileWithRoot(file, root string) error { return host(file, root, "") }

// Host runs the game like RunFile and lets other players join it at addr
// (":7777").
func Host(file, addr string) error { return host(file, "", addr) }

// Join plays the game on the server at addr ("192.168.1.5:7777"). The same
// game must be at file: the client draws with its images and sounds.
func Join(addr, file string) error {
	root, _, err := projfs.OpenRoot(file, "")
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	log := func(msg string) { fmt.Fprintln(os.Stderr, msg) }
	c, err := runtime.Dial(addr, root)
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	return runtime.NewClientGame(c, runtime.NewSource(root), runtime.NewDeviceAudio(log)).Run()
}

// Serve runs a server for the game at addr without a window or a local
// player, until stop is closed.
func Serve(file, addr string, stop <-chan struct{}) error {
	root, _, err := projfs.OpenRoot(file, "")
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	log := func(msg string) { fmt.Fprintln(os.Stderr, msg) }
	world, _, err := runtime.Load(file, "", runtime.Options{Scripts: true, Seed: uint64(time.Now().UnixNano()), Log: log})
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	s, err := runtime.NewServer(world, root, false, log)
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	if err := s.Listen(addr); err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	if err := s.Serve(stop); err != nil && err != runtime.ErrServerClosed {
		return fmt.Errorf("vide: %w", err)
	}
	return nil
}

func host(file, root, addr string) error {
	if file == "" {
		return fmt.Errorf("vide: project file path is empty")
	}
	if root == "" {
		if hint := projfs.NestedHint(file); hint != "" {
			return fmt.Errorf("vide: %s", hint)
		}
	}
	projectRoot, _, err := projfs.OpenRoot(file, root)
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	log := func(msg string) { fmt.Fprintln(os.Stderr, msg) }
	opts := runtime.Options{
		Scripts: true,
		Seed:    uint64(time.Now().UnixNano()),
		Log:     log,
	}.WithDevices(projectRoot, "")
	world, src, err := runtime.Load(file, root, opts)
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	game, err := runtime.NewHostGame(world, src, projectRoot, log)
	if err != nil {
		return fmt.Errorf("vide: %w", err)
	}
	if addr != "" {
		if err := game.Server().Listen(addr); err != nil {
			return fmt.Errorf("vide: %w", err)
		}
	}
	return game.Run()
}
