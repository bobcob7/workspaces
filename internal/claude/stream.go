package claude

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"strings"
)

// StreamEvent is one stream-json line, with the fields ws reads.
type StreamEvent struct {
	Type, Subtype string
	SessionID     string
	Raw           []byte         // the line as read
	Init          *StreamInit    // system/init
	Message       *StreamMessage // assistant, user
	Result        *StreamResult
	Denied        *StreamDenied  // system/permission_denied
	Retry         *StreamRetry   // system/api_retry
	Control       *StreamControl // control_request can_use_tool
}

// StreamInit is the system/init event: the session's setup.
type StreamInit struct {
	Model, CWD, PermissionMode, Version string
	Tools, MCPServers                   []string
}

// StreamMessage is an assistant or user turn.
type StreamMessage struct {
	Role   string
	Error  string
	Blocks []StreamBlock
	// ID is the API message id. Claude Code writes one line per content
	// block, so one request is several lines with the same id; empty when
	// the line has none.
	ID string
	// Sidechain is set for a subagent's message (the line has a
	// parent_tool_use_id): its request is not the session's.
	Sidechain bool
	// Usage is the tokens of the one API request behind an assistant
	// message; nil when the line has none.
	Usage *StreamUsage
	// Model is the model that answered the request; empty when the line
	// has none.
	Model string
	// UUID is the line's "uuid": for an echo, the one the caller wrote.
	UUID string
	// Replay is set on a user line that Claude Code echoes back under
	// --replay-user-messages: the model took that message.
	Replay bool
}

// StreamBlock is one content block of a message.
type StreamBlock struct {
	Type, Text, ID, Name, ToolUseID string
	Input                           jsontext.Value
	IsError                         bool
	Content                         string
}

// StreamResult is the result event that ends a turn.
type StreamResult struct {
	Subtype                                        string
	IsError                                        bool
	NumTurns                                       int
	Text, StopReason, TerminalReason, APIErrorType string
	APIErrorStatus                                 int
	Usage                                          StreamUsage
	CostUSD                                        float64
	Denials                                        int
}

// StreamUsage is the tokens a turn used.
type StreamUsage struct {
	InputTokens, OutputTokens, CacheCreationInputTokens, CacheReadInputTokens int
}

// StreamDenied is a system/permission_denied event.
type StreamDenied struct {
	Tool, ToolUseID, Message string
}

// StreamRetry is a system/api_retry event.
type StreamRetry struct {
	Attempt, MaxRetries, DelayMS, Status int
	Error                                string
}

// StreamControl is a control_request asking whether a tool may run.
type StreamControl struct {
	RequestID, Subtype, Tool, BlockedPath, ToolUseID string
	Input                                            jsontext.Value
}

// ParseStreamEvent parses one line. Unknown types parse with only
// Type, Subtype and Raw set; malformed JSON is an error.
func ParseStreamEvent(line []byte) (StreamEvent, error) {
	var head struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return StreamEvent{}, fmt.Errorf("parsing stream event: %w", err)
	}
	ev := StreamEvent{Type: head.Type, Subtype: head.Subtype, Raw: bytes.Clone(line)}
	var err error
	switch {
	case head.Type == "system" && head.Subtype == "init":
		err = parseInit(line, &ev)
	case head.Type == "system" && head.Subtype == "permission_denied":
		err = parseDenied(line, &ev)
	case head.Type == "system" && head.Subtype == "api_retry":
		err = parseRetry(line, &ev)
	case head.Type == "assistant" || head.Type == "user":
		err = parseMessage(line, &ev)
	case head.Type == "result":
		err = parseResult(line, &ev)
	case head.Type == "control_request":
		err = parseControl(line, &ev)
	}
	if err != nil {
		return StreamEvent{}, err
	}
	return ev, nil
}

func parseInit(line []byte, ev *StreamEvent) error {
	var w struct {
		SessionID      string           `json:"session_id"`
		CWD            string           `json:"cwd"`
		Model          string           `json:"model"`
		PermissionMode string           `json:"permissionMode"` //nolint:tagliatelle // Claude Code's wire name is camelCase.
		Version        string           `json:"claude_code_version"`
		Tools          []string         `json:"tools"`
		MCPServers     []jsontext.Value `json:"mcp_servers"`
	}
	if err := json.Unmarshal(line, &w); err != nil {
		return fmt.Errorf("parsing system init: %w", err)
	}
	ev.SessionID = w.SessionID
	ev.Init = &StreamInit{
		Model:          w.Model,
		CWD:            w.CWD,
		PermissionMode: w.PermissionMode,
		Version:        w.Version,
		Tools:          w.Tools,
		MCPServers:     mcpNames(w.MCPServers),
	}
	return nil
}

