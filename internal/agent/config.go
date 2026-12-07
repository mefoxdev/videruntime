package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mefoxdev/videruntime/internal/agent/llm"
)

// Config is how the agent reaches its model and how far it may go. It lives in
// <user config dir>/vide/agent.json (0600: it may hold the API key); the
// environment overrides it: VIDE_AI_BASE_URL, VIDE_AI_KEY, VIDE_AI_MODEL.
type Config struct {
	// BaseURL of an OpenAI-compatible API, like https://api.openai.com/v1,
	// https://openrouter.ai/api/v1, https://api.deepseek.com/v1 or
	// http://localhost:11434/v1 (Ollama).
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key,omitempty"`
	// APIKeyEnv names an environment variable that holds the key instead.
	APIKeyEnv string `json:"api_key_env,omitempty"`
	Model     string `json:"model"`
	// Vision: the model understands images (screenshots, pictures).
	Vision bool `json:"vision"`
	// Mode: "ask" (default: writes go ahead, deleting and accepting ask the
	// person), "auto" (nothing asks), "read" (only looking, no changes).
	Mode string `json:"mode,omitempty"`

	// Limits. 0 means the default.
	MaxSteps      int     `json:"max_steps,omitempty"`      // tool rounds per request, default 40
	MaxTokens     int     `json:"max_tokens,omitempty"`     // tokens of one answer (thinking included), default 32000
	ContextTokens int     `json:"context_tokens,omitempty"` // the model's context, default 64000
	BudgetTokens  int     `json:"budget_tokens,omitempty"`  // tokens of a whole session, default unlimited
	PriceIn       float64 `json:"price_in,omitempty"`       // money per million prompt tokens
	PriceOut      float64 `json:"price_out,omitempty"`      // money per million answer tokens
	BudgetMoney   float64 `json:"budget_money,omitempty"`   // money of a whole session, 0 = unlimited

	Headers map[string]string `json:"headers,omitempty"`
	// Preset is the service this was set up from (presets.go), "" for any other.
	Preset string `json:"preset,omitempty"`
	// Extra fields of every request body (service switches, like DeepSeek's
	// {"thinking":{"type":"disabled"}} or Qwen's {"enable_thinking":false}).
	Extra map[string]any `json:"extra,omitempty"`

	keyFromEnv bool
}

// ConfigPath is where the configuration is kept.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "vide", "agent.json"), nil
}

// LoadConfig reads the configuration; a missing file is an empty one.
func LoadConfig() (*Config, error) {
	c := &Config{}
	p, err := ConfigPath()
	if err == nil {
		data, err := os.ReadFile(p)
		switch {
		case err == nil:
			if err := json.Unmarshal(data, c); err != nil {
				return nil, fmt.Errorf("%s: %v", p, err)
			}
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		}
	}
	if v := os.Getenv("VIDE_AI_BASE_URL"); v != "" {
		c.BaseURL = v
	}
	if v := os.Getenv("VIDE_AI_MODEL"); v != "" {
		c.Model = v
	}
	if v := os.Getenv("VIDE_AI_KEY"); v != "" {
		c.APIKey = v
	}
	c.resolveKey()
	return c, nil
}

// resolveKey reads the key from APIKeyEnv when the settings hold none.
func (c *Config) resolveKey() {
	if c.APIKey == "" && c.APIKeyEnv != "" {
		c.APIKey = os.Getenv(c.APIKeyEnv)
		c.keyFromEnv = c.APIKey != ""
	}
}

// Save writes the configuration (readable only by its owner).
func (c *Config) Save() error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	saved := *c
	if c.keyFromEnv {
		saved.APIKey = "" // a key from the environment stays there
	}
	data, err := json.MarshalIndent(&saved, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Ready says whether a model is set up.
func (c *Config) Ready() bool { return c != nil && c.BaseURL != "" && c.Model != "" }

// Client makes the API client.
func (c *Config) Client() *llm.Client {
	c.resolveKey()
	return &llm.Client{BaseURL: c.BaseURL, APIKey: c.APIKey, Model: c.Model, Headers: c.Headers, Extra: c.Extra}
}

func (c *Config) maxSteps() int      { return or(c.MaxSteps, 40) }
func (c *Config) maxTokens() int     { return or(c.MaxTokens, 32000) }
func (c *Config) contextTokens() int { return or(c.ContextTokens, 64000) }

func or(v, d int) int {
	if v > 0 {
		return v
	}
	return d
}
