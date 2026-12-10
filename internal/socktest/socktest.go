// Package socktest has test helpers for tests that bind unix sockets.
package socktest

import (
	"os"
	"testing"
)

// ShortDir returns a new temporary directory whose path is short enough for a
// unix socket: t.TempDir embeds the test name, which can push the socket path
// past macOS's 104-byte sun_path limit. It is removed when the test ends.
func ShortDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ws")
	if err != nil {
		t.Fatalf("socktest: create temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}
