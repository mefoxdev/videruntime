// Package agent is the AI agent of ViDE: a model reached through any
// OpenAI-compatible API works in a project with the tools of package tools,
// under the person's permissions and limits. ViDE Studio's agent panel and
// the videx command use it.
package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/mefoxdev/videruntime/internal/agent/knowledge"
	"github.com/mefoxdev/videruntime/internal/agent/llm"
	"github.com/mefoxdev/videruntime/internal/agent/tools"
)

// EventKind says what happened.
type EventKind int

const (
	EventText     EventKind = iota // a piece of the answer
	EventToolCall                  // a tool is called (Tool, Args)
	EventToolDone                  // a tool finished (Tool, Result)
	EventUsage                     // tokens and money so far (Usage)
	EventNotice                    // something the person should know (Text)
)

// Event is something the agent did, for the panel or the terminal to show.
type Event struct {
	Kind   EventKind
	Text   string
	Tool   string
	Args   string
	Result tools.Result
	Usage  Usage
}

// Usage counts a session's tokens and money.
type Usage struct {
	PromptTokens, CompletionTokens int
	Money                          float64
}

// Agent is one conversation with the model about one project.
type Agent struct {
	Config *Config
	Box    *tools.Box
	Client *llm.Client
	// Confirm asks the person whether a destructive tool may run (deleting,
	// accepting a review). Nil means no: those tools are refused.
	Confirm func(ctx context.Context, tool, args string) bool
	// OnEvent receives what the agent does. May be nil.
	OnEvent func(Event)
	// Context is extra text for the system prompt (the studio says which file
	// and scene are open).
	Context string

	mu    sync.Mutex
	msgs  []llm.Message
	usage Usage
}

// New makes an agent for the project of box.
func New(cfg *Config, box *tools.Box) *Agent {
	return &Agent{Config: cfg, Box: box, Client: cfg.Client()}
}

// Usage returns the tokens and money spent so far.
func (a *Agent) Usage() Usage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.usage
}

// Reset forgets the conversation (the usage stays).
func (a *Agent) Reset() {
	a.mu.Lock()
	a.msgs = nil
	a.mu.Unlock()
}

func (a *Agent) emit(e Event) {
	if a.OnEvent != nil {
		a.OnEvent(e)
	}
}

const systemPrompt = `You are the AI agent of ViDE, a 2D game platform, working inside one game project together with its author.
You change the project only through your tools; they are the whole world you can act on. Paths are relative to the project folder.

How to work:
- Understand before changing: look at the files, the scene tree and the scripts involved.
- Make the smallest change that does what was asked, in the style of the project.
- After a change, run check_project, and playtest when behaviour changed; fix what you find. Say plainly what you could not verify.
- Every change you make is saved in the autosave history and waits for the author's review: never accept a review yourself unless the author asked for it.
- Do not invent engine features: if unsure whether TrueDSL has something, look it up with vide_docs (topic "reference").
- Answer in the language the author writes in. Be brief: say what you changed and what the author should look at.

%s`

func (a *Agent) system() string {
	var extra strings.Builder
	if a.Config.Mode == "read" {
		extra.WriteString("You are in read-only mode: you can look and explain, but not change anything.\n")
	}
	if !a.Config.Vision {
		extra.WriteString("Your model does not see images: use image_view with mode \"grid\" and the objects list of playtest instead of screenshots.\n")
	}
	if a.Context != "" {
		extra.WriteString("\nWhat the author has open now:\n" + a.Context + "\n")
	}
	return fmt.Sprintf(systemPrompt, extra.String()) + "\n\n" + knowledge.Guide
}

// tools lists the tools the mode allows, for the model.
func (a *Agent) tools() []llm.Tool {
	var out []llm.Tool
	for _, t := range a.Box.Tools() {
		if a.Config.Mode == "read" && t.Kind != tools.Read {
			continue
		}
		out = append(out, llm.NewTool(t.Name, t.Description, t.Schema))
	}
	return out
}

