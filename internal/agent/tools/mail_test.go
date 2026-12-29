package tools

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func toolNames(tools []Tool) []string {
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestMailTools(t *testing.T) {
	base := []string{"read_file", "list_files", "search", "write_file", "edit_file", "run"}
	t.Run("a run that may ask gets ask and send_message before record_result", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Mailer, cfg.Asks = &mailerMock{}, true
		assert.Equal(t, append(base, "ask", "send_message", "record_result"), toolNames(New(cfg)))
	})
	t.Run("a run that may not ask gets send_message only", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Mailer = &mailerMock{}
		assert.Equal(t, append(base, "send_message", "record_result"), toolNames(New(cfg)))
	})
	t.Run("a run without a mailer gets neither", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Asks = true
		assert.Equal(t, append(base, "record_result"), toolNames(New(cfg)))
	})
	t.Run("the descriptions name the addressee", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Mailer, cfg.Asks, cfg.MailTo = &mailerMock{}, true, "your parent agent"
		tools := New(cfg)
		assert.Contains(t, toolByName(t, tools, "ask").Description, "your parent agent")
		assert.Contains(t, toolByName(t, tools, "send_message").Description, "your parent agent")
	})
}

func TestAskTool(t *testing.T) {
	ask := func(t *testing.T, mailer *mailerMock, arguments string) (Result, error) {
		t.Helper()
		cfg := testConfig(t)
		cfg.Mailer, cfg.Asks = mailer, true
		return toolByName(t, New(cfg), "ask").Call(t.Context(), arguments)
	}
	t.Run("passes the question and options and reports the wait", func(t *testing.T) {
		mailer := &mailerMock{AskFunc: func(context.Context, string, []string) (time.Duration, error) { return time.Hour, nil }}
		res, err := ask(t, mailer, `{"question":"which?","options":["a","b"]}`)
		require.NoError(t, err)
		assert.Equal(t, "A message arrived. It follows as a <ws-message>.", res.Text)
		assert.Equal(t, time.Hour, res.Waited)
		require.Len(t, mailer.AskCalls(), 1)
		assert.Equal(t, "which?", mailer.AskCalls()[0].Question)
		assert.Equal(t, []string{"a", "b"}, mailer.AskCalls()[0].Options)
	})
	t.Run("keeps the wait of a failed call", func(t *testing.T) {
		boom := errors.New("refused")
		mailer := &mailerMock{AskFunc: func(context.Context, string, []string) (time.Duration, error) { return time.Minute, boom }}
		res, err := ask(t, mailer, `{"question":"which?"}`)
		require.ErrorIs(t, err, boom)
		assert.Equal(t, time.Minute, res.Waited)
	})
	t.Run("refuses a blank question", func(t *testing.T) {
		mailer := &mailerMock{}
		_, err := ask(t, mailer, `{"question":" "}`)
		require.ErrorContains(t, err, "missing question")
		assert.Empty(t, mailer.AskCalls())
	})
}

func TestSendMessageTool(t *testing.T) {
	send := func(t *testing.T, mailer *mailerMock, arguments string) (Result, error) {
		t.Helper()
		cfg := testConfig(t)
		cfg.Mailer = mailer
		return toolByName(t, New(cfg), "send_message").Call(t.Context(), arguments)
	}
	t.Run("sends the text", func(t *testing.T) {
		mailer := &mailerMock{SendFunc: func(context.Context, string) error { return nil }}
		res, err := send(t, mailer, `{"text":"done half"}`)
		require.NoError(t, err)
		assert.Equal(t, "sent", res.Text)
		require.Len(t, mailer.SendCalls(), 1)
		assert.Equal(t, "done half", mailer.SendCalls()[0].Text)
	})
	t.Run("returns a failed send", func(t *testing.T) {
		boom := errors.New("refused")
		_, err := send(t, &mailerMock{SendFunc: func(context.Context, string) error { return boom }}, `{"text":"x"}`)
		require.ErrorIs(t, err, boom)
	})
	t.Run("refuses a blank text", func(t *testing.T) {
		mailer := &mailerMock{}
		_, err := send(t, mailer, `{"text":""}`)
		require.ErrorContains(t, err, "missing text")
		assert.Empty(t, mailer.SendCalls())
	})
}
