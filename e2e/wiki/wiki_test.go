//go:build e2e

package wiki_test

import (
	"encoding/json/v2"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWikiGlobalServer runs ws against ws wiki serve over mutual TLS: pages
// are written to both scopes, searched and linked, and once the server stops
// the global page is read from the offline cache (ADR 0088).
func TestWikiGlobalServer(t *testing.T) {
	h := newHarness(t)
	url := h.startServe(t)
	h.writeClientConfig(t, url)
	t.Run("writes local and global pages and finds them across scopes", func(t *testing.T) {
		h.putPage(t, "local", "notes", "widget notes")
		h.putPage(t, "local", "todo", "widget todo, see [[wiki:local/notes]] and [[wiki:global/a]]")
		h.putPage(t, "global", "a", "widget page, see [[wiki:local/notes]]")
		h.assertSearchFinds(t, "widget", "local/notes", "local/todo", "global/a")
		h.assertBacklinkFrom(t, "local/notes", "local/todo")
	})
	t.Run("syncs, stops the server and serves the global page from the cache", func(t *testing.T) {
		out := h.jsonOK(t, "", "wiki", "sync")
		assert.EqualValues(t, 1, out["fetched"])
		h.stopServe(t)
		h.assertStaleGlobalRead(t, "global/a")
		h.assertGlobalWriteUnreachable(t)
		h.assertLocalStillWorks(t, "local/notes")
	})
}

// putPage creates a page at scope/path with body, through ws wiki put.
func (h *harness) putPage(t *testing.T, scope, path, body string) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"version":     1,
		"scope":       scope,
		"id":          nil,
		"path":        path,
		"title":       path,
		"tags":        []string{},
		"frontmatter": map[string]any{},
		"body":        body,
		"base_etag":   nil,
		"create_only": true,
	})
	require.NoError(t, err)
	out := h.jsonOK(t, string(payload), "wiki", "put", "-")
	page := objectAt(t, out, "page")
	assert.Equal(t, scope, page["scope"])
	assert.Equal(t, path, page["path"])
}

// assertSearchFinds requires that a search for query returns exactly the
// pages named as scope/path.
func (h *harness) assertSearchFinds(t *testing.T, query string, want ...string) {
	t.Helper()
	out := h.jsonOK(t, "", "wiki", "search", query)
	var got []string
	for _, hit := range listAt(t, out, "results") {
		got = append(got, pageKey(t, objectOf(t, hit["page"])))
	}
	require.ElementsMatch(t, want, got)
}

// assertBacklinkFrom requires that the page at ref has a backlink from from.
func (h *harness) assertBacklinkFrom(t *testing.T, ref, from string) {
	t.Helper()
	out := h.jsonOK(t, "", "wiki", "links", ref)
	var got []string
	for _, link := range listAt(t, out, "backlinks") {
		got = append(got, pageKey(t, objectOf(t, link["page"])))
	}
	assert.Contains(t, got, from)
}

// assertStaleGlobalRead requires that a page the cache holds is read with
// stale set and the warning that the global wiki is unreachable.
func (h *harness) assertStaleGlobalRead(t *testing.T, ref string) {
	t.Helper()
	out := h.jsonOK(t, "", "wiki", "show", ref)
	page := objectAt(t, out, "page")
	assert.Equal(t, true, page["stale"], "the global page from the cache is stale")
	assert.Contains(t, fmt.Sprint(out["warnings"]), "global wiki unreachable")
}

// assertGlobalWriteUnreachable requires that a write to global, which never
// uses the cache, fails with wiki_unreachable and exit 1.
func (h *harness) assertGlobalWriteUnreachable(t *testing.T) {
	t.Helper()
	payload := `{"version":1,"scope":"global","id":null,"path":"b","title":"b","tags":[],` +
		`"frontmatter":{},"body":"after the stop","base_etag":null,"create_only":true}`
	res := h.run(t, payload, "--json", "wiki", "put", "-")
	require.Equal(t, 1, res.code, res.stdout)
	assert.Equal(t, "wiki_unreachable", errorCode(t, res.stderr))
}

// assertLocalStillWorks requires that a local page is read and searched with
// the global server down.
func (h *harness) assertLocalStillWorks(t *testing.T, ref string) {
	t.Helper()
	out := h.jsonOK(t, "", "wiki", "show", ref)
	assert.NotEqual(t, true, objectAt(t, out, "page")["stale"])
	h.assertSearchFinds(t, "widget", "local/notes", "local/todo", "global/a")
}

// pageKey is a page's scope and path as scope/path.
func pageKey(t *testing.T, page map[string]any) string {
	t.Helper()
	scope, ok := page["scope"].(string)
	require.True(t, ok, "page has no scope: %v", page)
	path, ok := page["path"].(string)
	require.True(t, ok, "page has no path: %v", page)
	return scope + "/" + path
}

// objectOf is v as a JSON object.
func objectOf(t *testing.T, v any) map[string]any {
	t.Helper()
	obj, ok := v.(map[string]any)
	require.True(t, ok, "want a JSON object, got %T", v)
	return obj
}

// objectAt is the JSON object under key of obj.
func objectAt(t *testing.T, obj map[string]any, key string) map[string]any {
	t.Helper()
	return objectOf(t, obj[key])
}

// listAt is the JSON array under key of obj, each element an object.
func listAt(t *testing.T, obj map[string]any, key string) []map[string]any {
	t.Helper()
	items, ok := obj[key].([]any)
	require.True(t, ok, "%s is %T, want a list", key, obj[key])
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, objectOf(t, item))
	}
	return out
}
