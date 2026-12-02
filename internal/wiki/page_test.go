package wiki

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func testScope() Scope {
	return Scope{Kind: KindProject, Name: "infra"}
}

func testModTime() time.Time {
	return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
}

// testPage is a page with every field set and three extra keys of each type.
func testPage() *Page {
	return &Page{
		ID:        "wp-3f9a0c1d2e4b",
		Scope:     testScope(),
		Path:      "runbooks/deploy",
		Title:     "Deploy runbook",
		Tags:      []string{"ops", "deploy"},
		Aliases:   []string{"runbooks/old-deploy"},
		CreatedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
		UpdatedAt: testModTime(),
		Extra: map[string]any{
			"s1": "text", "s2": "123", "s3": "two words",
			"i1": int64(1), "i2": int64(-7), "i3": int64(4096),
			"f1": 1.5, "f2": 2.0, "f3": -0.25,
			"b1": true, "b2": false, "b3": true,
			"l1": []string{"a", "b"}, "l2": []string{"c"}, "l3": []string{"d e", "f"},
		},
		Body: "# Deploy runbook\n\nSee [[runbooks/rollback]].\n",
	}
}

func TestPage_Summary(t *testing.T) {
	t.Run("keeps the metadata and drops the body and extras", func(t *testing.T) {
		page := testPage()
		page.IDProvisional = true
		page.ETag = "sha256:abc"
		page.Size = 42
		summary := page.Summary()
		assert.Equal(t, "wp-3f9a0c1d2e4b", summary.ID)
		assert.True(t, summary.IDProvisional)
		assert.Equal(t, testScope(), summary.Scope)
		assert.Equal(t, "runbooks/deploy", summary.Path)
		assert.Equal(t, "Deploy runbook", summary.Title)
		assert.Equal(t, []string{"ops", "deploy"}, summary.Tags)
		assert.Equal(t, "sha256:abc", summary.ETag)
		assert.Equal(t, testModTime(), summary.UpdatedAt)
		assert.Equal(t, int64(42), summary.Size)
		assert.False(t, summary.Stale)
	})
	t.Run("carries the stale mark of a page the cache served", func(t *testing.T) {
		page := testPage()
		page.Stale = true
		assert.True(t, page.Summary().Stale)
	})
}

func TestSummary_Ref(t *testing.T) {
	t.Run("is the scope and path in the @wiki form", func(t *testing.T) {
		summary := testPage().Summary()
		assert.Equal(t, "@wiki:project:infra/runbooks/deploy", summary.Ref())
	})
	t.Run("works on the value a Summary call returns", func(t *testing.T) {
		assert.Equal(t, "@wiki:project:infra/runbooks/deploy", testPage().Summary().Ref())
	})
	t.Run("uses the scope name for a repo", func(t *testing.T) {
		summary := Summary{Scope: Scope{Kind: KindRepo, Name: "github.com/o/n"}, Path: "docs-page"}
		assert.Equal(t, "@wiki:repo:github.com/o/n/docs-page", summary.Ref())
	})
}
