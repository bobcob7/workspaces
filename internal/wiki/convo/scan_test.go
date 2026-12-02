package convo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const testWorkspace = "orch-1a2b3c4d"

// writeWorkspace makes state/<id>/workspace.toml, the record a scan needs.
func writeWorkspace(t *testing.T, stateDir, id string) {
	t.Helper()
	dir := filepath.Join(stateDir, id)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "workspace.toml"), []byte("version = 1\n"), 0o600))
}

// pageResolver resolves a reference to the page with id testPageID, and to
// no other.
func pageResolver(ref wiki.Ref) (PageInfo, bool) {
	if ref.ID == testPageID {
		return testPage(testPageID), true
	}
	return PageInfo{}, false
}

// refsOf parses each reference, failing the test on a bad one.
func refsOf(t *testing.T, refs ...string) []wiki.Ref {
	t.Helper()
	out := make([]wiki.Ref, 0, len(refs))
	for _, r := range refs {
		ref, err := wiki.ParseRef(r)
		require.NoError(t, err)
		out = append(out, ref)
	}
	return out
}

// scanOf is a scan of workspace testWorkspace from offset, with one citation
// of the page per key.
func scanOf(t *testing.T, transcript string, offset int64, keys ...string) *Scan {
	t.Helper()
	scan := &Scan{Workspace: testWorkspace, Name: "orch", Root: testWorkspace, Transcript: transcript, Offset: offset}
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, k := range keys {
		scan.Citations = append(scan.Citations, Citation{Key: k, At: at, Refs: refsOf(t, "@wiki:wp-0123456789ab")})
	}
	return scan
}

// stateOf is the scan state stored for testWorkspace in stateDir.
func stateOf(t *testing.T, stateDir string) scanState {
	t.Helper()
	state, err := readScanState(filepath.Join(stateDir, testWorkspace))
	require.NoError(t, err)
	return state
}

