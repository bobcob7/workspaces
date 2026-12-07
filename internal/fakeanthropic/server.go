// Package fakeanthropic imitates the Anthropic Messages API without a model,
// so the real claude binary can run in tests without a login. Replies come
// from rules, faults are injected through the Go API or the control API, and
// every request is recorded for the control API to report. It is a test tool
// (ADR 0067 style, see fake-ollama): make fakes builds it, releases never ship it.
package fakeanthropic

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"unicode/utf8"
)

// Request is an API request the server received. It never holds a header
// value, only whether the header was sent.
type Request struct {
	Method        string   `json:"method"`
	Path          string   `json:"path"`
	Model         string   `json:"model,omitzero"`
	Stream        bool     `json:"stream"`
	Messages      int      `json:"messages"`
	Tools         []string `json:"tools"`
	SystemLength  int      `json:"system_length"`
	APIKey        bool     `json:"x_api_key"`
	Authorization bool     `json:"authorization"`
	BodyBytes     int      `json:"body_bytes"`
}

// Server is a fake Anthropic Messages API.
type Server struct {
	cfg      Config
	logger   *slog.Logger
	rules    []rule
	mu       sync.Mutex
	faults   []Fault
	requests []Request
	ids      int
	// prompts is the prompt size of the last request of each model, for the
	// cache usage of the next.
	prompts map[string]int
}

// messagesRequest is the body of POST /v1/messages and count_tokens.
type messagesRequest struct {
	Model    string    `json:"model"`
	Stream   bool      `json:"stream"`
	System   any       `json:"system"`
	Messages []message `json:"messages"`
	Tools    []struct {
		Name string `json:"name"`
	} `json:"tools"`
}

// New validates cfg and returns a Server. Serve it with API and Control.
func New(cfg Config, logger *slog.Logger) (*Server, error) {
	if err := validateModels(cfg.Models); err != nil {
		return nil, err
	}
	rules, err := compileRules(cfg.Rules)
	if err != nil {
		return nil, err
	}
	if err := validateFaults(cfg.Faults, cfg.Models); err != nil {
		return nil, err
	}
	return &Server{cfg: cfg, logger: logger, rules: rules, faults: slices.Clone(cfg.Faults)}, nil
}

// API serves the Messages API: POST /v1/messages, POST
// /v1/messages/count_tokens and GET /v1/models. Anything else is a 404.
func (s *Server) API() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", s.handleMessages)
	mux.HandleFunc("POST /v1/messages/count_tokens", s.handleCountTokens)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("/", s.handleNotFound)
	return mux
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("reading body: %v", err))
		return
	}
	req, parseErr := parseMessages(body)
	call := requestOf(r, req)
	call.BodyBytes = len(body)
	s.record(call)
	fault, done := s.inject(r.Context(), w, target{model: req.Model, stream: req.Stream})
	if done {
		return
	}
	if parseErr != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", parseErr.Error())
		return
	}
	if !slices.Contains(s.cfg.Models, req.Model) {
		writeError(w, http.StatusNotFound, "not_found_error", "model: "+req.Model)
		return
	}
	rep, err := respond(s.rules, lastTurn(req.Messages))
	if err != nil {
		s.logger.ErrorContext(r.Context(), "computing reply", "error", err)
		writeError(w, http.StatusInternalServerError, "api_error", err.Error())
		return
	}
	msgID := s.nextID("msg")
	u := s.bill(req.Model, len(body)/4)
	if req.Stream {
		writeStream(w, streamEvents(msgID, req.Model, rep, u), dropAfter(fault))
		return
	}
	writeJSON(w, http.StatusOK, messageJSON(msgID, req.Model, rep, u))
}

// bill returns the usage of a request of total prompt tokens, and keeps the
// size for the next request of the model.
func (s *Server) bill(model string, total int) usage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prompts == nil {
		s.prompts = map[string]int{}
	}
	u := usageFor(total, s.prompts[model])
	s.prompts[model] = total
	return u
}

// dropAfter is how many events a stream sends before its connection is
// dropped, 0 for none.
func dropAfter(f Fault) int {
	if f.Effect != effectDropAfterEvents {
		return 0
	}
	return f.Events
}

func (s *Server) handleCountTokens(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("reading body: %v", err))
		return
	}
	req, parseErr := parseMessages(body)
	call := requestOf(r, req)
	call.BodyBytes = len(body)
	s.record(call)
	if _, done := s.inject(r.Context(), w, target{model: req.Model}); done {
		return
	}
	if parseErr != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", parseErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"input_tokens": len(body) / 4})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	s.record(requestOf(r, messagesRequest{}))
	if _, done := s.inject(r.Context(), w, target{}); done {
		return
	}
	data := make([]map[string]any, 0, len(s.cfg.Models))
	for _, m := range s.cfg.Models {
		data = append(data, map[string]any{"type": "model", "id": m, "display_name": m, "created_at": "2026-01-01T00:00:00Z"})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data":     data,
		"has_more": false,
		"first_id": s.cfg.Models[0],
		"last_id":  s.cfg.Models[len(s.cfg.Models)-1],
	})
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.record(requestOf(r, messagesRequest{}))
	writeError(w, http.StatusNotFound, "not_found_error", "not found: "+r.URL.Path)
}

// parseMessages decodes a Messages body.
func parseMessages(body []byte) (messagesRequest, error) {
	var req messagesRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return messagesRequest{}, fmt.Errorf("decoding body: %w", err)
	}
	return req, nil
}

// requestOf records what the request was, from its headers and its parsed
// body.
func requestOf(r *http.Request, req messagesRequest) Request {
	tools := make([]string, 0, len(req.Tools))
	for _, t := range req.Tools {
		tools = append(tools, t.Name)
	}
	return Request{
		Method:        r.Method,
		Path:          r.URL.Path,
		Model:         req.Model,
		Stream:        req.Stream,
		Messages:      len(req.Messages),
		Tools:         tools,
		SystemLength:  systemLength(req.System),
		APIKey:        r.Header.Get("X-Api-Key") != "",
		Authorization: r.Header.Get("Authorization") != "",
	}
}

// systemLength counts the characters of a system prompt given as a string or
// as text blocks.
func systemLength(system any) int {
	switch sys := system.(type) {
	case string:
		return utf8.RuneCountInString(sys)
	case []any:
		n := 0
		for _, b := range sys {
			if block, ok := b.(map[string]any); ok {
				n += utf8.RuneCountInString(textOf(block["text"]))
			}
		}
		return n
	}
	return 0
}

func (s *Server) record(r Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r)
}

// nextID returns a fresh id with the given prefix, such as msg_fake_3.
func (s *Server) nextID(prefix string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ids++
	return fmt.Sprintf("%s_fake_%d", prefix, s.ids)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// writeError writes an Anthropic error body.
func writeError(w http.ResponseWriter, status int, typ, msg string) {
	writeJSON(w, status, map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}})
}
