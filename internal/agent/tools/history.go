package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mefoxdev/videruntime/internal/agent/history"
)

// maxPatch bounds the patch text a tool returns.
const maxPatch = 60_000

func cutPatch(p string) string {
	if len(p) > maxPatch {
		return p[:maxPatch] + "\n(the diff is cut; ask for single files)"
	}
	return p
}

func (b *Box) historyTools() []Tool {
	need := func(run func(h *history.Repo, args json.RawMessage) Result) func(context.Context, json.RawMessage) Result {
		return func(_ context.Context, args json.RawMessage) Result {
			if b.History == nil {
				return Fail("this project has no history of saves (git is not installed, or the folder is not a git repository)")
			}
			return run(b.History, args)
		}
	}
	return []Tool{
		{
			Name: "history_pending", Kind: Read,
			Description: "Show what changed since the last autosave (the diff), to write the message of the next save.",
			Schema:      schema(nil),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				if err := decode(args, &struct{}{}); err != nil {
					return Fail("%v", err)
				}
				patch, files, err := h.Pending()
				if err != nil {
					return Fail("%v", err)
				}
				if patch == "" {
					return Text("nothing changed since the last save")
				}
				return Text("files: %s\n%s", strings.Join(files, ", "), cutPatch(patch))
			}),
		},
		{
			Name: "save_checkpoint", Kind: Write,
			Description: "Save the current files in the autosave history with a message: a short title of what was done (imperative, under 72 characters), then optionally a blank line and details.",
			Schema:      schema([]string{"message"}, [3]string{"message", "string", "the commit message"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct{ Message string }
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				c, err := h.Save(a.Message)
				if err != nil {
					return Fail("%v", err)
				}
				if c == "" {
					return Text("nothing to save: no changes")
				}
				return Text("saved %s", c[:10])
			}),
		},
		{
			Name: "history_log", Kind: Read,
			Description: "List the last autosaves: commit, time, message, files.",
			Schema:      schema(nil, [3]string{"n", "integer", "how many, default 20"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct{ N int }
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				if a.N <= 0 || a.N > 200 {
					a.N = 20
				}
				es, err := h.Log(a.N)
				if err != nil {
					return Fail("%v", err)
				}
				if len(es) == 0 {
					return Text("no saves yet")
				}
				var sb strings.Builder
				for _, e := range es {
					fmt.Fprintf(&sb, "%s %s %s [%s]\n", e.Commit[:10], e.Time.Format("2006-01-02 15:04"), e.Message, strings.Join(e.Files, ", "))
				}
				return Text("%s", sb.String())
			}),
		},
		{
			Name: "history_show", Kind: Read,
			Description: "Show the changes of one autosave commit.",
			Schema:      schema([]string{"commit"}, [3]string{"commit", "string", "the commit id from history_log"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct{ Commit string }
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				p, err := h.Show(a.Commit)
				if err != nil {
					return Fail("%v", err)
				}
				return Text("%s", cutPatch(p))
			}),
		},
		{
			Name: "history_restore", Kind: Write,
			Description: "Put a file back as it was in an autosave commit (undo). The present version stays in the history.",
			Schema:      schema([]string{"commit", "path"}, [3]string{"commit", "string", "commit id"}, [3]string{"path", "string", "project-relative path"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct{ Commit, Path string }
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				rel, err := relPath(a.Path)
				if err != nil {
					return Fail("%v", err)
				}
				if err := h.Restore(a.Commit, rel); err != nil {
					return Fail("%v", err)
				}
				b.wrote(rel)
				return Text("restored %s from %s", rel, a.Commit)
			}),
		},
		{
			Name: "review_diff", Kind: Read,
			Description: "Show the work waiting for review: everything that differs between the person's branch (HEAD) and the files now.",
			Schema:      schema(nil, [3]string{"paths", "array:string", "only these files"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct{ Paths []string }
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				patch, files, err := h.Review(a.Paths...)
				if err != nil {
					return Fail("%v", err)
				}
				if patch == "" {
					return Text("nothing waits for review")
				}
				return Text("files: %s\n%s", strings.Join(files, ", "), cutPatch(patch))
			}),
		},
		{
			Name: "review_accept", Kind: Destructive,
			Description: "Accept the reviewed work: one commit on the person's current branch with these files (all by default). Only when the person asked for it.",
			Schema:      schema([]string{"message"}, [3]string{"message", "string", "the commit message"}, [3]string{"paths", "array:string", "only these files"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct {
					Message string
					Paths   []string
				}
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				c, err := h.Accept(a.Message, a.Paths...)
				if err != nil {
					return Fail("%v", err)
				}
				return Text("committed %s on the current branch", c[:10])
			}),
		},
		{
			Name: "review_revert", Kind: Destructive,
			Description: "Throw away the unaccepted changes of a file: put it back as it is in the person's branch (HEAD). The changes stay in the autosave history.",
			Schema:      schema([]string{"path"}, [3]string{"path", "string", "project-relative path"}),
			Run: need(func(h *history.Repo, args json.RawMessage) Result {
				var a struct{ Path string }
				if err := decode(args, &a); err != nil {
					return Fail("%v", err)
				}
				rel, err := relPath(a.Path)
				if err != nil {
					return Fail("%v", err)
				}
				if err := h.Revert(rel); err != nil {
					return Fail("%v", err)
				}
				b.wrote(rel)
				return Text("%s is back as in HEAD", rel)
			}),
		},
	}
}
