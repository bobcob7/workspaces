// Package hub answers wiki requests for one caller across its scopes: which
// scopes it sees, what it may do in each, and how searches, links and checks
// span them.
package hub

import (
	"context"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

//go:generate go tool moq -out moq_test.go . Backend

// Backend is one scope's wiki.
type Backend interface {
	Scope() wiki.Scope
	// Get is the page with id, or (when Ref.Path is set) at path or alias.
	Get(ctx context.Context, ref wiki.PageRef) (*wiki.Page, error)
	List(ctx context.Context, opts wiki.ListOptions) (wiki.ListResult, error)
	Put(ctx context.Context, req *wiki.PutRequest) (*wiki.PutResult, error)
	Move(ctx context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error)
	Delete(ctx context.Context, id, baseETag string) (*wiki.DeleteResult, error)
	Search(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error)
	Outgoing(ctx context.Context, id string) ([]links.Raw, error)
	Backlinks(ctx context.Context, target wiki.Summary) ([]links.BacklinkEdge, error)
	Table(ctx context.Context) (links.Table, error)
	Graph(ctx context.Context, opts links.GraphOptions) (*links.Graph, error)
}

// checker is a file-backed scope's link check, with the backlink count of a
// page from every visible scope.
type checker interface {
	Check(ctx context.Context, backlinksFrom func(wiki.Summary) int) (*links.CheckResult, error)
}

// idFixer writes ids for a file-backed scope's provisional pages (W4).
type idFixer interface {
	FixIDs(ctx context.Context) ([]wiki.Summary, error)
}
