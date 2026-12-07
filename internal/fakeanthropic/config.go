package fakeanthropic

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"go.yaml.in/yaml/v3"
)

var errInvalidConfig = errors.New("invalid config")

// defaultYAML is the config the command uses without --config: the three
// default models and the reply rules of the design (section 4).
//
//go:embed testdata/default.yaml
var defaultYAML []byte

// Config configures a Server.
type Config struct {
	// Models are the model ids the server serves.
	Models []string `yaml:"models"`
	// Rules decide the reply, first match wins.
	Rules []Rule `yaml:"rules"`
	// Faults are active from startup.
	Faults []Fault `yaml:"faults"`
}

// Rule replies to the last user text matching a pattern, with text or with
// a tool_use. Set exactly one of Text and Tool.
type Rule struct {
	// Name labels the rule in errors.
	Name string `yaml:"name"`
	// Match is a regular expression matched against the last user text.
	Match string `yaml:"match"`
	// Text is a text/template for the reply text.
	Text string `yaml:"text"`
	// Tool is the name of a tool to call instead of replying with text.
	Tool string `yaml:"tool"`
	// Preface is a text/template for a text block sent before the tool_use
	// in the same message, so the reply has two content blocks. It needs
	// Tool.
	Preface string `yaml:"preface"`
	// Input maps each field of the tool's input to a text/template.
	Input map[string]string `yaml:"input"`
	// AfterTool makes the rule apply only when the last user message holds
	// a tool_result.
	AfterTool bool `yaml:"after_tool"`
}

// Fault is an injected failure, applied to the next requests it affects.
type Fault struct {
	// Model limits the fault to requests for this model. Empty means all.
	Model string `yaml:"model" json:"model"`
	// Count is how many requests the fault affects. Zero means until removed.
	Count int `yaml:"count" json:"count"`
	// Effect is one of "status", "hang", "slow_first_token" or
	// "drop_after_events".
	Effect string `yaml:"effect" json:"effect"`
	// Status is the HTTP status of the "status" effect.
	Status int `yaml:"status" json:"status"`
	// Type is error.type in the body of the "status" effect. Empty picks
	// the type Anthropic uses for the status.
	Type string `yaml:"type" json:"type"`
	// Message is error.message in the body of the "status" effect.
	Message string `yaml:"message" json:"message"`
	// Headers are added to the "status" response.
	Headers map[string]string `yaml:"headers" json:"headers"`
	// DelayMS is how long "slow_first_token" waits before replying.
	DelayMS int `yaml:"delay_ms" json:"delay_ms"`
	// Events is how many stream events "drop_after_events" sends before it
	// drops the connection.
	Events int `yaml:"events" json:"events"`
}

// ParseConfig decodes a YAML config. Fields the data omits keep their
// defaults, and unknown fields are an error. New validates the result.
func ParseConfig(data []byte) (Config, error) {
	cfg := Config{Models: defaultModels()}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("parsing config: %w", err)
	}
	return cfg, nil
}

// LoadConfig reads a YAML config file. See ParseConfig.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("reading config: %w", err)
	}
	return ParseConfig(data)
}

// DefaultConfig returns the config the command uses without --config.
func DefaultConfig() (Config, error) {
	return ParseConfig(defaultYAML)
}

func defaultModels() []string {
	return []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}
}

func validateModels(models []string) error {
	if len(models) == 0 {
		return fmt.Errorf("%w: at least one model is required", errInvalidConfig)
	}
	seen := make([]string, 0, len(models))
	for _, m := range models {
		if m == "" {
			return fmt.Errorf("%w: model name is required", errInvalidConfig)
		}
		if slices.Contains(seen, m) {
			return fmt.Errorf("%w: duplicate model %q", errInvalidConfig, m)
		}
		seen = append(seen, m)
	}
	return nil
}
