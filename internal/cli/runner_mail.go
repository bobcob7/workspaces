package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bobcob7/workspaces/internal/daemon"
	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
	"github.com/bobcob7/workspaces/internal/runner"
)

// runnerMailPage is how many messages the runner asks the daemon for at once
// (the daemon's own maximum).
const runnerMailPage = 1000

const (
	// runnerRetryLimit is how long a write keeps trying to reach a daemon
	// that went away.
	runnerRetryLimit = 10 * time.Minute
	// runnerReportLimit is how long a blocked run's report keeps trying.
	runnerReportLimit = time.Minute
	// runnerRetryFirst and runnerRetryMax bound the pause between those tries.
	runnerRetryFirst = time.Second
	runnerRetryMax   = 10 * time.Second
)

// runnerMail is the ws runner's mail: a client of the daemon's mail service
// for one workspace, which the daemon binds to the runner's pid (design §4.4,
// §6.1). It implements runner.mailClient and never opens the mailbox.
type runnerMail struct {
	workspace string
	dial      func(ctx context.Context, autostart bool) (mailClient, error)
	pause     func(ctx context.Context, d time.Duration)
	now       func() time.Time
}

func (a *App) newRunnerMail(workspace string) *runnerMail {
	return &runnerMail{workspace: workspace, dial: a.dialMail, pause: a.pause, now: a.now}
}

func (r *runnerMail) caller() mailapi.Caller {
	return mailapi.Caller{Kind: mailapi.KindAgent, Workspace: r.workspace}
}

// Inbox lists the down-kind messages to the workspace above afterSeq, every
// page of them. The daemon marks them delivered as it lists them. With wait it
// blocks up to that long while there is none. A failure that can pass by itself
// is a runner.ErrMailAway.
func (r *runnerMail) Inbox(ctx context.Context, afterSeq int64, wait time.Duration) ([]mail.Entry, error) {
	client, err := r.dial(ctx, false)
	if err != nil {
		if hasErrorCode(err, codeDaemonUnavailable) {
			return nil, fmt.Errorf("%w: %w", runner.ErrMailAway, err)
		}
		return nil, err
	}
	kinds := mail.DownKinds()
	req := mailapi.InboxRequest{Caller: r.caller(), SinceSeq: afterSeq, Limit: runnerMailPage, WaitMS: wait.Milliseconds()}
	for _, k := range kinds {
		req.Kinds = append(req.Kinds, string(k))
	}
	var out []mail.Entry
	for {
		page, err := client.MailInbox(ctx, req)
		if err != nil {
			if isConnectionError(err) || isRateLimited(err) {
				err = fmt.Errorf("%w: %w", runner.ErrMailAway, err)
			}
			return nil, fmt.Errorf("asking the daemon for the inbox: %w", err)
		}
		for i := range page.Messages {
			out = append(out, runnerEntry(&page.Messages[i]))
		}
		if !page.More || page.NextSeq <= req.SinceSeq {
			return out, nil
		}
		// Only the first page is waited for.
		req.SinceSeq, req.WaitMS = page.NextSeq, 0
	}
}

// isRateLimited is whether the daemon answered that it is busy, such as with
// every long-poll taken.
func isRateLimited(err error) bool {
	remote, ok := errors.AsType[*daemon.RemoteError](err)
	return ok && remote.Code == mailapi.CodeRateLimited
}

