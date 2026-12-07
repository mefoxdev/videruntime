package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mefoxdev/videruntime/internal/agent/tools"
)

func box(t *testing.T) *tools.Box {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.tdsl"), []byte("var a = 1\n"), 0o644)
	b, err := tools.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStdio(t *testing.T) {
	s := &Server{Box: box(t)}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_file","arguments":{"path":"a.tdsl"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_file","arguments":{"path":"../x"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"nope"}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"vide://guide"}}`,
	}, "\n")
	var out bytes.Buffer
	if err := s.ServeStdio(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("%d answers:\n%s", len(lines), out.String())
	}
	var init struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[0]), &init)
	if init.Result.ProtocolVersion != "2025-03-26" {
		t.Fatal(lines[0])
	}
	if !strings.Contains(lines[1], `"name":"playtest"`) || !strings.Contains(lines[1], `"destructiveHint":true`) {
		t.Fatal("tools/list")
	}
	if !strings.Contains(lines[2], `var a = 1`) || !strings.Contains(lines[2], `"isError":false`) {
		t.Fatal(lines[2])
	}
	if !strings.Contains(lines[3], `"isError":true`) {
		t.Fatal(lines[3])
	}
	if !strings.Contains(lines[4], `-32601`) {
		t.Fatal(lines[4])
	}
	if !strings.Contains(lines[5], "TrueDSL") {
		t.Fatal(lines[5])
	}
}

func TestReadOnly(t *testing.T) {
	s := &Server{Box: box(t), ReadOnly: true}
	out := string(s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	if strings.Contains(out, "write_file") || !strings.Contains(out, "read_file") {
		t.Fatal(out)
	}
	out = string(s.Handle(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write_file","arguments":{"path":"b.txt","content":"x"}}}`)))
	if !strings.Contains(out, "unknown tool") {
		t.Fatal(out)
	}
}

func TestHTTP(t *testing.T) {
	s := &Server{Box: box(t)}
	h := s.HTTPHandler("secret")
	post := func(body, tok, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	if w := post(init, "", ""); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
	if w := post(init, "wrong", ""); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
	if w := post(init, "secret", "https://evil.example"); w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
	w := post(init, "secret", "http://localhost:3000")
	if w.Code != 200 || w.Header().Get("Mcp-Session-Id") == "" || !strings.Contains(w.Body.String(), "serverInfo") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "secret", ""); w.Code != http.StatusAccepted {
		t.Fatal(w.Code)
	}
	if err := (&Server{Box: s.Box}).ListenHTTP(context.Background(), "0.0.0.0:0", "x"); err == nil {
		t.Fatal("listening on all interfaces is refused")
	}
}
