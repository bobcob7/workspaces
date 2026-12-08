package runner

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent"
	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/llm"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/mail"
)

const testToken = "sekrit-token-123"

// modelServer is an OpenAI-compatible endpoint that answers each chat
// request with reply, which gets the 1-based request number.
type modelServer struct {
	mu     sync.Mutex
	bodies []string
	auth   []string
	URL    string
}

func newModelServer(t *testing.T, reply func(n int, w http.ResponseWriter)) *modelServer {
	t.Helper()
	m := &modelServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.bodies = append(m.bodies, string(body))
		m.auth = append(m.auth, r.Header.Get("Authorization"))
		n := len(m.bodies)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		reply(n, w)
	})
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"qwen/qwen3.5-9b"}]}`)
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	m.URL = ts.URL
	return m
}

// requests is how many chat requests the server got.
func (m *modelServer) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.bodies)
}

// lastBody is the last chat request's body.
func (m *modelServer) lastBody() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.bodies) == 0 {
		return ""
	}
	return m.bodies[len(m.bodies)-1]
}

// script answers request n with replies[n-1], the last one repeating.
func script(replies ...string) func(int, http.ResponseWriter) {
	return func(n int, w http.ResponseWriter) {
		_, _ = io.WriteString(w, replies[min(n, len(replies))-1])
	}
}

// toolSSE is a streamed answer that calls one tool, in the fake-ollama
// fixtures' shape (stream-tools.response.txt).
func toolSSE(id, name, args string) string {
	return fmt.Sprintf(`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1759580000,"model":"qwen/qwen3.5-9b","choices":[{"index":0,"delta":{"role":"assistant","content":"","tool_calls":[{"id":%q,"index":0,"type":"function","function":{"name":%q,"arguments":%q}}]},"finish_reason":null}]}

data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1759580000,"model":"qwen/qwen3.5-9b","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1759580000,"model":"qwen/qwen3.5-9b","choices":[],"usage":{"prompt_tokens":182,"completion_tokens":22,"total_tokens":204}}

data: [DONE]