// ErrBudget means a limit of the session was reached.
var ErrBudget = errors.New("the limit of the session is reached")

func (a *Agent) overBudget() error {
	c := a.Config
	u := a.usage
	if c.BudgetTokens > 0 && u.PromptTokens+u.CompletionTokens >= c.BudgetTokens {
		return fmt.Errorf("%w: %d tokens (limit %d)", ErrBudget, u.PromptTokens+u.CompletionTokens, c.BudgetTokens)
	}
	if c.BudgetMoney > 0 && u.Money >= c.BudgetMoney {
		return fmt.Errorf("%w: %.4f spent (limit %.4f)", ErrBudget, u.Money, c.BudgetMoney)
	}
	return nil
}

// Send gives the agent a request (with optional PNG images) and runs it to
// the end: the model answers, calls tools, sees their results, until it is
// done. It returns the final answer.
func (a *Agent) Send(ctx context.Context, text string, images ...[]byte) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.overBudget(); err != nil {
		return "", err
	}
	if len(a.msgs) == 0 {
		a.msgs = append(a.msgs, llm.Message{Role: "system", Content: a.system()})
	} else {
		a.msgs[0].Content = a.system() // the open file may have changed
	}
	a.msgs = append(a.msgs, userMessage(text, images, a.Config.Vision))
	toolList := a.tools()
	for step := 0; ; step++ {
		if step >= a.Config.maxSteps() {
			a.emit(Event{Kind: EventNotice, Text: fmt.Sprintf("Stopped after %d steps (the max_steps limit).", step)})
			return "", fmt.Errorf("stopped after %d tool rounds; say \"continue\" to go on", step)
		}
		a.trim()
		resp, err := a.Client.Complete(ctx, llm.Request{Messages: a.msgs, Tools: toolList, MaxTokens: a.Config.maxTokens()},
			func(s string) { a.emit(Event{Kind: EventText, Text: s}) })
		if err != nil {
			return "", err
		}
		a.count(resp.Usage)
		msg := resp.Message
		msg.Role = "assistant"
		a.msgs = append(a.msgs, msg)
		if len(msg.ToolCalls) == 0 {
			return msg.Text(), nil
		}
		var pics []llm.ContentPart
		for _, call := range msg.ToolCalls {
			res := a.run(ctx, call)
			text := res.String()
			if res.IsError {
				text = "ERROR: " + text
			}
			for _, p := range res.Parts {
				if p.PNG == nil {
					continue
				}
				if a.Config.Vision {
					pics = append(pics, llm.ContentPart{Type: "image_url", ImageURL: &llm.ImageURL{URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(p.PNG)}})
				} else {
					text += "\n(the image is not shown: the model has no vision)"
				}
			}
			a.msgs = append(a.msgs, llm.Message{Role: "tool", ToolCallID: call.ID, Content: text})
		}
		if len(pics) > 0 {
			// tool messages carry text only: the pictures come as the
			// author's message right after them
			parts := append([]llm.ContentPart{{Type: "text", Text: "(images returned by the tools above)"}}, pics...)
			a.msgs = append(a.msgs, llm.Message{Role: "user", Content: parts})
		}
		if err := a.overBudget(); err != nil {
			a.emit(Event{Kind: EventNotice, Text: err.Error()})
			return "", err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
}

func userMessage(text string, images [][]byte, vision bool) llm.Message {
	if len(images) == 0 || !vision {
		return llm.Message{Role: "user", Content: text}
	}
	parts := []llm.ContentPart{{Type: "text", Text: text}}
	for _, img := range images {
		parts = append(parts, llm.ContentPart{Type: "image_url", ImageURL: &llm.ImageURL{URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)}})
	}
	return llm.Message{Role: "user", Content: parts}
}

