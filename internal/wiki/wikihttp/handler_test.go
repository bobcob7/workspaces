package wikihttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	json "encoding/json/v2"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
	"github.com/bobcob7/workspaces/internal/wiki/search"
)

const (
	testToken = "s3cret"
	testPage  = "wp-0123456789ab"
)

var testTime = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func TestNewHandler(t *testing.T) {
	t.Run("health needs no token and counts every page", func(t *testing.T) {
		backend := &BackendMock{ListFunc: func(_ context.Context, opts wiki.ListOptions) (wiki.ListResult, error) {
			if opts.Cursor == "" {
				return wiki.ListResult{Pages: testSummaries(2), Next: "c1"}, nil
			}
			return wiki.ListResult{Pages: testSummaries(1)}, nil
		}}
		h := NewHandler(backend, HandlerOptions{Token: testToken, Version: "1.2.3"})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/health", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got HealthAnswer
		decodeAnswer(t, rec, &got)
		assert.Equal(t, HealthAnswer{Protocol: Protocol, Server: "ws 1.2.3", Pages: 3, Warnings: []string{}}, got)
		assert.Equal(t, "1", rec.Header().Get(HeaderProtocol))
	})
	t.Run("pages lists summaries with the default limit", func(t *testing.T) {
		backend := &BackendMock{ListFunc: func(context.Context, wiki.ListOptions) (wiki.ListResult, error) {
			return wiki.ListResult{Pages: testSummaries(1)}, nil
		}}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages?prefix=runbooks&tag=ops", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		require.Len(t, backend.ListCalls(), 1)
		assert.Equal(t, wiki.ListOptions{Prefix: "runbooks", Tag: "ops", Limit: 500}, backend.ListCalls()[0].Opts)
		var got PagesAnswer
		decodeAnswer(t, rec, &got)
		require.Len(t, got.Pages, 1)
		assert.Equal(t, testPage, got.Pages[0].ID)
		assert.Nil(t, got.Next)
	})
	t.Run("pages refuses a limit out of range", func(t *testing.T) {
		backend := &BackendMock{}
		h := NewHandler(backend, HandlerOptions{})
		for _, target := range []string{"/v1/wiki/pages?limit=0", "/v1/wiki/pages?limit=501", "/v1/wiki/pages?limit=x"} {
			rec := serve(t, h, http.MethodGet, target, "", "")
			assert.Equal(t, http.StatusBadRequest, rec.Code, target)
			assert.Equal(t, "wiki_invalid", errorCode(t, rec), target)
		}
		assert.Empty(t, backend.ListCalls())
	})
	t.Run("pages gives the next cursor", func(t *testing.T) {
		backend := &BackendMock{ListFunc: func(context.Context, wiki.ListOptions) (wiki.ListResult, error) {
			return wiki.ListResult{Pages: testSummaries(1), Next: "c2"}, nil
		}}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages", "", "")
		var got PagesAnswer
		decodeAnswer(t, rec, &got)
		require.NotNil(t, got.Next)
		assert.Equal(t, "c2", *got.Next)
	})
	t.Run("limits accept their bounds", func(t *testing.T) {
		backend := &BackendMock{
			ListFunc: func(context.Context, wiki.ListOptions) (wiki.ListResult, error) {
				return wiki.ListResult{}, nil
			},
			SearchFunc: func(context.Context, search.Node, search.Options) (*search.Result, error) {
				return &search.Result{}, nil
			},
			GraphFunc: func(context.Context, links.GraphOptions) (*links.Graph, error) {
				return &links.Graph{}, nil
			},
		}
		changes := &ChangeLogMock{SinceFunc: func(time.Time, int) ([]Change, bool, time.Time, error) {
			return nil, false, time.Time{}, nil
		}}
		h := NewHandler(backend, HandlerOptions{Changes: changes})
		for _, target := range []string{
			"/v1/wiki/pages?limit=1",
			"/v1/wiki/pages?limit=500",
			"/v1/wiki/search?q=a&limit=1",
			"/v1/wiki/search?q=a&limit=200",
			"/v1/wiki/graph?depth=3&limit=2000",
			"/v1/wiki/changes?limit=1",
			"/v1/wiki/changes?limit=1000",
		} {
			assert.Equal(t, http.StatusOK, serve(t, h, http.MethodGet, target, "", "").Code, target)
		}
	})
	t.Run("get answers the full page with its body", func(t *testing.T) {
		backend := &BackendMock{GetFunc: func(_ context.Context, ref wiki.PageRef) (*wiki.Page, error) {
			assert.Equal(t, wiki.PageRef{ID: testPage}, ref)
			return testFullPage(), nil
		}}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages/"+testPage, "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got PageAnswer
		decodeAnswer(t, rec, &got)
		require.NotNil(t, got.Page)
		assert.Equal(t, "Steps.", got.Page.Body)
		assert.Equal(t, map[string]any{"owner": "ops"}, got.Page.Frontmatter)
		assert.Equal(t, "2026-11-30T12:00:00Z", got.Page.UpdatedAt)
		assert.Equal(t, "@wiki:global/runbooks/deploy", got.Page.Ref)
	})
	t.Run("get answers unknown pages with 404", func(t *testing.T) {
		backend := &BackendMock{GetFunc: func(context.Context, wiki.PageRef) (*wiki.Page, error) {
			return nil, wiki.ErrNotFound
		}}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages/"+testPage, "", "")
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, "wiki_unknown", errorCode(t, rec))
	})
	t.Run("resolve answers a summary by path and needs one", func(t *testing.T) {
		backend := &BackendMock{GetFunc: func(_ context.Context, ref wiki.PageRef) (*wiki.Page, error) {
			assert.Equal(t, wiki.PageRef{Path: "runbooks/deploy"}, ref)
			return testFullPage(), nil
		}}
		h := NewHandler(backend, HandlerOptions{})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/resolve?path=runbooks/deploy", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got SummaryAnswer
		decodeAnswer(t, rec, &got)
		assert.Equal(t, testPage, got.Page.ID)
		missing := serve(t, h, http.MethodGet, "/v1/wiki/resolve", "", "")
		assert.Equal(t, http.StatusBadRequest, missing.Code)
	})
	t.Run("put creates with 201 and records the change", func(t *testing.T) {
		backend := &BackendMock{PutFunc: func(_ context.Context, req *wiki.PutRequest) (*wiki.PutResult, error) {
			assert.Equal(t, testPage, req.ID)
			assert.Equal(t, "runbooks/deploy", req.Path)
			assert.Equal(t, map[string]any{"owner": "ops"}, req.Extra)
			assert.Empty(t, req.BaseETag)
			return &wiki.PutResult{Page: testFullPage(), Created: true}, nil
		}}
		changes := &ChangeLogMock{AppendFunc: func(Change) error { return nil }}
		body := `{"path":"runbooks/deploy","title":"Deploy runbook","tags":["ops"],"frontmatter":{"owner":"ops"},"body":"Steps.","base_etag":null,"create_only":false}`
		rec := serve(t, NewHandler(backend, HandlerOptions{Changes: changes}), http.MethodPut, "/v1/wiki/pages/"+testPage, body, "")
		require.Equal(t, http.StatusCreated, rec.Code)
		var got PutAnswer
		decodeAnswer(t, rec, &got)
		assert.True(t, got.Created)
		require.Len(t, changes.AppendCalls(), 1)
		assert.Equal(t, Change{ID: testPage, Path: "runbooks/deploy", ETag: "sha256:abc", UpdatedAt: testTime}, changes.AppendCalls()[0].C)
	})
	t.Run("put updates with 200 and passes base_etag", func(t *testing.T) {
		backend := &BackendMock{PutFunc: func(_ context.Context, req *wiki.PutRequest) (*wiki.PutResult, error) {
			assert.Equal(t, "sha256:old", req.BaseETag)
			return &wiki.PutResult{Page: testFullPage()}, nil
		}}
		body := `{"path":"runbooks/deploy","base_etag":"sha256:old"}`
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodPut, "/v1/wiki/pages/"+testPage, body, "")
		assert.Equal(t, http.StatusOK, rec.Code)
	})
	t.Run("put refuses a bad path before the backend", func(t *testing.T) {
		backend := &BackendMock{}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodPut, "/v1/wiki/pages/"+testPage, `{"path":"../x"}`, "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Equal(t, "wiki_invalid", errorCode(t, rec))
		assert.Empty(t, backend.PutCalls())
	})
	t.Run("put refuses a bad id before the backend", func(t *testing.T) {
		backend := &BackendMock{}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodPut, "/v1/wiki/pages/not-an-id", `{"path":"a"}`, "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Empty(t, backend.PutCalls())
	})
	t.Run("put refuses unknown fields and bodies over 2 MiB", func(t *testing.T) {
		backend := &BackendMock{}
		h := NewHandler(backend, HandlerOptions{})
		unknown := serve(t, h, http.MethodPut, "/v1/wiki/pages/"+testPage, `{"path":"a/b","bogus":1}`, "")
		assert.Equal(t, http.StatusBadRequest, unknown.Code)
		assert.Equal(t, "wiki_invalid", errorCode(t, unknown))
		huge := `{"path":"a/b","body":"` + strings.Repeat("x", maxBodyBytes) + `"}`
		big := serve(t, h, http.MethodPut, "/v1/wiki/pages/"+testPage, huge, "")
		assert.Equal(t, http.StatusRequestEntityTooLarge, big.Code)
		assert.Equal(t, "wiki_full", errorCode(t, big))
		assert.Empty(t, backend.PutCalls())
	})
	t.Run("put maps write failures to their codes and details", func(t *testing.T) {
		body := `{"path":"a/b","create_only":true}`
		cases := []struct {
			name   string
			err    error
			status int
			code   string
			detail map[string]any
		}{
			{"exists", &wiki.ExistsError{ID: testPage}, http.StatusConflict, "wiki_exists", map[string]any{"id": testPage}},
			{"conflict", &wiki.ConflictError{ETag: "sha256:x", Reason: "etag"}, http.StatusConflict, "wiki_conflict", map[string]any{"etag": "sha256:x", "reason": "etag"}},
			{"full", wiki.ErrFull, http.StatusRequestEntityTooLarge, "wiki_full", nil},
			{"forbidden", &wiki.ForbiddenError{Reason: "scope"}, http.StatusForbidden, "wiki_forbidden", map[string]any{"reason": "scope"}},
			{"unauthorized", &wiki.ForbiddenError{Reason: "auth"}, http.StatusUnauthorized, "wiki_forbidden", map[string]any{"reason": "auth"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				backend := &BackendMock{PutFunc: func(context.Context, *wiki.PutRequest) (*wiki.PutResult, error) {
					return nil, tc.err
				}}
				rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodPut, "/v1/wiki/pages/"+testPage, body, "")
				assert.Equal(t, tc.status, rec.Code)
				env := decodeEnvelopeOf(t, rec)
				assert.Equal(t, tc.code, env.Error.Code)
				assert.Equal(t, tc.detail, env.Error.Details)
			})
		}
	})
	t.Run("put fails with 500 when the change cannot be recorded", func(t *testing.T) {
		backend := &BackendMock{PutFunc: func(context.Context, *wiki.PutRequest) (*wiki.PutResult, error) {
			return &wiki.PutResult{Page: testFullPage(), Created: true}, nil
		}}
		changes := &ChangeLogMock{AppendFunc: func(Change) error { return errors.New("disk full") }}
		rec := serve(t, NewHandler(backend, HandlerOptions{Changes: changes}), http.MethodPut, "/v1/wiki/pages/"+testPage, `{"path":"a/b"}`, "")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Equal(t, "internal", errorCode(t, rec))
		assert.NotContains(t, rec.Body.String(), "disk full")
	})
	t.Run("move records the moved page and each rewritten one", func(t *testing.T) {
		backend := &BackendMock{MoveFunc: func(_ context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error) {
			assert.Equal(t, wiki.MoveRequest{ID: testPage, NewPath: "new/deploy", BaseETag: "sha256:abc", Rewrite: true}, *req)
			return &wiki.MoveResult{Page: testFullPage(), OldPath: "old/deploy", Rewritten: testSummaries(1)}, nil
		}}
		changes := &ChangeLogMock{AppendFunc: func(Change) error { return nil }}
		body := `{"path":"new/deploy","base_etag":"sha256:abc","rewrite":true}`
		rec := serve(t, NewHandler(backend, HandlerOptions{Changes: changes}), http.MethodPost, "/v1/wiki/pages/"+testPage+"/move", body, "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got MoveAnswer
		decodeAnswer(t, rec, &got)
		assert.Equal(t, "old/deploy", got.OldPath)
		require.Len(t, got.Rewritten, 1)
		assert.Len(t, changes.AppendCalls(), 2)
	})
	t.Run("move refuses a bad path and answers conflicts", func(t *testing.T) {
		backend := &BackendMock{MoveFunc: func(context.Context, *wiki.MoveRequest) (*wiki.MoveResult, error) {
			return nil, &wiki.ConflictError{ETag: "sha256:now", Reason: "etag"}
		}}
		h := NewHandler(backend, HandlerOptions{})
		bad := serve(t, h, http.MethodPost, "/v1/wiki/pages/"+testPage+"/move", `{"path":"../x"}`, "")
		assert.Equal(t, http.StatusBadRequest, bad.Code)
		assert.Empty(t, backend.MoveCalls())
		conflict := serve(t, h, http.MethodPost, "/v1/wiki/pages/"+testPage+"/move", `{"path":"ok/x"}`, "")
		assert.Equal(t, http.StatusConflict, conflict.Code)
		assert.Equal(t, "wiki_conflict", errorCode(t, conflict))
	})
	t.Run("delete answers the removed page and records a deletion", func(t *testing.T) {
		backend := &BackendMock{DeleteFunc: func(_ context.Context, id, baseETag string) (*wiki.DeleteResult, error) {
			assert.Equal(t, testPage, id)
			assert.Equal(t, "sha256:abc", baseETag)
			return &wiki.DeleteResult{Removed: testSummaries(1)[0]}, nil
		}}
		changes := &ChangeLogMock{AppendFunc: func(Change) error { return nil }}
		rec := serve(t, NewHandler(backend, HandlerOptions{Changes: changes}), http.MethodDelete, "/v1/wiki/pages/"+testPage+"?base_etag=sha256:abc", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		require.Len(t, changes.AppendCalls(), 1)
		assert.True(t, changes.AppendCalls()[0].C.Deleted)
		assert.Equal(t, testPage, changes.AppendCalls()[0].C.ID)
		at := changes.AppendCalls()[0].C.UpdatedAt
		assert.Equal(t, at.Truncate(time.Second), at, "the delete time is whole seconds, as the feed is")
		assert.Equal(t, time.UTC, at.Location())
	})
	t.Run("links answers outgoing links and backlinks", func(t *testing.T) {
		backend := &BackendMock{
			GetFunc: func(context.Context, wiki.PageRef) (*wiki.Page, error) {
				return testFullPage(), nil
			},
			OutgoingFunc: func(context.Context, string) ([]links.Raw, error) {
				return []links.Raw{{Kind: links.KindWikilink, Text: "[[rollback]]", Line: 3, Path: "rollback"}}, nil
			},
			BacklinksFunc: func(_ context.Context, target wiki.Summary) ([]links.BacklinkEdge, error) {
				assert.Equal(t, testPage, target.ID)
				return []links.BacklinkEdge{{From: testSummaries(1)[0], Raw: links.Raw{Kind: links.KindReference, Text: "@wiki:global/x", Line: 2}}}, nil
			},
		}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages/"+testPage+"/links", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got LinksAnswer
		decodeAnswer(t, rec, &got)
		require.Len(t, got.Outgoing, 1)
		assert.Equal(t, "wikilink", got.Outgoing[0].Kind)
		require.NotNil(t, got.Outgoing[0].Path)
		assert.Equal(t, "rollback", *got.Outgoing[0].Path)
		assert.Nil(t, got.Outgoing[0].Fragment)
		require.Len(t, got.Backlinks, 1)
		assert.Equal(t, "reference", got.Backlinks[0].Kind)
	})
	t.Run("search answers hits and passes the limit and sort", func(t *testing.T) {
		backend := &BackendMock{SearchFunc: func(context.Context, search.Node, search.Options) (*search.Result, error) {
			return &search.Result{Hits: []search.Hit{{Summary: testSummaries(1)[0], Score: 1.5, Snippet: "deploy", Highlights: [][2]int{{0, 6}}}}, Total: 1}, nil
		}}
		h := NewHandler(backend, HandlerOptions{})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/search?q=deploy&sort=title", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		require.Len(t, backend.SearchCalls(), 1)
		assert.Equal(t, search.Options{Limit: 20, Sort: "title", Now: backend.SearchCalls()[0].Opts.Now}, backend.SearchCalls()[0].Opts)
		var got SearchAnswer
		decodeAnswer(t, rec, &got)
		require.Len(t, got.Results, 1)
		assert.Equal(t, [][2]int{{0, 6}}, got.Results[0].Highlights)
		assert.Equal(t, 1, got.Total)
	})
	t.Run("search answers a query error with its column", func(t *testing.T) {
		backend := &BackendMock{}
		long := url.QueryEscape(strings.Repeat("a ", 600))
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/search?q="+long, "", "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		env := decodeEnvelopeOf(t, rec)
		assert.Equal(t, "wiki_invalid", env.Error.Code)
		assert.Equal(t, map[string]any{"column": float64(1)}, env.Error.Details)
		assert.Empty(t, backend.SearchCalls())
	})
	t.Run("search refuses a bad limit or sort", func(t *testing.T) {
		backend := &BackendMock{}
		h := NewHandler(backend, HandlerOptions{})
		for _, target := range []string{"/v1/wiki/search?q=a&limit=201", "/v1/wiki/search?q=a&sort=nope"} {
			rec := serve(t, h, http.MethodGet, target, "", "")
			assert.Equal(t, http.StatusBadRequest, rec.Code, target)
		}
		assert.Empty(t, backend.SearchCalls())
	})
	t.Run("backlinks answers links from the named page in another scope", func(t *testing.T) {
		backend := &BackendMock{BacklinksFunc: func(_ context.Context, target wiki.Summary) ([]links.BacklinkEdge, error) {
			assert.Equal(t, "project:infra", target.Scope.String())
			assert.Equal(t, "runbooks/deploy", target.Path)
			return []links.BacklinkEdge{}, nil
		}}
		h := NewHandler(backend, HandlerOptions{})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/backlinks?scope=project:infra&path=runbooks/deploy", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"backlinks":[]`)
		assert.Equal(t, http.StatusBadRequest, serve(t, h, http.MethodGet, "/v1/wiki/backlinks?path=x", "", "").Code)
		assert.Equal(t, http.StatusBadRequest, serve(t, h, http.MethodGet, "/v1/wiki/backlinks?scope=project:infra", "", "").Code)
	})
	t.Run("graph answers nodes and edges and bounds depth and limit", func(t *testing.T) {
		backend := &BackendMock{GraphFunc: func(_ context.Context, opts links.GraphOptions) (*links.Graph, error) {
			assert.Equal(t, links.GraphOptions{Root: testPage, Depth: 1}, opts)
			return &links.Graph{
				Nodes: []links.Node{{ID: testPage, Scope: wiki.Scope{Kind: wiki.KindGlobal}, Path: "runbooks/deploy", Title: "Deploy"}},
				Edges: []links.GraphEdge{{From: testPage, To: "missing:global/x", Kind: links.KindWikilink, Count: 1}},
			}, nil
		}}
		h := NewHandler(backend, HandlerOptions{})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/graph?root="+testPage, "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got Graph
		decodeAnswer(t, rec, &got)
		require.Len(t, got.Nodes, 1)
		assert.Equal(t, []string{}, got.Nodes[0].Tags)
		assert.Equal(t, "global", got.Nodes[0].Scope)
		require.Len(t, got.Edges, 1)
		assert.Equal(t, 1, got.Edges[0].Count)
		assert.Equal(t, http.StatusBadRequest, serve(t, h, http.MethodGet, "/v1/wiki/graph?depth=4", "", "").Code)
		assert.Equal(t, http.StatusBadRequest, serve(t, h, http.MethodGet, "/v1/wiki/graph?limit=2001", "", "").Code)
	})
	t.Run("changes pages the feed with more and next_since", func(t *testing.T) {
		changes := &ChangeLogMock{SinceFunc: func(since time.Time, limit int) ([]Change, bool, time.Time, error) {
			assert.Equal(t, testTime.Add(-time.Hour), since)
			assert.Equal(t, 5, limit)
			return []Change{{ID: testPage, Path: "a", ETag: "sha256:abc", UpdatedAt: testTime}}, true, testTime, nil
		}}
		h := NewHandler(&BackendMock{}, HandlerOptions{Changes: changes})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/changes?since="+url.QueryEscape(testTime.Add(-time.Hour).Format(time.RFC3339))+"&limit=5", "", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var got ChangesAnswer
		decodeAnswer(t, rec, &got)
		require.Len(t, got.Changes, 1)
		assert.Equal(t, "2026-11-30T12:00:00Z", got.Changes[0].UpdatedAt)
		assert.True(t, got.More)
		assert.Equal(t, "2026-11-30T12:00:00Z", got.NextSince)
	})
	t.Run("changes answers an empty list as [] and refuses bad since and limit", func(t *testing.T) {
		changes := &ChangeLogMock{SinceFunc: func(since time.Time, _ int) ([]Change, bool, time.Time, error) {
			return nil, false, since, nil
		}}
		h := NewHandler(&BackendMock{}, HandlerOptions{Changes: changes})
		rec := serve(t, h, http.MethodGet, "/v1/wiki/changes", "", "")
		assert.Contains(t, rec.Body.String(), `"changes":[]`)
		assert.Equal(t, http.StatusBadRequest, serve(t, h, http.MethodGet, "/v1/wiki/changes?since=yesterday", "", "").Code)
		assert.Equal(t, http.StatusBadRequest, serve(t, h, http.MethodGet, "/v1/wiki/changes?limit=1001", "", "").Code)
	})
	t.Run("a feed-less server answers no changes", func(t *testing.T) {
		rec := serve(t, NewHandler(&BackendMock{}, HandlerOptions{}), http.MethodGet, "/v1/wiki/changes", "", "")
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"changes":[]`)
	})
	t.Run("unknown routes answer the envelope with the protocol header", func(t *testing.T) {
		rec := serve(t, NewHandler(&BackendMock{}, HandlerOptions{}), http.MethodGet, "/v1/nope", "", "")
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, "wiki_unknown", errorCode(t, rec))
		assert.Equal(t, "1", rec.Header().Get(HeaderProtocol))
	})
	t.Run("unmapped backend errors answer internal error and are not echoed", func(t *testing.T) {
		backend := &BackendMock{GetFunc: func(context.Context, wiki.PageRef) (*wiki.Page, error) {
			return nil, errors.New("disk on fire")
		}}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages/"+testPage, "", "")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		env := decodeEnvelopeOf(t, rec)
		assert.Equal(t, "internal", env.Error.Code)
		assert.Equal(t, "internal error", env.Error.Message)
		assert.Equal(t, "1", rec.Header().Get(HeaderProtocol))
	})
	t.Run("a backend deadline answers 503 with reason timeout", func(t *testing.T) {
		backend := &BackendMock{GetFunc: func(context.Context, wiki.PageRef) (*wiki.Page, error) {
			return nil, context.DeadlineExceeded
		}}
		rec := serve(t, NewHandler(backend, HandlerOptions{}), http.MethodGet, "/v1/wiki/pages/"+testPage, "", "")
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
		env := decodeEnvelopeOf(t, rec)
		assert.Equal(t, "wiki_unreachable", env.Error.Code)
		assert.Equal(t, map[string]any{"reason": "timeout"}, env.Error.Details)
	})
}

func TestNewHandler_auth(t *testing.T) {
	backend := &BackendMock{ListFunc: func(context.Context, wiki.ListOptions) (wiki.ListResult, error) {
		return wiki.ListResult{}, nil
	}}
	h := NewHandler(backend, HandlerOptions{Token: testToken})
	t.Run("every route but health needs the token", func(t *testing.T) {
		rec := serve(t, h, http.MethodGet, "/v1/wiki/pages", "", "")
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		env := decodeEnvelopeOf(t, rec)
		assert.Equal(t, "wiki_forbidden", env.Error.Code)
		assert.Equal(t, map[string]any{"reason": "auth"}, env.Error.Details)
		assert.Empty(t, backend.ListCalls())
	})
	t.Run("a wrong token is refused", func(t *testing.T) {
		rec := serve(t, h, http.MethodGet, "/v1/wiki/pages", "", "Bearer nope")
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
	t.Run("the right token is accepted", func(t *testing.T) {
		rec := serve(t, h, http.MethodGet, "/v1/wiki/pages", "", "Bearer "+testToken)
		assert.Equal(t, http.StatusOK, rec.Code)
	})
	t.Run("health stays open without the token", func(t *testing.T) {
		rec := serve(t, h, http.MethodGet, "/v1/wiki/health", "", "")
		assert.Equal(t, http.StatusOK, rec.Code)
	})
}

// serve runs one request through h, with authorization as its Authorization header when set.
func serve(t *testing.T, h http.Handler, method, target, body, authorization string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// decodeAnswer decodes rec's JSON body into v.
func decodeAnswer(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), v))
}

// decodeEnvelopeOf decodes rec's error envelope.
func decodeEnvelopeOf(t *testing.T, rec *httptest.ResponseRecorder) envproto.ErrorEnvelope {
	t.Helper()
	var env envproto.ErrorEnvelope
	decodeAnswer(t, rec, &env)
	return env
}

// errorCode is the code of rec's error envelope.
func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return decodeEnvelopeOf(t, rec).Error.Code
}

// testFullPage is a global page with a body, an extra and an ETag.
func testFullPage() *wiki.Page {
	return &wiki.Page{
		ID:        testPage,
		Scope:     wiki.Scope{Kind: wiki.KindGlobal},
		Path:      "runbooks/deploy",
		Title:     "Deploy runbook",
		Tags:      []string{"ops"},
		Extra:     map[string]any{"owner": "ops"},
		CreatedAt: testTime,
		UpdatedAt: testTime,
		Body:      "Steps.",
		ETag:      "sha256:abc",
		Size:      6,
	}
}

// testSummaries are n copies of the summary of testFullPage.
func testSummaries(n int) []wiki.Summary {
	page := testFullPage()
	out := make([]wiki.Summary, 0, n)
	for range n {
		out = append(out, page.Summary())
	}
	return out
}