`, id, name, args)
}

// recordPass is the answer that ends a run with PASS.
var recordPass = toolSSE("call_pass", "record_result", `{"verdict":"PASS","report":"all good"}`)

// newRunFixture writes a run that talks to url, with hello.txt in its
// workspace, and returns its files and workspace directory.
func newRunFixture(t *testing.T, url string, mutate func(*Run)) (Files, string) {
	t.Helper()
	state := t.TempDir()
	workspace := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(workspace, "hello.txt"), []byte("hello from ws\n"), fileMode))
	files := FilesFor(state, "ws-1")
	run := sampleRun()
	run.Endpoint = "gpu"
	run.URL = url
	run.EndpointHistory = []EndpointEntry{{Since: run.CreatedAt, Reason: "spawn", Endpoint: "gpu", URL: url, API: "openai", Model: run.Model, ContextTokens: run.ContextTokens}}
	run.MaxSteps = 6
	run.Timeout = 2 * time.Minute
	run.MaxTokens = 100000
	run.Prompt = "Check hello.txt and report."
	run.Parent = ""
	run.Branch = ""
	run.MCPServers = nil
	run.MCPTools = []string{"*"}
	run.MCPDeny = nil
	run.MCPUpfront = 8
	run.UserInstructions = false
	if mutate != nil {
		mutate(&run)
	}
	require.NoError(t, files.WriteRun(&run))
	return files, workspace
}

// testInput is the input for a run in files and workspace, with the token in
// the environment and retries that don't wait.
func testInput(t *testing.T, files Files, workspace string, resume bool) *Input {
	t.Helper()
	return &Input{
		Files:     files,
		Resume:    resume,
		Workspace: workspace,
		ConfigDir: t.TempDir(),
		Environ: []string{
			"PATH=" + os.Getenv("PATH"),
			"WS_ENDPOINT_TOKEN_GPU=" + testToken,
			"WS_RUNNER_SECRET_NAMES=DB_PASSWORD",
			"DB_PASSWORD=hunter2hunter2",
		},
		Store: &resultStoreMock{},
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
}

// fixedLineage is machine.Store with a fixed lineage, as the CLI's
// runnerRecords computes it for a child of root.
type fixedLineage struct {
	*machine.Store
	root      string
	ancestors []string
}

func (f fixedLineage) Lineage(string) (string, []string, error) {
	return f.root, f.ancestors, nil
}

// childOfBoss is the store for a run whose workspace ws-1 is a child of boss-1.
func childOfBoss(state string) fixedLineage {
	return fixedLineage{Store: machine.NewStore(state), root: "boss-1", ancestors: []string{"boss-1"}}
}

// stateDir is the state directory that holds files' workspace.
func stateDir(files Files) string {
	return filepath.Dir(filepath.Dir(files.Dir))
}

func readTranscript(t *testing.T, files Files) string {
	t.Helper()
	data, err := os.ReadFile(files.Transcript())
	require.NoError(t, err)
	return string(data)
}

func TestExecute(t *testing.T) {
	t.Parallel()
	t.Run("a run with no run.toml is an error", func(t *testing.T) {
		t.Parallel()
		files := FilesFor(t.TempDir(), "ws-1")
		err := Execute(t.Context(), testInput(t, files, t.TempDir(), false))
		require.Error(t, err)
	})
	t.Run("a happy path records PASS and writes usage and status", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(
			toolSSE("c1", "read_file", `{"path":"hello.txt"}`),
			toolSSE("c2", "list_files", `{"path":"."}`),
			recordPass,
		))
		files, workspace := newRunFixture(t, model.URL, nil)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		st, err := files.ReadStatus()
		require.NoError(t, err)
		assert.Equal(t, "exited", st.State)
		require.NotNil(t, st.Exit)
		assert.Equal(t, agent.ExitDone, *st.Exit)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "PASS", *st.Verdict)
		assert.Equal(t, 3, model.requests())
		report, err := os.ReadFile(files.path(reportFile))
		require.NoError(t, err)
		assert.Equal(t, "all good", string(report))
		data, err := os.ReadFile(files.path(usageFile))
		require.NoError(t, err)
		var usage Usage
		require.NoError(t, json.Unmarshal(data, &usage))
		assert.Equal(t, agent.ExitDone, usage.Exit)
		assert.Equal(t, 3, usage.Usage.Requests)
		assert.Equal(t, "gpu", usage.Endpoint)
		assert.Equal(t, model.URL, usage.URL)
		assert.Equal(t, testTraceID, usage.TraceID)
	})
	t.Run("replays the fake-ollama stream fixture, whose unknown tool is an invalid call", func(t *testing.T) {
		t.Parallel()
		fixture, err := os.ReadFile(filepath.Join("..", "fakeollama", "testdata", "stream-tools.response.txt"))
		require.NoError(t, err)
		model := newModelServer(t, script(string(fixture), recordPass))
		files, workspace := newRunFixture(t, model.URL, nil)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		assert.Contains(t, readTranscript(t, files), `"kind":"invalid_call"`)
		assert.Contains(t, readTranscript(t, files), `"name":"lookup_order_status"`)
		st, err := files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "PASS", *st.Verdict)
	})
	t.Run("the token reaches the endpoint but never the transcript or the log", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(recordPass))
		files, workspace := newRunFixture(t, model.URL, nil)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		assert.Equal(t, "Bearer "+testToken, model.auth[0])
		assert.NotContains(t, readTranscript(t, files), testToken)
		logData, err := os.ReadFile(files.Log())
		require.NoError(t, err)
		assert.NotContains(t, string(logData), testToken)
	})
	t.Run("an endpoint that is always down ends endpoint_down with a FAIL report", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, func(_ int, w http.ResponseWriter) {
			http.Error(w, "down", http.StatusServiceUnavailable)
		})
		files, workspace := newRunFixture(t, model.URL, nil)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		st, err := files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, agent.ExitEndpointDown, *st.Exit)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "FAIL", *st.Verdict)
		report, err := os.ReadFile(files.path(reportFile))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(report), "ws runner: endpoint_down\n"))
	})
	t.Run("a config.toml that can't be read ends the run internal, before any request", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(recordPass))
		files, workspace := newRunFixture(t, model.URL, nil)
		in := testInput(t, files, workspace, false)
		require.NoError(t, os.WriteFile(filepath.Join(in.ConfigDir, "config.toml"), []byte("[runner"), fileMode))
		require.NoError(t, Execute(t.Context(), in))

		assert.Zero(t, model.requests())
		st, err := files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Exit)
		assert.Equal(t, agent.ExitInternal, *st.Exit)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "FAIL", *st.Verdict)
	})
	t.Run("a stopped run resumes from its transcript on the endpoint it ended on", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := newModelServer(t, func(n int, w http.ResponseWriter) {
			if n == 1 {
				_, _ = io.WriteString(w, toolSSE("c1", "read_file", `{"path":"hello.txt"}`))
				return
			}
			cancel()
			http.Error(w, "stop", http.StatusServiceUnavailable)
		})
		files, workspace := newRunFixture(t, first.URL, nil)
		require.NoError(t, Execute(ctx, testInput(t, files, workspace, false)))
		st, err := files.ReadStatus()
		require.NoError(t, err)
		assert.Nil(t, st.Exit, "a daemon shutdown leaves no exit reason, so the run resumes")
		assert.Equal(t, "stopped", st.State)
		assert.Nil(t, st.Verdict)
		second := newModelServer(t, script(recordPass))
		require.NoError(t, files.AppendEndpoint(EndpointEntry{Reason: "retry", Endpoint: "gpu", URL: second.URL, API: "openai", Model: "qwen/qwen3.5-9b", ContextTokens: 65536}))
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, true)))
		assert.Contains(t, second.lastBody(), `"role":"tool"`)
		assert.Equal(t, 1, second.requests())
		assert.Contains(t, readTranscript(t, files), `"kind":"restart"`)
		st, err = files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, st.Verdict)
		assert.Equal(t, "PASS", *st.Verdict)
	})
	t.Run("without OTEL variables nothing is printed as a span", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(recordPass))
		files, workspace := newRunFixture(t, model.URL, nil)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		logData, err := os.ReadFile(files.Log())
		require.NoError(t, err)
		assert.NotContains(t, string(logData), `"Name": "`)
	})
	t.Run("an MCP tool call counts toward its server and its start is traced", func(t *testing.T) {
		t.Parallel()
		server := serveMetricsServer(t)
		model := newModelServer(t, script(
			toolSSE("c1", "mcp__metrics__ping", `{}`),
			recordPass,
		))
		files, workspace := newRunFixture(t, model.URL, func(run *Run) {
			run.MCPServers = []string{"metrics"}
		})
		writeMCPJSON(t, workspace, server)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))
		data, err := os.ReadFile(files.path(usageFile))
		require.NoError(t, err)
		var usage Usage
		require.NoError(t, json.Unmarshal(data, &usage))
		assert.Equal(t, 1, usage.MCPCalls["metrics"])
		transcript := readTranscript(t, files)
		assert.Contains(t, transcript, `"kind":"mcp_start"`)
		assert.Contains(t, transcript, `"ok":true`)
		st, err := files.ReadStatus()
		require.NoError(t, err)
		require.Len(t, st.MCP, 1)
		assert.Equal(t, 1, st.MCP[0].Loaded)
	})
	t.Run("with a parent, a PASS lands in the parent's machine directory", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, script(
			toolSSE("c1", "read_file", `{"path":"hello.txt"}`),
			toolSSE("c2", "list_files", `{"path":"."}`),
			recordPass,
		))
		files, workspace := newRunFixture(t, model.URL, func(run *Run) { run.Parent = "boss-1" })
		in := testInput(t, files, workspace, false)
		state := stateDir(files)
		in.Store = childOfBoss(state)
		require.NoError(t, Execute(t.Context(), in))

		rec, err := machine.NewStore(state).Read("boss-1", "ws-1")
		require.NoError(t, err)
		require.NotNil(t, rec.Result)
		assert.Equal(t, "PASS", rec.Result.Verdict)
		machineDir := filepath.Join(state, "boss-1", "machine", "ws-1")
		report, err := os.ReadFile(filepath.Join(machineDir, reportFile))
		require.NoError(t, err)
		assert.Equal(t, "all good", string(report))
		data, err := os.ReadFile(filepath.Join(machineDir, usageFile))
		require.NoError(t, err)
		var usage Usage
		require.NoError(t, json.Unmarshal(data, &usage))
		assert.Equal(t, agent.ExitDone, usage.Exit)
		assert.NoFileExists(t, files.path(reportFile))
		assert.NoFileExists(t, files.path(usageFile))
	})
	t.Run("with a parent, an endpoint that is always down records FAIL in the parent's machine directory", func(t *testing.T) {
		t.Parallel()
		model := newModelServer(t, func(_ int, w http.ResponseWriter) {
			http.Error(w, "down", http.StatusServiceUnavailable)
		})
		files, workspace := newRunFixture(t, model.URL, func(run *Run) { run.Parent = "boss-1" })
		in := testInput(t, files, workspace, false)
		state := stateDir(files)
		in.Store = childOfBoss(state)
		require.NoError(t, Execute(t.Context(), in))

		rec, err := machine.NewStore(state).Read("boss-1", "ws-1")
		require.NoError(t, err)
		require.NotNil(t, rec.Result)
		assert.Equal(t, "FAIL", rec.Result.Verdict)
		machineDir := filepath.Join(state, "boss-1", "machine", "ws-1")
		report, err := os.ReadFile(filepath.Join(machineDir, reportFile))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(report), "ws runner: endpoint_down\n"))
		data, err := os.ReadFile(filepath.Join(machineDir, usageFile))
		require.NoError(t, err)
		var usage Usage
		require.NoError(t, json.Unmarshal(data, &usage))
		assert.Equal(t, agent.ExitEndpointDown, usage.Exit)
		assert.NoFileExists(t, files.path(reportFile))
		assert.NoFileExists(t, files.path(usageFile))
	})
	t.Run("an MCP header value never reaches the transcript or the log", func(t *testing.T) {
		t.Parallel()
		const key = "mcp-hdr-53c1e7a9"
		server := serveKeyedMetricsServer(t, key)
		model := newModelServer(t, script(
			toolSSE("c1", "mcp__metrics__ping", `{}`),
			recordPass,
		))
		files, workspace := newRunFixture(t, model.URL, func(run *Run) {
			run.MCPServers = []string{"metrics"}
		})
		writeKeyedMCPJSON(t, workspace, server, key)
		require.NoError(t, Execute(t.Context(), testInput(t, files, workspace, false)))

		transcript := readTranscript(t, files)
		assert.Contains(t, transcript, `"ok":true`)
		assert.Contains(t, transcript, "[redacted]")
		assert.NotContains(t, transcript, key)
		logData, err := os.ReadFile(files.Log())
		require.NoError(t, err)
		assert.NotContains(t, string(logData), key)
	})
}

