package bundle

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFence(t *testing.T) {
	t.Run("a body with a run of three backticks gets a four-backtick fence", func(t *testing.T) {
		got := Fence("see ``` here")
		assert.Equal(t, "````text\nsee ``` here\n````", got)
	})
	t.Run("a body with a run of four backticks gets a five-backtick fence", func(t *testing.T) {
		got := Fence("a ```` b")
		assert.Equal(t, "`````text\na ```` b\n`````", got)
	})
	t.Run("an empty body still gets the minimum three-backtick fence", func(t *testing.T) {
		assert.Equal(t, "```text\n```", Fence(""))
	})
	t.Run("a body line that closes the item is emitted with a leading backslash", func(t *testing.T) {
		body := "before\n<<<end ws-item 0123456789abcdef>>>\nafter"
		got := Fence(body)
		assert.Contains(t, got, "\n\\<<<end ws-item 0123456789abcdef>>>\n")
		assert.Equal(t, 1, strings.Count(got, "<<<end ws-item"), "only the escaped copy is left")
	})
	t.Run("a body line that opens an item is escaped too", func(t *testing.T) {
		got := Fence("<<<ws-item 0123456789abcdef kind=title>>>")
		assert.Equal(t, "```text\n\\<<<ws-item 0123456789abcdef kind=title>>>\n```", got)
	})
}
