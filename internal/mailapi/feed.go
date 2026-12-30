package mailapi

import "time"

// The types of a feed item (notifications design §8).
const (
	ItemQuestion      = "question"
	ItemApproval      = "approval"
	ItemMessage       = "message"
	ItemLoopBlocked   = "loop_blocked"
	ItemBlockedAction = "blocked_action"
	ItemUntrusted     = "untrusted"
)

// How an item reached the person.
const (
	ViaPerson = "person"
	ViaChild  = "child" // a child's question past 10 minutes
)

// Why an item is no longer open.
const (
	ClosedAnswered  = "answered"
	ClosedWithdrawn = "withdrawn"
	ClosedExpired   = "expired"
	ClosedRead      = "read"
	ClosedAllowed   = "allowed" // a blocked action whose approval was typed
)

// How far an answer has got to its agent.
const (
	DeliveryWaiting  = "waiting"
	DeliveryHeld     = "held"
	DeliveryNotified = "notified"
	DeliveryRead     = "read"
)

// FeedRequest is Mail.Feed.
type FeedRequest struct {
	Caller  Caller `json:"caller"`
	Version string `json:"version,omitempty"` // of the feed the caller has
	WaitMS  int64  `json:"wait_ms,omitempty"` // at most 30000
}

// ItemRequest is Mail.Item.
type ItemRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`
}

// Feed is the answer to Mail.Feed.
type Feed struct {
	Version  string     `json:"version"`
	Items    []FeedItem `json:"items"`
	Warnings []string   `json:"warnings"`
}

// FeedItem is one thing the person is told or asked.
type FeedItem struct {
	ID            string         `json:"id"`
	Workspace     string         `json:"workspace"`
	WorkspaceName string         `json:"workspace_name"`
	Runner        string         `json:"runner"`      // "claude", "claude-headless" or "ws"
	AgentEnded    bool           `json:"agent_ended"` // it has exited and can't be started again
	ParentName    string         `json:"parent_name"` // of the workspace's parent, for via child
	Loop          string         `json:"loop"`        // the loop's name, for loop_blocked
	Type          string         `json:"type"`
	Via           string         `json:"via"`
	Title         string         `json:"title"`
	Body          string         `json:"body"`
	Truncated     bool           `json:"truncated"`
	Options       []string       `json:"options"`
	Quiet         bool           `json:"quiet"`
	Open          bool           `json:"open"`
	Closed        *string        `json:"closed"`
	CreatedAt     time.Time      `json:"created_at"`
	ClosedAt      *time.Time     `json:"closed_at"`
	Answer        *FeedAnswer    `json:"answer"`
	Blocked       *FeedBlocked   `json:"blocked"`
	Untrusted     *FeedUntrusted `json:"untrusted"`
}

// FeedAnswer is the answer to a question item.
type FeedAnswer struct {
	Text       string    `json:"text"`
	At         time.Time `json:"at"`
	By         string    `json:"by"` // "person" or the answering workspace
	Delivery   string    `json:"delivery"`
	HeldReason string    `json:"held_reason"`
}

// FeedBlocked is an action Claude Code blocked. Delivery and HeldReason are set
// only while an approval is waiting to be typed. Question and Answer are the
// agent's last question to the person, and what they said.
type FeedBlocked struct {
	Tool    string `json:"tool"`
	Command string `json:"command"`
	// CommandSHA256 is what Allow takes, for the command shown.
	CommandSHA256 string `json:"command_sha256,omitzero"`
	Reason        string `json:"reason"`
	Allow         bool   `json:"allow"`
	AllowRefused  string `json:"allow_refused"`
	Delivery      string `json:"delivery"`
	HeldReason    string `json:"held_reason"`
	Question      string `json:"question"`
	Answer        string `json:"answer"`
}

// FeedUntrusted is a folder that could not be trusted.
type FeedUntrusted struct {
	Directory string `json:"directory"`
	Reason    string `json:"reason"`
}