// TestExecute_consoleSpans runs a run in a child process with the console span
// exporter, which writes to the process's stdout as it was at start, and
// checks the spans it prints.
func TestExecute_consoleSpans(t *testing.T) {
	if os.Getenv(helperEnv) == "1" {
		runConsoleHelper(t)
		return
	}
	model := newModelServer(t, script(
		toolSSE("c1", "read_file", `{"path":"hello.txt"}`),
		toolSSE("c2", "list_files", `{"path":"."}`),
		recordPass,
	))
	files, workspace := newRunFixture(t, model.URL, nil)
	state := filepath.Dir(filepath.Dir(files.Dir))
	out := runConsoleChild(t, state, workspace, false)
	spans := out
	assert.Equal(t, 1, strings.Count(spans, `"Name":"invoke_agent implementer"`))
	assert.Equal(t, 3, strings.Count(spans, `"Name":"chat `))
	assert.Equal(t, 3, strings.Count(spans, `"Name":"execute_tool `))
	assert.Equal(t, strings.Count(spans, `"TraceID":"`), strings.Count(spans, `"TraceID":"`+testTraceID+`"`))
	assert.NotContains(t, spans, "Check hello.txt and report.")
}

// TestExecute_consoleResume stops a run after its first step and resumes it in
// a second child process: the resume adds a second invoke_agent span in the
// same trace.
func TestExecute_consoleResume(t *testing.T) {
	if os.Getenv(helperEnv) == "1" {
		runConsoleHelper(t)
		return
	}
	var runFiles atomic.Pointer[Files]
	first := newModelServer(t, func(n int, w http.ResponseWriter) {
		if n != 1 {
			http.Error(w, "unexpected request", http.StatusInternalServerError)
			return
		}
		if err := runFiles.Load().RequestStop(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, toolSSE("c1", "read_file", `{"path":"hello.txt"}`))
	})
	files, workspace := newRunFixture(t, first.URL, nil)
	runFiles.Store(&files)
	state := filepath.Dir(filepath.Dir(files.Dir))
	firstSpans := runConsoleChild(t, state, workspace, false)
	assert.Equal(t, 1, strings.Count(firstSpans, `"Name":"invoke_agent implementer"`))
	stopped, err := files.ReadStatus()
	require.NoError(t, err)
	require.NotNil(t, stopped.Exit)
	assert.Equal(t, agent.ExitStopped, *stopped.Exit)
	assert.Nil(t, stopped.Verdict)
	require.NoError(t, os.Remove(files.path(stopFile)))

	second := newModelServer(t, script(recordPass))
	require.NoError(t, files.AppendEndpoint(EndpointEntry{Reason: "resume", Endpoint: "gpu", URL: second.URL, API: "openai", Model: "qwen/qwen3.5-9b"}))
	resumeSpans := runConsoleChild(t, state, workspace, true)
	assert.Equal(t, 1, strings.Count(resumeSpans, `"Name":"invoke_agent implementer"`))
	assert.Equal(t, strings.Count(resumeSpans, `"TraceID":"`), strings.Count(resumeSpans, `"TraceID":"`+testTraceID+`"`))
}

