package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApp_WikiScan(t *testing.T) {
	t.Run("record stores the pages a scan found and cursors lists where it stopped", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		writeWorkspaceRecord(t, e)
		e.app.stdin = strings.NewReader(`{"version":1,"workspace":"plan","transcript":"/t.jsonl","offset":42,"citations":[{"key":"m1","refs":["@wiki:local/runbooks/deploy"]}]}`)
		code, out := runWiki(t, e, "scan", "record", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.EqualValues(t, 42, out["offset"])
		assert.EqualValues(t, 1, out["recorded"])
		assert.EqualValues(t, 0, out["failed"])
		code, cursors := runWiki(t, e, "scan", "cursors")
		require.Equal(t, exitOK, code, e.stderr.String())
		rows := wikiItems(t, cursors, "cursors")
		require.Len(t, rows, 1)
		assert.Equal(t, "plan", jsonObject(t, rows[0])["workspace"])
		assert.EqualValues(t, 42, jsonObject(t, rows[0])["offset"])
	})
	t.Run("a reference that names no page is skipped, not recorded", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		writeWorkspaceRecord(t, e)
		e.app.stdin = strings.NewReader(`{"version":1,"workspace":"plan","transcript":"/t.jsonl","offset":1,"citations":[{"key":"m1","refs":["@wiki:local/nope"]}]}`)
		code, out := runWiki(t, e, "scan", "record", "-")
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.EqualValues(t, 0, out["recorded"])
		assert.EqualValues(t, 1, out["skipped"])
	})
	t.Run("a scan for a workspace ws doesn't list is workspace_not_found", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(`{"version":1,"workspace":"gone","transcript":"/t.jsonl","offset":1,"citations":[]}`)
		assert.NotEqual(t, exitOK, runMachine(t, e, "wiki", "scan", "record", "-", "--json"))
		assert.Equal(t, string(codeWorkspaceNotFound), errorCodeOf(t, e.stderr))
	})
	t.Run("a scan of another version is usage", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		e.app.stdin = strings.NewReader(`{"version":2,"workspace":"plan","transcript":"/t.jsonl","offset":1,"citations":[]}`)
		assert.Equal(t, exitUsage, runMachine(t, e, "wiki", "scan", "record", "-", "--json"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
	})
	t.Run("a reference that doesn't parse is usage", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		writeWorkspaceRecord(t, e)
		e.app.stdin = strings.NewReader(`{"version":1,"workspace":"plan","transcript":"/t.jsonl","offset":1,"citations":[{"key":"m1","refs":["@wiki:bogus"]}]}`)
		assert.Equal(t, exitUsage, runMachine(t, e, "wiki", "scan", "record", "-", "--json"))
	})
	t.Run("a scan over 1 MiB is usage, even when it is valid JSON", func(t *testing.T) {
		e, dir := newWikiAgentApp(t)
		seedWiki(t, e, dir)
		writeWorkspaceRecord(t, e)
		padding := strings.Repeat("t", maxWikiScanInput)
		e.app.stdin = strings.NewReader(`{"version":1,"workspace":"plan","transcript":"/` + padding + `","offset":1,"citations":[]}`)
		assert.Equal(t, exitUsage, runMachine(t, e, "wiki", "scan", "record", "-", "--json"))
		assert.Equal(t, string(codeUsage), errorCodeOf(t, e.stderr))
		assert.Contains(t, e.stderr.String(), "is over")
	})
}
