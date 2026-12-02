package wikihttp

import (
	"testing"
	"time"

	json "encoding/json/v2"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/links"
)

func TestFormatTime(t *testing.T) {
	t.Run("writes UTC to the second", func(t *testing.T) {
		at := time.Date(2026, 11, 30, 7, 0, 0, 900_000_000, time.FixedZone("CST", -5*3600))
		assert.Equal(t, "2026-11-30T12:00:00Z", formatTime(at))
	})
}

func TestSummaryOf(t *testing.T) {
	t.Run("sends a nil tag list as []", func(t *testing.T) {
		summary := wiki.Summary{ID: testPage, Scope: wiki.Scope{Kind: wiki.KindGlobal}, Path: "a", UpdatedAt: testTime}
		got := summaryOf(&summary)
		assert.Equal(t, []string{}, got.Tags)
		assert.Equal(t, "@wiki:global/a", got.Ref)
	})
}

func TestPageOf(t *testing.T) {
	t.Run("sends a nil frontmatter as {}", func(t *testing.T) {
		page := testFullPage()
		page.Extra = nil
		got := pageOf(page)
		assert.Equal(t, map[string]any{}, got.Frontmatter)
		assert.Equal(t, []string{}, got.Aliases)
		assert.False(t, got.Stale)
	})
}

func TestRawOf(t *testing.T) {
	t.Run("sends empty optional fields as null", func(t *testing.T) {
		raw := links.Raw{Kind: links.KindMarkdown, Text: "[x](y)", Line: 9}
		got := rawOf(&raw)
		assert.Nil(t, got.Fragment)
		assert.Nil(t, got.Scope)
		assert.Nil(t, got.Invalid)
	})
	t.Run("names the scope when the link has one", func(t *testing.T) {
		scope := wiki.Scope{Kind: wiki.KindProject, Name: "infra"}
		raw := links.Raw{Kind: links.KindReference, Text: "@wiki:project:infra/x", Line: 2, Scope: &scope, Fragment: "h"}
		got := rawOf(&raw)
		require.NotNil(t, got.Scope)
		assert.Equal(t, "project:infra", *got.Scope)
		require.NotNil(t, got.Fragment)
		assert.Equal(t, "h", *got.Fragment)
	})
}

func TestNilSlicesAreEmptyOnTheWire(t *testing.T) {
	t.Run("an empty list answer encodes its slices as []", func(t *testing.T) {
		data, err := json.Marshal(PagesAnswer{Pages: summariesOf(nil), Warnings: nonNilStrings(nil)})
		require.NoError(t, err)
		assert.JSONEq(t, `{"pages":[],"next":null,"warnings":[]}`, string(data))
	})
}
