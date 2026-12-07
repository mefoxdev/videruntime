package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mefoxdev/videruntime/internal/agent/tools"
)

// fakeModel answers chat completions from a script: each request gets the
// next reply; it records the requests.
type fakeModel struct {
	mu      sync.Mutex
	replies []string // JSON of the assistant message
	reqs    []map[string]any
	stream  bool
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer k" {
		http.Error(w, `{"error":{"message":"bad key"}}`, 401)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	json.Unmarshal(body, &req)
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	reply := `{"role":"assistant","content":"done"}`
	if len(f.replies) > 0 {
		reply, f.replies = f.replies[0], f.replies[1:]
	}
	f.mu.Unlock()
	if req["stream"] == true && f.stream {
		var m struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Function struct {
					Name, Arguments string
				} `json:"function"`
			} `json:"tool_calls"`
		}
		json.Unmarshal([]byte(reply), &m)
		w.Header().Set("Content-Type", "text/event-stream")
		if m.ReasoningContent != "" {
			b, _ := json.Marshal(m.ReasoningContent)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", b)
		}
		for _, word := range strings.SplitAfter(m.Content, " ") {
			b, _ := json.Marshal(word)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		}
		for i, tc := range m.ToolCalls {
			args := tc.Function.Arguments
			half := len(args) / 2
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":%q,\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\n", i, tc.ID, tc.Function.Name, args[:half])
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"function\":{\"arguments\":%q}}]}}]}\n\n", i, args[half:])
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":10}}\n\ndata: [DONE]\n\n")
		return
	}
	fmt.Fprintf(w, `{"choices":[{"message":%s,"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`, reply)
}

func call(id, name, args string) string {
	a, _ := json.Marshal(args)
	return fmt.Sprintf(`{"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}`, id, name, a)
}

func newProject(t *testing.T) *tools.Box {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "scripts"), 0o755)
	os.WriteFile(filepath.Join(dir, "scripts", "a.tdsl"), []byte("var speed = 1\n"), 0o644)
	b, err := tools.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAgentLoop(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint("stream=", stream), func(t *testing.T) {
			fm := &fakeModel{stream: stream, replies: []string{
				`{"role":"assistant","content":null,"tool_calls":[` + call("c1", "read_file", `{"path":"scripts/a.tdsl"}`) + `,` + call("c2", "edit_file", `{"path":"scripts/a.tdsl","old":"speed = 1","new":"speed = 2"}`) + `]}`,
				`{"role":"assistant","content":null,"tool_calls":[` + call("c3", "delete_file", `{"path":"scripts/a.tdsl"}`) + `]}`,
				`{"role":"assistant","content":"I made the speed 2."}`,
			}}
			srv := httptest.NewServer(fm)
			defer srv.Close()
			box := newProject(t)
			cfg := &Config{BaseURL: srv.URL, APIKey: "k", Model: "m", PriceIn: 1, PriceOut: 2}
			a := New(cfg, box)
			var text strings.Builder
			var toolsRun []string
			a.OnEvent = func(e Event) {
				switch e.Kind {
				case EventText:
					text.WriteString(e.Text)
				case EventToolDone:
					toolsRun = append(toolsRun, fmt.Sprintf("%s:%v", e.Tool, e.Result.IsError))
				}
			}
			asked := ""
			a.Confirm = func(_ context.Context, tool, args string) bool { asked = tool; return false }
			ans, err := a.Send(context.Background(), "make it faster")
			if err != nil {
				t.Fatal(err)
			}
			if ans != "I made the speed 2." {
				t.Fatalf("answer %q", ans)
			}
			if got := strings.Join(toolsRun, " "); got != "read_file:false edit_file:false delete_file:true" {
				t.Fatal(got)
			}
			if asked != "delete_file" {
				t.Fatal("the delete was not asked about")
			}
			data, _ := os.ReadFile(filepath.Join(box.Dir(), "scripts", "a.tdsl"))
			if string(data) != "var speed = 2\n" {
				t.Fatalf("file: %q", data)
			}
			if stream && !strings.Contains(text.String(), "I made the speed 2.") {
				t.Fatalf("streamed %q", text.String())
			}
			u := a.Usage()
			if u.PromptTokens != 300 || u.CompletionTokens != 30 || u.Money < 0.00035 || u.Money > 0.00037 {
				t.Fatalf("usage %+v", u)
			}
			// the model saw the tools and the tool results
			last := fm.reqs[len(fm.reqs)-1]
			msgs := last["messages"].([]any)
			var roles []string
			for _, m := range msgs {
				roles = append(roles, m.(map[string]any)["role"].(string))
			}
			if strings.Join(roles, ",") != "system,user,assistant,tool,tool,assistant,tool" {
				t.Fatal(roles)
			}
			if len(last["tools"].([]any)) < 20 {
				t.Fatal("tools are offered")
			}
		})
	}
}

