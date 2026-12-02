package search

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

var testNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

const (
	idDeploy  = "wp-0000000000a1"
	idMeeting = "wp-0000000000a2"
	idNetwork = "wp-0000000000a3"
)

// fakeGraph answers GraphFacts from maps; a missing key means no.
type fakeGraph struct {
	linksTo    map[string]map[string]bool
	linkedFrom map[string]map[string]bool
	orphans    map[string]bool
	broken     map[string]bool
}

func (g fakeGraph) LinksTo(target string) map[string]bool    { return g.linksTo[target] }
func (g fakeGraph) LinkedFrom(target string) map[string]bool { return g.linkedFrom[target] }
func (g fakeGraph) Orphan(id string) bool                    { return g.orphans[id] }
func (g fakeGraph) Broken(id string) bool                    { return g.broken[id] }

func newPage(id, pagePath, title, body string, updated time.Time) *wiki.Page {
	return &wiki.Page{
		ID:        id,
		Scope:     wiki.Scope{Kind: wiki.KindLocal},
		Path:      pagePath,
		Title:     title,
		Body:      body,
		CreatedAt: updated,
		UpdatedAt: updated,
	}
}

// corpus holds three pages with distinct tags, scopes, dates and front matter.
func corpus() []*wiki.Page {
	deploy := newPage(idDeploy, "runbooks/deploy", "Deploy guide", "Ship it.", testNow.Add(-24*time.Hour))
	deploy.Tags = []string{"ops"}
	deploy.Aliases = []string{"runbooks/ship"}
	deploy.CreatedAt = testNow.Add(-30 * 24 * time.Hour)
	deploy.IDProvisional = false
	deploy.Extra = map[string]any{
		"owner":     "ops",
		"reviewers": []string{"ann", "bob"},
		"count":     int64(3),
		"draft":     true,
	}
	meeting := newPage(idMeeting, "notes/meeting", "Meeting", "We discuss deploy plans.", testNow)
	meeting.Tags = []string{"people"}
	meeting.IDProvisional = true
	network := newPage(idNetwork, "infra/net", "Network", "routers and switches", testNow.Add(-240*time.Hour))
	network.Scope = wiki.Scope{Kind: wiki.KindProject, Name: "infra"}
	network.CreatedAt = testNow
	return []*wiki.Page{deploy, meeting, network}
}

func corpusGraph() fakeGraph {
	return fakeGraph{
		linksTo:    map[string]map[string]bool{idMeeting: {idDeploy: true}},
		linkedFrom: map[string]map[string]bool{idDeploy: {idMeeting: true}},
		orphans:    map[string]bool{idNetwork: true},
		broken:     map[string]bool{idMeeting: true},
	}
}

func runSearch(t *testing.T, ix *Index, query string, opts Options) *Result {
	t.Helper()
	node, err := Parse(query)
	require.NoError(t, err, query)
	if opts.Now.IsZero() {
		opts.Now = testNow
	}
	return ix.Search(node, opts)
}

func hitPaths(result *Result) []string {
	paths := make([]string, 0, len(result.Hits))
	for i := range result.Hits {
		paths = append(paths, result.Hits[i].Summary.Path)
	}
	return paths
}

func TestBuild(t *testing.T) {
	t.Run("indexes every page with its tokens and front matter text", func(t *testing.T) {
		ix := Build(corpus())
		require.Equal(t, 3, ix.live)
		deploy := ix.Docs[ix.numbers[idDeploy]]
		assert.Equal(t, "ops", deploy.Extra["owner"])
		assert.Equal(t, "ann\x1fbob", deploy.Extra["reviewers"])
		assert.Equal(t, "3", deploy.Extra["count"])
		assert.Equal(t, "true", deploy.Extra["draft"])
		assert.Equal(t, []string{"runbooks/ship"}, deploy.Aliases)
		assert.Equal(t, [fieldCount]int32{2, 2, 1, 2}, deploy.Len)
	})
	t.Run("keeps the averages of field lengths", func(t *testing.T) {
		ix := Build(corpus())
		assert.InDelta(t, 4.0/3.0, ix.FieldLen[fieldTitle], 1e-9)
	})
}

