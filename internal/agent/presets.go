package agent

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/mefoxdev/videruntime/internal/agent/llm"
)

// Preset is a ready way in to an AI service: the address, the models, how
// to switch thinking off for small jobs (commit messages), and where the
// key comes from. Prices are per million tokens, in dollars, at the
// service's busier rate (so a limit in money is never too generous); 0 means
// not known: fill them in to have a money limit.
type Preset struct {
	ID, Name string
	BaseURL  string
	Models   []PresetModel
	// KeyEnv is the environment variable the key is read from when the
	// settings hold none; KeyPage is where the key is made.
	KeyEnv, KeyPage string
	// NoThinking is added to requests that need no thinking (commit messages).
	NoThinking map[string]any
	Note       string
}

// PresetModel is one model of a preset.
type PresetModel struct {
	ID, Label         string
	Vision            bool
	Context           int // tokens the agent keeps (not the model's whole window: that would cost much)
	PriceIn, PriceOut float64
}

// Presets are the services ViDE knows how to reach (checked December 2026).
var Presets = []Preset{
	{
		ID: "deepseek", Name: "DeepSeek",
		BaseURL: "https://api.deepseek.com",
		Models: []PresetModel{
			{ID: "deepseek-flash", Label: "Flash: fast and cheap, sees images", Vision: true, Context: 128000, PriceIn: 0.3, PriceOut: 1.2},
			{ID: "deepseek-v4-pro", Label: "V4 Pro: stronger, no images", Context: 128000, PriceIn: 1.32, PriceOut: 3.96},
		},
		KeyEnv: "DEEPSEEK_API_KEY", KeyPage: "https://platform.deepseek.com/api_keys",
		NoThinking: map[string]any{"thinking": map[string]any{"type": "disabled"}},
		Note:       "Off-peak hours (outside 01-04 and 06-10 UTC on weekdays) cost half.",
	},
	{
		ID: "qwen", Name: "Qwen (Alibaba Cloud, Singapore)",
		BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
		Models:  qwenModels,
		KeyEnv:  "DASHSCOPE_API_KEY", KeyPage: "https://modelstudio.console.alibabacloud.com/",
		NoThinking: map[string]any{"enable_thinking": false},
		Note:       "Keys are per region: a Singapore key works only with the Singapore address.",
	},
	{
		ID: "qwen-us", Name: "Qwen (Alibaba Cloud, Virginia)",
		BaseURL: "https://dashscope-us.aliyuncs.com/compatible-mode/v1",
		Models:  qwenModels,
		KeyEnv:  "DASHSCOPE_API_KEY", KeyPage: "https://modelstudio.console.alibabacloud.com/",
		NoThinking: map[string]any{"enable_thinking": false},
		Note:       "Keys are per region: a Virginia key works only with the Virginia address.",
	},
	{
		ID: "qwen-cn", Name: "Qwen (Aliyun Bailian, Beijing)",
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		Models:  qwenModels,
		KeyEnv:  "DASHSCOPE_API_KEY", KeyPage: "https://bailian.console.aliyun.com/",
		NoThinking: map[string]any{"enable_thinking": false},
		Note:       "For accounts of mainland China. Newer Beijing workspaces may give their own address (https://<workspace>.cn-beijing.maas.aliyuncs.com/compatible-mode/v1): put it in Address if so.",
	},
}

var qwenModels = []PresetModel{
	{ID: "qwen3.7-plus", Label: "3.7 Plus: balanced, sees images", Vision: true, Context: 128000},
	{ID: "qwen4-max", Label: "4 Max: strongest, sees images", Vision: true, Context: 128000},
	{ID: "qwen3.8-flash", Label: "3.8 Flash: fast and cheap", Context: 128000},
}

// FindPreset returns the preset with id.
func FindPreset(id string) (*Preset, bool) {
	for i := range Presets {
		if Presets[i].ID == id {
			return &Presets[i], true
		}
	}
	return nil, false
}

// Model returns the preset's model with id (the first one if id is "").
func (p *Preset) Model(id string) (PresetModel, bool) {
	for _, m := range p.Models {
		if m.ID == id || id == "" {
			return m, true
		}
	}
	return PresetModel{}, false
}

// Use sets c up for the preset and one of its models (model "" is the
// first). The key stays as it is; without one, the preset's variable is used.
func (c *Config) Use(presetID, model string) error {
	p, ok := FindPreset(presetID)
	if !ok {
		return errors.New("unknown preset " + presetID)
	}
	m, ok := p.Model(model)
	if !ok {
		var ids []string
		for _, m := range p.Models {
			ids = append(ids, m.ID)
		}
		return errors.New(p.Name + " has no model " + model + "; it has " + strings.Join(ids, ", "))
	}
	c.Preset, c.BaseURL, c.Model, c.Vision = p.ID, p.BaseURL, m.ID, m.Vision
	c.ContextTokens, c.PriceIn, c.PriceOut = m.Context, m.PriceIn, m.PriceOut
	if c.APIKey == "" && c.APIKeyEnv == "" {
		c.APIKeyEnv = p.KeyEnv
	}
	return nil
}

// noThinking is what turns thinking off for the configured service.
func (c *Config) noThinking() map[string]any {
	if p, ok := FindPreset(c.Preset); ok {
		return p.NoThinking
	}
	return nil
}

// Test sends the model a tiny request and says what went wrong, if anything.
func (c *Config) Test(ctx context.Context) error {
	if !c.Ready() {
		return errors.New("the address and the model are needed")
	}
	if c.APIKey == "" && !strings.Contains(c.BaseURL, "localhost") && !strings.Contains(c.BaseURL, "127.0.0.1") {
		return errors.New("no API key")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	_, err := c.Client().Complete(ctx, llm.Request{
		Messages:  []llm.Message{{Role: "user", Content: "Answer with one word: ready"}},
		MaxTokens: 20,
		Extra:     c.noThinking(),
	}, nil)
	return err
}