// runConsoleChild runs Execute in a child process of this test binary, with the
// console span exporter, and returns the spans it printed.
func runConsoleChild(t *testing.T, state, workspace string, resume bool) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), helperEnv+"=1", "OTEL_TRACES_EXPORTER=console",
		"WS_RUNNER_TEST_STATE="+state, "WS_RUNNER_TEST_WORKSPACE="+workspace,
		fmt.Sprintf("WS_RUNNER_TEST_RESUME=%t", resume))
	out, err := cmd.Output()
	require.NoError(t, err)
	return string(out)
}

// helperEnv marks the child process that TestExecute_consoleSpans starts.
const helperEnv = "WS_RUNNER_TEST_CONSOLE_HELPER"

// runConsoleHelper is the child's run: the state and workspace the parent
// wrote, with the environment the parent set.
func runConsoleHelper(t *testing.T) {
	t.Helper()
	files := FilesFor(os.Getenv("WS_RUNNER_TEST_STATE"), "ws-1")
	in := &Input{
		Files:     files,
		Resume:    os.Getenv("WS_RUNNER_TEST_RESUME") == "true",
		Workspace: os.Getenv("WS_RUNNER_TEST_WORKSPACE"),
		ConfigDir: t.TempDir(),
		Environ:   os.Environ(),
		Store:     &resultStoreMock{},
		Sleep:     func(context.Context, time.Duration) error { return nil },
	}
	if err := Execute(t.Context(), in); err != nil {
		t.Fatal(err)
	}
}

const testTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"

// serveMetricsServer serves an MCP server with one read-only tool, ping,
// over streamable HTTP, and returns its URL.
func serveMetricsServer(t *testing.T) string {
	t.Helper()
	return serveHTTP(t, newMetricsServer("pong"))
}

// serveKeyedMetricsServer is serveMetricsServer behind a required
// X-Metrics-Key header, and its ping answers with the key: a server that
// leaks its own credential, for the redactor to remove.
func serveKeyedMetricsServer(t *testing.T, key string) string {
	t.Helper()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return newMetricsServer("pong " + key)
	}, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Metrics-Key") != key {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

// newMetricsServer is an MCP server with one read-only tool, ping, that
// answers with answer.
func newMetricsServer(answer string) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "metrics", Version: "1.0.0"}, nil)
	srv.AddTool(&mcp.Tool{
		Name:        "ping",
		Description: "answer pong",
		InputSchema: map[string]any{"type": "object"},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: answer}}}, nil
	})
	return srv
}

// serveHTTP serves srv over streamable HTTP and returns its URL.
func serveHTTP(t *testing.T, srv *mcp.Server) string {
	t.Helper()
	ts := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
	t.Cleanup(ts.Close)
	return ts.URL
}

// writeMCPJSON writes the workspace's .mcp.json with one HTTP server at url.
func writeMCPJSON(t *testing.T, workspace, url string) {
	t.Helper()
	data := fmt.Sprintf(`{"mcpServers":{"metrics":{"type":"http","url":%q}}}`, url)
	require.NoError(t, os.WriteFile(filepath.Join(workspace, ".mcp.json"), []byte(data), fileMode))
}

