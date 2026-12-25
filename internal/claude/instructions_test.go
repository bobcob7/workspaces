package claude

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_splitInstructions(t *testing.T) {
	t.Parallel()
	files := map[string]string{"a.md": "from a", "empty.md": ""}
	read := func(name string) ([]byte, error) {
		content, ok := files[name]
		if !ok {
			return nil, errors.New("no such file")
		}
		return []byte(content), nil
	}
	t.Run("takes both options in both spellings and joins their texts in order", func(t *testing.T) {
		t.Parallel()
		text, rest, err := splitInstructions([]string{
			"--model", "opus", "--append-system-prompt", "one", "--append-system-prompt=two\nlines",
			"--append-system-prompt-file", "a.md", "--append-system-prompt-file=a.md", "fix it",
		}, read)
		require.NoError(t, err)
		assert.Equal(t, "one\n\ntwo\nlines\n\nfrom a\n\nfrom a", text)
		assert.Equal(t, []string{"--model", "opus", "fix it"}, rest)
	})
	t.Run("leaves everything after -- alone", func(t *testing.T) {
		t.Parallel()
		args := []string{"--", "--append-system-prompt", "x"}
		text, rest, err := splitInstructions(args, read)
		require.NoError(t, err)
		assert.Empty(t, text)
		assert.Equal(t, args, rest)
	})
	t.Run("skips empty texts", func(t *testing.T) {
		t.Parallel()
		text, rest, err := splitInstructions([]string{"--append-system-prompt=", "--append-system-prompt-file=empty.md"}, read)
		require.NoError(t, err)
		assert.Empty(t, text)
		assert.Empty(t, rest)
	})
	for name, args := range map[string][]string{
		"an option with no value":     {"--append-system-prompt"},
		"a file option with no value": {"--append-system-prompt-file"},
		"a file that can't be read":   {"--append-system-prompt-file", "nope"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			_, _, err := splitInstructions(args, read)
			require.ErrorIs(t, err, ErrInstructionsArg)
		})
	}
}
