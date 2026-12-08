package environment

import (
	"context"
	"crypto/tls"
	"encoding/json"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/envscope"
)

//go:generate go tool moq -out moq_test.go . broker LocalScopes

// LocalScopes reads the scopes of workspaces on the controller's machine.
type LocalScopes interface {
	// Scope is local workspace id's scope (envscope.Read with self local);
	// ErrWorkspaceNotFound when the workspace doesn't exist here.
	Scope(id string) (envscope.Scope, error)
	// Exists reports whether local workspace id exists.
	Exists(id string) (bool, error)
}

// LocalMail is the controller's own mailboxes: where a message up from an
// environment is appended (agent-comms design §4.4).
type LocalMail interface {
	// Ancestors is local workspace id's ancestors, nearest first;
	// ErrWorkspaceNotFound when the workspace doesn't exist here.
	Ancestors(id string) ([]string, error)
	// Append stores raw, a mail.Message from a workspace of environment
	// from (a name), in the log of the tree of local workspace id, which it
	// is addressed to. The id of a stored message is kept, so a repeat is a
	// duplicate.
	Append(ctx context.Context, id, from string, raw json.RawMessage) (envproto.MailResult, error)
	// Outbox lists at most limit messages from local workspaces that wait to
	// be appended on an environment, oldest first.
	Outbox(ctx context.Context, limit int) ([]MailOut, error)
	// Sent marks the message id of root's log as appended on its environment.
	Sent(ctx context.Context, root, id, environment string) error
}

// MailOut is a queued message to a workspace on another environment.
type MailOut struct {
	Root        string          // the log it is in
	ID          string          // the message id
	Sender      string          // the local workspace that sent it
	To          string          // the workspace on Environment
	Environment string          // the environment's name
	Message     json.RawMessage // the message, as mail.append takes it
}

// broker is the MQTT 5 broker the daemon embeds (ADR 0074). envtest.Broker
// and internal/mqttbroker implement it.
type broker interface {
	// Start listens on addr for MQTT over TLS with tlsConfig, checks every
	// client with rules, serves until Close, and returns the address it
	// listens on.
	Start(ctx context.Context, addr string, tlsConfig *tls.Config, rules envproto.Rules) (string, error)
	// Publish and Subscribe act as the in-process controller, unchecked.
	Publish(ctx context.Context, msg envproto.Message) error
	Subscribe(ctx context.Context, filter string, fn func(envproto.Message)) (func(), error)
	// Clients lists the connected peers.
	Clients() []envproto.Peer
	// Disconnect drops every client whose certificate has serial.
	Disconnect(serial string) int
	Close() error
}