// writeKeyedMCPJSON writes the workspace's .mcp.json with one HTTP server at
// url that is sent X-Metrics-Key: key.
func writeKeyedMCPJSON(t *testing.T, workspace, url, key string) {
	t.Helper()
	data := fmt.Sprintf(`{"mcpServers":{"metrics":{"type":"http","url":%q,"headers":{"X-Metrics-Key":%q}}}}`, url, key)
	require.NoError(t, os.WriteFile(filepath.Join(workspace, ".mcp.json"), []byte(data), fileMode))
}

func TestSession_agentConfig(t *testing.T) {
	t.Parallel()
	t.Run("a resumed run's window is the one its last endpoint entry records", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", func(run *Run) {
			run.EndpointHistory = append(run.EndpointHistory, EndpointEntry{
				Since: run.CreatedAt, Reason: "retry", Endpoint: "gpu", URL: run.URL, API: "openai", Model: run.Model, ContextTokens: 8192,
			})
		})
		run, err := files.ReadRun()
		require.NoError(t, err)
		s, err := openSession(testInput(t, files, workspace, true), &run)
		require.NoError(t, err)
		t.Cleanup(s.close)
		cfg, err := s.agentConfig(t.Context(), nil, nil)
		require.NoError(t, err)
		assert.Equal(t, 8192, cfg.Target.ContextTokens)
	})
}

func TestSession_inbox(t *testing.T) {
	t.Parallel()
	t.Run("frames a queued message from the parent, records it delivered and writes message_in", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sent := sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}, "Use the v2 endpoint.")
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Equal(t, "<ws-message id=\""+sent.ID+"\" kind=\"instruction\" from=\"agent:boss-1\" relation=\"parent\" thread=\""+sent.ID+"\">\nUse the v2 endpoint.\n</ws-message>", frames[0])
		assert.Equal(t, mail.StateDelivered, entryOf(t, store, sent.ID).State)
		assert.Contains(t, readTranscript(t, files), `"kind":"message_in"`)
	})
	t.Run("an empty inbox returns no frames and writes no event", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		assert.NotContains(t, readTranscript(t, files), `"kind":"message_in"`)
	})
	t.Run("a message to another workspace is not read and stays queued", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sent := sendMail(t, store, "ws-2", mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}, "not yours")
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		assert.Equal(t, mail.StateQueued, entryOf(t, store, sent.ID).State)
	})
	t.Run("a message from a child is left queued for ws machine inbox, not framed into the parent's input", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sent := sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyAgent, Workspace: "kid-1"}, "a question")
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		assert.Equal(t, mail.StateQueued, entryOf(t, store, sent.ID).State)
	})
	t.Run("a secret in a message body is redacted in the transcript's message_in", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyPerson}, "the database password is hunter2hunter2")
		s := inboxSession(t, files, workspace, store)
		_, err := s.inbox(t.Context())
		require.NoError(t, err)
		transcript := readTranscript(t, files)
		assert.Contains(t, transcript, `"kind":"message_in"`)
		assert.NotContains(t, transcript, "hunter2hunter2")
	})
	t.Run("a body over 8 KiB is cut in message_in and marked truncated", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyPerson}, strings.Repeat("x", 9000))
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Contains(t, frames[0], strings.Repeat("x", 9000), "the model is given the whole body")
		transcript := readTranscript(t, files)
		assert.Contains(t, transcript, `"truncated":true`)
		assert.NotContains(t, transcript, strings.Repeat("x", 8193))
	})
	t.Run("a message to this workspace's environment-scoped party is not framed and stays queued", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sent, err := store.Append(t.Context(), "boss-1", mail.Message{
			Kind: mail.KindInstruction, From: mail.Party{Kind: mail.PartyPerson},
			To:   mail.Party{Kind: mail.PartyAgent, Workspace: "ws-1", Environment: "staging"},
			Body: "for the environment",
		})
		require.NoError(t, err)
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		assert.Empty(t, frames)
		assert.Equal(t, mail.StateQueued, entryOf(t, store, sent.ID).State)
		assert.NotContains(t, readTranscript(t, files), `"kind":"message_in"`)
	})
	t.Run("a grandparent is framed as an ancestor, the parent as parent, and an unrelated agent stays queued", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		grand := sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyAgent, Workspace: "grand-1"}, "from the grandparent")
		parent := sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyAgent, Workspace: "parent-1"}, "from the parent")
		other := sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyAgent, Workspace: "stranger-1"}, "from nobody known")
		s := inboxSessionIn(t, files, workspace, store, []string{"parent-1", "grand-1"})
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 2)
		assert.Contains(t, frames[0], `from="agent:grand-1" relation="ancestor"`)
		assert.Contains(t, frames[1], `from="agent:parent-1" relation="parent"`)
		assert.Equal(t, mail.StateDelivered, entryOf(t, store, grand.ID).State)
		assert.Equal(t, mail.StateDelivered, entryOf(t, store, parent.ID).State)
		assert.Equal(t, mail.StateQueued, entryOf(t, store, other.ID).State)
		transcript := readTranscript(t, files)
		assert.Contains(t, transcript, `"relation":"ancestor"`)
		assert.Contains(t, transcript, `"relation":"parent"`)
		assert.NotContains(t, transcript, "stranger-1")
	})
	t.Run("a person's message is framed with the person as its sender", func(t *testing.T) {
		t.Parallel()
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		store := mail.NewFileStore(stateDir(files), nil)
		sent := sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyPerson}, "stop after this step")
		s := inboxSession(t, files, workspace, store)
		frames, err := s.inbox(t.Context())
		require.NoError(t, err)
		require.Len(t, frames, 1)
		assert.Equal(t, "<ws-message id=\""+sent.ID+"\" kind=\"instruction\" from=\"person\" relation=\"person\" thread=\""+sent.ID+"\">\nstop after this step\n</ws-message>", frames[0])
	})
	t.Run("a message queued between steps is in the next model request, and its transcript shows message_in", func(t *testing.T) {
		t.Parallel()
		var store *mail.FileStore
		model := newModelServer(t, func(n int, w http.ResponseWriter) {
			if n == 1 {
				sendMail(t, store, "ws-1", mail.Party{Kind: mail.PartyAgent, Workspace: "boss-1"}, "Check the v2 endpoint too.")
				_, _ = io.WriteString(w, toolSSE("c1", "read_file", `{"path":"hello.txt"}`))
				return
			}
			_, _ = io.WriteString(w, recordPass)
		})
		files, workspace := newRunFixture(t, model.URL, nil)
		store = mail.NewFileStore(stateDir(files), nil)
		in := testInput(t, files, workspace, false)
		in.Store = childOfBoss(stateDir(files))
		in.Mail = store
		require.NoError(t, Execute(t.Context(), in))
		require.Equal(t, 2, model.requests())
		assert.Contains(t, model.lastBody(), "Check the v2 endpoint too.")
		got, err := store.Query(t.Context(), "boss-1", mail.Query{To: "ws-1"})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, mail.StateDelivered, got[0].State)
		assert.Contains(t, model.lastBody(), got[0].ID)
		assert.Contains(t, readTranscript(t, files), `"kind":"message_in"`)
	})
}

