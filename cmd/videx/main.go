// Command videx is the AI agent of ViDE and its tools, for the terminal and
// for other programs: chat with the agent about a project, give other agents
// the project through MCP, check, playtest, and keep the history of saves.
//
//	videx [-C dir] <command> [arguments]
//
// Run "videx help" for the commands.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mefoxdev/vide-formats/projfs"
	"github.com/mefoxdev/videruntime/internal/agent"
	"github.com/mefoxdev/videruntime/internal/agent/tools"
	"github.com/mefoxdev/videruntime/internal/mcp"
)

const usage = `videx — the AI agent of ViDE and its tools

usage: videx [-C project-folder] <command> [arguments]

The project is the folder with project.vide.json: -C, or the current folder
or one above it.

  chat                      talk with the agent (the default command)
  ask "request"             one request to the agent, then exit
  setup [deepseek|qwen|qwen-us|qwen-cn [model]]
                            choose the AI service, model and key
  mcp [-http 127.0.0.1:7801] [-read-only]
                            serve the project's tools to other agents over
                            MCP (stdio, or HTTP with a token)
  tools                     list the tools
  tool <name> ['{json}']    run one tool (arguments as JSON, or read from stdin)
  check                     check the whole project
  playtest ['{json}']       play without a window (see "videx tool playtest")
  save [-m message]         save the files in the history (vide/autosave);
                            without -m the AI writes the message, or you do
  watch                     save automatically whenever files change
  log                       the last saves
  review [paths]            what waits for review (differs from your branch)
  accept -m message [paths] commit the reviewed work to your branch
  revert <path>             put a file back as it is in your branch

The AI: any OpenAI-compatible API, set by "videx setup" or by the variables
VIDE_AI_BASE_URL, VIDE_AI_MODEL and VIDE_AI_KEY.
`

func main() {
	dir := flag.String("C", "", "the project folder")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	args := flag.Args()
	cmd := "chat"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(usage)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cmd == "setup" {
		exit(setup(args))
		return
	}
	root, err := findProject(*dir)
	if err != nil {
		exit(err)
	}
	box, err := tools.Open(root)
	if err != nil {
		exit(err)
	}
	switch cmd {
	case "chat":
		exit(chat(ctx, box, ""))
	case "ask":
		exit(chat(ctx, box, strings.Join(args, " ")))
	case "mcp":
		exit(serveMCP(ctx, box, args))
	case "tools":
		for _, t := range box.Tools() {
			first, _, _ := strings.Cut(t.Description, "\n")
			fmt.Printf("%-16s %-11s %s\n", t.Name, t.Kind, first)
		}
	case "tool":
		if len(args) == 0 {
			exit(errors.New("usage: videx tool <name> ['{json}']"))
		}
		exit(runTool(ctx, box, args[0], args[1:]))
	case "check":
		exit(runTool(ctx, box, "check_project", nil))
	case "playtest":
		exit(runTool(ctx, box, "playtest", args))
	case "save":
		fs := flag.NewFlagSet("save", flag.ExitOnError)
		msg := fs.String("m", "", "the message")
		fs.Parse(args)
		exit(save(ctx, box, *msg, true))
	case "watch":
		exit(watch(ctx, box))
	case "log":
		exit(runTool(ctx, box, "history_log", nil))
	case "review":
		exit(withHistory(box, func() error {
			patch, files, err := box.History.Review(args...)
			if err != nil {
				return err
			}
			if patch == "" {
				fmt.Println("Nothing waits for review.")
				return nil
			}
			fmt.Printf("%d file(s): %s\n\n%s", len(files), strings.Join(files, ", "), patch)
			return nil
		}))
	case "accept":
		fs := flag.NewFlagSet("accept", flag.ExitOnError)
		msg := fs.String("m", "", "the commit message (needed)")
		fs.Parse(args)
		exit(withHistory(box, func() error {
			c, err := box.History.Accept(*msg, fs.Args()...)
			if err == nil {
				fmt.Println("Committed", c[:10])
			}
			return err
		}))
	case "revert":
		if len(args) != 1 {
			exit(errors.New("usage: videx revert <path>"))
		}
		exit(runTool(ctx, box, "review_revert", []string{mustJSON(map[string]string{"path": args[0]})}))
	default:
		exit(fmt.Errorf("unknown command %q; see videx help", cmd))
	}
}