func TestIndex_Upsert(t *testing.T) {
	t.Run("replaces the page with the same id", func(t *testing.T) {
		ix := Build(corpus())
		ix.Upsert(newPage(idMeeting, "notes/meeting", "Retro", "nothing here", testNow), FileStat{Size: 9})
		assert.Equal(t, 3, ix.live)
		assert.Empty(t, runSearch(t, ix, "discuss", Options{}).Hits)
		hits := runSearch(t, ix, "retro", Options{}).Hits
		require.Len(t, hits, 1)
		assert.Equal(t, idMeeting, hits[0].Summary.ID)
		meeting := ix.Docs[ix.numbers[idMeeting]]
		assert.Equal(t, int64(9), meeting.File.Size)
	})
	t.Run("adds a page that is new", func(t *testing.T) {
		ix := Build(corpus())
		ix.Upsert(newPage("wp-0000000000a4", "misc/new", "Fresh", "text", testNow), FileStat{})
		assert.Equal(t, 4, ix.live)
		assert.Len(t, runSearch(t, ix, "fresh", Options{}).Hits, 1)
	})
}

func TestIndex_Remove(t *testing.T) {
	t.Run("hides the page from searches at once", func(t *testing.T) {
		ix := Build(corpus())
		ix.Remove(idDeploy)
		assert.Equal(t, 2, ix.live)
		assert.Equal(t, 1, ix.dead)
		assert.Empty(t, runSearch(t, ix, "guide", Options{}).Hits)
	})
	t.Run("an empty query lists only the live pages", func(t *testing.T) {
		ix := Build(corpus())
		ix.Remove(idDeploy)
		result := runSearch(t, ix, "", Options{})
		assert.Equal(t, 2, result.Total)
		assert.ElementsMatch(t, []string{"notes/meeting", "infra/net"}, hitPaths(result))
	})
	t.Run("ignores an unknown id", func(t *testing.T) {
		ix := Build(corpus())
		ix.Remove("wp-0000000000ff")
		assert.Equal(t, 3, ix.live)
		assert.Equal(t, 0, ix.dead)
	})
	t.Run("restores the field averages", func(t *testing.T) {
		ix := Build(corpus())
		before := ix.FieldLen
		ix.Upsert(newPage("wp-0000000000a4", "misc/new", "Fresh words here", "text", testNow), FileStat{})
		ix.Remove("wp-0000000000a4")
		for field := range before {
			assert.InDelta(t, before[field], ix.FieldLen[field], 1e-9)
		}
	})
}

