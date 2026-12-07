package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/mefoxdev/vide-formats/project"
	"github.com/mefoxdev/vide-formats/projfs"
)

// Scenes, objects and maps (.vide.json) are edited as a tree of nodes. A node is
// named by the path of names from the root: "" is the root, "level/coin" is the
// child "coin" of the root's child "level". "coin[2]" picks the second of
// several children with the same name. Every change is checked by the format
// package and the file is written in its canonical form, as Studio writes it.

const maxTreeLines = 1500

func (b *Box) sceneTools() []Tool {
	file := [3]string{"file", "string", "the .vide.json document, default project.vide.json"}
	node := [3]string{"node", "string", `path of names from the root, like "level/coin" or "coin[2]"; "" is the root`}
	return []Tool{
		{
			Name: "scene_tree", Kind: Read,
			Description: "Show the tree of nodes of a scene, object or map document: name, kind, position, size, tag, script, texture. Use the names it shows as node paths.",
			Schema:      schema(nil, file, node, [3]string{"depth", "integer", "how deep to show, default all"}),
			Run:         b.sceneTree,
		},
		{
			Name: "node_get", Kind: Read,
			Description: "Show one node as JSON (its children are listed by name only). The JSON keys are those of the .vide.json format.",
			Schema:      schema([]string{"node"}, file, node),
			Run:         b.nodeGet,
		},
		{
			Name: "node_set", Kind: Write,
			Description: `Change fields of a node: fields is a JSON object merged into the node, like {"x":40,"color":"#ff0000","script":"scripts/coin.tdsl"}; null removes a field. Children cannot be set here (use node_add, node_move, node_remove).`,
			Schema:      schemaObj([]string{"node", "fields"}, file, node, [3]string{"fields", "object", "the fields to change"}),
			Run:         b.nodeSet,
		},
		{
			Name: "node_add", Kind: Write,
			Description: `Add a node (with its own children, if any) under parent. node is a JSON object in the .vide.json format, like {"name":"coin9","kind":"Sprite","x":10,"y":20,"w":8,"h":8,"texture":"images/coin.vimg","tag":"coin"}.`,
			Schema: schemaObj([]string{"parent", "node"}, file,
				[3]string{"parent", "string", "path of the parent node; \"\" is the root"},
				[3]string{"node", "object", "the new node"},
				[3]string{"index", "integer", "position among the parent's children, default last"}),
			Run: b.nodeAdd,
		},
		{
			Name: "node_remove", Kind: Write,
			Description: "Remove a node and its children from the document.",
			Schema:      schema([]string{"node"}, file, node),
			Run:         b.nodeRemove,
		},
		{
			Name: "node_move", Kind: Write,
			Description: "Move a node to another parent, or to another place among its siblings.",
			Schema: schema([]string{"node", "parent"}, file, node,
				[3]string{"parent", "string", "path of the new parent"},
				[3]string{"index", "integer", "position among the new parent's children, default last"}),
			Run: b.nodeMove,
		},
		{
			Name: "scene_settings", Kind: Write,
			Description: `Show or change the settings of a document (everything but its nodes): view {"w","h"}, tick_rate, image_mode, true_pixel, ui_scale, theme, map, project {"true_pixel"}... Without set it only shows them.`,
			Schema:      schemaObj(nil, file, [3]string{"set", "object", "fields to change; null removes a field"}),
			Run:         b.sceneSettings,
		},
	}
}

// schemaObj is schema for tools that take JSON objects as arguments.
func schemaObj(required []string, props ...[3]string) json.RawMessage {
	return schema(required, props...)
}

// doc is a .vide.json document as plain JSON.
type doc struct {
	rel  string
	top  map[string]any
	root map[string]any
}

