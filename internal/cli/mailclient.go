package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// The mail verbs are clients of the daemon's mail service (design §4.9, §4.11):
// they dial it, tell it who they are, and print what it answers. Nothing here
// opens the mailbox file.

const (
	// mailRetries is how many times a write that lost its connection after the
	// request left is sent again with the same idempotency key, one second apart
	// (design §4.11: three times over three seconds).
	mailRetries = 3
	// mailRetryEvery is the pause before each of those.
	mailRetryEvery = time.Second
	// mailHintTimeout bounds the unread hint's call: it must never slow a verb.
	mailHintTimeout = time.Second
)

// relationParent names the caller's parent as a send target (design §4.5).
const relationParent = "parent"

// The hints of daemon_unavailable (design §4.11).
const (
	daemonDownHint = "the ws daemon is not running; ask the person to start it (the desktop app does), then retry; nothing was stored"
	daemonLostHint = "the ws daemon stopped answering; ask the person to start it (the desktop app does), then retry"
)

// mailCaller is the claim of an agent's verb: the workspace of the working
// directory, checked against WS_AGENT_WORKSPACE. The check catches a stale or
// wrong shell; it is not authentication, since a shell can unset the variable
// and the daemon decides who a connection is (design §4.10).
func (a *App) mailCaller() (mailapi.Caller, error) {
	caller, err := a.caller()
	if err != nil {
		return mailapi.Caller{}, err
	}
	for _, kv := range a.environ {
		if v, ok := strings.CutPrefix(kv, agentWorkspaceEnv+"="); ok && v != caller {
			return mailapi.Caller{}, newError(codeCallerMismatch, fmt.Errorf("%s names another workspace than the working directory's: this shell is not %s's; cd back into your own workspace", agentWorkspaceEnv, v))
		}
	}
	return mailapi.Caller{Kind: mailapi.KindAgent, Workspace: caller}, nil
}

// personCaller is the claim of `ws message`: the person, with no workspace.
func personCaller() mailapi.Caller { return mailapi.Caller{Kind: mailapi.KindPerson} }

// dialMailDaemon is a client of this config directory's daemon. It starts one
// when none runs, if autostart is set and WS_DAEMON_AUTOSTART is not 0, as
// `spawn --runner ws` does. A daemon that cannot be reached is
// daemon_unavailable, and nothing has been stored.
func (a *App) dialMailDaemon(ctx context.Context, autostart bool) (mailClient, error) {
	paths := a.daemonPaths()
	exe, err := os.Executable()
	if err != nil {
		return nil, newError(codeInternal, err)
	}
	autostart = autostart && environValue(a.environ, "WS_DAEMON_AUTOSTART") != "0"
	client, err := daemon.Ensure(ctx, paths, exe, autostart, a.version)
	if err != nil {
		return nil, daemonUnavailable(fmt.Errorf("%s: %w", daemonDownHint, err), paths)
	}
	return client, nil
}

// isConnectionError is whether err is the daemon not answering (nothing
// listens, or the connection dropped), as opposed to an answer, an error
// code, or the caller giving up.
func isConnectionError(err error) bool {
	if _, ok := errors.AsType[*daemon.RemoteError](err); ok {
		return false
	}
	return !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// newIdempotencyKey is a key for a write that was given none, so that a retry
// after a daemon restart stores nothing twice.
func newIdempotencyKey() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("making an idempotency key: %w", err)
	}
	return "ws-" + hex.EncodeToString(raw[:]), nil
}

// keyOr is key, or a new key when there is none.
func keyOr(key string) (string, error) {
	if key != "" {
		return key, nil
	}
	return newIdempotencyKey()
}

// lostWrite is the error of a write the daemon stopped answering after: the
// message may have been stored, so it names the key to look for or retry with.
func (a *App) lostWrite(err error, key string) error {
	return a.daemonGone(fmt.Errorf("the message may have been stored; run ws machine inbox --all or retry with --idempotency-key %s: %w", key, err), "idempotency_key", key)
}

// lostRead is the error of a read the daemon stopped answering. id, when
// there is one, is the message the verb was waiting on: it is stored, and so
// is its answer, whenever the daemon returns.
func (a *App) lostRead(err error, id string) error {
	if id == "" {
		return a.daemonGone(fmt.Errorf("%s: %w", daemonLostHint, err), "", "")
	}
	return a.daemonGone(fmt.Errorf("the ws daemon stopped answering while waiting on %s; it is stored, and its answer will be too: run ws machine inbox --id %s once the daemon is back: %w", id, id, err), "id", id)
}

// daemonGone is daemon_unavailable with the socket and log of the daemon, and
// one detail more when key is not empty.
func (a *App) daemonGone(err error, key, value string) error {
	ce := newError(codeDaemonUnavailable, err)
	paths := a.daemonPaths()
	ce.details = map[string]any{"socket": paths.Socket, "log": paths.Log}
	if key != "" {
		ce.details[key] = value
	}
	return ce
}

// mailCall says what a call may do when the daemon stops answering: key makes a
// write safe to send again; id names the stored message a wait was waiting on.
type mailCall struct {
	key, id string
}

// callMail runs call against the daemon. A refusal keeps its code and details.
// A write (c.key is not empty) that loses its connection after the request left
// is sent again up to mailRetries times with the same key, so the daemon
// returns the stored message with duplicate true; a read, or a write that
// never reached the daemon, is not.
func callMail[T any](ctx context.Context, a *App, c mailCall, call func(mailClient) (T, error)) (T, error) {
	var zero T
	client, err := a.dialMail(ctx, true)
	if err != nil {
		return zero, err
	}
	out, err := call(client)
	if err == nil {
		return out, nil
	}
	if !isConnectionError(err) {
		return zero, remoteRunnerError(err)
	}
	if c.key == "" {
		return zero, a.lostRead(err, c.id)
	}
	for range mailRetries {
		a.pause(ctx, mailRetryEvery)
		if ctx.Err() != nil {
			break
		}
		client, derr := a.dialMail(ctx, true)
		if derr != nil {
			err = derr
			continue
		}
		out, err = call(client)
		if err == nil {
			return out, nil
		}
		if !isConnectionError(err) {
			return zero, remoteRunnerError(err)
		}
	}
	return zero, a.lostWrite(err, c.key)
}
