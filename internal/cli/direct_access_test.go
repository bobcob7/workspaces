package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDirectAccess pins that only the daemon opens the mailbox: mail.NewFileStore
// is called only in internal/cli/daemon.go and log.jsonl is named only in
// internal/mail/store.go (design §4.4, security check 7).
func TestDirectAccess(t *testing.T) {
	repo := filepath.Join("..", "..")
	var storeCalls, logMentions, walked int
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(repo, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			walked++
			raw, err := os.ReadFile(path) //nolint:gosec // G304: a source file of this repository.
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repo, path)
			require.NoError(t, err)
			rel = filepath.ToSlash(rel)
			if strings.Contains(string(raw), "mail.NewFileStore") {
				storeCalls++
				assert.Equal(t, "internal/cli/daemon.go", rel, "only the daemon opens the mailbox")
			}
			if strings.Contains(string(raw), "log.jsonl") && rel != "internal/mail/store.go" {
				logMentions++
				assert.Fail(t, "log.jsonl named outside internal/mail/store.go", rel)
			}
			return nil
		})
		require.NoError(t, err)
	}
	assert.Positive(t, walked)
	assert.Equal(t, 1, storeCalls, "mail.NewFileStore must be called in exactly one place")
	assert.Zero(t, logMentions)
}
