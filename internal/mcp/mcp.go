// Package mcp serves the tools of a ViDE project (package tools) over the Model
// Context Protocol, so that other agents (Claude Code, Cursor, Codex, any MCP
// client) can work in it: over stdio, or over HTTP on this computer only.
package mcp

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mefoxdev/videruntime/internal/agent/knowledge"
	"github.com/mefoxdev/videruntime/internal/agent/tools"
)

// Server answers MCP requests with the tools of a box.
type Server struct {
	Box *tools.Box
	// ReadOnly offers only the tools that change nothing.
	ReadOnly bool
	// Name and Version are told to clients.
	Name, Version string
}

// The protocol versions this server speaks, newest first.
var versions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

const instructions = `This server works in one ViDE game project (a 2D game platform): its files, scenes (.vide.json), TrueDSL scripts (.tdsl), Vimg pictures (.vimg) and Vtune songs (.vtune).
Start with vide_docs {"topic":"guide"}. Use the narrowest tool for a change (edit_file, node_set, image_paint, song_pattern), then check_project and playtest.
After a finished piece of work call history_pending, then save_checkpoint with a short commit message that sums the change up: the project keeps every save on the branch vide/autosave for the author to review. Never call review_accept unless the author asked.`

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// MaxMessage bounds one request.
const MaxMessage = 16 << 20

// Handle answers one JSON-RPC message (or a batch); nil means no answer (a
// notification).
func (s *Server) Handle(ctx context.Context, data []byte) []byte {
	data = []byte(strings.TrimSpace(string(data)))
	if len(data) > 0 && data[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(data, &batch); err != nil {
			return mustJSON(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
		}
		var out []json.RawMessage
		for _, m := range batch {
			if r := s.Handle(ctx, m); r != nil {
				out = append(out, r)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return mustJSON(out)
	}
	var req request
	if err := json.Unmarshal(data, &req); err != nil {
		return mustJSON(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
	}
	result, rerr := s.dispatch(ctx, &req)
	if len(req.ID) == 0 { // a notification
		return nil
	}
	resp := response{JSONRPC: "2.0", ID: req.ID}
	if rerr != nil {
		resp.Error = rerr
	} else {
		resp.Result = result
	}
	return mustJSON(resp)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32603, err.Error()}})
	}
	return b
}

func (s *Server) dispatch(ctx context.Context, req *request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		v := versions[0]
		for _, known := range versions {
			if p.ProtocolVersion == known {
				v = known
			}
		}
		name, ver := s.Name, s.Version
		if name == "" {
			name = "vide"
		}
		if ver == "" {
			ver = "0.1"
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{},
			},
			"serverInfo":   map[string]any{"name": name, "version": ver},
			"instructions": instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil
	case "tools/list":
		var list []map[string]any
		for _, t := range s.Box.Tools() {
			if s.ReadOnly && t.Kind != tools.Read {
				continue
			}
			list = append(list, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"inputSchema": t.Schema,
				"annotations": map[string]any{
					"readOnlyHint":    t.Kind == tools.Read,
					"destructiveHint": t.Kind == tools.Destructive,
					"openWorldHint":   false,
				},
			})
		}
		return map[string]any{"tools": list}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "bad params"}
		}
		t, ok := s.Box.Find(p.Name)
		if !ok || (s.ReadOnly && t.Kind != tools.Read) {
			return nil, &rpcError{-32602, fmt.Sprintf("unknown tool %q", p.Name)}
		}
		res := s.Box.Call(ctx, p.Name, p.Arguments)
		var content []map[string]any
		for _, part := range res.Parts {
			if part.PNG != nil {
				content = append(content, map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(part.PNG)})
			} else {
				content = append(content, map[string]any{"type": "text", "text": part.Text})
			}
		}
		if content == nil {
			content = []map[string]any{{"type": "text", "text": ""}}
		}
		return map[string]any{"content": content, "isError": res.IsError}, nil
	case "resources/list":
		return map[string]any{"resources": []map[string]any{{
			"uri": "vide://guide", "name": "ViDE guide", "mimeType": "text/markdown",
			"description": "How a ViDE project is made, the scene format and TrueDSL in short",
		}}}, nil
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		json.Unmarshal(req.Params, &p)
		if p.URI != "vide://guide" {
			return nil, &rpcError{-32002, "resource not found"}
		}
		return map[string]any{"contents": []map[string]any{{"uri": p.URI, "mimeType": "text/markdown", "text": knowledge.Guide}}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

// ServeStdio reads newline-delimited messages from r and writes answers to w
// until r ends. Requests run one after another, in order.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), MaxMessage)
	bw := bufio.NewWriter(w)
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		if out := s.Handle(ctx, line); out != nil {
			bw.Write(out)
			bw.WriteByte('\n')
			if err := bw.Flush(); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// TokenPath is where the HTTP token is kept.
func TokenPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "vide", "mcp-token"), nil
}

// Token reads the HTTP token, making one (0600) the first time.
func Token() (string, error) {
	p, err := TokenPath()
	if err != nil {
		return "", err
	}
	if data, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		return strings.TrimSpace(string(data)), nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

// HTTPHandler serves MCP's streamable HTTP transport at any path (JSON
// answers, no server-sent events). Every request needs "Authorization: Bearer
// <token>"; a request from a web page of another site (its Origin is not
// this computer) is refused, so a browser cannot be used to reach the tools.
func (s *Server) HTTPHandler(token string) http.Handler {
	var mu sync.Mutex
	sessions := map[string]bool{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && !localOrigin(o) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="vide"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodPost:
		case http.MethodDelete:
			mu.Lock()
			delete(sessions, r.Header.Get("Mcp-Session-Id"))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			w.Header().Set("Allow", "POST, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, MaxMessage+1))
		if err != nil || len(data) > MaxMessage {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		var head struct {
			Method string `json:"method"`
		}
		json.Unmarshal(data, &head)
		if head.Method == "initialize" {
			b := make([]byte, 16)
			rand.Read(b)
			id := hex.EncodeToString(b)
			mu.Lock()
			sessions[id] = true
			mu.Unlock()
			w.Header().Set("Mcp-Session-Id", id)
		}
		out := s.Handle(r.Context(), data)
		if out == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(out)
	})
}

func localOrigin(o string) bool {
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// ListenHTTP serves MCP at http://addr/mcp; addr must be on this computer
// (127.0.0.1, ::1 or localhost).
func (s *Server) ListenHTTP(ctx context.Context, addr, token string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return errors.New("the MCP server listens only on this computer: use 127.0.0.1:<port>")
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", s.HTTPHandler(token))
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	err = srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
