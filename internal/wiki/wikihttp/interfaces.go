package wikihttp

import (
	"context"
	"time"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

//go:generate go tool moq -out moq_test.go . Backend ChangeLog

// Backend is the wiki the handler serves: the methods of one scope's store
// that the protocol uses.
type Backend interface {
	Get(ctx context.Context, ref wiki.PageRef) (*wiki.Page, error)
	List(ctx context.Context, opts wiki.ListOptions) (wiki.ListResult, error)
	Put(ctx context.Context, req *wiki.PutRequest) (*wiki.PutResult, error)
	Move(ctx context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error)
	Delete(ctx context.Context, id, baseETag string) (*wiki.DeleteResult, error)
	Search(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error)
	Outgoing(ctx context.Context, id string) ([]links.Raw, error)
	Backlinks(ctx context.Context, target wiki.Summary) ([]links.BacklinkEdge, error)
	Graph(ctx context.Context, opts links.GraphOptions) (*links.Graph, error)
}

// ChangeLog is the server's change feed.
type ChangeLog interface {
	// Since returns the changes after since, at most limit of them (a
	// timestamp is never split across pages), whether more follow, and the
	// time to continue from.
	Since(since time.Time, limit int) ([]Change, bool, time.Time, error)
	// Append records one change.
	Append(c Change) error
}