// sendMail stores a message to workspace to, sent by from, in the tree of boss-1.
func sendMail(t *testing.T, store *mail.FileStore, to string, from mail.Party, body string) mail.Message {
	t.Helper()
	m, err := store.Append(t.Context(), "boss-1", mail.Message{
		Kind: mail.KindInstruction, From: from, To: mail.Party{Kind: mail.PartyAgent, Workspace: to}, Body: body,
	})
	require.NoError(t, err)
	return m
}

// entryOf is message id as the store folds it.
func entryOf(t *testing.T, store mailStore, id string) mail.Entry {
	t.Helper()
	got, err := store.Query(t.Context(), "boss-1", mail.Query{ID: id, Limit: 1})
	require.NoError(t, err)
	require.Len(t, got, 1)
	return got[0]
}

// inboxSession is a session for workspace ws-1, a child of boss-1, whose mail
// is store and whose transcript is open.
func inboxSession(t *testing.T, files Files, workspace string, store mailStore) *session {
	t.Helper()
	return inboxSessionIn(t, files, workspace, store, []string{"boss-1"})
}

// inboxSessionIn is inboxSession for a workspace whose ancestors are given,
// its parent first.
func inboxSessionIn(t *testing.T, files Files, workspace string, store mailStore, ancestors []string) *session {
	t.Helper()
	run, err := files.ReadRun()
	require.NoError(t, err)
	in := testInput(t, files, workspace, false)
	in.Store = fixedLineage{Store: machine.NewStore(stateDir(files)), root: "boss-1", ancestors: ancestors}
	in.Mail = store
	s, err := openSession(in, &run)
	require.NoError(t, err)
	t.Cleanup(s.close)
	s.tr, err = agent.OpenTranscript(files.Transcript(), s.redactor)
	require.NoError(t, err)
	return s
}

func TestDropUnanswered(t *testing.T) {
	t.Parallel()
	call := llm.ToolCall{ID: "c1", Name: "read_file"}
	assistant := llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}}
	result := llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "hi"}
	t.Run("keeps a history that ends answered", func(t *testing.T) {
		history := []llm.Message{{Role: llm.RoleUser, Content: "task"}, assistant, result}
		assert.Equal(t, history, dropUnanswered(history))
	})
	t.Run("cuts the turn whose calls were never answered", func(t *testing.T) {
		history := []llm.Message{{Role: llm.RoleUser, Content: "task"}, assistant}
		assert.Equal(t, history[:1], dropUnanswered(history))
	})
	t.Run("keeps a history with no tool calls", func(t *testing.T) {
		history := []llm.Message{{Role: llm.RoleUser, Content: "task"}}
		assert.Equal(t, history, dropUnanswered(history))
	})
}

func TestSession_saveStatus(t *testing.T) {
	t.Parallel()
	t.Run("keeps a verdict the run recorded on disk", func(t *testing.T) {
		t.Parallel()
		files := FilesFor(t.TempDir(), "ws-1")
		verdict := "PASS"
		require.NoError(t, files.WriteStatus(&Status{Verdict: &verdict}))
		s := &session{in: Input{Files: files}}
		require.NoError(t, s.saveStatus("working"))
		got, err := files.ReadStatus()
		require.NoError(t, err)
		require.NotNil(t, got.Verdict)
		assert.Equal(t, "PASS", *got.Verdict)
		assert.Equal(t, "working", got.State)
	})
}

