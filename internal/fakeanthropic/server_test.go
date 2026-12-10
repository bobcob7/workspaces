package fakeanthropic

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	if cfg.Models == nil {
		cfg.Models = defaultModels()
	}
	if cfg.Rules == nil {
		cfg.Rules = defaultRules(t)
	}
	s, err := New(cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	require.NoError(t, err)
	return s
}

// serveTest serves h on a loopback port for the test and returns its URL.
func serveTest(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// call sends one request and returns the response and its body.
func call(t *testing.T, method, url, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res, string(data)
}

// decode reads a JSON body into a generic value.
func decode(t *testing.T, body string) map[string]any {
	t.Helper()
	var v map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &v))
	return v
}

const promptBody = `{"model":"claude-haiku-5-5","max_tokens":64,"messages":[{"role":"user","content":%q}]}`

func TestNew(t *testing.T) {
	t.Run("rejects a config without models", func(t *testing.T) {
		_, err := New(Config{Models: []string{}}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		require.ErrorIs(t, err, errInvalidConfig)
	})
	t.Run("rejects an invalid rule", func(t *testing.T) {
		_, err := New(Config{Models: defaultModels(), Rules: []Rule{{Name: "r", Match: "(", Text: "x"}}}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		require.Error(t, err)
	})
	t.Run("rejects an invalid fault", func(t *testing.T) {
		_, err := New(Config{Models: defaultModels(), Faults: []Fault{{Effect: "explode"}}}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		require.ErrorIs(t, err, errInvalidFault)
	})
}

func TestMessages(t *testing.T) {
	t.Run("answers a text prompt with a message", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		res, body := call(t, http.MethodPost, url+"/v1/messages", strings.Replace(promptBody, "%q", `"hello"`, 1), nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		got := decode(t, body)
		assert.Equal(t, "message", got["type"])
		assert.Equal(t, "claude-haiku-5-5", got["model"])
		assert.Equal(t, []any{map[string]any{"type": "text", "text": "ok"}}, got["content"])
		assert.Equal(t, "end_turn", got["stop_reason"])
	})
	t.Run("answers a TOOL: prompt with a tool_use", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		res, body := call(t, http.MethodPost, url+"/v1/messages", strings.Replace(promptBody, "%q", `"TOOL:echo hi"`, 1), nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		got := decode(t, body)
		assert.Equal(t, "tool_use", got["stop_reason"])
		content, ok := got["content"].([]any)
		require.True(t, ok)
		block, ok := content[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "Bash", block["name"])
		assert.Equal(t, map[string]any{"command": "echo hi"}, block["input"])
	})
	t.Run("ignores a trailing system message", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		body := `{"model":"claude-haiku-5-5","messages":[{"role":"user","content":"TOOL:ls"},{"role":"system","content":"environment"}]}`
		res, got := call(t, http.MethodPost, url+"/v1/messages", body, nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.Contains(t, got, `"name":"Bash"`)
	})
	t.Run("streams a text reply as server-sent events", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		body := `{"model":"claude-haiku-5-5","stream":true,"messages":[{"role":"user","content":"hello"}]}`
		res, got := call(t, http.MethodPost, url+"/v1/messages", body, nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
		assert.Equal(t, textEventNames, eventNames(got))
	})
	t.Run("rejects an unknown model with not_found_error", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		res, body := call(t, http.MethodPost, url+"/v1/messages", `{"model":"gpt-x","messages":[]}`, nil)
		require.Equal(t, http.StatusNotFound, res.StatusCode)
		assert.JSONEq(t, `{"type":"error","error":{"type":"not_found_error","message":"model: gpt-x"}}`, body)
	})
	t.Run("rejects a body that is not JSON with 400", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		res, _ := call(t, http.MethodPost, url+"/v1/messages", "{not json", nil)
		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
	})
	t.Run("answers a status fault before the reply", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectStatus, Status: 401}}})
		url := serveTest(t, s.API())
		res, body := call(t, http.MethodPost, url+"/v1/messages", `{"model":"claude-haiku-5-5","messages":[]}`, nil)
		require.Equal(t, http.StatusUnauthorized, res.StatusCode)
		assert.Contains(t, body, `"authentication_error"`)
		assert.Len(t, s.Faults(), 1, "an uncounted fault stays until it is removed")
	})
	t.Run("drops a stream after the fault's events", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectDropAfterEvents, Events: 2}}})
		url := serveTest(t, s.API())
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/v1/messages", strings.NewReader(`{"model":"claude-haiku-5-5","stream":true,"messages":[]}`))
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		data, err := io.ReadAll(res.Body)
		require.Error(t, err)
		assert.Equal(t, []string{"message_start", "content_block_start"}, eventNames(string(data)))
	})
	t.Run("does not drop a non-streamed reply", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectDropAfterEvents, Events: 2}}})
		url := serveTest(t, s.API())
		res, _ := call(t, http.MethodPost, url+"/v1/messages", `{"model":"claude-haiku-5-5","messages":[]}`, nil)
		assert.Equal(t, http.StatusOK, res.StatusCode)
		assert.Len(t, s.Faults(), 1)
	})
}

