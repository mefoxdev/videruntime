package history

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A game inside a bigger repository (an engine checkout): the history and
// the review cover the game's folder only, and the author's work elsewhere
// is never taken into autosaves nor undone by an accept.
func TestProjectInsideRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	top := t.TempDir()
	game := filepath.Join(top, "examples", "game")
	write(t, filepath.Join(top, "engine.go"), "package engine\n")
	write(t, filepath.Join(game, "project.vide.json"), "{}\n")
	write(t, filepath.Join(game, "scripts", "a.tdsl"), "var a = 1\n")
	gitT(t, top, "init", "-q", "-b", "main")
	gitT(t, top, "add", "-A")
	gitT(t, top, "commit", "-qm", "start")

	r, err := Open(game, false)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(top, "engine.go"), "package engine // the author's own work\n")
	write(t, filepath.Join(game, "scripts", "a.tdsl"), "var a = 2\n")
	write(t, filepath.Join(game, "scripts", "b.tdsl"), "var b = 1\n")
	_, files, err := r.Pending()
	if err != nil || strings.Join(files, " ") != "scripts/a.tdsl scripts/b.tdsl" {
		t.Fatal(files, err)
	}
	if _, err := r.Save("Change a, add b"); err != nil {
		t.Fatal(err)
	}
	if s := gitT(t, top, "show", "--name-only", "--format=", Branch); strings.Contains(s, "engine.go") {
		t.Fatalf("the autosave took the engine: %s", s)
	}
	// the author commits elsewhere in the meantime
	write(t, filepath.Join(top, "README"), "hi\n")
	gitT(t, top, "add", "README")
	gitT(t, top, "commit", "-qm", "readme")

	_, files, err = r.Review()
	if err != nil || strings.Join(files, " ") != "scripts/a.tdsl scripts/b.tdsl" {
		t.Fatal(files, err)
	}
	if _, err := r.Accept("Game changes"); err != nil {
		t.Fatal(err)
	}
	if s := gitT(t, top, "show", "--name-only", "--format=", "main"); strings.TrimSpace(s) != "examples/game/scripts/a.tdsl\nexamples/game/scripts/b.tdsl" {
		t.Fatalf("accepted: %q", s)
	}
	if s := gitT(t, top, "ls-tree", "--name-only", "main"); !strings.Contains(s, "README") {
		t.Fatal("the accept undid the author's commit")
	}
	st := gitT(t, top, "status", "--porcelain")
	if strings.TrimSpace(st) != "M engine.go" {
		t.Fatalf("status: %q", st)
	}
	if _, files, _ := r.Review(); len(files) != 0 {
		t.Fatal(files)
	}
	// a second autosave has the author's new HEAD as a parent too
	write(t, filepath.Join(game, "scripts", "a.tdsl"), "var a = 3\n")
	c, err := r.Save("a = 3")
	if err != nil || c == "" {
		t.Fatal(c, err)
	}
	if s := gitT(t, top, "merge-base", "--is-ancestor", "main", Branch); s != "" {
		t.Fatal(s)
	}
	hs, err := r.ChangedLines("scripts/a.tdsl")
	if err != nil || len(hs) != 1 || hs[0] != (Hunk{1, 1}) {
		t.Fatal(hs, err)
	}
	if err := r.Revert("scripts/a.tdsl"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(game, "scripts", "a.tdsl")); string(b) != "var a = 2\n" {
		t.Fatalf("%q", b)
	}
}