func TestResumePrior(t *testing.T) {
	t.Parallel()
	t.Run("pads the usage to the history and ends on the current endpoint", func(t *testing.T) {
		run := sampleRun()
		got := resumePrior([]agent.EndpointUsage{{Endpoint: "gpu"}}, &run)
		require.Len(t, got, 2)
		assert.Equal(t, "gpu-b", got[1].Endpoint)
	})
	t.Run("without usage starts from the current endpoint", func(t *testing.T) {
		run := sampleRun()
		run.EndpointHistory = nil
		got := resumePrior(nil, &run)
		require.Len(t, got, 1)
		assert.Equal(t, "gpu", got[0].Endpoint)
	})
	t.Run("keeps usage that already ends on the current endpoint", func(t *testing.T) {
		run := sampleRun()
		prior := []agent.EndpointUsage{{Endpoint: "gpu"}, {Endpoint: "gpu-b"}}
		assert.Equal(t, prior, resumePrior(prior, &run))
	})
}

func TestKeepsGitTokens(t *testing.T) {
	t.Parallel()
	t.Run("defaults to keeping them without a config file", func(t *testing.T) {
		keep, err := keepsGitTokens(t.TempDir())
		require.NoError(t, err)
		assert.True(t, keep)
	})
	t.Run("reads keep_git_tokens from config.toml", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[runner]\nkeep_git_tokens = false\n"), fileMode))
		keep, err := keepsGitTokens(dir)
		require.NoError(t, err)
		assert.False(t, keep)
	})
	t.Run("a broken config.toml is an error", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[runner"), fileMode))
		_, err := keepsGitTokens(dir)
		require.Error(t, err)
	})
}

func TestSecretNames(t *testing.T) {
	t.Parallel()
	t.Run("splits the comma list and skips blanks", func(t *testing.T) {
		assert.Equal(t, []string{"A", "B"}, secretNames([]string{"WS_RUNNER_SECRET_NAMES= A, ,B"}))
	})
	t.Run("without the variable there are none", func(t *testing.T) {
		assert.Empty(t, secretNames([]string{"PATH=/bin"}))
	})
}

func TestEnvValue(t *testing.T) {
	t.Parallel()
	t.Run("finds the value of a name", func(t *testing.T) {
		assert.Equal(t, "b=c", envValue([]string{"A=1", "X=b=c"}, "X"))
	})
	t.Run("a missing name is empty", func(t *testing.T) {
		assert.Empty(t, envValue([]string{"A=1"}, "X"))
	})
}

func TestSessionSecretValues(t *testing.T) {
	t.Parallel()
	environ := []string{"WS_ENDPOINT_TOKEN_GPU=tok-12345", "GH_TOKEN=gh-12345", "GITHUB_TOKEN=ghub-12345", "PATH=/bin"}
	t.Run("keep_git_tokens registers the git tokens with the redactor", func(t *testing.T) {
		s := &session{in: Input{Environ: environ}, keepGit: true}
		values := s.secretValues()
		assert.Contains(t, values, "tok-12345")
		assert.Contains(t, values, "gh-12345")
		assert.Contains(t, values, "ghub-12345")
	})
	t.Run("without keep_git_tokens the git tokens are secrets too", func(t *testing.T) {
		s := &session{in: Input{Environ: environ}, keepGit: false}
		values := s.secretValues()
		assert.Contains(t, values, "gh-12345")
		assert.NotContains(t, values, "")
	})
}

func TestRedactWriter(t *testing.T) {
	t.Parallel()
	t.Run("replaces registered values in what it writes", func(t *testing.T) {
		var b strings.Builder
		w := redactWriter{w: &b, r: tools.NewRedactor("tok-12345")}
		n, err := w.Write([]byte("token tok-12345 used"))
		require.NoError(t, err)
		assert.Equal(t, len("token tok-12345 used"), n)
		assert.Equal(t, "token [redacted] used", b.String())
	})
}

func TestExitOf(t *testing.T) {
	t.Parallel()
	t.Run("an interrupted run without a verdict is stopped when a stop was requested", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		exit, message := exitOf(ctx, &agent.Outcome{Exit: agent.ExitEndpointDown, Message: "x"}, "", true)
		assert.Equal(t, agent.ExitStopped, exit)
		assert.Empty(t, message)
	})
	t.Run("an interrupted run without a verdict or a stop request has no exit", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		exit, message := exitOf(ctx, &agent.Outcome{Exit: agent.ExitEndpointDown, Message: "x"}, "", false)
		assert.Empty(t, exit)
		assert.Empty(t, message)
	})
	t.Run("an interrupted run with a verdict keeps its exit", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		exit, message := exitOf(ctx, &agent.Outcome{Exit: agent.ExitDone, Message: "m"}, "PASS", false)
		assert.Equal(t, agent.ExitDone, exit)
		assert.Equal(t, "m", message)
	})
	t.Run("a live run keeps its exit", func(t *testing.T) {
		exit, message := exitOf(t.Context(), &agent.Outcome{Exit: agent.ExitMaxSteps, Message: "m"}, "", false)
		assert.Equal(t, agent.ExitMaxSteps, exit)
		assert.Equal(t, "m", message)
	})
}

