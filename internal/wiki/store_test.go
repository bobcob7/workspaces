package wiki

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// store.go holds request and result types only. These tests pin their field
// names, which the Backend contract in design.md depends on.
func TestPutRequest(t *testing.T) {
	t.Run("carries the create and update fields", func(t *testing.T) {
		req := PutRequest{ID: "wp-0123456789ab", Path: "a", Title: "A", Tags: []string{"t"}, Extra: map[string]any{"k": "v"}, Body: "b", BaseETag: "sha256:x", CreateOnly: true, By: "me"}
		assert.Equal(t, "wp-0123456789ab", req.ID)
		assert.Equal(t, "a", req.Path)
		assert.Equal(t, "A", req.Title)
		assert.Equal(t, []string{"t"}, req.Tags)
		assert.Equal(t, map[string]any{"k": "v"}, req.Extra)
		assert.Equal(t, "b", req.Body)
		assert.Equal(t, "sha256:x", req.BaseETag)
		assert.True(t, req.CreateOnly)
		assert.Equal(t, "me", req.By)
	})
}

func TestMoveRequest(t *testing.T) {
	t.Run("carries the rename and rewrite fields", func(t *testing.T) {
		req := MoveRequest{ID: "wp-0123456789ab", NewPath: "b", BaseETag: "sha256:x", Rewrite: true}
		assert.Equal(t, "wp-0123456789ab", req.ID)
		assert.Equal(t, "b", req.NewPath)
		assert.Equal(t, "sha256:x", req.BaseETag)
		assert.True(t, req.Rewrite)
	})
}

func TestListOptions(t *testing.T) {
	t.Run("carries the filter, paging and cursor fields", func(t *testing.T) {
		opts := ListOptions{Prefix: "runbooks/", Tag: "ops", Limit: 50, Cursor: "next"}
		assert.Equal(t, "runbooks/", opts.Prefix)
		assert.Equal(t, "ops", opts.Tag)
		assert.Equal(t, 50, opts.Limit)
		assert.Equal(t, "next", opts.Cursor)
	})
}
