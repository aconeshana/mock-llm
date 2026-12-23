package directive

import (
	"regexp"
	"strconv"
	"strings"
)

// Protocol identifies one of the four wire protocols or cloud-wrapped variants.
type Protocol string

const (
	ProtoOpenAIChat      Protocol = "P1_OPENAI_CHAT"
	ProtoOpenAIResponses Protocol = "P2_OPENAI_RESPONSES"
	ProtoAnthropic       Protocol = "P3_ANTHROPIC_MESSAGES"
	ProtoGemini          Protocol = "P4_GEMINI_CONTENT"
)

// ToolSpec holds a normalized function tool definition extracted from the request.
type ToolSpec struct {
	Name string
}

// Directive holds the resolved behavior and parameters for a single request.
type Directive struct {
	Protocol        Protocol          `json:"protocol"`
	BedrockBinary   bool              `json:"bedrock_binary,omitempty"`
	Model           string            `json:"model"`
	Stream          bool              `json:"stream"`
	IncludeUsage    bool              `json:"include_usage"`
	PromptText      string            `json:"prompt_text"`
	Scenarios       []string          `json:"scenarios"`
	Params          map[string]string `json:"params"`
	Tools           []ToolSpec        `json:"tools,omitempty"`
	HasThinkingReq  bool              `json:"has_thinking_req"`
	Temperature     *float64          `json:"temperature,omitempty"`
	TopP            *float64          `json:"top_p,omitempty"`
	HasStreamOption bool              `json:"has_stream_options"`
	RawBody         map[string]any    `json:"-"`
}

// Has reports whether the named scenario was triggered on this request.
func (d *Directive) Has(name string) bool {
	for _, s := range d.Scenarios {
		if s == name {
			return true
		}
	}
	return false
}

// PrimaryScenario returns a joined summary of active scenarios, or "normal".
func (d *Directive) PrimaryScenario() string {
	if len(d.Scenarios) == 0 {
		return "normal"
	}
	return strings.Join(d.Scenarios, "+")
}

// IntParam returns the integer value of a directive parameter, or def when absent/invalid.
func (d *Directive) IntParam(key string, def int) int {
	v, ok := d.Params[key]
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

var mockTagRe = regexp.MustCompile(`\[mock:([^\]]+)\]`)

// CleanEchoText strips inline [mock:...] tags and produces a bounded echo reply string.
func CleanEchoText(prompt string) string {
	cleaned := strings.TrimSpace(mockTagRe.ReplaceAllString(prompt, ""))
	if cleaned == "" {
		return "Mock LLM verified protocol handling."
	}
	runes := []rune(cleaned)
	if len(runes) > 48 {
		cleaned = string(runes[:48])
	}
	return "Ack: " + cleaned
}
