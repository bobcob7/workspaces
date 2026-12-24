// Package mailapi is the wire contract of the daemon's mail service (design
// §4.9): the request and answer types, their strict decoding, and the error
// codes. The daemon, its client and the CLI share it; it has no logic and does
// no I/O.
package mailapi

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
)

// The error codes of the mail service (design §4.9). The daemon sends them in
// the error envelope; `daemon_unavailable` is made by the client, never sent.
const (
	CodeUsage             = "usage"
	CodeNotInTree         = "not_in_tree"
	CodeCallerMismatch    = "caller_mismatch"
	CodePersonOnly        = "person_only"
	CodeOutsideWorkspace  = "outside_workspace"
	CodeNoMessage         = "no_message"
	CodeNoParent          = "no_parent"
	CodeWorkspaceNotFound = "workspace_not_found"
	CodeAlreadyAnswered   = "already_answered"
	CodeNotAQuestion      = "not_a_question"
	CodeWrongDirection    = "wrong_direction"
	CodeMessageTooLarge   = "message_too_large"
	CodeRateLimited       = "rate_limited"
	CodeTooManyOpen       = "too_many_open"
	CodeMailboxFull       = "mailbox_full"
	CodeInternal          = "internal"
	CodeUseParent         = "use_parent"         // 403
	CodeLoopRun           = "loop_run"           // 409
	CodePersonUnavailable = "person_unavailable" // 409
)

// TargetPerson is the `to` that names the person.
const TargetPerson = "person"

// Status is the HTTP status of an error code (design §4.9). An unknown code
// is a 500.
func Status(code string) int {
	switch code {
	case CodeUsage:
		return http.StatusBadRequest
	case CodeNotInTree, CodeCallerMismatch, CodePersonOnly, CodeOutsideWorkspace, CodeUseParent:
		return http.StatusForbidden
	case CodeNoMessage, CodeNoParent, CodeWorkspaceNotFound:
		return http.StatusNotFound
	case CodeAlreadyAnswered, CodeNotAQuestion, CodeWrongDirection, CodeLoopRun, CodePersonUnavailable:
		return http.StatusConflict
	case CodeMessageTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeRateLimited, CodeTooManyOpen:
		return http.StatusTooManyRequests
	case CodeMailboxFull:
		return http.StatusInsufficientStorage
	}
	return http.StatusInternalServerError
}

// Error is a refusal of the mail service: a code, a message for a person and
// optional details (rate_limited carries retry_after_s).
type Error struct {
	Code    string
	Message string
	Details map[string]any
	// Err is the error that caused it, for errors.Is; not sent.
	Err error
}

func (e *Error) Error() string { return e.Message }

// Unwrap returns the cause, if any.
func (e *Error) Unwrap() error { return e.Err }

// Errorf is an Error of code with a formatted message. A %w operand becomes its cause.
func Errorf(code, format string, args ...any) *Error {
	err := fmt.Errorf(format, args...)
	return &Error{Code: code, Message: err.Error(), Err: errors.Unwrap(err)}
}

// Wrap is an Error of code whose message is err's.
func Wrap(code string, err error) *Error {
	return &Error{Code: code, Message: err.Error(), Err: err}
}

// Decode reads one JSON request from data into v. Unknown members, duplicate
// members and trailing data are refused with a usage error: no request has a
// `from`, so a body that names one is rejected here (design §4.5).
func Decode(data []byte, v any) error {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	if err := json.UnmarshalDecode(dec, v, json.RejectUnknownMembers(true)); err != nil {
		return Errorf(CodeUsage, "the request is not valid: %v", err)
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return Errorf(CodeUsage, "the request has data after its JSON value")
	}
	return nil
}

// The kinds of a caller.
const (
	KindAgent  = "agent"
	KindPerson = "person"
)

// Caller is who the client says it is (design §4.10): a claim the daemon
// checks against what it knows of the connection.
type Caller struct {
	Kind      string `json:"kind"`                // "agent" or "person"
	Workspace string `json:"workspace,omitempty"` // claimed: the working directory's workspace, or WS_AGENT_WORKSPACE
}

// SendRequest is Mail.Send.
type SendRequest struct {
	Caller         Caller         `json:"caller"`
	To             string         `json:"to"` // "parent" or a workspace id
	Kind           string         `json:"kind,omitempty"`
	Subject        string         `json:"subject,omitempty"`
	Body           string         `json:"body"`
	Data           jsontext.Value `json:"data,omitempty"`
	ReplyTo        string         `json:"reply_to,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
}

// AskRequest is Mail.Ask.
type AskRequest struct {
	Caller         Caller         `json:"caller"`
	To             string         `json:"to"`
	Subject        string         `json:"subject,omitempty"`
	Body           string         `json:"body"`
	Options        []string       `json:"options,omitempty"`
	ExpiresIn      string         `json:"expires_in,omitempty"` // a Go duration
	Data           jsontext.Value `json:"data,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
}

// ReplyRequest is Mail.Reply.
type ReplyRequest struct {
	Caller Caller         `json:"caller"`
	ID     string         `json:"id"`
	Body   string         `json:"body,omitempty"`
	Data   jsontext.Value `json:"data,omitempty"`
	Allow  *bool          `json:"allow,omitempty"` // only for an approval_request
	// Workspace is, for a person's reply only, a workspace of the tree that
	// holds the message: a person has no tree of its own to look in.
	Workspace      string `json:"workspace,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// CancelRequest is Mail.Cancel.
type CancelRequest struct {
	Caller Caller `json:"caller"`
	To     string `json:"to"`
	Body   string `json:"body,omitempty"`
}

// InboxRequest is Mail.Inbox.
type InboxRequest struct {
	Caller    Caller   `json:"caller"`
	From      string   `json:"from,omitempty"`
	Child     string   `json:"child,omitempty"`
	Kinds     []string `json:"kinds,omitempty"`
	Open      bool     `json:"open,omitempty"`
	All       bool     `json:"all,omitempty"`
	ID        string   `json:"id,omitempty"`
	Thread    string   `json:"thread,omitempty"`
	SinceSeq  int64    `json:"since_seq,omitempty"`
	Limit     int      `json:"limit,omitempty"` // 0 = 50, max 1000
	MarkRead  bool     `json:"mark_read"`
	WaitMS    int64    `json:"wait_ms,omitempty"`
	CountOnly bool     `json:"count_only,omitempty"`
}

// WaitRequest is Mail.Wait.
type WaitRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`      // the question
	WaitMS int64  `json:"wait_ms"` // at most 570000
}

