package projects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/wiki"
)

var registryTime = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// writeRawProject writes text as the record of project name under wikiDir.
func writeRawProject(t *testing.T, wikiDir, name, text string) {
	t.Helper()
	dir := filepath.Join(wikiDir, projectsDirName, name)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, projectFileName), []byte(text), 0o600))
}

func TestEnsure(t *testing.T) {
	t.Parallel()
	t.Run("creates a missing record with an empty description", func(t *testing.T) {
		wikiDir := t.TempDir()
		got, err := Ensure(wikiDir, "infra", registryTime)
		require.NoError(t, err)
		assert.Equal(t, Project{Name: "infra", CreatedAt: registryTime}, got)
		_, err = os.Stat(filepath.Join(wikiDir, projectsDirName, "infra", projectFileName))
		assert.NoError(t, err)
	})
	t.Run("keeps an existing record", func(t *testing.T) {
		wikiDir := t.TempDir()
		_, err := Add(wikiDir, "infra", "shared ops", registryTime)
		require.NoError(t, err)
		got, err := Ensure(wikiDir, "infra", registryTime.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, "shared ops", got.Description)
		assert.True(t, got.CreatedAt.Equal(registryTime))
	})
	t.Run("rejects a bad name", func(t *testing.T) {
		_, err := Ensure(t.TempDir(), "Bad Name", registryTime)
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

func TestAdd(t *testing.T) {
	t.Parallel()
	t.Run("creates a record that List returns", func(t *testing.T) {
		wikiDir := t.TempDir()
		added, err := Add(wikiDir, "infra", "shared ops", registryTime)
		require.NoError(t, err)
		projects, warnings, err := List(wikiDir)
		require.NoError(t, err)
		assert.Empty(t, warnings)
		assert.Equal(t, []Project{added}, projects)
	})
	t.Run("refuses a project that exists", func(t *testing.T) {
		wikiDir := t.TempDir()
		_, err := Add(wikiDir, "infra", "", registryTime)
		require.NoError(t, err)
		_, err = Add(wikiDir, "infra", "", registryTime)
		assert.ErrorIs(t, err, wiki.ErrExists)
	})
	t.Run("accepts a description of 200 runes", func(t *testing.T) {
		_, err := Add(t.TempDir(), "infra", strings.Repeat("é", 200), registryTime)
		assert.NoError(t, err)
	})
	t.Run("rejects a description of 201 runes", func(t *testing.T) {
		_, err := Add(t.TempDir(), "infra", strings.Repeat("é", 201), registryTime)
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
	t.Run("rejects a bad name", func(t *testing.T) {
		_, err := Add(t.TempDir(), "-infra", "", registryTime)
		assert.ErrorIs(t, err, wiki.ErrInvalid)
	})
}

func TestList(t *testing.T) {
	t.Parallel()
	t.Run("returns empty lists when there is no registry", func(t *testing.T) {
		projects, warnings, err := List(t.TempDir())
		require.NoError(t, err)
		assert.Equal(t, []Project{}, projects)
		assert.Equal(t, []string{}, warnings)
	})
	t.Run("sorts by name", func(t *testing.T) {
		wikiDir := t.TempDir()
		_, err := Add(wikiDir, "beta", "", registryTime)
		require.NoError(t, err)
		_, err = Add(wikiDir, "alpha", "", registryTime)
		require.NoError(t, err)
		projects, _, err := List(wikiDir)
		require.NoError(t, err)
		require.Len(t, projects, 2)
		assert.Equal(t, "alpha", projects[0].Name)
		assert.Equal(t, "beta", projects[1].Name)
	})
	t.Run("skips a directory with no record silently", func(t *testing.T) {
		wikiDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(wikiDir, projectsDirName, "bare"), 0o700))
		projects, warnings, err := List(wikiDir)
		require.NoError(t, err)
		assert.Empty(t, projects)
		assert.Empty(t, warnings)
	})
	t.Run("skips a bad record with a warning", func(t *testing.T) {
		wikiDir := t.TempDir()
		writeRawProject(t, wikiDir, "broken", "version = 1\nname = \"broken\"\ncreated_at = 2026-11-30T12:00:00Z\nextra = 1\n")
		_, err := Add(wikiDir, "good", "", registryTime)
		require.NoError(t, err)
		projects, warnings, err := List(wikiDir)
		require.NoError(t, err)
		require.Len(t, projects, 1)
		assert.Equal(t, "good", projects[0].Name)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "broken")
	})
	t.Run("warns on a record that names another project", func(t *testing.T) {
		wikiDir := t.TempDir()
		writeRawProject(t, wikiDir, "alpha", "version = 1\nname = \"beta\"\ncreated_at = 2026-11-30T12:00:00Z\n")
		projects, warnings, err := List(wikiDir)
		require.NoError(t, err)
		assert.Empty(t, projects)
		assert.Len(t, warnings, 1)
	})
	t.Run("warns on a newer record version", func(t *testing.T) {
		wikiDir := t.TempDir()
		writeRawProject(t, wikiDir, "alpha", "version = 2\nname = \"alpha\"\ncreated_at = 2026-11-30T12:00:00Z\n")
		projects, warnings, err := List(wikiDir)
		require.NoError(t, err)
		assert.Empty(t, projects)
		assert.Len(t, warnings, 1)
	})
}