func (b *Box) loadDoc(file string) (*doc, error) {
	rel := projfs.ProjectFile
	if file != "" {
		var err error
		if rel, err = relPath(file); err != nil {
			return nil, err
		}
	}
	if !strings.HasSuffix(rel, projfs.DocExt) {
		return nil, fmt.Errorf("%s is not a %s document", rel, projfs.DocExt)
	}
	data, err := b.Root.ReadFile(rel, projfs.MaxDocBytes)
	if err != nil {
		return nil, err
	}
	if project.IsThemeDoc(data) {
		return nil, fmt.Errorf("%s is a UI theme; edit it with read_file and edit_file", rel)
	}
	if _, err := project.Unmarshal(data); err != nil {
		return nil, fmt.Errorf("%s does not load: %v", rel, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var top map[string]any
	if err := dec.Decode(&top); err != nil {
		return nil, err
	}
	root, _ := top["scene"].(map[string]any)
	if root == nil {
		return nil, fmt.Errorf("%s has no node tree", rel)
	}
	return &doc{rel: rel, top: top, root: root}, nil
}

// save checks the document and writes it in canonical form.
func (b *Box) saveDoc(d *doc) error {
	raw, err := json.Marshal(d.top)
	if err != nil {
		return err
	}
	sc, err := project.Unmarshal(raw)
	if err != nil {
		return fmt.Errorf("not saved, the document would be invalid: %v", err)
	}
	out, err := project.Marshal(sc)
	if err != nil {
		return fmt.Errorf("not saved: %v", err)
	}
	if err := b.Root.WriteFile(d.rel, append(out, '\n')); err != nil {
		return err
	}
	b.wrote(d.rel)
	return nil
}

func children(n map[string]any) []any {
	c, _ := n["children"].([]any)
	return c
}

func nodeName(n map[string]any) string {
	s, _ := n["name"].(string)
	return s
}

// find returns the node at path, its parent and its index there.
func (d *doc) find(path string) (node, parent map[string]any, idx int, err error) {
	path = strings.Trim(path, "/")
	node, idx = d.root, -1
	if path == "" {
		return node, nil, -1, nil
	}
	parts := strings.Split(path, "/")
	node, parent, idx, err = d.findFrom(d.root, parts)
	if err != nil && parts[0] == nodeName(d.root) {
		// the path may start with the root's own name
		if len(parts) == 1 {
			return d.root, nil, -1, nil
		}
		if n2, p2, i2, e2 := d.findFrom(d.root, parts[1:]); e2 == nil {
			return n2, p2, i2, nil
		}
	}
	return node, parent, idx, err
}

func (d *doc) findFrom(start map[string]any, parts []string) (node, parent map[string]any, idx int, err error) {
	node = start
	for depth, part := range parts {
		name, nth := part, 1
		if i := strings.LastIndex(part, "["); i > 0 && strings.HasSuffix(part, "]") {
			if k, e := strconv.Atoi(part[i+1 : len(part)-1]); e == nil && k > 0 {
				name, nth = part[:i], k
			}
		}
		var found map[string]any
		at, seen := -1, 0
		for i, c := range children(node) {
			cm, _ := c.(map[string]any)
			if cm != nil && nodeName(cm) == name {
				seen++
				if seen == nth {
					found, at = cm, i
				}
			}
		}
		if found == nil {
			var names []string
			for _, c := range children(node) {
				if cm, _ := c.(map[string]any); cm != nil {
					names = append(names, nodeName(cm))
				}
			}
			where := strings.Join(parts[:depth], "/")
			if where == "" {
				where = "the root"
			}
			return nil, nil, 0, fmt.Errorf("no node %q under %s (children: %s)", part, where, strings.Join(names, ", "))
		}
		if nth == 1 && seen > 1 && !strings.HasSuffix(part, "]") {
			return nil, nil, 0, fmt.Errorf("%d nodes are called %q; say %s[1]..%s[%d]", seen, name, name, name, seen)
		}
		parent, node, idx = node, found, at
	}
	return node, parent, idx, nil
}

func describeNode(n map[string]any) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s (%v)", nodeName(n), n["kind"])
	if x, ok := n["x"]; ok {
		fmt.Fprintf(&sb, " at %v,%v", x, n["y"])
	}
	if w, ok := n["w"]; ok {
		fmt.Fprintf(&sb, " %vx%v", w, n["h"])
	}
	for _, k := range []string{"tag", "script", "texture", "ref", "text", "color"} {
		if v, ok := n[k]; ok && v != "" {
			fmt.Fprintf(&sb, " %s=%v", k, v)
		}
	}
	if t, _ := n["template"].(bool); t {
		sb.WriteString(" template")
	}
	return sb.String()
}

func (b *Box) sceneTree(_ context.Context, args json.RawMessage) Result {
	var a struct {
		File, Node string
		Depth      int
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	start, _, _, err := d.find(a.Node)
	if err != nil {
		return Fail("%v", err)
	}
	var sb strings.Builder
	for _, k := range []string{"type", "view", "tick_rate", "image_mode", "true_pixel", "map"} {
		if v, ok := d.top[k]; ok {
			j, _ := json.Marshal(v)
			fmt.Fprintf(&sb, "%s: %s  ", k, j)
		}
	}
	sb.WriteString("\n")
	lines := 0
	var walk func(n map[string]any, depth int)
	walk = func(n map[string]any, depth int) {
		if lines >= maxTreeLines {
			return
		}
		lines++
		fmt.Fprintf(&sb, "%s%s\n", strings.Repeat("  ", depth), describeNode(n))
		if a.Depth > 0 && depth >= a.Depth {
			if c := len(children(n)); c > 0 {
				fmt.Fprintf(&sb, "%s  (%d children)\n", strings.Repeat("  ", depth), c)
			}
			return
		}
		for _, c := range children(n) {
			if cm, _ := c.(map[string]any); cm != nil {
				walk(cm, depth+1)
			}
		}
	}
	walk(start, 0)
	if lines >= maxTreeLines {
		sb.WriteString("(the tree is cut; ask for a node with depth)\n")
	}
	return Text("%s", sb.String())
}

func (b *Box) nodeGet(_ context.Context, args json.RawMessage) Result {
	var a struct{ File, Node string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	n, _, _, err := d.find(a.Node)
	if err != nil {
		return Fail("%v", err)
	}
	cp := map[string]any{}
	for k, v := range n {
		if k != "children" {
			cp[k] = v
		}
	}
	out, _ := json.MarshalIndent(cp, "", "  ")
	var names []string
	for _, c := range children(n) {
		if cm, _ := c.(map[string]any); cm != nil {
			names = append(names, nodeName(cm))
		}
	}
	s := string(out)
	if len(names) > 0 {
		s += "\nchildren: " + strings.Join(names, ", ")
	}
	return Text("%s", s)
}

// rawObject decodes a JSON object argument keeping numbers exact.
func rawObject(raw json.RawMessage) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, fmt.Errorf("a JSON object is needed")
	}
	return m, nil
}

func (b *Box) nodeSet(_ context.Context, args json.RawMessage) Result {
	var a struct {
		File, Node string
		Fields     json.RawMessage
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	fields, err := rawObject(a.Fields)
	if err != nil {
		return Fail("fields: %v", err)
	}
	if _, ok := fields["children"]; ok {
		return Fail("children cannot be set; use node_add, node_move and node_remove")
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	n, _, _, err := d.find(a.Node)
	if err != nil {
		return Fail("%v", err)
	}
	for k, v := range fields {
		if v == nil {
			delete(n, k)
		} else {
			n[k] = v
		}
	}
	if err := b.saveDoc(d); err != nil {
		return Fail("%v", err)
	}
	return Text("changed %s in %s", describeNode(n), d.rel)
}

func insertAt(list []any, idx *int, v any) []any {
	if idx == nil || *idx < 0 || *idx >= len(list) {
		return append(list, v)
	}
	list = append(list, nil)
	copy(list[*idx+1:], list[*idx:])
	list[*idx] = v
	return list
}

func (b *Box) nodeAdd(_ context.Context, args json.RawMessage) Result {
	var a struct {
		File, Parent string
		Node         json.RawMessage
		Index        *int
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	n, err := rawObject(a.Node)
	if err != nil {
		return Fail("node: %v", err)
	}
	if nodeName(n) == "" {
		return Fail("the node needs a name")
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	p, _, _, err := d.find(a.Parent)
	if err != nil {
		return Fail("%v", err)
	}
	p["children"] = insertAt(children(p), a.Index, n)
	if err := b.saveDoc(d); err != nil {
		return Fail("%v", err)
	}
	return Text("added %s under %s in %s", describeNode(n), nodeName(p), d.rel)
}

func (b *Box) nodeRemove(_ context.Context, args json.RawMessage) Result {
	var a struct{ File, Node string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	n, p, idx, err := d.find(a.Node)
	if err != nil {
		return Fail("%v", err)
	}
	if p == nil {
		return Fail("the root cannot be removed")
	}
	c := children(p)
	p["children"] = append(c[:idx:idx], c[idx+1:]...)
	if len(children(p)) == 0 {
		delete(p, "children")
	}
	if err := b.saveDoc(d); err != nil {
		return Fail("%v", err)
	}
	return Text("removed %s from %s", describeNode(n), d.rel)
}

func (b *Box) nodeMove(_ context.Context, args json.RawMessage) Result {
	var a struct {
		File, Node, Parent string
		Index              *int
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	n, p, idx, err := d.find(a.Node)
	if err != nil {
		return Fail("%v", err)
	}
	if p == nil {
		return Fail("the root cannot be moved")
	}
	np, _, _, err := d.find(a.Parent)
	if err != nil {
		return Fail("%v", err)
	}
	// the new parent may not lie inside the node
	var inside func(m map[string]any) bool
	inside = func(m map[string]any) bool {
		if m != nil && fmt.Sprintf("%p", m) == fmt.Sprintf("%p", np) {
			return true
		}
		for _, c := range children(m) {
			if cm, _ := c.(map[string]any); cm != nil && inside(cm) {
				return true
			}
		}
		return false
	}
	if inside(n) {
		return Fail("a node cannot be moved into itself")
	}
	c := children(p)
	p["children"] = append(c[:idx:idx], c[idx+1:]...)
	if len(children(p)) == 0 {
		delete(p, "children")
	}
	np["children"] = insertAt(children(np), a.Index, n)
	if err := b.saveDoc(d); err != nil {
		return Fail("%v", err)
	}
	return Text("moved %s under %s", nodeName(n), nodeName(np))
}

func (b *Box) sceneSettings(_ context.Context, args json.RawMessage) Result {
	var a struct {
		File string
		Set  json.RawMessage
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	d, err := b.loadDoc(a.File)
	if err != nil {
		return Fail("%v", err)
	}
	if len(a.Set) > 0 && string(a.Set) != "null" {
		set, err := rawObject(a.Set)
		if err != nil {
			return Fail("set: %v", err)
		}
		for k, v := range set {
			if k == "scene" || k == "version" {
				return Fail("%s cannot be set here", k)
			}
			if v == nil {
				delete(d.top, k)
			} else {
				d.top[k] = v
			}
		}
		if err := b.saveDoc(d); err != nil {
			return Fail("%v", err)
		}
		if d, err = b.loadDoc(a.File); err != nil {
			return Fail("%v", err)
		}
	}
	cp := map[string]any{}
	for k, v := range d.top {
		if k != "scene" {
			cp[k] = v
		}
	}
	out, _ := json.MarshalIndent(cp, "", "  ")
	return Text("%s", out)
}
