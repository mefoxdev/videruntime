// Package llm talks to any OpenAI-compatible chat completions API (OpenAI,
// OpenRouter, DeepSeek, Mistral, a local llama.cpp / Ollama / LM Studio
// server...) with function calling and streaming.
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Message is one message of a chat.
type Message struct {
	Role       string     `json:"role"` // system, user, assistant, tool
	Content    any        `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// ReasoningContent is the model's thinking (DeepSeek, Qwen in thinking
	// mode). It is kept in the conversation and sent back: DeepSeek refuses a
	// conversation with tools whose earlier thinking is missing.
	ReasoningContent string `json:"reasoning_content,omitempty"`
	Name             string `json:"name,omitempty"`
}

// Text returns the content as text (parts joined).
func (m Message) Text() string {
	switch c := m.Content.(type) {
	case string:
		return c
	case []ContentPart:
		var b strings.Builder
		for _, p := range c {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// ContentPart is a piece of a multimodal message.
type ContentPart struct {
	Type     string    `json:"type"` // text, image_url
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ImageURL is an image, usually a data: URL.
type ImageURL struct {
	URL string `json:"url"`
}

// ToolCall is a call the model asks for.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Tool describes a function the model may call.
type Tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

// NewTool makes a function tool.
func NewTool(name, desc string, params json.RawMessage) Tool {
	var t Tool
	t.Type = "function"
	t.Function.Name, t.Function.Description, t.Function.Parameters = name, desc, params
	return t
}

// Usage is what a request cost in tokens.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// Request is one chat completion.
type Request struct {
	Messages    []Message
	Tools       []Tool
	MaxTokens   int
	Temperature *float64
	// Extra fields of the request body, over the client's own (like
	// {"thinking":{"type":"disabled"}} for DeepSeek).
	Extra map[string]any
}

// Response is the model's answer.
type Response struct {
	Message      Message
	FinishReason string
	Usage        Usage
}

// Client is a chat completions endpoint.
type Client struct {
	BaseURL string // like https://api.openai.com/v1
	APIKey  string
	Model   string
	HTTP    *http.Client
	// Headers are sent with every request (some services want their own).
	Headers map[string]string
	// Extra fields of every request body (service-specific switches).
	Extra map[string]any
}

// MaxResponseBytes bounds one response.
const MaxResponseBytes = 32 << 20

// Complete runs one request. With onText set the answer is streamed and the
// text arrives piece by piece as it is written.
func (c *Client) Complete(ctx context.Context, req Request, onText func(string)) (*Response, error) {
	if c.BaseURL == "" || c.Model == "" {
		return nil, errors.New("the AI is not set up: base URL and model are needed")
	}
	body := map[string]any{}
	for k, v := range c.Extra {
		body[k] = v
	}
	for k, v := range req.Extra {
		body[k] = v
	}
	body["model"], body["messages"] = c.Model, req.Messages
	if len(req.Tools) > 0 {
		body["tools"] = req.Tools
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	stream := onText != nil
	if stream {
		body["stream"] = true
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		hr.Header.Set("Content-Type", "application/json")
		if c.APIKey != "" {
			hr.Header.Set("Authorization", "Bearer "+c.APIKey)
		}
		for k, v := range c.Headers {
			hr.Header.Set(k, v)
		}
		hc := c.HTTP
		if hc == nil {
			hc = &http.Client{Timeout: 10 * time.Minute}
		}
		resp, err = hc.Do(hr)
		if err != nil {
			return nil, err
		}
		// busy or overloaded: wait and try again, a few times
		if (resp.StatusCode == 429 || resp.StatusCode >= 500) && attempt < 3 {
			resp.Body.Close()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(2<<attempt) * time.Second):
			}
			continue
		}
		break
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("the AI service answered %s: %s", resp.Status, apiError(msg))
	}
	if !stream || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		var r struct {
			Choices []struct {
				Message      Message `json:"message"`
				FinishReason string  `json:"finish_reason"`
			} `json:"choices"`
			Usage Usage `json:"usage"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, MaxResponseBytes)).Decode(&r); err != nil {
			return nil, fmt.Errorf("the AI service sent a bad answer: %v", err)
		}
		if len(r.Choices) == 0 {
			return nil, errors.New("the AI service sent no answer")
		}
		out := &Response{Message: r.Choices[0].Message, FinishReason: r.Choices[0].FinishReason, Usage: r.Usage}
		if stream {
			onText(out.Message.Text())
		}
		return out, nil
	}
	return readStream(io.LimitReader(resp.Body, MaxResponseBytes), onText)
}

// apiError pulls the message out of an error body.
func apiError(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return strings.TrimSpace(string(body))
}

func readStream(r io.Reader, onText func(string)) (*Response, error) {
	out := &Response{Message: Message{Role: "assistant"}}
	var text, reasoning strings.Builder
	var calls []ToolCall
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			break
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *Usage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		if ev.Error != nil {
			return nil, fmt.Errorf("the AI service: %s", ev.Error.Message)
		}
		if ev.Usage != nil {
			out.Usage = *ev.Usage
		}
		for _, ch := range ev.Choices {
			reasoning.WriteString(ch.Delta.ReasoningContent)
			if ch.Delta.Content != "" {
				text.WriteString(ch.Delta.Content)
				onText(ch.Delta.Content)
			}
			for _, tc := range ch.Delta.ToolCalls {
				if tc.Index < 0 || tc.Index > 128 {
					continue
				}
				for len(calls) <= tc.Index {
					calls = append(calls, ToolCall{Type: "function"})
				}
				c := &calls[tc.Index]
				if tc.ID != "" {
					c.ID = tc.ID
				}
				if tc.Function.Name != "" {
					c.Function.Name += tc.Function.Name
				}
				c.Function.Arguments += tc.Function.Arguments
			}
			if ch.FinishReason != "" {
				out.FinishReason = ch.FinishReason
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("the AI answer broke off: %v", err)
	}
	out.Message.Content = text.String()
	out.Message.ReasoningContent = reasoning.String()
	for i := range calls {
		if calls[i].ID == "" {
			calls[i].ID = fmt.Sprintf("call_%d", i)
		}
	}
	out.Message.ToolCalls = calls
	return out, nil
}
