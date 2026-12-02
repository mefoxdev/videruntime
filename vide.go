// Package vide provides the public entry points for embedding the ViDe runtime.
//
// Run starts a complete ViDe project. Animate2D and Animate2DWithSound play a
// standalone .vimg without requiring a project file.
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
func RunFileWithRoot(file, root string) error {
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
	return runtime.NewGame(world, src).Run()
}