func TestCountTokens(t *testing.T) {
	t.Run("estimates input tokens as a quarter of the body", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		body := `{"model":"claude-haiku-5-5","messages":[{"role":"user","content":"` + strings.Repeat("x", 30) + `"}]}`
		res, got := call(t, http.MethodPost, url+"/v1/messages/count_tokens", body, nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.JSONEq(t, fmt.Sprintf(`{"input_tokens":%d}`, len(body)/4), got)
	})
}

func TestModels(t *testing.T) {
	t.Run("lists the configured models", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{Models: []string{"a", "b"}}).API())
		res, body := call(t, http.MethodGet, url+"/v1/models", "", nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		got := decode(t, body)
		data, ok := got["data"].([]any)
		require.True(t, ok)
		require.Len(t, data, 2)
		first, ok := data[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "a", first["id"])
		assert.Equal(t, false, got["has_more"])
	})
}

func TestNotFound(t *testing.T) {
	t.Run("answers any other path with not_found_error", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		res, body := call(t, http.MethodGet, url+"/nope", "", nil)
		require.Equal(t, http.StatusNotFound, res.StatusCode)
		assert.Contains(t, body, `"not_found_error"`)
	})
	t.Run("answers a wrong method on a known path with not_found_error", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).API())
		res, _ := call(t, http.MethodGet, url+"/v1/messages", "", nil)
		assert.Equal(t, http.StatusNotFound, res.StatusCode)
	})
}

func TestRequestRecording(t *testing.T) {
	t.Run("records the shape of each request without header values", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{})
		url := serveTest(t, s.API())
		body := `{"model":"claude-haiku-5-5","stream":true,"system":"abcd","tools":[{"name":"Bash"},{"name":"Read"}],"messages":[{"role":"user","content":"hi"},{"role":"system","content":"s"}]}`
		_, _ = call(t, http.MethodPost, url+"/v1/messages", body, map[string]string{"x-api-key": "secret-value", "Authorization": "Bearer other-secret"})
		reqs := s.Requests()
		require.Len(t, reqs, 1)
		assert.Equal(t, Request{
			Method:        http.MethodPost,
			Path:          "/v1/messages",
			Model:         "claude-haiku-5-5",
			Stream:        true,
			Messages:      2,
			Tools:         []string{"Bash", "Read"},
			SystemLength:  4,
			APIKey:        true,
			Authorization: true,
			BodyBytes:     len(body),
		}, reqs[0])
	})
	t.Run("records requests that have no headers as sending neither", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{})
		url := serveTest(t, s.API())
		_, _ = call(t, http.MethodGet, url+"/v1/models", "", nil)
		reqs := s.Requests()
		require.Len(t, reqs, 1)
		assert.False(t, reqs[0].APIKey)
		assert.False(t, reqs[0].Authorization)
	})
}

func TestServerBill(t *testing.T) {
	s, err := New(Config{Models: []string{"m", "n"}}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	assert.Equal(t, usage{input: 3, cacheCreation: 997}, s.bill("m", 1000))
	assert.Equal(t, usage{input: 3, cacheCreation: 97, cacheRead: 1000}, s.bill("m", 1100), "the next request reads the last one's prompt")
	assert.Equal(t, usage{input: 3, cacheCreation: 497}, s.bill("n", 500), "each model has its own cache")
}