func TestRecordScan(t *testing.T) {
	t.Run("records a cited link for each resolved reference and moves the cursor", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		scan := scanOf(t, "/abs/x.jsonl", 4096, "msg-1", "msg-2")
		res, err := RecordScan(t.Context(), stateDir, linksDir, scan, pageResolver)
		require.NoError(t, err)
		assert.Equal(t, ScanResult{Offset: 4096, Recorded: 2}, withoutWarnings(res))
		links := readBack(t, linksDir)
		require.Len(t, links, 1)
		assert.Equal(t, ActionCited, links[0].Action)
		assert.Equal(t, 2, links[0].Count)
		assert.Equal(t, int64(4096), stateOf(t, stateDir).Offset)
	})
	t.Run("a pair recorded before is skipped, not recorded twice", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		_, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/x.jsonl", 10, "msg-1"), pageResolver)
		require.NoError(t, err)
		res, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/x.jsonl", 20, "msg-1", "msg-2"), pageResolver)
		require.NoError(t, err)
		assert.Equal(t, 1, res.Recorded)
		assert.Equal(t, 1, res.Skipped)
		assert.Equal(t, 2, readBack(t, linksDir)[0].Count)
	})
	t.Run("a repeat within one scan is skipped", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		scan := scanOf(t, "/x.jsonl", 1, "msg-1")
		scan.Citations[0].Refs = refsOf(t, "@wiki:wp-0123456789ab", "wp-0123456789ab")
		res, err := RecordScan(t.Context(), stateDir, linksDir, scan, pageResolver)
		require.NoError(t, err)
		assert.Equal(t, 1, res.Recorded)
		assert.Equal(t, 1, res.Skipped)
	})
	t.Run("a reference that resolves to nothing is skipped", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		scan := scanOf(t, "/x.jsonl", 1)
		scan.Citations = []Citation{{Key: "msg-1", Refs: refsOf(t, "@wiki:local/unknown")}}
		res, err := RecordScan(t.Context(), stateDir, linksDir, scan, pageResolver)
		require.NoError(t, err)
		assert.Equal(t, 0, res.Recorded)
		assert.Equal(t, 1, res.Skipped)
		assert.Empty(t, readLinksDir(t, linksDir))
	})
	t.Run("the cursor is not moved when a write fails", func(t *testing.T) {
		stateDir := t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		notADir := filepath.Join(t.TempDir(), "links")
		require.NoError(t, os.WriteFile(notADir, []byte("x"), 0o600))
		res, err := RecordScan(t.Context(), stateDir, notADir, scanOf(t, "/x.jsonl", 500, "msg-1"), pageResolver)
		require.NoError(t, err)
		assert.Equal(t, 1, res.Failed)
		assert.Equal(t, int64(0), res.Offset)
		assert.Len(t, res.Warnings, 1)
		assert.Equal(t, int64(0), stateOf(t, stateDir).Offset)
	})
	t.Run("the cursor never moves backwards in the same transcript", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		_, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/x.jsonl", 10), pageResolver)
		require.NoError(t, err)
		res, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/x.jsonl", 5), pageResolver)
		require.NoError(t, err)
		assert.Equal(t, int64(10), res.Offset)
	})
	t.Run("a new transcript takes its offset", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		_, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/old.jsonl", 10), pageResolver)
		require.NoError(t, err)
		res, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/new.jsonl", 3), pageResolver)
		require.NoError(t, err)
		assert.Equal(t, int64(3), res.Offset)
		assert.Equal(t, "/new.jsonl", stateOf(t, stateDir).Transcript)
	})
	t.Run("a workspace whose record is gone is refused", func(t *testing.T) {
		_, err := RecordScan(t.Context(), t.TempDir(), t.TempDir(), scanOf(t, "/x.jsonl", 1, "msg-1"), pageResolver)
		require.ErrorIs(t, err, ErrNoWorkspace)
	})
	t.Run("the seen pairs keep the newest MaxSeen", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		for batch := range 5 {
			keys := make([]string, 0, MaxScanCitations)
			for i := range MaxScanCitations {
				keys = append(keys, fmt.Sprintf("msg-%d-%d", batch, i))
			}
			_, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/x.jsonl", int64(batch+1), keys...), pageResolver)
			require.NoError(t, err)
		}
		state := stateOf(t, stateDir)
		require.Len(t, state.Seen, MaxSeen)
		assert.True(t, strings.HasPrefix(state.Seen[len(state.Seen)-1], "msg-4-"))
	})
	t.Run("a scan that doesn't check is ErrInvalid", func(t *testing.T) {
		keys := make([]string, MaxScanCitations+1)
		for i := range keys {
			keys[i] = fmt.Sprintf("msg-%d", i)
		}
		tooMany := scanOf(t, "/x.jsonl", 1, keys...)
		_, err := RecordScan(t.Context(), t.TempDir(), t.TempDir(), tooMany, pageResolver)
		require.ErrorIs(t, err, wiki.ErrInvalid)
		_, err = RecordScan(t.Context(), t.TempDir(), t.TempDir(), scanOf(t, "/x.jsonl", -1), pageResolver)
		require.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

// withoutWarnings is res with its warnings cleared, for comparing counts.
func withoutWarnings(res ScanResult) ScanResult {
	res.Warnings = nil
	return res
}

// readLinksDir is the page ids that have a record in dir.
func readLinksDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestCheckScan(t *testing.T) {
	t.Run("a key of MaxScanKeyBytes is accepted and one more byte is refused", func(t *testing.T) {
		atLimit := scanOf(t, "/x.jsonl", 0, strings.Repeat("k", MaxScanKeyBytes))
		require.NoError(t, CheckScan(atLimit))
		past := scanOf(t, "/x.jsonl", 0, strings.Repeat("k", MaxScanKeyBytes+1))
		require.ErrorIs(t, CheckScan(past), wiki.ErrInvalid)
	})
	t.Run("an empty key is refused", func(t *testing.T) {
		require.ErrorIs(t, CheckScan(scanOf(t, "/x.jsonl", 0, "")), wiki.ErrInvalid)
	})
	t.Run("a workspace id with a slash is refused", func(t *testing.T) {
		scan := scanOf(t, "/x.jsonl", 0)
		scan.Workspace = "a/b"
		require.ErrorIs(t, CheckScan(scan), wiki.ErrInvalid)
	})
}

func TestCursors(t *testing.T) {
	t.Run("lists each workspace's cursor and warns about one it can't read", func(t *testing.T) {
		stateDir, linksDir := t.TempDir(), t.TempDir()
		writeWorkspace(t, stateDir, testWorkspace)
		_, err := RecordScan(t.Context(), stateDir, linksDir, scanOf(t, "/x.jsonl", 7, "msg-1"), pageResolver)
		require.NoError(t, err)
		writeWorkspace(t, stateDir, "broken-0000")
		require.NoError(t, os.WriteFile(filepath.Join(stateDir, "broken-0000", scanFile), []byte("{"), 0o600))
		cursors, warnings, err := Cursors(stateDir)
		require.NoError(t, err)
		require.Len(t, cursors, 1)
		assert.Equal(t, testWorkspace, cursors[0].Workspace)
		assert.Equal(t, int64(7), cursors[0].Offset)
		assert.Len(t, warnings, 1)
	})
	t.Run("a missing state directory is no cursors", func(t *testing.T) {
		cursors, warnings, err := Cursors(filepath.Join(t.TempDir(), "state"))
		require.NoError(t, err)
		assert.Nil(t, cursors)
		assert.Nil(t, warnings)
	})
}