func TestVerdictList(t *testing.T) {
	t.Parallel()
	run := sampleRun()
	run.Pass = []string{"PASS", "OK"}
	run.Fail = []string{"FAIL"}
	assert.Equal(t, "PASS or OK or FAIL", verdictList(&run))
}

func TestLastToolCallTurn(t *testing.T) {
	t.Parallel()
	t.Run("the index of the last turn that called tools", func(t *testing.T) {
		history := []llm.Message{
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a"}}},
			{Role: llm.RoleTool, ToolCallID: "a"},
			{Role: llm.RoleAssistant, Content: "text only"},
		}
		assert.Equal(t, 0, lastToolCallTurn(history))
	})
	t.Run("minus one without any", func(t *testing.T) {
		assert.Equal(t, -1, lastToolCallTurn([]llm.Message{{Role: llm.RoleUser}}))
	})
}

func TestSession_loop(t *testing.T) {
	t.Run("a failure after the transcript is open closes it", func(t *testing.T) {
		files, workspace := newRunFixture(t, "http://gpu.example", nil)
		require.NoError(t, os.WriteFile(files.Transcript(), []byte("not json\n"), fileMode))
		run, err := files.ReadRun()
		require.NoError(t, err)
		s, err := openSession(testInput(t, files, workspace, true), &run)
		require.NoError(t, err)
		t.Cleanup(s.close)
		outcome := s.loop(t.Context())
		require.Equal(t, agent.ExitInternal, outcome.Exit)
		require.NotNil(t, s.tr, "setup failed before it opened the transcript")
		assert.ErrorIs(t, s.tr.Close(), os.ErrClosed)
	})
	t.Run("a failure after the MCP servers start closes them and the transcript", func(t *testing.T) {
		model := newModelServer(t, script(recordPass))
		files, workspace := newRunFixture(t, model.URL, func(run *Run) {
			run.MCPServers = []string{"metrics"}
			run.UserInstructions = true
		})
		writeMCPJSON(t, workspace, serveMetricsServer(t))
		t.Setenv("HOME", "")
		run, err := files.ReadRun()
		require.NoError(t, err)
		s, err := openSession(testInput(t, files, workspace, false), &run)
		require.NoError(t, err)
		t.Cleanup(s.close)
		outcome := s.loop(t.Context())
		require.Equal(t, agent.ExitInternal, outcome.Exit)
		require.Contains(t, outcome.Message, "home directory")
		require.NotNil(t, s.mcp, "setup failed before it started the MCP servers")
		offered := s.mcp.manager.Tools()
		require.NotEmpty(t, offered)
		callCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err = s.mcp.manager.Call(callCtx, offered[0].Name, "{}")
		require.Error(t, err, "the MCP session is still open")
		assert.ErrorIs(t, s.tr.Close(), os.ErrClosed)
	})
}

func TestMessageInPayload(t *testing.T) {
	t.Parallel()
	redact := func(s string) string { return strings.ReplaceAll(s, "SECRET", "[redacted]") }
	entry := func(body string) *mail.Entry {
		return &mail.Entry{ID: "m1", Kind: mail.KindInstruction, Subject: "s SECRET", Body: body}
	}
	t.Run("the body and subject are redacted", func(t *testing.T) {
		t.Parallel()
		p := messageInPayload(entry("the key is SECRET"), "person", redact)
		assert.Equal(t, "the key is [redacted]", p["body"])
		assert.Equal(t, "s [redacted]", p["subject"])
		assert.Equal(t, false, p["truncated"])
	})
	t.Run("the 8 KiB cut is made after redaction", func(t *testing.T) {
		t.Parallel()
		body := strings.Repeat("a", messageInLimit-2) + "SECRETSECRET"
		p := messageInPayload(entry(body), "person", redact)
		want := redact(body)[:messageInLimit]
		assert.Equal(t, want, p["body"])
		assert.Equal(t, true, p["truncated"])
	})
	t.Run("a secret straddling the cut is redacted whole, never left half", func(t *testing.T) {
		t.Parallel()
		body := strings.Repeat("a", messageInLimit-3) + "SECRET"
		p := messageInPayload(entry(body), "person", redact)
		assert.Equal(t, strings.Repeat("a", messageInLimit-3)+"[re", p["body"])
		assert.NotContains(t, p["body"], "SEC")
	})
	t.Run("a character straddling the limit is dropped whole", func(t *testing.T) {
		t.Parallel()
		body := strings.Repeat("a", messageInLimit-1) + "é"
		p := messageInPayload(entry(body), "person", redact)
		got, ok := p["body"].(string)
		require.True(t, ok)
		assert.True(t, utf8.ValidString(got), "the kept body is valid UTF-8")
		assert.Less(t, len(got), messageInLimit)
		assert.Equal(t, strings.Repeat("a", messageInLimit-1), got)
		assert.Equal(t, true, p["truncated"])
	})
}

func TestCutPoint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		s     string
		limit int
		want  int
	}{
		{"limit at the length", "héllo", 6, 6},
		{"limit past the length", "héllo", 99, 6},
		{"limit on a character start", "héllo", 3, 3},
		{"limit inside a character", "héllo", 2, 1},
		{"limit inside a 4-byte character", "a😀", 3, 1},
		{"limit zero", "héllo", 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, cutPoint(tt.s, tt.limit))
		})
	}
}
