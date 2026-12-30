// Package mail is the mailbox of agent-comms: messages between agents and
// people, stored in one append-only log per tree (design §4).
package mail

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"
)

// Version is the schema version written in every message's "v".
const Version = 1

// Kind is what a message is for (design §4.2).
type Kind string

// The kinds of a message.
const (
	KindInstruction     Kind = "instruction"
	KindQuestion        Kind = "question"
	KindAnswer          Kind = "answer"
	KindNote            Kind = "note"
	KindApprovalRequest Kind = "approval_request"
	KindDecision        Kind = "decision"
	KindCancel          Kind = "cancel"
	KindResult          Kind = "result"
)

// Valid reports whether k is one of the kinds above.
func (k Kind) Valid() bool {
	switch k {
	case KindInstruction, KindQuestion, KindAnswer, KindNote, KindApprovalRequest, KindDecision, KindCancel, KindResult:
		return true
	}
	return false
}

// State is where a message is in its life (design §4.3), folded from receipts.
type State string

// The states of a message.
const (
	StateQueued    State = "queued"
	StateWritten   State = "written"
	StateDelivered State = "delivered"
	StateRead      State = "read"
	StateAnswered  State = "answered"
	StateHeld      State = "held"
	StateCancelled State = "cancelled"
	StateExpired   State = "expired"
)

// Valid reports whether s is one of the states above.
func (s State) Valid() bool {
	switch s {
	case StateQueued, StateWritten, StateDelivered, StateRead, StateAnswered, StateHeld, StateCancelled, StateExpired:
		return true
	}
	return false
}

// The kinds of a party.
const (
	PartyAgent  = "agent"  // a workspace
	PartyPerson = "person" // the desktop or `ws message`
	PartyWS     = "ws"     // messages ws generates
)

// Party is one end of a message. ws fills From; no flag sets it.
type Party struct {
	Kind        string `json:"kind"`
	Workspace   string `json:"workspace"`
	Environment string `json:"environment"` // "" is this machine
	Role        string `json:"role,omitempty"`
}

// ApprovalData is the data of an approval_request. InputTruncated says Input
// is only the start of the call's input, so nobody may allow the call: an allow
// runs the whole input.
type ApprovalData struct {
	Tool           string `json:"tool"`
	Input          string `json:"input"`
	InputTruncated bool   `json:"input_truncated,omitzero"`
	RequestID      string `json:"request_id"`
}

// Decision is the payload of a KindDecision message.
type Decision struct {
	RequestID string `json:"request_id"`
	Allow     bool   `json:"allow"`
	Message   string `json:"message,omitempty"`
}

// Message is one line of the log (design §4.1).
type Message struct {
	V              int            `json:"v"`
	ID             string         `json:"id"`
	Seq            int64          `json:"seq"`
	Thread         string         `json:"thread"`
	ReplyTo        string         `json:"reply_to"`
	Kind           Kind           `json:"kind"`
	From           Party          `json:"from"`
	To             Party          `json:"to"`
	Subject        string         `json:"subject"`
	Body           string         `json:"body"`
	Data           jsontext.Value `json:"data,omitzero"`
	Options        []string       `json:"options,omitzero"`
	Decision       *Decision      `json:"decision"`
	IdempotencyKey string         `json:"idempotency_key"`
	UUID           string         `json:"uuid"`
	CreatedAt      time.Time      `json:"created_at"`
	ExpiresAt      *time.Time     `json:"expires_at"`
}

// Receipt is a state change of a message, appended to the log.
type Receipt struct {
	ID     string    `json:"id"`
	State  State     `json:"state"`
	At     time.Time `json:"at"`
	By     string    `json:"by,omitempty"`
	Detail string    `json:"detail,omitempty"`
}

// Entry is a message folded with its receipts.
type Entry struct {
	Message
	State   State     `json:"state"`
	StateAt time.Time `json:"state_at"`
	Answer  string    `json:"answer_id,omitempty"` // the answering message, if any
	// Detail is that of the held or read receipt: why the message is held, or
	// how it came to be read. Empty in any other state.
	Detail string `json:"detail,omitempty"`

	size int // encoded size of Message, set when the store folds it; 0 means not known
}

// Query selects entries. The zero value matches everything.
type Query struct {
	To, From string // workspace ids; "" = any
	Party    string // "person" or "ws": match messages from or to that party
	Kinds    []Kind
	States   []State
	Thread   string
	ID       string
	// IdempotencyKey, when set, matches only messages sent with that key.
	IdempotencyKey string
	AfterSeq       int64
	Limit          int // 0 or less = 200, max 1000
}

// Errors of the mailbox. A caller tests them with errors.Is.
var (
	ErrDuplicate       = errors.New("duplicate message")
	ErrNoMessage       = errors.New("no such message")
	ErrTooLarge        = errors.New("message too large")
	ErrRateLimited     = errors.New("rate limited")
	ErrTooManyOpen     = errors.New("too many open questions")
	ErrFull            = errors.New("mailbox full")
	ErrAlreadyAnswered = errors.New("already answered")
)

// RateLimitError is ErrRateLimited with the wait until the sender may try again.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%s: retry after %s", ErrRateLimited, e.RetryAfter)
}

// Is makes errors.Is(err, ErrRateLimited) true.
func (*RateLimitError) Is(target error) bool { return target == ErrRateLimited }