// WithdrawRequest is Mail.Withdraw.
type WithdrawRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`
}

// ReceiptRequest is Mail.Receipt.
type ReceiptRequest struct {
	Caller Caller   `json:"caller"`
	IDs    []string `json:"ids"`
	State  string   `json:"state"` // "delivered" or "read"
	// Workspace is, for a person's receipt only, a workspace of the tree that
	// holds the messages.
	Workspace string `json:"workspace,omitempty"`
}

// WatchRequest is Mail.Watch.
type WatchRequest struct {
	Caller    Caller `json:"caller"`
	Workspace string `json:"workspace"` // the workspace whose mail to follow
	AfterSeq  int64  `json:"after_seq"`
	WaitMS    int64  `json:"wait_ms,omitempty"` // at most 30000
	Limit     int    `json:"limit,omitempty"`
}

// RemoteRequest is Mail.Remote: the mail.append of design §4.4, for a message
// that crosses environments. Down is a controller's message to a workspace on
// this machine (Root names the tree it was granted); Up is a remote child's
// message to a workspace here (Environment names where it came from).
type RemoteRequest struct {
	Up          bool           `json:"up,omitempty"`
	Root        string         `json:"root,omitempty"`
	Environment string         `json:"environment,omitempty"`
	Message     jsontext.Value `json:"message"`
}

// RemoteResult is the answer to Mail.Remote.
type RemoteResult struct {
	ID        string `json:"id"`
	Duplicate bool   `json:"duplicate"`
}

// Party is one end of a message in an answer, with its relation to the caller.
type Party struct {
	Kind        string `json:"kind"`
	Workspace   string `json:"workspace"`
	Environment string `json:"environment"`
	Relation    string `json:"relation,omitempty"`
}

// PartyOf is p as an answer's party; relation is its relation to the caller,
// asked only for an agent on this machine.
func PartyOf(p *mail.Party, relation func(*mail.Party) string) Party {
	out := Party{Kind: p.Kind, Workspace: p.Workspace, Environment: p.Environment}
	if relation != nil && p.Kind == mail.PartyAgent && p.Environment == "" {
		out.Relation = relation(p)
	}
	return out
}

// Sent is the answer to Send, Ask, Reply and Cancel (design §8.1).
type Sent struct {
	ID        string     `json:"id"`
	Seq       int64      `json:"seq"`
	Thread    string     `json:"thread"`
	Kind      mail.Kind  `json:"kind"`
	To        Party      `json:"to"`
	State     mail.State `json:"state"`
	Duplicate bool       `json:"duplicate"`
	Warnings  []string   `json:"warnings,omitempty"`
}

// Entry is one message in an answer: an inbox item (design §8.1).
type Entry struct {
	ID        string         `json:"id"`
	Seq       int64          `json:"seq"`
	Thread    string         `json:"thread"`
	ReplyTo   *string        `json:"reply_to"`
	Kind      mail.Kind      `json:"kind"`
	From      Party          `json:"from"`
	To        Party          `json:"to"`
	Subject   string         `json:"subject"`
	Body      string         `json:"body"`
	Data      jsontext.Value `json:"data"`
	Options   []string       `json:"options"`
	Decision  *mail.Decision `json:"decision,omitempty"`
	State     mail.State     `json:"state"`
	CreatedAt time.Time      `json:"created_at"`
	ExpiresAt *time.Time     `json:"expires_at"`
}

// EntryOf is e as an answer's item. relation gives a workspace's relation to
// the caller.
func EntryOf(e *mail.Entry, relation func(*mail.Party) string) Entry {
	item := Entry{
		ID: e.ID, Seq: e.Seq, Thread: e.Thread, Kind: e.Kind,
		From: PartyOf(&e.From, relation), To: PartyOf(&e.To, relation),
		Subject: e.Subject, Body: e.Body, Options: e.Options, Decision: e.Decision, State: e.State,
		CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt,
	}
	if e.ReplyTo != "" {
		item.ReplyTo = &e.ReplyTo
	}
	if len(e.Data) > 0 {
		item.Data = e.Data
	}
	return item
}

// Inbox is the answer to Mail.Inbox.
type Inbox struct {
	Messages []Entry `json:"messages"`
	More     bool    `json:"more"`
	NextSeq  int64   `json:"next_seq"`
}

// Counts is the answer to Mail.Inbox with count_only.
type Counts struct {
	Unread    int `json:"unread"`
	Questions int `json:"questions"`
}

// Waited is the answer to Mail.Wait: the answer, or a timeout.
type Waited struct {
	Entry    *Entry `json:"entry"`
	TimedOut bool   `json:"timed_out"`
	// Closed is "withdrawn" or "expired" for a question that takes no answer;
	// TimedOut is set too, for a client that doesn't know it.
	Closed string `json:"closed,omitempty"`
}

// Watched is the answer to Mail.Watch.
type Watched struct {
	Messages []Entry `json:"messages"`
	NextSeq  int64   `json:"next_seq"`
}