func TestReadOnlyAndBudget(t *testing.T) {
	fm := &fakeModel{replies: []string{
		`{"role":"assistant","content":null,"tool_calls":[` + call("c1", "write_file", `{"path":"x.txt","content":"x"}`) + `]}`,
		`{"role":"assistant","content":"cannot"}`,
	}}
	srv := httptest.NewServer(fm)
	defer srv.Close()
	box := newProject(t)
	a := New(&Config{BaseURL: srv.URL, APIKey: "k", Model: "m", Mode: "read", BudgetTokens: 150}, box)
	if ans, err := a.Send(context.Background(), "write"); err != nil || ans != "cannot" {
		t.Fatal(ans, err)
	}
	if _, err := os.Stat(filepath.Join(box.Dir(), "x.txt")); err == nil {
		t.Fatal("read-only mode wrote a file")
	}
	for _, tl := range fm.reqs[0]["tools"].([]any) {
		name := tl.(map[string]any)["function"].(map[string]any)["name"]
		if name == "write_file" {
			t.Fatal("read-only mode offers write_file")
		}
	}
	if _, err := a.Send(context.Background(), "again"); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("the budget stops the session: %v", err)
	}
}

func TestSummarize(t *testing.T) {
	fm := &fakeModel{replies: []string{`{"role":"assistant","content":"Make the hero faster\n\nSpeed 90 -> 99."}`}}
	srv := httptest.NewServer(fm)
	defer srv.Close()
	cfg := &Config{BaseURL: srv.URL, APIKey: "k", Model: "m"}
	msg, err := Summarize(context.Background(), cfg.Client(), "diff --git a/x b/x\n-1\n+2\n")
	if err != nil || !strings.HasPrefix(msg, "Make the hero faster") {
		t.Fatal(msg, err)
	}
	bad := &Config{BaseURL: srv.URL, APIKey: "wrong", Model: "m"}
	if _, err := Summarize(context.Background(), bad.Client(), "x"); err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatal(err)
	}
}

// DeepSeek refuses a conversation with tools whose earlier thinking is
// missing: the agent keeps reasoning_content and sends it back.
func TestReasoningIsSentBack(t *testing.T) {
	for _, stream := range []bool{false, true} {
		fm := &fakeModel{stream: stream, replies: []string{
			`{"role":"assistant","content":"","reasoning_content":"I should read a.tdsl","tool_calls":[` + call("c1", "read_file", `{"path":"scripts/a.tdsl"}`) + `]}`,
			`{"role":"assistant","content":"ok"}`,
		}}
		srv := httptest.NewServer(fm)
		cfg := &Config{BaseURL: srv.URL, APIKey: "k", Model: "m", Preset: "deepseek", Extra: map[string]any{"thinking": map[string]any{"type": "enabled"}}}
		a := New(cfg, newProject(t))
		if !stream {
			a.OnEvent = nil
		} else {
			a.OnEvent = func(Event) {}
		}
		if _, err := a.Send(context.Background(), "go"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		second := fm.reqs[1]
		if _, ok := second["thinking"]; !ok {
			t.Fatal("the extra fields are sent")
		}
		asst := second["messages"].([]any)[2].(map[string]any)
		if asst["reasoning_content"] != "I should read a.tdsl" {
			t.Fatalf("stream=%v: %v", stream, asst)
		}
	}
}

func TestPresets(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "from-env")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	c := &Config{}
	if err := c.Use("deepseek", ""); err != nil {
		t.Fatal(err)
	}
	if c.Model != "deepseek-flash" || !c.Vision || c.BaseURL != "https://api.deepseek.com" || c.APIKeyEnv != "DEEPSEEK_API_KEY" {
		t.Fatalf("%+v", c)
	}
	if err := c.Use("qwen", "qwen4-max"); err != nil || c.Model != "qwen4-max" || !strings.Contains(c.BaseURL, "dashscope-intl") {
		t.Fatal(c, err)
	}
	if err := c.Use("qwen", "nope"); err == nil {
		t.Fatal("unknown model")
	}
	if c.noThinking()["enable_thinking"] != false {
		t.Fatal("qwen thinking switch")
	}
	// a key from the environment is used but not written to the file
	d := &Config{}
	d.Use("deepseek", "deepseek-v4-pro")
	if d.Client().APIKey != "from-env" {
		t.Fatal("the key comes from the environment")
	}
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	p, _ := ConfigPath()
	data, _ := os.ReadFile(p)
	if strings.Contains(string(data), "from-env") || !strings.Contains(string(data), "DEEPSEEK_API_KEY") {
		t.Fatalf("saved: %s", data)
	}
}