// mcpNames gives each MCP server's name, whether the listing holds names
// or objects with a name field.
func mcpNames(servers []jsontext.Value) []string {
	var names []string
	for _, raw := range servers {
		names = append(names, mcpName(raw))
	}
	return names
}

func mcpName(raw jsontext.Value) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name
	}
	var server struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &server) == nil {
		return server.Name
	}
	return ""
}

func parseMessage(line []byte, ev *StreamEvent) error {
	var w struct {
		SessionID string  `json:"session_id"`
		Error     string  `json:"error"`
		UUID      string  `json:"uuid"`
		IsReplay  bool    `json:"isReplay"` //nolint:tagliatelle // Claude Code's wire name is camelCase.
		Parent    *string `json:"parent_tool_use_id"`
		Message   struct {
			ID      string         `json:"id"`
			Model   string         `json:"model"`
			Role    string         `json:"role"`
			Error   string         `json:"error"`
			Content jsontext.Value `json:"content"`
			Usage   *wireUsage     `json:"usage"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &w); err != nil {
		return fmt.Errorf("parsing %s: %w", ev.Type, err)
	}
	blocks, err := contentBlocks(w.Message.Content)
	if err != nil {
		return err
	}
	msg := &StreamMessage{Role: w.Message.Role, Error: w.Message.Error, Blocks: blocks, ID: w.Message.ID, Model: w.Message.Model, Sidechain: w.Parent != nil && *w.Parent != "", UUID: w.UUID, Replay: w.IsReplay}
	if msg.Error == "" {
		msg.Error = w.Error
	}
	if w.Message.Usage != nil {
		u := StreamUsage(*w.Message.Usage)
		msg.Usage = &u
	}
	ev.SessionID = w.SessionID
	ev.Message = msg
	return nil
}

// contentBlocks reads a message's content, which is a string or a list of
// blocks.
func contentBlocks(raw jsontext.Value) ([]StreamBlock, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []StreamBlock{{Type: "text", Text: text}}, nil
	}
	var wire []struct {
		Type      string         `json:"type"`
		Text      string         `json:"text"`
		ID        string         `json:"id"`
		Name      string         `json:"name"`
		Input     jsontext.Value `json:"input"`
		ToolUseID string         `json:"tool_use_id"`
		IsError   bool           `json:"is_error"`
		Content   jsontext.Value `json:"content"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("parsing message content: %w", err)
	}
	blocks := make([]StreamBlock, 0, len(wire))
	for i := range wire {
		b := &wire[i]
		content, err := toolResultText(b.Content)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, StreamBlock{
			Type:      b.Type,
			Text:      b.Text,
			ID:        b.ID,
			Name:      b.Name,
			Input:     b.Input,
			ToolUseID: b.ToolUseID,
			IsError:   b.IsError,
			Content:   content,
		})
	}
	return blocks, nil
}

// toolResultText reads a tool result's content, which is a string or a list
// of blocks; the text blocks are joined with newlines.
func toolResultText(raw jsontext.Value) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", fmt.Errorf("parsing tool result content: %w", err)
	}
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n"), nil
}

func parseResult(line []byte, ev *StreamEvent) error {
	var w struct {
		SessionID      string           `json:"session_id"`
		IsError        bool             `json:"is_error"`
		NumTurns       int              `json:"num_turns"`
		Result         string           `json:"result"`
		StopReason     string           `json:"stop_reason"`
		TerminalReason string           `json:"terminal_reason"`
		APIErrorStatus int              `json:"api_error_status"`
		APIErrorType   string           `json:"api_error_type"`
		Usage          wireUsage        `json:"usage"`
		TotalCostUSD   float64          `json:"total_cost_usd"`
		Denials        []jsontext.Value `json:"permission_denials"`
	}
	if err := json.Unmarshal(line, &w); err != nil {
		return fmt.Errorf("parsing result: %w", err)
	}
	ev.SessionID = w.SessionID
	ev.Result = &StreamResult{
		Subtype:        ev.Subtype,
		IsError:        w.IsError,
		NumTurns:       w.NumTurns,
		Text:           w.Result,
		StopReason:     w.StopReason,
		TerminalReason: w.TerminalReason,
		APIErrorStatus: w.APIErrorStatus,
		APIErrorType:   w.APIErrorType,
		Usage:          StreamUsage(w.Usage),
		CostUSD:        w.TotalCostUSD,
		Denials:        len(w.Denials),
	}
	return nil
}

// wireUsage is a result's usage object. It has StreamUsage's fields, so the
// two convert to each other.
type wireUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

