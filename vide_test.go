package vide

import (
	"strings"
	"testing"
)

func TestRunFileEmptyPath(t *testing.T) {
	if err := RunFile(""); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("RunFile(empty) = %v, want a path error", err)
	}
}

func TestRunFileMissingProject(t *testing.T) {
	if err := RunFile("does-not-exist.vide.json"); err == nil {
		t.Fatal("RunFile(missing) should return an error")
	}
}

func TestAnimate2DMissingFile(t *testing.T) {
	if err := Animate2D("does-not-exist.vimg"); err == nil {
		t.Fatal("Animate2D(missing) should return an error")
	}
}

func TestAnimate2DWithSoundMissingSound(t *testing.T) {
	if err := Animate2DWithSound("any.vimg", ""); err == nil {
		t.Fatal("Animate2DWithSound(empty sound) should return an error")
	}
}
