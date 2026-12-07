package tdsl

import (
	"fmt"
	"sort"
	"strings"
)

// Reference is a short generated list of the language's words: control words,
// commands, events, built-in functions and properties, each with its one-line
// description (the same the editor's completion shows). Tools that teach the
// language to an AI agent use it, so it never falls behind the checker.
func Reference() string {
	var b strings.Builder
	section := func(title string, items []cmItem) {
		fmt.Fprintf(&b, "%s:\n", title)
		for _, it := range items {
			fmt.Fprintf(&b, "  %s — %s\n", it.label, it.detail)
		}
	}
	section("Control", cmControl)
	section("Commands", cmCommands)
	section("Events (when ...)", cmEvents)
	builtins := cmBuiltinItems()
	sort.Slice(builtins, func(i, j int) bool { return builtins[i].label < builtins[j].label })
	section("Functions", builtins)
	section("Properties of objects (self.x, other.y, find(\"a\").visible)", cmProperties)
	section("Properties of UI nodes", cmUIProperties)
	return b.String()
}
