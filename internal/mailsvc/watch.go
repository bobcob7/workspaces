package mailsvc

import (
	"context"
	"slices"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// maxWatchWait is the longest a watch blocks (design §4.9).
const maxWatchWait = 30 * time.Second

// Watch lists the messages to or from r.Workspace after r.AfterSeq, oldest
// first, for the live view. So that a viewer sees an approval request settled,
// the decisions on requests to r.Workspace are listed too, whoever made them. A person may watch any workspace of this machine;
// an agent only its descendants. It marks nothing. With wait_ms it blocks
// until a message of that workspace arrives; next_seq continues from the last
// one returned, or stays at after_seq.
func (s *Service) Watch(ctx context.Context, c Identity, r mailapi.WatchRequest) (mailapi.Watched, error) {
	f, err := s.resolveSender(c)
	if err != nil {
		return mailapi.Watched{}, err
	}
	switch {
	case r.Workspace == "":
		return mailapi.Watched{}, mailapi.Errorf(mailapi.CodeUsage, "name the workspace to watch")
	case r.AfterSeq < 0:
		return mailapi.Watched{}, mailapi.Errorf(mailapi.CodeUsage, "after_seq must not be negative, got %d", r.AfterSeq)
	case r.Limit < 0:
		return mailapi.Watched{}, mailapi.Errorf(mailapi.CodeUsage, "limit must not be negative, got %d", r.Limit)
	case r.WaitMS < 0 || r.WaitMS > maxWatchWait.Milliseconds():
		return mailapi.Watched{}, mailapi.Errorf(mailapi.CodeUsage, "wait_ms must be from 0 to %d, got %d", maxWatchWait.Milliseconds(), r.WaitMS)
	}
	root, err := s.watchRoot(&f, r.Workspace)
	if err != nil {
		return mailapi.Watched{}, err
	}
	limit := r.Limit
	if limit == 0 {
		limit = defaultListLimit
	}
	limit = min(limit, maxListLimit)
	wait := time.Duration(r.WaitMS) * time.Millisecond
	poll := s.newPoll(c, wait)
	defer poll.done()
	for {
		changed := s.changes.Changed(root)
		entries, err := s.watched(ctx, root, r.Workspace, r.AfterSeq, limit)
		if err != nil {
			return mailapi.Watched{}, err
		}
		if len(entries) > 0 || wait <= 0 {
			return s.watchedOf(&f, entries, r.AfterSeq), nil
		}
		timedOut, err := poll.block(ctx, changed)
		if err != nil {
			return mailapi.Watched{}, err
		}
		if timedOut {
			return s.watchedOf(&f, nil, r.AfterSeq), nil
		}
	}
}

// watchRoot is the mailbox of workspace ws, if f may watch it.
func (s *Service) watchRoot(f *sender, ws string) (string, error) {
	if !f.isAgent() {
		root, ok := s.tree.Root(ws)
		if !ok {
			return "", mailapi.Errorf(mailapi.CodeWorkspaceNotFound, "%s is not a workspace of this machine", ws)
		}
		return root, nil
	}
	if rel, ok := s.tree.Relation(f.party.Workspace, ws); !ok || rel != relationChild {
		return "", mailapi.Errorf(mailapi.CodeNotInTree, "%s is not a descendant of %s; only a descendant's mail can be watched", ws, f.party.Workspace)
	}
	return f.root, nil
}

// watched is the first limit messages after seq that are to or from ws, or
// decide an approval request to ws. It picks them from one read of everything
// after seq: with a read for each kind of match, a message appended between two
// of them could be left out while a later one moved next_seq past it.
func (s *Service) watched(ctx context.Context, root, ws string, after int64, limit int) ([]mail.Entry, error) {
	entries, err := queryAll(ctx, s.store, root, &mail.Query{AfterSeq: after})
	if err != nil {
		return nil, s.readError(err)
	}
	asked, err := s.askedOf(ctx, root, ws, entries)
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(entries, func(e mail.Entry) bool {
		decides := e.Kind == mail.KindDecision && asked[e.ReplyTo]
		return e.To.Workspace != ws && e.From.Workspace != ws && !decides
	})
	return out[:min(len(out), limit)], nil
}

// askedOf is the ids of the approval requests to ws, none when entries holds
// no decision. A decision is From the person or an ancestor and To the child, so
// only its request says that it concerns ws. The requests are read after
// entries, so the request of each decision there is among them.
func (s *Service) askedOf(ctx context.Context, root, ws string, entries []mail.Entry) (map[string]bool, error) {
	if !slices.ContainsFunc(entries, func(e mail.Entry) bool { return e.Kind == mail.KindDecision }) {
		return map[string]bool{}, nil
	}
	requests, err := queryAll(ctx, s.store, root, &mail.Query{To: ws, Kinds: []mail.Kind{mail.KindApprovalRequest}})
	if err != nil {
		return nil, s.readError(err)
	}
	asked := make(map[string]bool, len(requests))
	for i := range requests {
		asked[requests[i].ID] = true
	}
	return asked, nil
}

// watchedOf is the answer for entries.
func (s *Service) watchedOf(f *sender, entries []mail.Entry, after int64) mailapi.Watched {
	in := s.inboxOf(f, entries, false, after)
	return mailapi.Watched{Messages: in.Messages, NextSeq: in.NextSeq}
}