// Ask stores a question to to. A daemon that can't be reached is tried again;
// open is false when key names a question that is closed.
func (r *runnerMail) Ask(ctx context.Context, to, question, key string, options []string) (bool, error) {
	req := mailapi.AskRequest{Caller: r.caller(), To: to, Body: question, Options: options, IdempotencyKey: key}
	var sent mailapi.Sent
	err := r.retry(ctx, runnerRetryLimit, func(client mailClient) (err error) {
		sent, err = client.MailAsk(ctx, req)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("asking %s: %w", to, err)
	}
	closed := sent.State == mail.StateAnswered || sent.State == mail.StateExpired || sent.State == mail.StateCancelled
	return !sent.Duplicate || !closed, nil
}

// Send stores a message to to, trying again while the daemon can't be reached.
func (r *runnerMail) Send(ctx context.Context, to, text, key string) error {
	req := mailapi.SendRequest{Caller: r.caller(), To: to, Body: text, IdempotencyKey: key}
	err := r.retry(ctx, runnerRetryLimit, func(client mailClient) error {
		_, err := client.MailSend(ctx, req)
		return err
	})
	if err != nil {
		return fmt.Errorf("sending to %s: %w", to, err)
	}
	return nil
}

// ReportBlocked tells the person that this run of loop is blocked, with its
// question as the body, as ws machine result does. It tries for up to
// runnerReportLimit and never starts a daemon.
func (r *runnerMail) ReportBlocked(ctx context.Context, loop, question string) error {
	ctx, cancel := context.WithTimeout(ctx, runnerReportLimit)
	defer cancel()
	req := mailapi.ReportRequest{
		Caller: r.caller(), Type: mailapi.ItemLoopBlocked,
		Title: fmt.Sprintf("Loop %s is blocked", loop), Body: reportBody([]byte(question)), Loop: loop,
	}
	err := r.retry(ctx, runnerReportLimit, func(client mailClient) error {
		_, err := client.MailReport(ctx, req)
		return err
	})
	if err != nil {
		return fmt.Errorf("reporting that loop %s is blocked: %w", loop, err)
	}
	return nil
}

// retry runs call against the daemon until it answers, for up to limit. It never starts a daemon, which would get the runner's
// environment. A refusal is returned at once. The request's key makes a
// second send harmless.
func (r *runnerMail) retry(ctx context.Context, limit time.Duration, call func(mailClient) error) error {
	var goneSince time.Time
	pause := runnerRetryFirst
	for {
		client, err := r.dial(ctx, false)
		gone := hasErrorCode(err, codeDaemonUnavailable)
		if err == nil {
			err = call(client)
			gone = err != nil && isConnectionError(err)
		}
		if !gone {
			return err
		}
		if goneSince.IsZero() {
			goneSince = r.now()
		}
		if r.now().Sub(goneSince) >= limit {
			return err
		}
		r.pause(ctx, pause)
		if ctx.Err() != nil {
			return fmt.Errorf("reaching the daemon: %w", ctx.Err())
		}
		pause = min(2*pause, runnerRetryMax)
	}
}

// Delivered records that message id was appended to the model's input.
func (r *runnerMail) Delivered(ctx context.Context, id string) error {
	client, err := r.dial(ctx, false)
	if err != nil {
		return err
	}
	if _, err := client.MailReceipt(ctx, mailapi.ReceiptRequest{Caller: r.caller(), IDs: []string{id}, State: string(mail.StateDelivered)}); err != nil {
		return fmt.Errorf("recording that %s was delivered: %w", id, err)
	}
	return nil
}

// runnerEntry is the mail.Entry an answer's item stands for: what the runner
// frames and checks.
func runnerEntry(e *mailapi.Entry) mail.Entry {
	m := mail.Message{
		V: mail.Version, ID: e.ID, Seq: e.Seq, Thread: e.Thread, Kind: e.Kind,
		From:    mail.Party{Kind: e.From.Kind, Workspace: e.From.Workspace, Environment: e.From.Environment},
		To:      mail.Party{Kind: e.To.Kind, Workspace: e.To.Workspace, Environment: e.To.Environment},
		Subject: e.Subject, Body: e.Body, Data: e.Data, Options: e.Options, Decision: e.Decision,
		CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt,
	}
	if e.ReplyTo != nil {
		m.ReplyTo = *e.ReplyTo
	}
	return mail.Entry{Message: m, State: e.State, StateAt: e.CreatedAt}
}