func parseDenied(line []byte, ev *StreamEvent) error {
	var w struct {
		SessionID string `json:"session_id"`
		ToolName  string `json:"tool_name"`
		ToolUseID string `json:"tool_use_id"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(line, &w); err != nil {
		return fmt.Errorf("parsing permission_denied: %w", err)
	}
	ev.SessionID = w.SessionID
	ev.Denied = &StreamDenied{Tool: w.ToolName, ToolUseID: w.ToolUseID, Message: w.Message}
	return nil
}

func parseRetry(line []byte, ev *StreamEvent) error {
	var w struct {
		SessionID   string `json:"session_id"`
		Attempt     int    `json:"attempt"`
		MaxRetries  int    `json:"max_retries"`
		DelayMS     int    `json:"retry_delay_ms"`
		ErrorStatus int    `json:"error_status"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(line, &w); err != nil {
		return fmt.Errorf("parsing api_retry: %w", err)
	}
	ev.SessionID = w.SessionID
	ev.Retry = &StreamRetry{
		Attempt:    w.Attempt,
		MaxRetries: w.MaxRetries,
		DelayMS:    w.DelayMS,
		Status:     w.ErrorStatus,
		Error:      w.Error,
	}
	return nil
}

func parseControl(line []byte, ev *StreamEvent) error {
	var w struct {
		SessionID string `json:"session_id"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype     string         `json:"subtype"`
			ToolName    string         `json:"tool_name"`
			Input       jsontext.Value `json:"input"`
			BlockedPath string         `json:"blocked_path"`
			ToolUseID   string         `json:"tool_use_id"`
		} `json:"request"`
	}
	if err := json.Unmarshal(line, &w); err != nil {
		return fmt.Errorf("parsing control_request: %w", err)
	}
	ev.SessionID = w.SessionID
	ev.Control = &StreamControl{
		RequestID:   w.RequestID,
		Subtype:     w.Request.Subtype,
		Tool:        w.Request.ToolName,
		BlockedPath: w.Request.BlockedPath,
		ToolUseID:   w.Request.ToolUseID,
		Input:       w.Request.Input,
	}
	return nil
}

// userTurn is the stdin line for one user message.
type userTurn struct {
	Type    string          `json:"type"`
	Message userTurnMessage `json:"message"`
}

type userTurnMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// UserTurn is the stdin line for one user message.
func UserTurn(text string) []byte {
	// A struct of strings always marshals.
	line, _ := json.Marshal(userTurn{Type: "user", Message: userTurnMessage{Role: "user", Content: text}})
	return append(line, '\n')
}

// interruptRequest is the stdin line that interrupts the turn in flight.
type interruptRequest struct {
	Type      string           `json:"type"`
	RequestID string           `json:"request_id"`
	Request   interruptSubtype `json:"request"`
}

type interruptSubtype struct {
	Subtype string `json:"subtype"`
}

// InterruptRequest is the stdin line that interrupts the turn in flight:
// claude aborts the running tools (they die at once), ends the turn with an
// error_during_execution result, and answers with a success control_response.
func InterruptRequest(requestID string) []byte {
	// A struct of strings always marshals.
	line, _ := json.Marshal(interruptRequest{Type: "control_request", RequestID: requestID, Request: interruptSubtype{Subtype: "interrupt"}})
	return append(line, '\n')
}

// controlEnvelope is the stdin line answering a control_request.
type controlEnvelope struct {
	Type     string       `json:"type"`
	Response controlReply `json:"response"`
}

type controlReply struct {
	Subtype   string        `json:"subtype"`
	RequestID string        `json:"request_id"`
	Response  controlAnswer `json:"response"`
}

type controlAnswer struct {
	Behavior     string         `json:"behavior"`
	UpdatedInput jsontext.Value `json:"updatedInput,omitzero"` //nolint:tagliatelle // the wire name is camelCase.
	Message      string         `json:"message,omitzero"`
}

// ControlResponse is the stdin line answering a can_use_tool request. An
// allow runs the tool with input, which should be the request's input as it
// was asked; a nil or invalid input allows with an empty object.
func ControlResponse(requestID string, allow bool, input jsontext.Value, message string) []byte {
	answer := controlAnswer{Behavior: "deny", Message: message}
	if allow {
		answer = controlAnswer{Behavior: "allow", UpdatedInput: allowedInput(input)}
	}
	// The envelope holds strings and validated JSON, so it always marshals.
	line, _ := json.Marshal(controlEnvelope{
		Type:     "control_response",
		Response: controlReply{Subtype: "success", RequestID: requestID, Response: answer},
	})
	return append(line, '\n')
}

func allowedInput(input jsontext.Value) jsontext.Value {
	if len(input) == 0 || !input.IsValid() {
		return jsontext.Value("{}")
	}
	return input
}