func exit(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "videx:", err)
		os.Exit(1)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// findProject finds the folder with project.vide.json at dir or above.
func findProject(dir string) (string, error) {
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, projfs.ProjectFile)); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return "", fmt.Errorf("no %s in %s or above it; give the project with -C", projfs.ProjectFile, abs)
}

func withHistory(box *tools.Box, fn func() error) error {
	if err := box.EnableHistory(); err != nil {
		return err
	}
	return fn()
}

// runTool runs a tool with JSON arguments from args or, if "-", from stdin.
func runTool(ctx context.Context, box *tools.Box, name string, args []string) error {
	raw := "{}"
	if len(args) > 0 {
		raw = strings.Join(args, " ")
		if raw == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
			if err != nil {
				return err
			}
			raw = string(b)
		}
	}
	if strings.HasPrefix(name, "history_") || strings.HasPrefix(name, "review_") || name == "save_checkpoint" {
		box.EnableHistory()
	}
	res := box.Call(ctx, name, json.RawMessage(raw))
	for i, p := range res.Parts {
		if p.PNG != nil {
			// pictures go outside the project, so they never get into its history
			f := filepath.Join(os.TempDir(), fmt.Sprintf("videx-%s-%d-%d.png", name, time.Now().Unix(), i))
			if err := os.WriteFile(f, p.PNG, 0o600); err != nil {
				return err
			}
			fmt.Println("[image saved to " + f + "]")
			continue
		}
		fmt.Println(p.Text)
	}
	if res.IsError {
		os.Exit(1)
	}
	return nil
}

var stdin = bufio.NewReader(os.Stdin)

