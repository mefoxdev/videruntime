package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode/utf8"

	"github.com/mefoxdev/vide-formats/project"
	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/videruntime/internal/tdsl/vm"
)

// Limits of the file tools.
const (
	maxTextFile    = 1 << 20 // read_file, write_file
	maxSearchHits  = 200
	maxListEntries = 2000
)

// textExts are the files the text tools read and write.
var textExts = []string{".tdsl", ".json", ".md", ".txt", ".pxfont.json"}

func isText(rel string) bool {
	l := strings.ToLower(rel)
	for _, e := range textExts {
		if strings.HasSuffix(l, e) {
			return true
		}
	}
	return false
}

func (b *Box) fileTools() []Tool {
	return []Tool{
		{
			Name: "list_files", Kind: Read,
			Description: "List the files of the project (folders first). Shows each file's kind (code, image, sound, scene, object, map, theme, font) and size. Hidden files are skipped.",
			Schema:      schema(nil, [3]string{"folder", "string", "only this folder (project-relative), default: the whole project"}),
			Run:         b.listFiles,
		},
		{
			Name: "read_file", Kind: Read,
			Description: "Read a text file of the project (.tdsl script, .vide.json scene/object/map/theme, .md, .txt), with line numbers.",
			Schema:      schema([]string{"path"}, [3]string{"path", "string", "project-relative path, like scripts/hero.tdsl"}),
			Run:         b.readFile,
		},
		{
			Name: "write_file", Kind: Write,
			Description: "Create or replace a text file. A .tdsl script is checked after writing (errors are returned, fix them); a .vide.json document must be valid or it is not written. Prefer edit_file for small changes and the scene tools for scenes.",
			Schema: schema([]string{"path", "content"},
				[3]string{"path", "string", "project-relative path"},
				[3]string{"content", "string", "the whole new content (TrueDSL indents with one Tab per level)"}),
			Run: b.writeFile,
		},
		{
			Name: "edit_file", Kind: Write,
			Description: "Replace one exact piece of a text file with another. old must occur exactly once (include surrounding lines to make it unique). Checked like write_file.",
			Schema: schema([]string{"path", "old", "new"},
				[3]string{"path", "string", "project-relative path"},
				[3]string{"old", "string", "the exact text to replace, whitespace and Tabs included"},
				[3]string{"new", "string", "the replacement"}),
			Run: b.editFile,
		},
		{
			Name: "delete_file", Kind: Destructive,
			Description: "Delete a file of the project (it stays in the autosave history).",
			Schema:      schema([]string{"path"}, [3]string{"path", "string", "project-relative path"}),
			Run:         b.deleteFile,
		},
		{
			Name: "search_text", Kind: Read,
			Description: "Find a piece of text (case-insensitive) in the project's text files: scripts, documents, notes. Returns file:line: text.",
			Schema:      schema([]string{"query"}, [3]string{"query", "string", "text to find"}),
			Run:         b.searchText,
		},
	}
}

func (b *Box) listFiles(_ context.Context, args json.RawMessage) Result {
	var a struct{ Folder string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	top, trunc := projfs.Scan(b.Dir())
	prefix := ""
	if a.Folder != "" && a.Folder != "." {
		p, err := relPath(a.Folder)
		if err != nil {
			return Fail("%v", err)
		}
		prefix = strings.TrimSuffix(p, "/") + "/"
	}
	var sb strings.Builder
	n := 0
	projfs.Walk(top, func(e *projfs.Entry) {
		if n >= maxListEntries || (prefix != "" && !strings.HasPrefix(e.Path+"/", prefix)) {
			return
		}
		n++
		indent := strings.Repeat("  ", e.Depth)
		if e.Kind == projfs.KindDir {
			fmt.Fprintf(&sb, "%s%s/\n", indent, e.Name)
		} else {
			fmt.Fprintf(&sb, "%s%s  (%s, %d bytes)\n", indent, e.Name, e.Kind, e.Size)
		}
	})
	if n == 0 {
		return Text("(no files)")
	}
	if trunc || n >= maxListEntries {
		sb.WriteString("(the list is cut short)\n")
	}
	return Text("%s", sb.String())
}

func (b *Box) readText(rel string) (string, error) {
	if !isText(rel) {
		return "", fmt.Errorf("%s is not a text file; use the image or song tools for .vimg and .vtune", rel)
	}
	data, err := b.Root.ReadFile(rel, maxTextFile)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%s is not UTF-8 text", rel)
	}
	return string(data), nil
}

