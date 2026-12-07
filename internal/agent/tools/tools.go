// Package tools is what an AI agent can do in a ViDE project: read and edit
// files, scenes, Vimg images and Vtune songs, check the project, play the game
// without a window and look at it, and work with the autosave history. The
// built-in agent (internal/agent), the MCP server (internal/mcp) and the studio
// use the same tools.
//
// Sandbox: a Box works on one project folder through projfs.Root (os.Root):
// no path leaves the folder, no link is followed. Tools do not run programs,
// do not reach the network and do not touch anything else. Every tool has a
// Kind: Read tools change nothing; Write tools change files of the project
// (every write is saved in the autosave history, so it can be undone);
// Destructive tools delete or overwrite in a way the agent must be allowed to
// (the agent asks the user first, MCP marks them destructive).
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/videruntime/internal/agent/history"
)

// Kind says what a tool may change.
type Kind int

const (
	Read        Kind = iota // changes nothing
	Write                   // changes project files (undoable through the autosave history)
	Destructive             // deletes, or needs the user's yes
)

func (k Kind) String() string { return [...]string{"read", "write", "destructive"}[k] }

// Part is one piece of a tool result: text, or a PNG image.
type Part struct {
	Text string
	PNG  []byte
}

// Result is what a tool returns. IsError marks a failure the agent should
// read and correct (a bad argument, a format error), not a crash.
type Result struct {
	Parts   []Part
	IsError bool
}

// Text makes a text result.
func Text(format string, a ...any) Result {
	return Result{Parts: []Part{{Text: fmt.Sprintf(format, a...)}}}
}

// Fail makes an error result.
func Fail(format string, a ...any) Result {
	return Result{Parts: []Part{{Text: fmt.Sprintf(format, a...)}}, IsError: true}
}

// String is the text of the result (images as a note).
func (r Result) String() string {
	var b strings.Builder
	for i, p := range r.Parts {
		if i > 0 {
			b.WriteString("\n")
		}
		if p.PNG != nil {
			fmt.Fprintf(&b, "[image, %d bytes of PNG]", len(p.PNG))
			continue
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

// Tool is one action.
type Tool struct {
	Name        string
	Description string
	Schema      json.RawMessage // JSON Schema of the arguments (an object)
	Kind        Kind
	Run         func(ctx context.Context, args json.RawMessage) Result
}

// Box is a project an agent works in.
type Box struct {
	Root *projfs.Root
	// OnWrite is called after a tool changed files (project-relative paths),
	// for example to reload them in the studio and save them in the history.
	OnWrite func(paths []string)
	// Extra tools (the studio adds its window: screenshots, clicks).
	Extra []Tool
	// History is the autosave history (nil: no git).
	History *history.Repo

	mu    sync.Mutex // one tool at a time: tools edit the same files
	tools []Tool
}

// Open makes a Box for the project folder dir.
func Open(dir string) (*Box, error) {
	r, err := projfs.OpenDir(dir)
	if err != nil {
		return nil, err
	}
	b := &Box{Root: r}
	if h, err := history.Open(dir, false); err == nil {
		b.History = h
	}
	return b, nil
}

// EnableHistory turns on the autosave history, making a git repository in the
// project folder if it has none.
func (b *Box) EnableHistory() error {
	if b.History != nil {
		return nil
	}
	h, err := history.Open(b.Dir(), true)
	if err != nil {
		return err
	}
	b.History = h
	return nil
}

// Dir is the project folder.
func (b *Box) Dir() string { return b.Root.Dir() }

// Tools lists every tool of the box, sorted by name.
func (b *Box) Tools() []Tool {
	if b.tools == nil {
		b.tools = append(b.tools, b.fileTools()...)
		b.tools = append(b.tools, b.checkTools()...)
		b.tools = append(b.tools, b.sceneTools()...)
		b.tools = append(b.tools, b.vimgTools()...)
		b.tools = append(b.tools, b.vtuneTools()...)
		b.tools = append(b.tools, b.playTools()...)
		b.tools = append(b.tools, b.historyTools()...)
		b.tools = append(b.tools, b.docTools()...)
	}
	all := append(append([]Tool(nil), b.tools...), b.Extra...)
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all
}

// Find returns the tool called name.
func (b *Box) Find(name string) (Tool, bool) {
	for _, t := range b.Tools() {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// Call runs the tool called name. Tools of one box never run at the same time.
func (b *Box) Call(ctx context.Context, name string, args json.RawMessage) Result {
	t, ok := b.Find(name)
	if !ok {
		return Fail("no tool %q", name)
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return t.Run(ctx, args)
}

func (b *Box) wrote(paths ...string) {
	if b.OnWrite != nil && len(paths) > 0 {
		b.OnWrite(paths)
	}
}

// schema builds the JSON Schema of an object: props is name -> (type,
// description); names in required must be given. A type may be "string",
// "integer", "number", "boolean", "object", "array:<type>" or a raw schema
// starting with "{".
func schema(required []string, props ...[3]string) json.RawMessage {
	var b strings.Builder
	b.WriteString(`{"type":"object","properties":{`)
	for i, p := range props {
		if i > 0 {
			b.WriteByte(',')
		}
		name, typ, desc := p[0], p[1], p[2]
		d, _ := json.Marshal(desc)
		n, _ := json.Marshal(name)
		switch {
		case strings.HasPrefix(typ, "{"):
			fmt.Fprintf(&b, `%s:%s`, n, typ)
		case typ == "array":
			fmt.Fprintf(&b, `%s:{"type":"array","items":{"type":"object"},"description":%s}`, n, d)
		case strings.HasPrefix(typ, "array:"):
			fmt.Fprintf(&b, `%s:{"type":"array","items":{"type":%q},"description":%s}`, n, strings.TrimPrefix(typ, "array:"), d)
		default:
			fmt.Fprintf(&b, `%s:{"type":%q,"description":%s}`, n, typ, d)
		}
	}
	b.WriteString(`},"required":[`)
	for i, r := range required {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q", r)
	}
	b.WriteString(`],"additionalProperties":false}`)
	return json.RawMessage(b.String())
}

// decode reads the arguments into v; unknown fields are an error the agent
// can read.
func decode(args json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad arguments: %v", err)
	}
	return nil
}

// relPath checks a project-relative path from an agent.
func relPath(p string) (string, error) {
	p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
	if !projfs.ValidRel(p) {
		return "", errors.New("the path must be relative to the project folder, without \"..\" (like scripts/hero.tdsl)")
	}
	return p, nil
}