func TestIndex_Search_filters(t *testing.T) {
	deployID := idDeploy
	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"title word", "title:deploy", []string{"runbooks/deploy"}},
		{"title phrase", `title:"deploy guide"`, []string{"runbooks/deploy"}},
		{"title phrase out of order", `title:"guide deploy"`, nil},
		{"path prefix", "path:runbooks/", []string{"runbooks/deploy"}},
		{"path glob", "path:runbooks/*", []string{"runbooks/deploy"}},
		{"path glob does not cross slash", "path:runbooks*", nil},
		{"path exact", "path:runbooks/deploy", []string{"runbooks/deploy"}},
		{"path alias", "path:runbooks/ship", []string{"runbooks/deploy"}},
		{"path miss", "path:runbooks/other", nil},
		{"tag", "tag:ops", []string{"runbooks/deploy"}},
		{"tag miss", "tag:nothing", nil},
		{"scope kind project", "scope:project", []string{"infra/net"}},
		{"scope kind local", "scope:local", []string{"runbooks/deploy", "notes/meeting"}},
		{"scope exact", "scope:project:infra", []string{"infra/net"}},
		{"scope exact miss", "scope:project:other", nil},
		{"id", "id:" + idMeeting, []string{"notes/meeting"}},
		{"links to target", "links:" + idMeeting, []string{"runbooks/deploy"}},
		{"linked from target", "linkedfrom:" + idDeploy, []string{"notes/meeting"}},
		{"is orphan", "is:orphan", []string{"infra/net"}},
		{"is broken", "is:broken", []string{"notes/meeting"}},
		{"is provisional", "is:provisional", []string{"notes/meeting"}},
		{"is stale", "is:stale", []string{"runbooks/deploy"}},
		{"updated after date", "updated:>2026-11-29", []string{"notes/meeting", "runbooks/deploy"}},
		{"updated before date", "updated:<2026-11-25", []string{"infra/net"}},
		{"updated within hours", "updated:2h", []string{"notes/meeting"}},
		{"created within days", "created:7d", []string{"notes/meeting", "infra/net"}},
		{"front matter equal ignoring case", "fm.owner:OPS", []string{"runbooks/deploy"}},
		{"front matter list contains", "fm.reviewers:bob", []string{"runbooks/deploy"}},
		{"front matter number", "fm.count:3", []string{"runbooks/deploy"}},
		{"front matter bool", "fm.draft:true", []string{"runbooks/deploy"}},
		{"front matter miss", "fm.owner:other", nil},
		{"front matter absent key", "fm.missing:x", nil},
		{"negated filter", "NOT tag:ops", []string{"notes/meeting", "infra/net"}},
	}
	ix := Build(corpus())
	ix.Docs[ix.numbers[idDeploy]].Summary.Stale = true
	graph := corpusGraph()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runSearch(t, ix, tc.query, Options{Graph: graph})
			assert.ElementsMatch(t, tc.want, hitPaths(result), tc.query)
			assert.Len(t, result.Hits, len(tc.want))
		})
	}
	t.Run("link filters match nothing without a graph", func(t *testing.T) {
		assert.Empty(t, runSearch(t, ix, "links:"+deployID, Options{}).Hits)
		assert.Empty(t, runSearch(t, ix, "is:orphan", Options{}).Hits)
		assert.Empty(t, runSearch(t, ix, "is:broken", Options{}).Hits)
	})
}

func TestIndex_Search_graphLinkFilterNotMatched(t *testing.T) {
	ix := Build(corpus())
	result := runSearch(t, ix, "NOT links:"+idMeeting, Options{Graph: corpusGraph()})
	assert.ElementsMatch(t, []string{"notes/meeting", "infra/net"}, hitPaths(result))
}

func TestExtraText(t *testing.T) {
	t.Run("renders each front matter type as text", func(t *testing.T) {
		text := extraText(map[string]any{
			"s": "word",
			"l": []string{"a", "b"},
			"i": int64(-4),
			"f": 2.5,
			"b": false,
		})
		assert.Equal(t, map[string]string{"s": "word", "l": "a\x1fb", "i": "-4", "f": "2.5", "b": "false"}, text)
	})
}

func TestIndex_Search_updatedBoundary(t *testing.T) {
	at := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	ix := Build([]*wiki.Page{newPage(pageID(1), "edge", "", "", at)})
	t.Run("after excludes a page updated exactly at the bound", func(t *testing.T) {
		assert.Empty(t, runSearch(t, ix, "updated:>2026-11-29", Options{}).Hits)
	})
	t.Run("on or after includes a page updated exactly at the bound", func(t *testing.T) {
		assert.Equal(t, []string{"edge"}, hitPaths(runSearch(t, ix, "updated:>=2026-11-29", Options{})))
	})
}

func TestIndex_Search_tagIgnoresCase(t *testing.T) {
	// The parser rejects upper-case tags, so the node is built directly.
	ix := Build(corpus())
	result := ix.Search(Filter{Field: "tag", Value: "OPS"}, Options{Now: testNow})
	assert.Equal(t, []string{"runbooks/deploy"}, hitPaths(result))
}
