package cli

import (
	"context"
	"fmt"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// runnerMailPage is how many messages the runner asks the daemon for at once
// (the daemon's own maximum).
const runnerMailPage = 1000

// runnerMail is the ws runner's mail: a client of the daemon's mail service
// for one workspace, which the daemon binds to the runner's pid (design §4.4,
// §6.1). It implements runner.mailClient and never opens the mailbox.
type runnerMail struct {
	workspace string
	dial      func(ctx context.Context, autostart bool) (mailClient, error)
}

func (a *App) newRunnerMail(workspace string) *runnerMail {
	return &runnerMail{workspace: workspace, dial: a.dialMail}
}

func (r *runnerMail) caller() mailapi.Caller {
	return mailapi.Caller{Kind: mailapi.KindAgent, Workspace: r.workspace}
}

// Inbox lists the down-kind messages to the workspace above afterSeq, every
// page of them. The daemon marks them delivered as it lists them.
func (r *runnerMail) Inbox(ctx context.Context, afterSeq int64) ([]mail.Entry, error) {
	client, err := r.dial(ctx, false)
	if err != nil {
		return nil, err
	}
	kinds := mail.DownKinds()
	req := mailapi.InboxRequest{Caller: r.caller(), SinceSeq: afterSeq, Limit: runnerMailPage}
	for _, k := range kinds {
		req.Kinds = append(req.Kinds, string(k))
	}
	var out []mail.Entry
	for {
		page, err := client.MailInbox(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("asking the daemon for the inbox: %w", err)
		}
		for i := range page.Messages {
			out = append(out, runnerEntry(&page.Messages[i]))
		}
		if !page.More || page.NextSeq <= req.SinceSeq {
			return out, nil
		}
		req.SinceSeq = page.NextSeq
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
