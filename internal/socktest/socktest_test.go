package socktest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// maxSocketPath is a margin under macOS's 104-byte sun_path limit.
	maxSocketPath = 100
	longName      = "a_unix_connection_reports_the_pid_of_the_peer_with_a_deliberately_long_name"
)

func TestShortDir(t *testing.T) {
	t.Run(longName, func(t *testing.T) {
		sock := filepath.Join(ShortDir(t), "agent-0123456789ab.sock")
		assert.Less(t, len(sock), maxSocketPath)
	})
	t.Run("t.TempDir would overflow with a long test name", func(t *testing.T) {
		// A macOS-like long temp root.
		root := filepath.Join(ShortDir(t), "var-folders-zz-0123456789abcdefghijklmnopqrstuv")
		require.NoError(t, os.MkdirAll(root, 0o700))
		t.Setenv("TMPDIR", root)
		t.Run(longName, func(t *testing.T) {
			//nolint:usetesting // this documents the failure the helper avoids.
			assert.GreaterOrEqual(t, len(filepath.Join(t.TempDir(), "s")), maxSocketPath)
		})
	})
}
