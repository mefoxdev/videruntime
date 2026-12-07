// Package history keeps every save of a ViDE project in git without getting in
// the way of the person's own git work.
//
// Every save (by the person in the studio, or by an agent) becomes a commit on
// the branch vide/autosave. The commits are made with a separate, temporary
// index, so the person's index, HEAD and working files are never touched. The
// autosave branch grows on top of the person's branch: when HEAD moves (the
// person committed), the next autosave has HEAD as a second parent.
//
// Review: the difference between HEAD and the tip of vide/autosave is what was
// changed and not yet accepted. Accept makes one ordinary commit on the
// person's current branch with the reviewed files (all, or some); Revert puts
// a file back as it is in HEAD.
//
// The commit message is written by the caller: the AI summarises the diff, or,
// without an AI, the person is asked; MCP clients pass their own.
package history

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mefoxdev/vide-formats/projfs"
)

// Branch is the autosave branch.
const Branch = "vide/autosave"

const ref = "refs/heads/" + Branch

// ErrNoGit means that git is not installed.
var ErrNoGit = errors.New("git is not installed: the history of saves needs it")

// Repo is the git history of one project folder.
type Repo struct {
	Dir string // the project folder (the work tree, or a folder inside it)

	mu sync.Mutex
}

// Open returns the history of the project folder dir. With create set, a
// folder that is not in a git repository gets one (git init).
func Open(dir string, create bool) (*Repo, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, ErrNoGit
	}
	r := &Repo{Dir: dir}
	if _, err := r.git(nil, "rev-parse", "--git-dir"); err != nil {
		if !create {
			return nil, fmt.Errorf("%s is not in a git repository", dir)
		}
		if _, err := r.git(nil, "init", "-q"); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// git runs git in the project folder. env adds variables.
func (r *Repo) git(env []string, args ...string) (string, error) {
	return r.gitIn(env, nil, args...)
}

func (r *Repo) gitIn(env []string, stdin []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotepath=off", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = r.Dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.Env = append(cmd.Env, env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out.String(), nil
}

func (r *Repo) revParse(name string) string {
	out, err := r.git(nil, "rev-parse", "-q", "--verify", name+"^{commit}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// prefix is the project folder inside the work tree ("" or "game/", with a slash).
func (r *Repo) prefix() string {
	out, _ := r.git(nil, "rev-parse", "--show-prefix")
	return strings.TrimSpace(out)
}

// withIndex runs fn with a temporary index file.
func (r *Repo) withIndex(fn func(env []string) error) error {
	f, err := os.CreateTemp("", "vide-index-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	os.Remove(name) // git makes it; an empty file is not a valid index
	defer os.Remove(name)
	return fn([]string{"GIT_INDEX_FILE=" + name})
}

// scope is the pathspec of the project folder.
func (r *Repo) scope() string { return ":(top)" + r.prefix() }

// snapshotTree writes the current files of the work tree (as git sees them,
// .gitignore respected) as a tree and returns its id.
func (r *Repo) snapshotTree() (string, error) {
	var tree string
	err := r.withIndex(func(env []string) error {
		top, err := r.git(nil, "rev-parse", "--show-toplevel")
		if err != nil {
			return err
		}
		if head := r.revParse("HEAD"); head != "" {
			if _, err := r.git(env, "read-tree", head); err != nil {
				return err
			}
		}
		// only the project folder: the rest of the repository (an engine
		// checkout around the game, say) is taken from HEAD as it is
		if _, err := r.git(env, "-C", strings.TrimSpace(top), "add", "-A", "--", r.scope()); err != nil {
			return err
		}
		out, err := r.git(env, "write-tree")
		tree = strings.TrimSpace(out)
		return err
	})
	return tree, err
}

func (r *Repo) treeOf(commit string) string {
	out, err := r.git(nil, "rev-parse", commit+"^{tree}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Pending is the diff (patch text) between the last autosave (or HEAD) and
// the files now, and the files it touches; "" if nothing changed.
func (r *Repo) Pending() (patch string, files []string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tree, err := r.snapshotTree()
	if err != nil {
		return "", nil, err
	}
	base := r.base()
	baseTree := emptyTree
	if base != "" {
		baseTree = r.treeOf(base)
	}
	if baseTree == tree {
		return "", nil, nil
	}
	patch, files, err = r.diffTrees(baseTree, tree, r.scope())
	for i := range files {
		files[i] = r.strip(files[i])
	}
	return patch, files, err
}

// emptyTree is git's id of the empty tree.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// base is what the next autosave builds on: the autosave tip, else HEAD.
func (r *Repo) base() string {
	if tip := r.revParse(ref); tip != "" {
		return tip
	}
	return r.revParse("HEAD")
}

func (r *Repo) diffTrees(a, b string, paths ...string) (string, []string, error) {
	for i, p := range paths {
		if !strings.HasPrefix(p, ":(") {
			paths[i] = ":(top)" + p // from the top of the work tree, wherever git runs
		}
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "-M", a, b}
	if len(paths) > 0 {
		args = append(append(args, "--"), paths...)
	}
	patch, err := r.git(nil, args...)
	if err != nil {
		return "", nil, err
	}
	names, err := r.git(nil, append([]string{"diff", "--name-only", "-M", a, b, "--"}, paths...)...)
	if err != nil {
		return "", nil, err
	}
	return patch, lines(names), nil
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Save makes an autosave commit of the files now, with message; it returns
// the commit, or "" if nothing changed since the last save.
func (r *Repo) Save(message string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	message = strings.TrimSpace(message)
	if message == "" {
		message = "Autosave"
	}
	tree, err := r.snapshotTree()
	if err != nil {
		return "", err
	}
	tip := r.revParse(ref)
	head := r.revParse("HEAD")
	var parents []string
	switch {
	case tip != "":
		parents = append(parents, tip)
		// the person committed since: keep their branch in the history
		if head != "" && head != tip && !r.isAncestor(head, tip) {
			parents = append(parents, head)
		}
	case head != "":
		parents = append(parents, head)
	}
	if len(parents) == 1 && r.treeOf(parents[0]) == tree {
		return "", nil
	}
	args := []string{"commit-tree", tree, "-F", "-"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	out, err := r.gitIn(r.identity(), []byte(message+"\n"), args...)
	if err != nil {
		return "", err
	}
	c := strings.TrimSpace(out)
	old := tip
	if old == "" {
		old = strings.Repeat("0", len(c))
	}
	if _, err := r.git(nil, "update-ref", "-m", "vide autosave", ref, c, old); err != nil {
		return "", err
	}
	return c, nil
}

// identity fills in an author for repositories without user.name, so that a
// save never fails on that; the person's own setting wins when it exists.
func (r *Repo) identity() []string {
	var env []string
	if os.Getenv("GIT_AUTHOR_NAME") == "" {
		if out, err := r.git(nil, "config", "user.name"); err != nil || strings.TrimSpace(out) == "" {
			env = append(env, "GIT_AUTHOR_NAME=ViDE", "GIT_COMMITTER_NAME=ViDE")
		}
	}
	if os.Getenv("GIT_AUTHOR_EMAIL") == "" {
		if out, err := r.git(nil, "config", "user.email"); err != nil || strings.TrimSpace(out) == "" {
			env = append(env, "GIT_AUTHOR_EMAIL=vide@localhost", "GIT_COMMITTER_EMAIL=vide@localhost")
		}
	}
	return env
}

func (r *Repo) isAncestor(a, b string) bool {
	_, err := r.git(nil, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// Entry is one save of the history.
type Entry struct {
	Commit  string
	Time    time.Time
	Message string
	Files   []string
}

// Log returns the last n autosaves, newest first.
func (r *Repo) Log(n int) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revParse(ref) == "" {
		return nil, nil
	}
	out, err := r.git(nil, "log", "--first-parent", "-n", strconv.Itoa(n), "--format=%x1e%H%x1f%ct%x1f%s", "--name-only", ref)
	if err != nil {
		return nil, err
	}
	var es []Entry
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		head, files, _ := strings.Cut(rec, "\n")
		f := strings.SplitN(head, "\x1f", 3)
		if len(f) != 3 {
			continue
		}
		sec, _ := strconv.ParseInt(f[1], 10, 64)
		es = append(es, Entry{Commit: f[0], Time: time.Unix(sec, 0), Message: f[2], Files: lines(files)})
	}
	return es, nil
}

// Show is the patch of one commit.
func (r *Repo) Show(commit string) (string, error) {
	if !validRev(commit) {
		return "", fmt.Errorf("bad commit %q", commit)
	}
	return r.git(nil, "show", "--no-color", "--first-parent", "-m", "--format=%H %s", commit)
}

var revRe = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

func validRev(s string) bool { return revRe.MatchString(s) }

// rel turns a project-relative path into a path from the top of the work tree.
func (r *Repo) rel(p string) string { return r.prefix() + filepath.ToSlash(p) }

// strip turns a path from the top of the work tree into a project-relative one.
func (r *Repo) strip(p string) string { return strings.TrimPrefix(p, r.prefix()) }

// Review is what differs between HEAD and the files now (saved first), the
// work waiting to be accepted; paths limits it.
func (r *Repo) Review(paths ...string) (patch string, files []string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now, err := r.snapshotTree()
	if err != nil {
		return "", nil, err
	}
	headTree := emptyTree
	if head := r.revParse("HEAD"); head != "" {
		headTree = r.treeOf(head)
	}
	full := []string{r.scope()}
	if len(paths) > 0 {
		full = full[:0]
		for _, p := range paths {
			full = append(full, r.rel(p))
		}
	}
	patch, files, err = r.diffTrees(headTree, now, full...)
	for i := range files {
		files[i] = r.strip(files[i])
	}
	return patch, files, err
}

// Accept commits the reviewed changes (all, or only paths) to the current
// branch with message, as one ordinary commit, and updates the index for
// those files. The working files stay as they are.
func (r *Repo) Accept(message string, paths ...string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", errors.New("a commit message is needed")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	branch, err := r.git(nil, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", errors.New("HEAD is not on a branch (detached); check out a branch first")
	}
	branch = strings.TrimSpace(branch)
	// the files as they are now (the history keeps them as well)
	tip, err := r.snapshotTree()
	if err != nil {
		return "", err
	}
	head := r.revParse("HEAD")
	var tree string
	var full []string
	for _, p := range paths {
		full = append(full, r.rel(p))
	}
	top, _ := r.git(nil, "rev-parse", "--show-toplevel")
	top = strings.TrimSpace(top)
	// the author's branch as it is now, with the project's files as saved:
	// nothing outside the project (or outside paths) changes
	err = r.withIndex(func(env []string) error {
		if head != "" {
			if _, err := r.git(env, "read-tree", head); err != nil {
				return err
			}
		}
		if len(full) == 0 {
			if _, err := r.git(env, "-C", top, "reset", "-q", tip, "--", r.scope()); err != nil {
				return err
			}
		}
		for _, p := range full {
			// the file as saved, or gone if it was deleted
			if _, err := r.git(nil, "cat-file", "-e", tip+":"+p); err == nil {
				if _, err := r.git(env, "-C", top, "reset", "-q", tip, "--", p); err != nil {
					return err
				}
			} else if _, err := r.git(env, "-C", top, "rm", "-q", "--cached", "--ignore-unmatch", "--", p); err != nil {
				return err
			}
		}
		out, err := r.git(env, "write-tree")
		tree = strings.TrimSpace(out)
		return err
	})
	if err != nil {
		return "", err
	}
	if head != "" && r.treeOf(head) == tree {
		return "", errors.New("nothing to accept: the branch already has these files")
	}
	args := []string{"commit-tree", tree, "-F", "-"}
	if head != "" {
		args = append(args, "-p", head)
	}
	out, err := r.gitIn(r.identity(), []byte(strings.TrimSpace(message)+"\n"), args...)
	if err != nil {
		return "", err
	}
	c := strings.TrimSpace(out)
	old := head
	if old == "" {
		old = strings.Repeat("0", len(c))
	}
	if _, err := r.git(nil, "update-ref", "-m", "vide: accept review", branch, c, old); err != nil {
		return "", err
	}
	// the index follows the new commit for the accepted files only
	if len(full) == 0 {
		full = []string{r.scope()}
	}
	r.git(nil, append([]string{"-C", top, "reset", "-q", "HEAD", "--"}, full...)...)
	return c, nil
}

// Revert puts the file back as it is in HEAD (a file that HEAD has not got is
// deleted). The change stays in the autosave history.
func (r *Repo) Revert(path string) error {
	if _, err := r.Save("Before reverting " + path); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.restore("HEAD", path)
}

// Restore puts the file back as it was in the autosave commit.
func (r *Repo) Restore(commit, path string) error {
	if !validRev(commit) {
		return fmt.Errorf("bad commit %q", commit)
	}
	if _, err := r.Save("Before restoring " + path); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.restore(commit, path)
}

func (r *Repo) restore(rev, path string) error {
	if !projfs.ValidRel(path) {
		return fmt.Errorf("bad path %q", path)
	}
	if _, err := r.git(nil, "cat-file", "-e", rev+"^{commit}"); err != nil {
		return fmt.Errorf("no commit %s", rev)
	}
	root, err := projfs.OpenDir(r.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := r.git(nil, "cat-file", "blob", rev+":"+r.rel(path))
	if err != nil { // the file was not there: it goes
		if err := root.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return root.WriteFile(path, []byte(data))
}

// Hunk is a range of changed lines in the file now (1-based, Count lines;
// Count 0 means lines were deleted before line Start).
type Hunk struct{ Start, Count int }

var hunkRe = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

// ChangedLines returns the lines of the file that differ from HEAD (for the
// editor to highlight what is waiting for review).
func (r *Repo) ChangedLines(path string) ([]Hunk, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	full := r.rel(path)
	var out string
	var err error
	if r.revParse("HEAD") == "" {
		return nil, nil
	}
	if _, e := r.git(nil, "cat-file", "-e", "HEAD:"+full); e != nil {
		return []Hunk{{Start: 1, Count: -1}}, nil // a new file: all of it
	}
	top, _ := r.git(nil, "rev-parse", "--show-toplevel")
	out, err = r.git(nil, "-C", strings.TrimSpace(top), "diff", "--no-color", "--no-ext-diff", "-U0", "HEAD", "--", full)
	if err != nil {
		return nil, err
	}
	var hs []Hunk
	for _, l := range strings.Split(out, "\n") {
		m := hunkRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		s, _ := strconv.Atoi(m[1])
		c := 1
		if m[2] != "" {
			c, _ = strconv.Atoi(m[2])
		}
		hs = append(hs, Hunk{Start: s, Count: c})
	}
	return hs, nil
}
