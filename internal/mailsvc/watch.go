package mailsvc

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/bobcob7/workspaces/internal/mail"
	"github.com/bobcob7/workspaces/internal/mailapi"
)

// maxWatchWait is the longest a watch blocks (design §4.9).
const maxWatchWait = 30 * time.Second

// Watch lists the messages to or from r.Workspace after r.AfterSeq, oldest
// first, for the live view. A person may watch any workspace of this machine;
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

// watched is the first limit messages to or from ws after seq.
func (s *Service) watched(ctx context.Context, root, ws string, after int64, limit int) ([]mail.Entry, error) {
	var merged []mail.Entry
	queries := []mail.Query{{To: ws, AfterSeq: after, Limit: limit}, {From: ws, AfterSeq: after, Limit: limit}}
	for i := range queries {
		got, err := s.store.Query(ctx, root, queries[i])
		if err != nil {
			return nil, s.readError(err)
		}
		merged = append(merged, got...)
	}
	slices.SortFunc(merged, func(x, y mail.Entry) int { return cmp.Compare(x.Seq, y.Seq) })
	merged = slices.CompactFunc(merged, func(x, y mail.Entry) bool { return x.ID == y.ID })
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged, nil
}

// watchedOf is the answer for entries.
func (s *Service) watchedOf(f *sender, entries []mail.Entry, after int64) mailapi.Watched {
	in := s.inboxOf(f, entries, false, after)
	return mailapi.Watched{Messages: in.Messages, NextSeq: in.NextSeq}
}
