package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// waitForever is the value of ask's --wait when it was given without a
// duration.
const waitForever = "forever"

const (
	// waitRetryEvery is the pause before a wait asks a daemon that went away
	// again.
	waitRetryEvery = 5 * time.Second
	// waitDaemonLimit is how long a wait without a duration keeps trying to
	// reach the daemon.
	waitDaemonLimit = 10 * time.Minute
)

// waitValue is ask's --wait: a duration, or forever.
type waitValue struct {
	d       time.Duration
	forever bool
}

// Set reads a duration or waitForever.
func (w *waitValue) Set(s string) error {
	if s == waitForever {
		*w = waitValue{forever: true}
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return err //nolint:wrapcheck // pflag words it as it does for a duration flag.
	}
	*w = waitValue{d: d}
	return nil
}

// String is empty for no wait, so the help shows no default.
func (w *waitValue) String() string {
	switch {
	case w.forever:
		return waitForever
	case w.d == 0:
		return ""
	}
	return w.d.String()
}

// Type names the value in the help.
func (*waitValue) Type() string { return "duration" }

// askValueFlags are the flags of ws machine ask, and of the root, that take
// the next argument as their value.
func askValueFlags() []string {
	return []string{"--config-dir", "--subject", "--option", "--expires", "--file", "--data", "--idempotency-key"}
}

// normalizeWait rewrites the arguments of ws machine ask before cobra parses
// them, so that --wait may be given with or without a duration: --wait and a
// duration become --wait=<duration>, and any other bare --wait becomes
// --wait=forever. pflag alone can't offer both. Other commands' arguments are
// returned as they are.
func normalizeWait(args []string) []string {
	if !isMachineAsk(args) {
		return args
	}
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return append(out, args[i:]...)
		case slices.Contains(askValueFlags(), arg) && i+1 < len(args):
			out = append(out, arg, args[i+1])
			i++
		case arg != "--wait":
			out = append(out, arg)
		case i+1 < len(args) && isDuration(args[i+1]):
			out = append(out, "--wait="+args[i+1])
			i++
		default:
			out = append(out, "--wait="+waitForever)
		}
	}
	return out
}

// isMachineAsk is whether args name ws machine ask: its first two words that
// are not flags or a flag's value.
func isMachineAsk(args []string) bool {
	var words []string
	for i := 0; i < len(args) && len(words) < 2; i++ {
		switch {
		case args[i] == "--":
			return false
		case args[i] == "--config-dir":
			i++
		case !strings.HasPrefix(args[i], "-"):
			words = append(words, args[i])
		}
	}
	return slices.Equal(words, []string{"machine", "ask"})
}

func isDuration(s string) bool {
	_, err := time.ParseDuration(s)
	return err == nil
}

// waitClosed waits until question id has an answer or is closed. It asks the
// daemon again after each call that times out. A daemon that goes away is
// started again and tried every waitRetryEvery for up to waitDaemonLimit; the
// question stays stored either way.
func (a *App) waitClosed(ctx context.Context, caller mailapi.Caller, out *mailAskJSON) error {
	req := mailapi.WaitRequest{Caller: caller, ID: out.ID, WaitMS: mail.MaxAskWait.Milliseconds()}
	var goneSince time.Time
	for {
		var waited mailapi.Waited
		client, err := a.dialMail(ctx, true)
		gone := hasErrorCode(err, codeDaemonUnavailable)
		if err == nil {
			waited, err = client.MailWait(ctx, req)
			gone = err != nil && isConnectionError(err)
		}
		if ctx.Err() != nil {
			return fmt.Errorf("waiting for the answer to %s: %w", out.ID, ctx.Err())
		}
		switch {
		case gone:
			if goneSince.IsZero() {
				goneSince = a.now()
			}
			if a.now().Sub(goneSince) >= waitDaemonLimit {
				return a.lostRead(err, out.ID)
			}
			a.pause(ctx, waitRetryEvery)
		case err != nil:
			return remoteRunnerError(err)
		case waited.Entry != nil || waited.Closed != "":
			if waited.Entry != nil {
				item := itemJSON(waited.Entry)
				out.Answer = &item
			}
			out.TimedOut, out.Closed = new(false), optional(waited.Closed)
			a.refreshState(ctx, caller, out)
			return nil
		default:
			goneSince = time.Time{}
		}
	}
}

// refreshState puts the question's state now in out. A failure leaves the
// state it had when it was stored.
func (a *App) refreshState(ctx context.Context, caller mailapi.Caller, out *mailAskJSON) {
	look := mailapi.InboxRequest{Caller: caller, ID: out.ID, All: true}
	cur, err := callMail(ctx, a, mailCall{}, func(c mailClient) (mailapi.Inbox, error) { return c.MailInbox(ctx, look) })
	if err == nil && len(cur.Messages) == 1 {
		out.State = cur.Messages[0].State
	}
}