func prompt(q string) string {
	fmt.Fprint(os.Stderr, q)
	line, _ := stdin.ReadString('\n')
	return strings.TrimSpace(line)
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func setup(args []string) error {
	c, err := agent.LoadConfig()
	if err != nil {
		return err
	}
	// videx setup deepseek [model]  /  videx setup qwen qwen4-max: no questions but the key
	if len(args) > 0 {
		model := ""
		if len(args) > 1 {
			model = args[1]
		}
		if err := c.Use(args[0], model); err != nil {
			return err
		}
	} else {
		fmt.Println("Which AI?")
		for i, p := range agent.Presets {
			fmt.Printf("  %d  %s\n", i+1, p.Name)
		}
		fmt.Printf("  %d  another OpenAI-compatible service (OpenAI, OpenRouter, Ollama...)\n", len(agent.Presets)+1)
		var n int
		fmt.Sscan(prompt("Number: "), &n)
		switch {
		case n >= 1 && n <= len(agent.Presets):
			p := agent.Presets[n-1]
			fmt.Println("Model:")
			for i, m := range p.Models {
				fmt.Printf("  %d  %s — %s\n", i+1, m.ID, m.Label)
			}
			var k int
			fmt.Sscan(prompt("Number [1]: "), &k)
			k = max(k, 1)
			if k > len(p.Models) {
				return errors.New("no such model")
			}
			c.APIKey, c.APIKeyEnv = "", ""
			if err := c.Use(p.ID, p.Models[k-1].ID); err != nil {
				return err
			}
		case n == len(agent.Presets)+1:
			fmt.Println("Examples: https://api.openai.com/v1   https://openrouter.ai/api/v1   http://localhost:11434/v1 (Ollama)")
			ask := func(q, cur string) string {
				if v := prompt(fmt.Sprintf("%s [%s]: ", q, cur)); v != "" {
					return v
				}
				return cur
			}
			c.Preset, c.Extra = "", nil
			c.BaseURL = ask("Address", c.BaseURL)
			c.Model = ask("Model", c.Model)
			c.Vision = strings.HasPrefix(strings.ToLower(ask("Does the model see images? (yes/no)", yesNo(c.Vision))), "y")
		default:
			return errors.New("no such choice")
		}
	}
	if p, ok := agent.FindPreset(c.Preset); ok {
		if p.Note != "" {
			fmt.Println(p.Note)
		}
		fmt.Printf("The key is made at %s.\n", p.KeyPage)
		if c.APIKeyEnv != "" && os.Getenv(c.APIKeyEnv) != "" {
			fmt.Printf("(Empty: take it from $%s.)\n", c.APIKeyEnv)
		}
	}
	if k := prompt("API key (empty: keep; \"-\": none): "); k == "-" {
		c.APIKey = ""
	} else if k != "" {
		c.APIKey, c.APIKeyEnv = k, ""
	}
	fmt.Print("Checking... ")
	if err := c.Test(context.Background()); err != nil {
		fmt.Println("it does not work:", err)
		if !strings.HasPrefix(strings.ToLower(prompt("Save anyway? (y/N) ")), "y") {
			return nil
		}
	} else {
		fmt.Println("works.")
	}
	if err := c.Save(); err != nil {
		return err
	}
	p, _ := agent.ConfigPath()
	fmt.Printf("Saved to %s: %s, model %s\n", p, c.BaseURL, c.Model)
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// commitMessage asks the AI, or the person, for the message of the pending changes.
func commitMessage(ctx context.Context, box *tools.Box, interactive bool) (string, []string, error) {
	patch, files, err := box.History.Pending()
	if err != nil || patch == "" {
		return "", nil, err
	}
	if c, _ := agent.LoadConfig(); c.Ready() {
		sctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		msg, err := agent.SummarizeWith(sctx, c, patch)
		cancel()
		if err == nil {
			return msg, files, nil
		}
		fmt.Fprintln(os.Stderr, "The AI could not write the message:", err)
	}
	if interactive && isTerminal(os.Stdin) {
		fmt.Fprintf(os.Stderr, "Changed: %s\n", strings.Join(files, ", "))
		if msg := prompt("What did you do? (the message of this save): "); msg != "" {
			return msg, files, nil
		}
	}
	return "Save " + strings.Join(short(files, 4), ", "), files, nil
}

func short(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return append(append([]string(nil), s[:n]...), fmt.Sprintf("and %d more", len(s)-n))
}

func save(ctx context.Context, box *tools.Box, msg string, interactive bool) error {
	if err := box.EnableHistory(); err != nil {
		return err
	}
	if msg == "" {
		var err error
		if msg, _, err = commitMessage(ctx, box, interactive); err != nil {
			return err
		}
		if msg == "" {
			fmt.Println("Nothing changed since the last save.")
			return nil
		}
	}
	c, err := box.History.Save(msg)
	if err != nil {
		return err
	}
	if c == "" {
		fmt.Println("Nothing changed since the last save.")
		return nil
	}
	first, _, _ := strings.Cut(msg, "\n")
	fmt.Printf("Saved %s: %s\n", c[:10], first)
	return nil
}

// watch saves whenever the files of the project change (and stay unchanged
// for two seconds).
func watch(ctx context.Context, box *tools.Box) error {
	if err := box.EnableHistory(); err != nil {
		return err
	}
	fmt.Println("Watching", box.Dir(), "— every change is saved to the branch", "vide/autosave", "(Ctrl+C to stop).")
	last, stableSince := "", time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
		sig := stamp(box.Dir())
		if sig != last {
			last, stableSince = sig, time.Now()
			continue
		}
		if time.Since(stableSince) < 2*time.Second {
			continue
		}
		stableSince = time.Now().Add(time.Hour) // until the next change
		if err := save(ctx, box, "", true); err != nil {
			fmt.Fprintln(os.Stderr, "videx:", err)
		}
	}
}

// stamp sums up the names, sizes and times of the project's files.
func stamp(dir string) string {
	top, _ := projfs.Scan(dir)
	var parts []string
	projfs.Walk(top, func(e *projfs.Entry) {
		if e.Kind == projfs.KindDir {
			return
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(e.Path)))
		if err == nil {
			parts = append(parts, fmt.Sprintf("%s:%d:%d", e.Path, st.Size(), st.ModTime().UnixNano()))
		}
	})
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

func serveMCP(ctx context.Context, box *tools.Box, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	addr := fs.String("http", "", "serve over HTTP at this address on this computer (127.0.0.1:7801) instead of stdio")
	ro := fs.Bool("read-only", false, "offer only the tools that change nothing")
	noHistory := fs.Bool("no-history", false, "do not keep the history of saves (no git repository is made)")
	fs.Parse(args)
	if !*noHistory {
		box.EnableHistory()
	}
	s := &mcp.Server{Box: box, ReadOnly: *ro, Name: "vide"}
	if *addr == "" {
		return s.ServeStdio(ctx, os.Stdin, os.Stdout)
	}
	tok, err := mcp.Token()
	if err != nil {
		return err
	}
	p, _ := mcp.TokenPath()
	fmt.Fprintf(os.Stderr, "MCP at http://%s/mcp for %s\nThe token (header \"Authorization: Bearer <token>\") is in %s\n", *addr, box.Dir(), p)
	return s.ListenHTTP(ctx, *addr, tok)
}

// chat talks with the agent: one request, or a conversation in the terminal.
func chat(ctx context.Context, box *tools.Box, once string) error {
	cfg, err := agent.LoadConfig()
	if err != nil {
		return err
	}
	if !cfg.Ready() {
		return errors.New("the AI is not set up: run \"videx setup\" (or set VIDE_AI_BASE_URL and VIDE_AI_MODEL)")
	}
	if err := box.EnableHistory(); err != nil {
		fmt.Fprintln(os.Stderr, "No history of saves:", err)
	}
	a := agent.New(cfg, box)
	a.OnEvent = func(e agent.Event) {
		switch e.Kind {
		case agent.EventText:
			fmt.Print(e.Text)
		case agent.EventToolCall:
			args := e.Args
			if len(args) > 120 {
				args = args[:117] + "..."
			}
			fmt.Fprintf(os.Stderr, "\n  · %s %s\n", e.Tool, args)
		case agent.EventToolDone:
			if e.Result.IsError {
				first, _, _ := strings.Cut(e.Result.String(), "\n")
				fmt.Fprintf(os.Stderr, "    ! %s\n", first)
			}
		case agent.EventNotice:
			fmt.Fprintln(os.Stderr, "\n"+e.Text)
		}
	}
	a.Confirm = func(_ context.Context, tool, args string) bool {
		if !isTerminal(os.Stdin) {
			return false
		}
		return strings.HasPrefix(strings.ToLower(prompt(fmt.Sprintf("\nThe agent wants to run %s %s. Allow? (y/N) ", tool, args))), "y")
	}
	turn := func(text string) error {
		tctx, cancel := context.WithCancel(ctx)
		defer cancel()
		_, err := a.Send(tctx, text)
		fmt.Println()
		if box.History != nil {
			if serr := save(ctx, box, "", false); serr != nil {
				fmt.Fprintln(os.Stderr, "videx: save:", serr)
			}
		}
		u := a.Usage()
		fmt.Fprintf(os.Stderr, "[%d tokens", u.PromptTokens+u.CompletionTokens)
		if u.Money > 0 {
			fmt.Fprintf(os.Stderr, ", %.4f", u.Money)
		}
		fmt.Fprintln(os.Stderr, "]")
		return err
	}
	if once != "" {
		return turn(once)
	}
	fmt.Fprintf(os.Stderr, "ViDE agent in %s (%s). Empty line or Ctrl+D to quit; /reset forgets the conversation.\n", box.Dir(), cfg.Model)
	for {
		fmt.Fprint(os.Stderr, "\n> ")
		line, err := stdin.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" || err != nil {
			return nil
		}
		if line == "/reset" {
			a.Reset()
			continue
		}
		if err := turn(line); err != nil {
			fmt.Fprintln(os.Stderr, "videx:", err)
		}
	}
}
