package tools

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// project copies an example project into a temporary folder and opens it.
func openExample(t *testing.T, example string) *Box {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join("..", "..", "..", "examples", example)
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		dst := filepath.Join(dir, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func call(t *testing.T, b *Box, name string, args string) Result {
	t.Helper()
	return b.Call(context.Background(), name, json.RawMessage(args))
}

func ok(t *testing.T, b *Box, name, args string) string {
	t.Helper()
	r := call(t, b, name, args)
	if r.IsError {
		t.Fatalf("%s %s: %s", name, args, r)
	}
	return r.String()
}

func bad(t *testing.T, b *Box, name, args, want string) {
	t.Helper()
	r := call(t, b, name, args)
	if !r.IsError || !strings.Contains(r.String(), want) {
		t.Fatalf("%s %s: want an error with %q, got %v: %s", name, args, want, r.IsError, r)
	}
}

func TestSchemasAreJSON(t *testing.T) {
	b := openExample(t, "platformer")
	seen := map[string]bool{}
	for _, tool := range b.Tools() {
		var v map[string]any
		if err := json.Unmarshal(tool.Schema, &v); err != nil {
			t.Errorf("%s: %v\n%s", tool.Name, err, tool.Schema)
		}
		if seen[tool.Name] {
			t.Errorf("two tools called %s", tool.Name)
		}
		seen[tool.Name] = true
		if tool.Description == "" {
			t.Errorf("%s has no description", tool.Name)
		}
	}
}

func TestFiles(t *testing.T) {
	b := openExample(t, "platformer")
	var wrote []string
	b.OnWrite = func(p []string) { wrote = append(wrote, p...) }
	if s := ok(t, b, "list_files", `{}`); !strings.Contains(s, "hero.tdsl") {
		t.Fatal(s)
	}
	if s := ok(t, b, "read_file", `{"path":"scripts/hero.tdsl"}`); !strings.Contains(s, "\twhen start") && !strings.Contains(s, "when start") {
		t.Fatal(s)
	}
	bad(t, b, "read_file", `{"path":"../etc/passwd"}`, "relative")
	bad(t, b, "read_file", `{"path":"/etc/passwd"}`, "relative")
	bad(t, b, "read_file", `{"path":"scripts/hero.tdsl","x":1}`, "bad arguments")

	ok(t, b, "write_file", `{"path":"scripts/new.tdsl","content":"when start\n\tprint \"hi\"\n"}`)
	r := call(t, b, "write_file", `{"path":"scripts/broken.tdsl","content":"when start\n    print 1\n"}`)
	if !r.IsError || !strings.Contains(r.String(), "TD002") {
		t.Fatalf("an indentation error is reported: %s", r)
	}
	bad(t, b, "write_file", `{"path":"game/x.vide.json","content":"{\"nope\":1}"}`, "not written")

	ok(t, b, "edit_file", `{"path":"scripts/hero.tdsl","old":"var speed = 90","new":"var speed = 95"}`)
	bad(t, b, "edit_file", `{"path":"scripts/hero.tdsl","old":"var speed = 90","new":"x"}`, "does not occur")
	bad(t, b, "edit_file", `{"path":"scripts/hero.tdsl","old":"\t","new":"x"}`, "times")
	if s := ok(t, b, "search_text", `{"query":"SPEED = 95"}`); !strings.Contains(s, "scripts/hero.tdsl:") {
		t.Fatal(s)
	}
	ok(t, b, "delete_file", `{"path":"scripts/new.tdsl"}`)
	bad(t, b, "delete_file", `{"path":"project.vide.json"}`, "cannot be deleted")
	if len(wrote) < 4 {
		t.Fatalf("writes reported: %v", wrote)
	}
	if s := ok(t, b, "vide_docs", `{"topic":"reference"}`); !strings.Contains(s, "camera_to") {
		t.Fatal("the reference lists the builtins")
	}
}

func TestScenes(t *testing.T) {
	b := openExample(t, "platformer")
	tree := ok(t, b, "scene_tree", `{"depth":1}`)
	if !strings.Contains(tree, "hero") || !strings.Contains(tree, "children)") {
		t.Fatal(tree)
	}
	bad(t, b, "node_get", `{"node":"top"}`, "no node")
	bad(t, b, "node_get", `{"node":"ground1/nothere"}`, "children: top, fill")
	if s := ok(t, b, "node_get", `{"node":"ground1/top"}`); !strings.Contains(s, `"w": 400`) {
		t.Fatal(s)
	}
	ok(t, b, "node_set", `{"node":"ground1/top","fields":{"color":"#ff0000","w":390}}`)
	if s := ok(t, b, "node_get", `{"node":"Platformer/ground1/top"}`); !strings.Contains(s, `"#ff0000"`) || !strings.Contains(s, "390") {
		t.Fatal(s)
	}
	bad(t, b, "node_set", `{"node":"ground1/top","fields":{"kind":"Nonsense"}}`, "not saved")
	ok(t, b, "node_add", `{"parent":"","node":{"name":"coin_new","kind":"Sprite","x":100,"y":100,"w":8,"h":8,"color":"#ffd800","tag":"coin"},"index":2}`)
	ok(t, b, "node_move", `{"node":"coin_new","parent":"ground1"}`)
	if s := ok(t, b, "scene_tree", `{"node":"ground1"}`); !strings.Contains(s, "coin_new") {
		t.Fatal(s)
	}
	bad(t, b, "node_move", `{"node":"ground1","parent":"ground1/coin_new"}`, "into itself")
	ok(t, b, "node_remove", `{"node":"ground1/coin_new"}`)
	if s := ok(t, b, "scene_settings", `{"set":{"tick_rate":120}}`); !strings.Contains(s, "120") {
		t.Fatal(s)
	}
	bad(t, b, "scene_settings", `{"set":{"tick_rate":61}}`, "not saved")
	if s := ok(t, b, "check_project", `{}`); !strings.Contains(s, "no problems") {
		t.Fatal(s)
	}
}

func TestPlaytest(t *testing.T) {
	b := openExample(t, "platformer")
	r := call(t, b, "playtest", `{"actions":[{"op":"press","key":"right"},{"op":"wait","seconds":2},{"op":"look","filter":"hero"},{"op":"shot"}]}`)
	if r.IsError {
		t.Fatal(r)
	}
	s := r.String()
	if !strings.Contains(s, "after 120 steps") || !strings.Contains(s, "coins = ") || !strings.Contains(s, "[image") {
		t.Fatal(s)
	}
	// broken script: check_project finds it
	call(t, b, "edit_file", `{"path":"scripts/hero.tdsl","old":"var speed = 90","new":"var speed = 90\nvar distance = 1"}`)
	if r := call(t, b, "check_project", `{}`); !r.IsError || !strings.Contains(r.String(), "hero.tdsl") {
		t.Fatal(r)
	}
}

func TestImages(t *testing.T) {
	b := openExample(t, "platformer")
	ok(t, b, "image_new", `{"path":"images/ball.vimg","w":5,"h":3}`)
	bad(t, b, "image_new", `{"path":"images/ball.vimg","w":5,"h":3}`, "cannot create")
	ok(t, b, "image_paint", `{"path":"images/ball.vimg","rows":[" kkk ","kyyyk"," kkk "],"legend":{"k":"#000000","y":"#ffd800"}}`)
	s := ok(t, b, "image_view", `{"path":"images/ball.vimg","mode":"grid"}`)
	if !strings.Contains(s, ".aaa.\nabbba\n.aaa.") {
		t.Fatal(s)
	}
	ok(t, b, "image_draw", `{"path":"images/ball.vimg","ops":[{"op":"replace","from":"#ffd800","color":"#ff0000"},{"op":"line","x":0,"y":0,"x2":4,"y2":0,"color":"#ffffff"}]}`)
	s = ok(t, b, "image_view", `{"path":"images/ball.vimg","mode":"grid"}`)
	if !strings.Contains(s, "aaaaa\nbcccb\n.bbb.") || !strings.Contains(s, "#ff0000") {
		t.Fatal(s)
	}
	ok(t, b, "image_edit", `{"path":"images/ball.vimg","ops":[{"op":"add_frame","name":"b","copy":0},{"op":"anim","name":"spin","frames":[0,1],"ms":80},{"op":"add_layer","frame":1,"name":"top"}]}`)
	ok(t, b, "image_draw", `{"path":"images/ball.vimg","frame":1,"layer":1,"ops":[{"op":"fill","x":0,"y":0,"color":"#0000ff"}]}`)
	info := ok(t, b, "image_info", `{"path":"images/ball.vimg"}`)
	if !strings.Contains(info, `animation "spin": frames [0 1]`) || !strings.Contains(info, `[1 "top"]`) {
		t.Fatal(info)
	}
	if r := call(t, b, "image_view", `{"path":"images/ball.vimg","frame":1}`); r.IsError || len(r.Parts) != 2 || r.Parts[1].PNG == nil {
		t.Fatal(r)
	}
	ok(t, b, "image_edit", `{"path":"images/ball.vimg","ops":[{"op":"remove_frame","frame":0},{"op":"resize","w":8,"h":8}]}`)
	if s := ok(t, b, "image_info", `{"path":"images/ball.vimg"}`); !strings.Contains(s, "8x8") || !strings.Contains(s, "frames [0]") {
		t.Fatal(s)
	}
}

func TestMusic(t *testing.T) {
	b := openExample(t, "platformer")
	ok(t, b, "song_new", `{"path":"music/theme.vtune","title":"Theme","bpm":140,"channels":[{"name":"lead","wave":"square","volume":60,"duty":25},{"name":"bass","wave":"triangle","volume":80}]}`)
	ok(t, b, "song_pattern", `{"path":"music/theme.vtune","pattern":"A","tracks":{"lead":"C5 . E5:70 . G5 . - . | Bb4","bass":"C3 . . . G2"}}`)
	ok(t, b, "song_pattern", `{"path":"music/theme.vtune","pattern":"B","tracks":{"1":"F2"},"rows":8}`)
	ok(t, b, "song_set", `{"path":"music/theme.vtune","order":["A","B","A"],"loop":false}`)
	s := ok(t, b, "song_view", `{"path":"music/theme.vtune"}`)
	for _, want := range []string{"lead: C5 . E5:70 . G5 . - . A#4", "bass: C3 . . . G2", "order: 0:A 1:B 0:A", "140 bpm", "40 rows"} {
		if !strings.Contains(s, want) {
			t.Fatalf("no %q in\n%s", want, s)
		}
	}
	bad(t, b, "song_pattern", `{"path":"music/theme.vtune","pattern":"A","tracks":{"lead":"H4"}}`, "bad note")
	ok(t, b, "song_set", `{"path":"music/theme.vtune","channels":[{"name":"lead","wave":"saw","volume":50}],"remove_pattern":"B"}`)
	s = ok(t, b, "song_view", `{"path":"music/theme.vtune"}`)
	if strings.Contains(s, "bass") || !strings.Contains(s, "order: 0:A 0:A") {
		t.Fatal(s)
	}
}

func TestHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	b := openExample(t, "platformer")
	bad(t, b, "history_log", `{}`, "no history")
	if err := b.EnableHistory(); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = b.Dir()
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("add", "-A")
	git("commit", "-qm", "start")
	git("checkout", "-qb", "work")
	statusBefore := git("status", "--porcelain")

	ok(t, b, "edit_file", `{"path":"scripts/hero.tdsl","old":"var speed = 90","new":"var speed = 99"}`)
	if s := ok(t, b, "history_pending", `{}`); !strings.Contains(s, "+var speed = 99") {
		t.Fatal(s)
	}
	ok(t, b, "save_checkpoint", `{"message":"Make the hero faster"}`)
	if s := ok(t, b, "save_checkpoint", `{"message":"again"}`); !strings.Contains(s, "nothing to save") {
		t.Fatal(s)
	}
	ok(t, b, "image_new", `{"path":"images/new.vimg","w":2,"h":2}`)
	ok(t, b, "save_checkpoint", `{"message":"Add a picture"}`)
	log := ok(t, b, "history_log", `{}`)
	if !strings.Contains(log, "Make the hero faster [scripts/hero.tdsl]") || !strings.Contains(log, "Add a picture") {
		t.Fatal(log)
	}
	// the person's branch, index and status did not move
	if s := git("rev-parse", "--abbrev-ref", "HEAD"); strings.TrimSpace(s) != "work" {
		t.Fatal(s)
	}
	if s := git("diff", "--cached", "--name-only"); s != "" {
		t.Fatalf("the index was touched: %s", s)
	}
	_ = statusBefore

	rev := ok(t, b, "review_diff", `{}`)
	if !strings.Contains(rev, "scripts/hero.tdsl") || !strings.Contains(rev, "images/new.vimg") {
		t.Fatal(rev)
	}
	// accept only the script
	ok(t, b, "review_accept", `{"message":"Faster hero","paths":["scripts/hero.tdsl"]}`)
	if s := git("log", "-1", "--format=%s", "work"); strings.TrimSpace(s) != "Faster hero" {
		t.Fatal(s)
	}
	if s := git("show", "--name-only", "--format=", "work"); strings.TrimSpace(s) != "scripts/hero.tdsl" {
		t.Fatal(s)
	}
	if s := git("status", "--porcelain"); strings.Contains(s, "hero.tdsl") || !strings.Contains(s, "images/") {
		t.Fatalf("status after accept:\n%s", s)
	}
	rev = ok(t, b, "review_diff", `{}`)
	if strings.Contains(rev, "hero.tdsl") || !strings.Contains(rev, "new.vimg") {
		t.Fatal(rev)
	}
	// revert the picture: it was not in HEAD, so it goes
	ok(t, b, "review_revert", `{"path":"images/new.vimg"}`)
	if _, err := os.Stat(filepath.Join(b.Dir(), "images", "new.vimg")); !os.IsNotExist(err) {
		t.Fatal("the new picture is still there")
	}
	if s := ok(t, b, "review_diff", `{}`); !strings.Contains(s, "nothing waits") {
		t.Fatal(s)
	}
	// and undo from the history
	es, _ := b.History.Log(10)
	var withPic string
	for _, e := range es {
		if e.Message == "Add a picture" {
			withPic = e.Commit
		}
	}
	ok(t, b, "history_restore", `{"commit":"`+withPic+`","path":"images/new.vimg"}`)
	if _, err := os.Stat(filepath.Join(b.Dir(), "images", "new.vimg")); err != nil {
		t.Fatal("not restored")
	}
	hs, err := b.History.ChangedLines("images/new.vimg")
	if err != nil || len(hs) != 1 || hs[0].Count != -1 {
		t.Fatal(hs, err)
	}
	ok(t, b, "edit_file", `{"path":"scripts/hero.tdsl","old":"var gravity = 650","new":"var gravity = 600\n# heavier later"}`)
	hs, err = b.History.ChangedLines("scripts/hero.tdsl")
	if err != nil || len(hs) != 1 || hs[0].Count != 2 {
		t.Fatal(hs, err)
	}
}
