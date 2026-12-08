package mailapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/mail"
)

func TestDecode(t *testing.T) {
	t.Run("decodes a send request", func(t *testing.T) {
		var r SendRequest
		err := Decode([]byte(`{"caller":{"kind":"agent","workspace":"w1"},"to":"parent","body":"hi","data":{"a":1},"idempotency_key":"k"}`), &r)
		require.NoError(t, err)
		assert.Equal(t, Caller{Kind: "agent", Workspace: "w1"}, r.Caller)
		assert.Equal(t, "parent", r.To)
		assert.JSONEq(t, `{"a":1}`, string(r.Data))
		assert.Equal(t, "k", r.IdempotencyKey)
	})
	t.Run("refuses a from field, whatever the request", func(t *testing.T) {
		bodies := map[string]any{
			`{"caller":{"kind":"agent","workspace":"w1"},"to":"parent","body":"x","from":{"kind":"person"}}`: &SendRequest{},
			`{"caller":{"kind":"agent","workspace":"w1"},"to":"parent","body":"x","from":"w2"}`:             &AskRequest{},
			`{"caller":{"kind":"agent","workspace":"w1"},"id":"m-1","from":"w2"}`:                          &ReplyRequest{},
			`{"caller":{"kind":"agent","workspace":"w1"},"to":"w2","from":"w2"}`:                            &CancelRequest{},
		}
		for body, into := range bodies {
			err := Decode([]byte(body), into)
			require.Error(t, err, body)
			assertCode(t, err, CodeUsage)
		}
	})
	t.Run("refuses an unknown field nested in the caller", func(t *testing.T) {
		var r SendRequest
		err := Decode([]byte(`{"caller":{"kind":"agent","workspace":"w1","pid":4},"to":"parent","body":"x"}`), &r)
		assertCode(t, err, CodeUsage)
	})
	t.Run("refuses a duplicate member, trailing data and bad JSON", func(t *testing.T) {
		var r SendRequest
		assertCode(t, Decode([]byte(`{"to":"a","to":"b"}`), &r), CodeUsage)
		assertCode(t, Decode([]byte(`{"to":"a"} {"to":"b"}`), &r), CodeUsage)
		assertCode(t, Decode([]byte(`{"to":`), &r), CodeUsage)
	})
	t.Run("keeps allow unset when the request has no allow", func(t *testing.T) {
		var r ReplyRequest
		require.NoError(t, Decode([]byte(`{"caller":{"kind":"agent"},"id":"m-1"}`), &r))
		assert.Nil(t, r.Allow)
		require.NoError(t, Decode([]byte(`{"caller":{"kind":"agent"},"id":"m-1","allow":false}`), &r))
		require.NotNil(t, r.Allow)
		assert.False(t, *r.Allow)
	})
}

func TestError(t *testing.T) {
	t.Run("carries the code, the message and the wrapped error", func(t *testing.T) {
		e := Wrap(CodeRateLimited, mail.ErrRateLimited)
		assert.Equal(t, CodeRateLimited, e.Code)
		require.ErrorIs(t, e, mail.ErrRateLimited)
		assert.Contains(t, e.Error(), "rate limited")
	})
	t.Run("is found with errors.As through a wrap", func(t *testing.T) {
		wrapped := errors.Join(errors.New("x"), Errorf(CodeNoParent, "no parent for %s", "w1"))
		got, ok := errors.AsType[*Error](wrapped)
		require.True(t, ok)
		assert.Equal(t, CodeNoParent, got.Code)
		assert.Equal(t, "no parent for w1", got.Message)
	})
}

func TestStatus(t *testing.T) {
	want := map[string]int{
		CodeUsage: http.StatusBadRequest, CodeNotInTree: http.StatusForbidden, CodeCallerMismatch: http.StatusForbidden,
		CodePersonOnly: http.StatusForbidden, CodeOutsideWorkspace: http.StatusForbidden,
		CodeNoMessage: http.StatusNotFound, CodeNoParent: http.StatusNotFound, CodeWorkspaceNotFound: http.StatusNotFound,
		CodeAlreadyAnswered: http.StatusConflict, CodeNotAQuestion: http.StatusConflict, CodeWrongDirection: http.StatusConflict,
		CodeMessageTooLarge: http.StatusRequestEntityTooLarge, CodeRateLimited: http.StatusTooManyRequests,
		CodeTooManyOpen: http.StatusTooManyRequests, CodeMailboxFull: http.StatusInsufficientStorage,
		CodeInternal: http.StatusInternalServerError, "something_else": http.StatusInternalServerError,
	}
	for code, status := range want {
		assert.Equal(t, status, Status(code), code)
	}
}

func TestEntryOf(t *testing.T) {
	created := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	rel := func(p *mail.Party) string {
		if p.Workspace == "kid" {
			return "child"
		}
		return ""
	}
	e := mail.Entry{
		Message: mail.Message{
			ID: "m-1", Seq: 3, Thread: "m-1", Kind: mail.KindQuestion, Subject: "s", Body: "b",
			From: mail.Party{Kind: mail.PartyAgent, Workspace: "kid"}, To: mail.Party{Kind: mail.PartyAgent, Workspace: "boss"},
			CreatedAt: created,
		},
		State: mail.StateRead,
	}
	t.Run("an unanswered message has a null reply_to and data and an empty options array", func(t *testing.T) {
		raw, err := json.Marshal(EntryOf(&e, rel))
		require.NoError(t, err)
		var got map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(raw, &got))
		assert.JSONEq(t, `null`, string(got["reply_to"]))
		assert.JSONEq(t, `null`, string(got["data"]))
		assert.JSONEq(t, `[]`, string(got["options"]))
		assert.JSONEq(t, `{"kind":"agent","workspace":"kid","environment":"","relation":"child"}`, string(got["from"]))
		assert.JSONEq(t, `"read"`, string(got["state"]))
	})
	t.Run("a reply carries reply_to, data and options", func(t *testing.T) {
		e2 := e
		e2.ReplyTo, e2.Data, e2.Options = "m-0", jsontext.Value(`{"x":1}`), []string{"a"}
		got := EntryOf(&e2, rel)
		require.NotNil(t, got.ReplyTo)
		assert.Equal(t, "m-0", *got.ReplyTo)
		assert.JSONEq(t, `{"x":1}`, string(got.Data))
		assert.Equal(t, []string{"a"}, got.Options)
	})
	t.Run("no relation is asked for a person or a message from another environment", func(t *testing.T) {
		e3 := e
		e3.From = mail.Party{Kind: mail.PartyPerson}
		e3.To = mail.Party{Kind: mail.PartyAgent, Workspace: "kid", Environment: "box"}
		got := EntryOf(&e3, rel)
		assert.Empty(t, got.From.Relation)
		assert.Empty(t, got.To.Relation)
	})
}

func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	got, ok := errors.AsType[*Error](err)
	require.True(t, ok, "want a mailapi error, got %v", err)
	assert.Equal(t, code, got.Code)
}
