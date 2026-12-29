package agent

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/agent/tools"
	"github.com/bobcob7/workspaces/internal/llm"
)

func TestAgent_Run(t *testing.T) {
	t.Parallel()
	t.Run("runs write_file, run and record_result to done", func(t *testing.T) {
		chat := scripted(t,
			reply(call("1", "write_file", `{"path":"a.go","content":"x"}`)),
			reply(call("2", "run", `{"command":"go test"}`)),
			reply(call("3", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		out, events := runWithTranscript(t, testConfig(chat), advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Equal(t, "PASS", out.Verdict)
		assert.Equal(t, 3, out.Steps)
		assert.Equal(t, Usage{Requests: 3}, out.Usage)
		assert.Equal(t, []string{
			"start", "request", "response", "tool_result",
			"request", "response", "tool_result",
			"request", "response", "tool_result", "exit",
		}, kindsOf(events))
	})
	t.Run("ends at max_steps when the step budget is used up", func(t *testing.T) {
		chat := scripted(t, reply(call("1", "run", `{"command":"true"}`)))
		cfg := testConfig(chat)
		cfg.Budget = Budget{MaxSteps: 1}
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitMaxSteps, out.Exit)
		assert.Equal(t, 1, out.Steps)
	})
	t.Run("ends at timeout when the wall clock passes the budget", func(t *testing.T) {
		chat := scripted(t, fail(retryable()), reply(call("1", "run", `{"command":"true"}`)))
		cfg := testConfig(chat)
		cfg.Budget = Budget{Timeout: time.Second}
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitTimeout, out.Exit)
	})
	t.Run("does not count the time a tool waited against the timeout, whether or not it failed", func(t *testing.T) {
		for _, failed := range []error{nil, errors.New("refused")} {
			clk := advancingClock()
			waiter := tools.Tool{
				Name:       "run",
				Parameters: objectSchema(map[string]any{"command": stringField()}, "command"),
				Call: func(ctx context.Context, _ string) (tools.Result, error) {
					require.NoError(t, clk.Sleep(ctx, time.Hour))
					return tools.Result{Text: "exit 0", Waited: time.Hour}, failed
				},
			}
			cfg := testConfig(scripted(t, reply(call("c1", "run", `{"command":"a"}`)), reply(call("c2", "record_result", `{"verdict":"PASS","report":"r"}`))))
			cfg.Tools = StaticToolset(withRun(waiter))
			cfg.Budget.Timeout = time.Minute
			out, _ := runWithTranscript(t, cfg, clk, nil)
			assert.Equal(t, ExitDone, out.Exit, "failed: %v", failed)
		}
	})
	t.Run("ends at max_tokens when the token budget is used up", func(t *testing.T) {
		chat := scripted(t, step{resp: llm.Response{
			Message:    llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call("1", "run", `{"command":"true"}`)}},
			StopReason: llm.StopToolCalls,
			Usage:      llm.Usage{InputTokens: 60, OutputTokens: 50, Reported: true},
		}})
		cfg := testConfig(chat)
		cfg.Budget = Budget{MaxTokens: 100}
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitMaxTokens, out.Exit)
		assert.Equal(t, Usage{Requests: 1, PromptTokens: 60, CompletionTokens: 50}, out.Usage)
	})
	t.Run("compacts once on a context error and sends again, then ends context_overflow on the second", func(t *testing.T) {
		chat := scripted(t,
			reply(call("1", "run", `{"command":"step 1"}`)),
			reply(call("2", "run", `{"command":"step 2"}`)),
			reply(call("3", "run", `{"command":"step 3"}`)),
			reply(call("4", "run", `{"command":"step 4"}`)),
			fail(llm.ErrContextExceeded),
			fail(llm.ErrContextExceeded),
		)
		cfg := testConfig(chat)
		cfg.Target.ContextTokens = 1000
		cfg.Target.MaxOutput = 0
		cfg.Tools = StaticToolset(withRun(runTool(strings.Repeat("x", 440))))
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitContextOverflow, out.Exit)
		assert.Len(t, chat.ChatCalls(), 6)
		compactions := eventsOf(events, KindCompaction)
		require.Len(t, compactions, 1)
		assert.Equal(t, 1, payloadOf[*CompactionEvent](t, compactions[0]).Elided)
	})
	t.Run("records the compaction that did not make the last turn fit before ending context_overflow", func(t *testing.T) {
		chat := scripted(t,
			reply(call("1", "run", `{"command":"step 1"}`)),
			reply(call("2", "run", `{"command":"`+strings.Repeat("y", 5000)+`"}`)),
		)
		cfg := testConfig(chat)
		cfg.Target.ContextTokens = 1500
		cfg.Target.MaxOutput = 0
		cfg.Tools = StaticToolset(withRun(runTool(strings.Repeat("x", 440))))
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitContextOverflow, out.Exit)
		compactions := eventsOf(events, KindCompaction)
		require.Len(t, compactions, 1)
		assert.Equal(t, 1, payloadOf[*CompactionEvent](t, compactions[0]).DroppedTurns)
	})
	t.Run("compacts a context error the estimate missed, though the estimate is far under the window", func(t *testing.T) {
		chat := scripted(t,
			reply(call("1", "run", `{"command":"step 1"}`)),
			reply(call("2", "run", `{"command":"step 2"}`)),
			reply(call("3", "run", `{"command":"step 3"}`)),
			reply(call("4", "run", `{"command":"step 4"}`)),
			fail(llm.ErrContextExceeded),
			reply(call("5", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		cfg.Tools = StaticToolset(withRun(runTool(strings.Repeat("x", 440))))
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		requests := chat.ChatCalls()
		require.Len(t, requests, 6)
		assert.True(t, strings.HasPrefix(requests[5].Req.Messages[2].Content, elidedPrefix))
		compactions := eventsOf(events, KindCompaction)
		require.Len(t, compactions, 1)
		assert.Equal(t, 1, payloadOf[*CompactionEvent](t, compactions[0]).Elided)
	})
	t.Run("counts every attempt as a request, the failed ones too", func(t *testing.T) {
		chat := scripted(t,
			fail(retryable()), fail(retryable()), fail(retryable()),
			reply(call("1", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		out, _ := runWithTranscript(t, testConfig(chat), advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Equal(t, 4, out.Usage.Requests)
		require.Len(t, out.Endpoints, 1)
		assert.Equal(t, 4, out.Endpoints[0].Usage.Requests)
	})
	t.Run("keeps the written files and the run exit codes in the progress note", func(t *testing.T) {
		chat := scripted(t,
			reply(call("1", "write_file", fmt.Sprintf(`{"path":"a.go","content":%q}`, strings.Repeat("x", 2400)))),
			reply(call("2", "run", `{"command":"go test ./..."}`)),
			reply(call("3", "run", `{"command":"go vet ./..."}`)),
			reply(call("4", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		cfg.Target.ContextTokens = 1000
		cfg.Target.MaxOutput = 0
		cfg.Tools = StaticToolset(withRun(runTool("exit 3\n--- stdout ---\nFAIL", "exit 0\n--- stdout ---\nok")))
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		requests := chat.ChatCalls()
		require.Len(t, requests, 4)
		assert.Equal(t, progressNoteOpening+"\n- write_file a.go\n- run go test ./... (exit 3)", requests[3].Req.Messages[1].Content)
		compactions := eventsOf(events, KindCompaction)
		require.Len(t, compactions, 1)
		assert.Equal(t, 1, payloadOf[*CompactionEvent](t, compactions[0]).DroppedTurns)
	})
	t.Run("ends stopped without asking the model when stop was requested", func(t *testing.T) {
		chat := scripted(t)
		cfg := testConfig(chat)
		cfg.Stop = func() bool { return true }
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitStopped, out.Exit)
		assert.Empty(t, chat.ChatCalls())
	})
	t.Run("ends done without asking the model when the result is written", func(t *testing.T) {
		chat := scripted(t)
		cfg := testConfig(chat)
		cfg.ResultWritten = func() bool { return true }
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Empty(t, out.Verdict)
		assert.Empty(t, chat.ChatCalls())
	})
	t.Run("resumes from history without a new task message", func(t *testing.T) {
		chat := scripted(t, reply(call("1", "record_result", `{"verdict":"PASS","report":"ok"}`)))
		history := []llm.Message{{Role: llm.RoleUser, Content: "fix it"}}
		out, events := runWithTranscript(t, testConfig(chat), advancingClock(), history)
		assert.Equal(t, ExitDone, out.Exit)
		start := payloadOf[*StartEvent](t, eventsOf(events, KindStart)[0])
		assert.True(t, start.Resume)
	})
	t.Run("lowers the working limit on the second truncated prompt, not the first", func(t *testing.T) {
		chat := scripted(t,
			replyWithPrompt(180, call("1", "run", `{"command":"step 1"}`)),
			replyWithPrompt(140, call("2", "run", `{"command":"step 2"}`)),
			replyWithPrompt(300, call("3", "run", `{"command":"step 3"}`)),
			reply(call("4", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		cfg.Task = strings.Repeat("t", 600)
		cfg.Tools = StaticToolset(withRun(runTool("exit 0", strings.Repeat("x", 3000), "exit 0")))
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		truncated := eventsOf(events, KindTruncated)
		require.Len(t, truncated, 2)
		assert.Equal(t, 140, payloadOf[*TruncatedEvent](t, truncated[0]).PromptTokens)
		assert.Equal(t, 300, payloadOf[*TruncatedEvent](t, truncated[1]).PromptTokens)
		compactions := eventsOf(events, KindCompaction)
		require.Len(t, compactions, 1)
		assert.Positive(t, payloadOf[*CompactionEvent](t, compactions[0]).DroppedTurns)
		assert.Equal(t, []string{
			"start", "request", "response", "tool_result",
			"request", "truncated", "response", "tool_result",
			"request", "truncated", "response", "tool_result",
			"compaction", "request", "response", "tool_result", "exit",
		}, kindsOf(events))
		requests := chat.ChatCalls()
		require.Len(t, requests, 4)
		assert.True(t, isProgressNote(&requests[3].Req.Messages[1]))
	})
	t.Run("adds no truncated event when the prompt is at 80 percent of the estimate or more", func(t *testing.T) {
		chat := scripted(t,
			replyWithPrompt(162, call("1", "run", `{"command":"step 1"}`)),
			reply(call("2", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		cfg.Task = strings.Repeat("t", 600)
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Empty(t, eventsOf(events, KindTruncated))
	})
}

func TestAgent_Inbox(t *testing.T) {
	t.Parallel()
	const frameA = "<ws-message id=\"m-1\" kind=\"instruction\" from=\"agent:boss-1\" relation=\"parent\">\nfirst\n</ws-message>"
	const frameB = "<ws-message id=\"m-2\" kind=\"note\" from=\"person\" relation=\"person\">\nsecond\n</ws-message>"
	t.Run("appends each frame the inbox returns as a user message before the next request", func(t *testing.T) {
		t.Parallel()
		chat := scripted(t,
			reply(call("1", "run", `{"command":"true"}`)),
			reply(call("2", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		calls := 0
		cfg.Inbox = func(context.Context) ([]string, error) {
			calls++
			if calls == 2 {
				return []string{frameA, frameB}, nil
			}
			return nil, nil
		}
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Equal(t, 2, calls, "the inbox is read before each of the two requests")
		requests := chat.ChatCalls()
		require.Len(t, requests, 2)
		msgs := requests[1].Req.Messages
		require.Len(t, msgs, 5)
		assert.Equal(t, llm.Message{Role: llm.RoleUser, Content: frameA}, msgs[3])
		assert.Equal(t, llm.Message{Role: llm.RoleUser, Content: frameB}, msgs[4])
	})
	t.Run("an empty inbox changes no request", func(t *testing.T) {
		t.Parallel()
		chat := scripted(t,
			reply(call("1", "run", `{"command":"true"}`)),
			reply(call("2", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		cfg.Inbox = func(context.Context) ([]string, error) { return nil, nil }
		out, events := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Equal(t, []string{
			"start", "request", "response", "tool_result",
			"request", "response", "tool_result", "exit",
		}, kindsOf(events))
		requests := chat.ChatCalls()
		require.Len(t, requests, 2)
		assert.Len(t, requests[1].Req.Messages, 3)
	})
	t.Run("reads the inbox once per model request, not once per retry", func(t *testing.T) {
		t.Parallel()
		chat := scripted(t,
			fail(retryable()),
			reply(call("1", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		calls := 0
		cfg.Inbox = func(context.Context) ([]string, error) {
			calls++
			return nil, nil
		}
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		assert.Len(t, chat.ChatCalls(), 2, "one failed attempt and one answer")
		assert.Equal(t, 1, calls)
	})
	t.Run("an inbox error leaves the request to go on without frames", func(t *testing.T) {
		t.Parallel()
		chat := scripted(t,
			reply(call("1", "run", `{"command":"true"}`)),
			reply(call("2", "record_result", `{"verdict":"PASS","report":"ok"}`)),
		)
		cfg := testConfig(chat)
		cfg.Inbox = func(context.Context) ([]string, error) { return nil, errors.New("reading the mailbox") }
		out, _ := runWithTranscript(t, cfg, advancingClock(), nil)
		assert.Equal(t, ExitDone, out.Exit)
		requests := chat.ChatCalls()
		require.Len(t, requests, 2)
		assert.Len(t, requests[1].Req.Messages, 3)
	})
	t.Run("resume replays a message_in event as the frame it was delivered in", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "transcript.jsonl")
		tr, err := OpenTranscript(path, nil)
		require.NoError(t, err)
		now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
		require.NoError(t, tr.Write(Event{Time: now, Kind: KindStart, Payload: &StartEvent{Messages: []messageView{{Role: "system", Content: "s"}, {Role: "user", Content: "fix it"}}}}))
		require.NoError(t, tr.Write(Event{Time: now, Step: 1, Kind: KindMessageIn, Payload: map[string]any{
			"id":        "m-1",
			"msg_kind":  "instruction",
			"from":      map[string]any{"kind": "agent", "workspace": "boss-1", "relation": "parent"},
			"reply_to":  "",
			"thread":    "",
			"subject":   "",
			"body":      "first",
			"truncated": false,
		}}))
		require.NoError(t, tr.Close())
		history, _, err := ReadHistory(path)
		require.NoError(t, err)
		require.Len(t, history, 2)
		assert.Equal(t, llm.Message{Role: llm.RoleUser, Content: frameA}, history[1])
	})
}

// replyWithPrompt is a tool-call reply whose prompt the server counted as prompt tokens.
func replyWithPrompt(prompt int, calls ...llm.ToolCall) step {
	return step{resp: llm.Response{
		Message:    llm.Message{Role: llm.RoleAssistant, ToolCalls: calls},
		StopReason: llm.StopToolCalls,
		Usage:      llm.Usage{InputTokens: prompt, OutputTokens: 10, Reported: true},
	}}
}
