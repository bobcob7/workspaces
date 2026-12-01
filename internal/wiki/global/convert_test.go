package global

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/wikihttp"
)

func TestSummaryFromWire(t *testing.T) {
	t.Parallel()
	t.Run("reads a summary the server sent", func(t *testing.T) {
		t.Parallel()
		summary, err := summaryFromWire(wikihttp.Summary{ID: "wp-0123456789ab", Path: "ops/x", Scope: "global", UpdatedAt: "2026-11-01T00:00:00Z"})
		require.NoError(t, err)
		assert.Equal(t, "ops/x", summary.Path)
		assert.Equal(t, wiki.KindGlobal, summary.Scope.Kind)
	})
	t.Run("an unreadable time is an error", func(t *testing.T) {
		t.Parallel()
		_, err := summaryFromWire(wikihttp.Summary{ID: "wp-0123456789ab", Scope: "global", UpdatedAt: "yesterday"})
		require.Error(t, err)
	})
	t.Run("an unreadable scope is an error", func(t *testing.T) {
		t.Parallel()
		_, err := summaryFromWire(wikihttp.Summary{Scope: "nowhere", UpdatedAt: "2026-11-01T00:00:00Z"})
		require.Error(t, err)
	})
}

func TestRawFromWire(t *testing.T) {
	t.Parallel()
	t.Run("a link into another scope keeps the scope", func(t *testing.T) {
		t.Parallel()
		scope := "project:infra"
		raw, err := rawFromWire(wikihttp.Raw{Kind: "wikilink", Text: "[[infra:x]]", Line: 3, Scope: &scope})
		require.NoError(t, err)
		require.NotNil(t, raw.Scope)
		assert.Equal(t, "infra", raw.Scope.Name)
	})
	t.Run("a link with no scope keeps none", func(t *testing.T) {
		t.Parallel()
		raw, err := rawFromWire(wikihttp.Raw{Kind: "wikilink", Text: "[[x]]", Line: 1})
		require.NoError(t, err)
		assert.Nil(t, raw.Scope)
	})
}

func TestOptionalString(t *testing.T) {
	t.Parallel()
	t.Run("an empty string is null", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, optionalString(""))
	})
	t.Run("a string is kept", func(t *testing.T) {
		t.Parallel()
		got := optionalString("\"abc\"")
		require.NotNil(t, got)
		assert.Equal(t, "\"abc\"", *got)
	})
}