func (b *Box) readFile(_ context.Context, args json.RawMessage) Result {
	var a struct{ Path string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, err := relPath(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	s, err := b.readText(rel)
	if err != nil {
		return Fail("%v", err)
	}
	var sb strings.Builder
	for i, line := range strings.Split(s, "\n") {
		fmt.Fprintf(&sb, "%5d\t%s\n", i+1, line)
	}
	return Text("%s", sb.String())
}

// putText checks and writes a text file; the result says what the checks found.
func (b *Box) putText(rel, content string) Result {
	if !isText(rel) {
		return Fail("%s: only text files (%s) can be written with this tool", rel, strings.Join(textExts, " "))
	}
	if len(content) > maxTextFile {
		return Fail("the content is larger than %d bytes", maxTextFile)
	}
	if strings.HasSuffix(strings.ToLower(rel), projfs.DocExt) {
		if _, err := project.Unmarshal([]byte(content)); err != nil {
			if _, terr := project.UnmarshalTheme([]byte(content)); terr != nil {
				return Fail("not written: %s is not a valid ViDE document: %v", rel, err)
			}
		}
	}
	if err := b.Root.WriteFile(rel, []byte(content)); err != nil {
		return Fail("cannot write %s: %v", rel, err)
	}
	b.wrote(rel)
	if strings.HasSuffix(strings.ToLower(rel), ".tdsl") {
		if errs := checkScript(rel, content); errs != "" {
			return Result{Parts: []Part{{Text: "written, but the script has errors (the game would run without it):\n" + errs}}, IsError: true}
		}
		return Text("written %s; the script compiles", rel)
	}
	return Text("written %s", rel)
}

// checkScript compiles a script on its own; "" if it has no errors.
func checkScript(rel, src string) string {
	_, errs := vm.CompileSource(rel, src, nil)
	var sb strings.Builder
	for _, e := range errs {
		sb.WriteString(e.Format(src))
		sb.WriteString("\n")
	}
	return sb.String()
}

func (b *Box) writeFile(_ context.Context, args json.RawMessage) Result {
	var a struct{ Path, Content string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, err := relPath(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	return b.putText(rel, a.Content)
}

func (b *Box) editFile(_ context.Context, args json.RawMessage) Result {
	var a struct{ Path, Old, New string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, err := relPath(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	s, err := b.readText(rel)
	if err != nil {
		return Fail("%v", err)
	}
	if a.Old == "" {
		return Fail("old is empty")
	}
	switch n := strings.Count(s, a.Old); n {
	case 0:
		return Fail("old does not occur in %s (read_file shows the exact text; Tabs matter)", rel)
	case 1:
	default:
		return Fail("old occurs %d times in %s; add surrounding lines to make it unique", n, rel)
	}
	return b.putText(rel, strings.Replace(s, a.Old, a.New, 1))
}

func (b *Box) deleteFile(_ context.Context, args json.RawMessage) Result {
	var a struct{ Path string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, err := relPath(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	if rel == projfs.ProjectFile {
		return Fail("the main scene %s cannot be deleted", rel)
	}
	if err := b.Root.Remove(rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Fail("%s does not exist", rel)
		}
		return Fail("cannot delete %s: %v", rel, err)
	}
	b.wrote(rel)
	return Text("deleted %s", rel)
}

func (b *Box) searchText(_ context.Context, args json.RawMessage) Result {
	var a struct{ Query string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	q := strings.ToLower(a.Query)
	if q == "" {
		return Fail("query is empty")
	}
	top, _ := projfs.Scan(b.Dir())
	var sb strings.Builder
	hits := 0
	projfs.Walk(top, func(e *projfs.Entry) {
		if hits >= maxSearchHits || e.Kind == projfs.KindDir || !isText(e.Path) {
			return
		}
		s, err := b.readText(e.Path)
		if err != nil {
			return
		}
		for i, line := range strings.Split(s, "\n") {
			if strings.Contains(strings.ToLower(line), q) {
				fmt.Fprintf(&sb, "%s:%d: %s\n", e.Path, i+1, strings.TrimSpace(line))
				if hits++; hits >= maxSearchHits {
					sb.WriteString("(more hits cut)\n")
					return
				}
			}
		}
	})
	if hits == 0 {
		return Text("nothing found")
	}
	return Text("%s", sb.String())
}
