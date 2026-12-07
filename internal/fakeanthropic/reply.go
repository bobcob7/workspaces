package fakeanthropic

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"
)

// toolResultLimit is how many characters of a tool result the templates see.
const toolResultLimit = 200

// message is one entry of a Messages request. Content is a string or a list
// of blocks.
type message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// turn is what a reply is computed from: the last user message.
type turn struct {
	// last is the text of the text blocks and tool_result contents of the
	// last user message, joined with newlines.
	last string
	// toolResult is the text of its tool_result contents.
	toolResult    string
	hasToolResult bool
}

// reply is the answer to a request: text, or a tool_use.
type reply struct {
	text string
	// preface is a text block sent before the tool_use of the same message.
	preface string
	tool    string
	input   map[string]string
}

// rule is a compiled Rule.
type rule struct {
	name      string
	match     *regexp.Regexp
	afterTool bool
	text      *template.Template
	tool      string
	preface   *template.Template
	input     map[string]*template.Template
}

// templateData is what the rule templates see.
type templateData struct {
	// Match holds the submatches of the match, index 0 being the whole match.
	Match []string
	// Last is the last user text.
	Last string
	// ToolResult is the tool result text, cut to toolResultLimit characters.
	ToolResult string
}

// lastTurn reads the last message whose role is user. Messages after it, such
// as the system message Claude Code 2.1.337 sends, are skipped.
func lastTurn(msgs []message) turn {
	for _, m := range slices.Backward(msgs) {
		if m.Role == "user" {
			return userTurn(m.Content)
		}
	}
	return turn{}
}

func userTurn(content any) turn {
	switch c := content.(type) {
	case string:
		return turn{last: c}
	case []any:
		return blocksTurn(c)
	}
	return turn{}
}

func blocksTurn(blocks []any) turn {
	var pieces, results []string
	hasResult := false
	for _, b := range blocks {
		block, ok := b.(map[string]any)
		if !ok {
			continue
		}
		switch block["type"] {
		case "text":
			pieces = append(pieces, textOf(block["text"]))
		case "tool_result":
			hasResult = true
			text := blockText(block["content"])
			pieces = append(pieces, text)
			results = append(results, text)
		}
	}
	return turn{last: strings.Join(pieces, "\n"), toolResult: strings.Join(results, "\n"), hasToolResult: hasResult}
}

// blockText is the text of a tool_result content: a string, or a list of
// text blocks.
func blockText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var texts []string
		for _, b := range c {
			if block, ok := b.(map[string]any); ok && block["type"] == "text" {
				texts = append(texts, textOf(block["text"]))
			}
		}
		return strings.Join(texts, "\n")
	}
	return ""
}

func textOf(v any) string {
	s, _ := v.(string)
	return s
}

// compileRules checks and compiles the rules of a config.
func compileRules(rules []Rule) ([]rule, error) {
	out := make([]rule, 0, len(rules))
	for _, r := range rules {
		c, err := compileRule(r)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.Name, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func compileRule(r Rule) (rule, error) {
	if (r.Text == "") == (r.Tool == "") {
		return rule{}, fmt.Errorf("%w: set exactly one of text and tool", errInvalidConfig)
	}
	if r.Tool == "" && r.Preface != "" {
		return rule{}, fmt.Errorf("%w: preface needs tool", errInvalidConfig)
	}
	if r.Tool == "" && len(r.Input) > 0 {
		return rule{}, fmt.Errorf("%w: input needs tool", errInvalidConfig)
	}
	match, err := regexp.Compile(r.Match)
	if err != nil {
		return rule{}, fmt.Errorf("compiling match: %w", err)
	}
	c := rule{name: r.Name, match: match, afterTool: r.AfterTool, tool: r.Tool}
	if r.Text != "" {
		c.text, err = parseTemplate(r.Name, r.Text)
		if err != nil {
			return rule{}, err
		}
	}
	if r.Preface != "" {
		c.preface, err = parseTemplate(r.Name, r.Preface)
		if err != nil {
			return rule{}, err
		}
	}
	c.input = make(map[string]*template.Template, len(r.Input))
	for k, v := range r.Input {
		tpl, err := parseTemplate(r.Name, v)
		if err != nil {
			return rule{}, fmt.Errorf("input %q: %w", k, err)
		}
		c.input[k] = tpl
	}
	return c, nil
}

func parseTemplate(name, src string) (*template.Template, error) {
	tpl, err := template.New(name).Parse(src)
	if err != nil {
		return nil, fmt.Errorf("parsing template: %w", err)
	}
	return tpl, nil
}

// respond answers t with the first rule that matches it. Without a match
// the answer is "ok".
func respond(rules []rule, t turn) (reply, error) {
	for _, r := range rules {
		if r.afterTool && !t.hasToolResult {
			continue
		}
		sub := r.match.FindStringSubmatch(t.last)
		if sub == nil {
			continue
		}
		return r.render(templateData{Match: sub, Last: t.last, ToolResult: truncateRunes(t.toolResult, toolResultLimit)})
	}
	return reply{text: "ok"}, nil
}

func (r rule) render(d templateData) (reply, error) {
	if r.tool == "" {
		text, err := execute(r.text, d)
		if err != nil {
			return reply{}, fmt.Errorf("rule %q: text: %w", r.name, err)
		}
		return reply{text: text}, nil
	}
	input := make(map[string]string, len(r.input))
	for k, tpl := range r.input {
		v, err := execute(tpl, d)
		if err != nil {
			return reply{}, fmt.Errorf("rule %q: input %q: %w", r.name, k, err)
		}
		input[k] = v
	}
	rep := reply{tool: r.tool, input: input}
	if r.preface != nil {
		preface, err := execute(r.preface, d)
		if err != nil {
			return reply{}, fmt.Errorf("rule %q: preface: %w", r.name, err)
		}
		rep.preface = preface
	}
	return rep, nil
}

func execute(tpl *template.Template, d templateData) (string, error) {
	var b strings.Builder
	if err := tpl.Execute(&b, d); err != nil {
		return "", fmt.Errorf("executing template: %w", err)
	}
	return b.String(), nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