func (a *Agent) count(u llm.Usage) {
	a.usage.PromptTokens += u.PromptTokens
	a.usage.CompletionTokens += u.CompletionTokens
	a.usage.Money += float64(u.PromptTokens)*a.Config.PriceIn/1e6 + float64(u.CompletionTokens)*a.Config.PriceOut/1e6
	a.emit(Event{Kind: EventUsage, Usage: a.usage})
}

// run calls one tool under the permissions.
func (a *Agent) run(ctx context.Context, call llm.ToolCall) tools.Result {
	name, args := call.Function.Name, call.Function.Arguments
	t, ok := a.Box.Find(name)
	if !ok {
		return tools.Fail("there is no tool %q", name)
	}
	if !json.Valid([]byte(args)) && strings.TrimSpace(args) != "" {
		return tools.Fail("the arguments are not valid JSON")
	}
	a.emit(Event{Kind: EventToolCall, Tool: name, Args: args})
	var res tools.Result
	switch {
	case a.Config.Mode == "read" && t.Kind != tools.Read:
		res = tools.Fail("read-only mode: %s changes the project and is not allowed", name)
	case t.Kind == tools.Destructive && a.Config.Mode != "auto" && (a.Confirm == nil || !a.Confirm(ctx, name, args)):
		res = tools.Fail("the author did not allow %s; ask them or do something else", name)
	default:
		res = a.Box.Call(ctx, name, json.RawMessage(args))
	}
	a.emit(Event{Kind: EventToolDone, Tool: name, Result: res})
	return res
}

// trim keeps the conversation inside the model's context: old tool results
// and pictures are replaced by a note, oldest first.
func (a *Agent) trim() {
	limit := a.Config.contextTokens() * 3 // about 3-4 characters a token
	size := func() int {
		n := 0
		for _, m := range a.msgs {
			n += len(m.Text()) + len(m.ToolCalls)*200
			if parts, ok := m.Content.([]llm.ContentPart); ok {
				n += len(parts) * 3000 // a picture costs about a thousand tokens
			}
		}
		return n
	}
	keep := len(a.msgs) - 8 // the latest exchange stays whole
	for i := 1; i < keep && size() > limit; i++ {
		m := &a.msgs[i]
		switch {
		case m.Role == "tool" && len(m.Text()) > 200:
			m.Content = "(an old tool result, removed to save space)"
		case m.Role == "user":
			if parts, ok := m.Content.([]llm.ContentPart); ok {
				m.Content = llmText(parts) + " (images removed to save space)"
			}
		}
	}
}

func llmText(parts []llm.ContentPart) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// Summarize writes a commit message for a patch: a title under 72
// characters, a blank line and a few lines of what changed.
func Summarize(ctx context.Context, c *llm.Client, patch string) (string, error) {
	return summarize(ctx, c, patch, nil)
}

// SummarizeWith is Summarize with the thinking of cfg's service switched off
// (a commit message needs none, and thinking costs time and tokens).
func SummarizeWith(ctx context.Context, cfg *Config, patch string) (string, error) {
	return summarize(ctx, cfg.Client(), patch, cfg.noThinking())
}

func summarize(ctx context.Context, c *llm.Client, patch string, extra map[string]any) (string, error) {
	if len(patch) > 40000 {
		patch = patch[:40000] + "\n(cut)"
	}
	zero := 0.2
	resp, err := c.Complete(ctx, llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: "You write git commit messages for a game project made with ViDE. Reply with the message only: a title in the imperative mood under 72 characters, then, if the change is not trivial, a blank line and up to 5 short lines of what changed and why. No quotes, no markdown fences. Write in English unless the diff's comments are in another language."},
			{Role: "user", Content: patch},
		},
		MaxTokens:   300,
		Temperature: &zero,
		Extra:       extra,
	}, nil)
	if err != nil {
		return "", err
	}
	msg := strings.TrimSpace(strings.Trim(strings.TrimSpace(resp.Message.Text()), "`"))
	if msg == "" {
		return "", errors.New("the AI wrote no message")
	}
	return msg, nil
}
