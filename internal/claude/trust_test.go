package claude

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// trustFixture is a Claude Code config directory with a resolved workspace
// root trusted in its .claude.json, and a Client using it.
type trustFixture struct {
	client *Client
	config string
	root   string
}

var errTrustTest = errors.New("test")

func newTrustFixture(t *testing.T, rootTrusted bool) *trustFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root := filepath.Join(base, "workspaces")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "x", "api"), 0o750))
	configDir := filepath.Join(base, "claude")
	require.NoError(t, os.MkdirAll(configDir, 0o700))
	f := &trustFixture{client: New(discardLogger(), "claude", []string{"CLAUDE_CONFIG_DIR=" + configDir}), config: filepath.Join(configDir, ".claude.json"), root: root}
	f.write(t, map[string]any{
		"numStartups":  12,
		"oauthAccount": map[string]any{"emailAddress": "a&b@example.test"},
		"projects": map[string]any{
			root:     map[string]any{"hasTrustDialogAccepted": rootTrusted, "allowedTools": []any{}},
			"/other": map[string]any{"hasTrustDialogAccepted": true, "lastCost": 0.25},
		},
	})
	return f
}

func (f *trustFixture) write(t *testing.T, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(f.config, data, 0o600))
}

func (f *trustFixture) read(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(f.config)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(data, &got))
	return got
}

func (f *trustFixture) project(t *testing.T, dir string) map[string]any {
	t.Helper()
	projects, ok := f.read(t)["projects"].(map[string]any)
	require.True(t, ok)
	project, _ := projects[dir].(map[string]any)
	return project
}

// noRecord is a Trust record callback that keeps nothing.
func noRecord(string, bool) error { return nil }

func TestConfigFile(t *testing.T) {
	t.Parallel()
	t.Run("CLAUDE_CONFIG_DIR wins", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/c/.claude.json", configFile([]string{"HOME=/h", "CLAUDE_CONFIG_DIR=/c"}))
	})
	t.Run("else the home directory", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/h/.claude.json", configFile([]string{"HOME=/h", "CLAUDE_CONFIG_DIR="}))
	})
	t.Run("else none", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, configFile(nil))
	})
}

func TestClient_Trust(t *testing.T) {
	t.Parallel()
	t.Run("trusts a directory below a trusted root", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		assert.Equal(t, map[string]any{"hasTrustDialogAccepted": true}, f.project(t, dir))
	})
	t.Run("keeps every other key as it was", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		before := f.read(t)
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		after := f.read(t)
		projects, ok := after["projects"].(map[string]any)
		require.True(t, ok)
		delete(projects, dir)
		assert.Equal(t, before, after)
	})
	t.Run("doesn't escape HTML in values it rewrites", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		root, err := json.Marshal(f.root)
		require.NoError(t, err)
		config := `{"oauthAccount":{"emailAddress":"a&b@example.test"},"projects":{` + string(root) + `:{"hasTrustDialogAccepted":true}}}`
		require.NoError(t, os.WriteFile(f.config, []byte(config), 0o600))
		require.NoError(t, f.client.Trust(t.Context(), filepath.Join(f.root, "x", "api"), f.root, noRecord))
		data, err := os.ReadFile(f.config)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"a&b@example.test"`)
	})
	t.Run("keeps an existing entry's keys", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		f.write(t, map[string]any{"projects": map[string]any{
			f.root: map[string]any{"hasTrustDialogAccepted": true},
			dir:    map[string]any{"hasTrustDialogAccepted": false, "lastCost": 1.5},
		}})
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		assert.Equal(t, map[string]any{"hasTrustDialogAccepted": true, "lastCost": 1.5}, f.project(t, dir))
	})
	t.Run("keys both directories with symlinks resolved", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		link := filepath.Join(filepath.Dir(f.root), "link")
		require.NoError(t, os.Symlink(f.root, link))
		require.NoError(t, f.client.Trust(t.Context(), filepath.Join(link, "x", "api"), link, noRecord))
		assert.Equal(t, true, f.project(t, filepath.Join(f.root, "x", "api"))["hasTrustDialogAccepted"])
	})
	t.Run("accepts a directory and a root spelled through different links", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		link := filepath.Join(filepath.Dir(f.root), "link")
		require.NoError(t, os.Symlink(f.root, link))
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), filepath.Join(link, "x", "api"), f.root, noRecord))
		assert.Equal(t, true, f.project(t, dir)["hasTrustDialogAccepted"])
		require.NoError(t, f.client.Untrust(dir, true))
		require.NoError(t, f.client.Trust(t.Context(), dir, link, noRecord))
		assert.Equal(t, true, f.project(t, dir)["hasTrustDialogAccepted"])
	})
	t.Run("keeps the file's permissions", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, f.client.Trust(t.Context(), filepath.Join(f.root, "x", "api"), f.root, noRecord))
		info, err := os.Stat(f.config)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})
	t.Run("writes the trust when the root's entry is false", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, false)
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		assert.Equal(t, map[string]any{"hasTrustDialogAccepted": true}, f.project(t, dir))
		assert.Equal(t, false, f.project(t, f.root)["hasTrustDialogAccepted"], "the root stays as it was")
	})
	t.Run("writes the trust with no entry for the root", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, false)
		f.write(t, map[string]any{"numStartups": 1})
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		assert.Equal(t, map[string]any{"hasTrustDialogAccepted": true}, f.project(t, dir))
		assert.Nil(t, f.project(t, f.root))
	})
	t.Run("writes nothing when the directory is already trusted", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		old := time.Now().Add(-time.Hour)
		require.NoError(t, os.Chtimes(f.config, old, old))
		dir := filepath.Join(f.root, "x", "api")
		f.write(t, map[string]any{"projects": map[string]any{dir: map[string]any{"hasTrustDialogAccepted": true}}})
		require.NoError(t, os.Chtimes(f.config, old, old))
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		info, err := os.Stat(f.config)
		require.NoError(t, err)
		assert.WithinDuration(t, old, info.ModTime(), time.Second)
	})
	for name, content := range map[string]string{
		"isn't JSON":             "{",
		"is null":                "null",
		"is an array":            "[]",
		"is a string":            `"x"`,
		"is empty":               "",
		"has a list of projects": `{"projects":[]}`,
	} {
		t.Run("leaves a config that "+name+" as it was", func(t *testing.T) {
			t.Parallel()
			f := newTrustFixture(t, true)
			require.NoError(t, os.WriteFile(f.config, []byte(content), 0o600))
			dir := filepath.Join(f.root, "x", "api")
			require.Error(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
			data, err := os.ReadFile(f.config)
			require.NoError(t, err)
			assert.Equal(t, content, string(data))
			_, err = f.client.Trusted(dir)
			assert.Error(t, err)
		})
	}
	t.Run("fails on a config that is a directory", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.Remove(f.config))
		require.NoError(t, os.Mkdir(f.config, 0o700))
		require.Error(t, f.client.Trust(t.Context(), filepath.Join(f.root, "x", "api"), f.root, noRecord))
		entries, err := os.ReadDir(f.config)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
	t.Run("creates a missing config with mode 0600", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.Remove(f.config))
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		info, err := os.Stat(f.config)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		assert.Equal(t, true, f.project(t, dir)["hasTrustDialogAccepted"])
	})
	t.Run("doesn't replace a dangling symlinked config", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.Remove(f.config))
		require.NoError(t, os.Symlink(filepath.Join(f.root, "gone", "claude.json"), f.config))
		require.Error(t, f.client.Trust(t.Context(), filepath.Join(f.root, "x", "api"), f.root, noRecord))
		info, err := os.Lstat(f.config)
		require.NoError(t, err)
		assert.Equal(t, os.ModeSymlink, info.Mode()&os.ModeSymlink)
	})
	t.Run("releases Claude Code's lock", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, f.client.Trust(t.Context(), filepath.Join(f.root, "x", "api"), f.root, noRecord))
		assert.NoDirExists(t, f.config+".lock")
	})
}

func TestClient_Trust_record(t *testing.T) {
	t.Parallel()
	t.Run("records a new entry before writing it", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		var gotDir string
		var gotCreated bool
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, func(d string, created bool) error {
			gotDir, gotCreated = d, created
			assert.Nil(t, f.project(t, dir), "not written yet")
			return nil
		}))
		assert.Equal(t, dir, gotDir)
		assert.True(t, gotCreated)
	})
	t.Run("turns a false entry true, recorded as not created", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		f.write(t, map[string]any{"projects": map[string]any{dir: map[string]any{"hasTrustDialogAccepted": false}}})
		created := true
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, func(_ string, c bool) error { created = c; return nil }))
		assert.False(t, created)
		assert.Equal(t, true, f.project(t, dir)["hasTrustDialogAccepted"])
	})
	t.Run("records an existing untrusted entry as not created", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		f.write(t, map[string]any{"projects": map[string]any{f.root: map[string]any{"hasTrustDialogAccepted": true}, dir: map[string]any{"lastCost": 1}}})
		created := true
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, func(_ string, c bool) error { created = c; return nil }))
		assert.False(t, created)
	})
	t.Run("doesn't record a directory already trusted", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		called := false
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, func(string, bool) error { called = true; return nil }))
		assert.False(t, called)
	})
	t.Run("writes nothing when recording fails", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		before, err := os.ReadFile(f.config)
		require.NoError(t, err)
		require.ErrorIs(t, f.client.Trust(t.Context(), dir, f.root, func(string, bool) error { return errTrustTest }), errTrustTest)
		after, err := os.ReadFile(f.config)
		require.NoError(t, err)
		assert.Equal(t, before, after)
	})
	t.Run("follows a symlinked config file", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		target := filepath.Join(filepath.Dir(f.root), "dotfiles", "claude.json")
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o700))
		require.NoError(t, os.Rename(f.config, target))
		require.NoError(t, os.Symlink(target, f.config))
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		info, err := os.Lstat(f.config)
		require.NoError(t, err)
		assert.Equal(t, os.ModeSymlink, info.Mode()&os.ModeSymlink, "the link stays a link")
		assert.Equal(t, true, f.project(t, dir)["hasTrustDialogAccepted"])
		entries, err := os.ReadDir(filepath.Dir(f.config))
		require.NoError(t, err)
		assert.Len(t, entries, 1, "no temp file left next to the link")
	})
}

func TestClient_Untrust(t *testing.T) {
	t.Parallel()
	t.Run("gives back the same JSON after Trust", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, false)
		before := f.read(t)
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		require.NoError(t, f.client.Untrust(dir, true))
		assert.Equal(t, before, f.read(t))
	})
	t.Run("removes an entry ws created, with what Claude Code added to it", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		cfg := f.read(t)
		projects, ok := cfg["projects"].(map[string]any)
		require.True(t, ok)
		entry, ok := projects[dir].(map[string]any)
		require.True(t, ok)
		entry["lastCost"] = 0.5
		f.write(t, cfg)
		require.NoError(t, f.client.Untrust(dir, true))
		assert.Nil(t, f.project(t, dir))
		assert.NotNil(t, f.project(t, "/other"), "other entries stay")
	})
	t.Run("removes only the trust key from an entry that was there", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		f.write(t, map[string]any{"projects": map[string]any{f.root: map[string]any{"hasTrustDialogAccepted": true}, dir: map[string]any{"lastCost": 1}}})
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		require.NoError(t, f.client.Untrust(dir, false))
		assert.Equal(t, map[string]any{"lastCost": float64(1)}, f.project(t, dir))
	})
	t.Run("an entry already gone is fine", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		before, err := os.ReadFile(f.config)
		require.NoError(t, err)
		require.NoError(t, f.client.Untrust(filepath.Join(f.root, "gone"), true))
		after, err := os.ReadFile(f.config)
		require.NoError(t, err)
		assert.Equal(t, before, after)
	})
	t.Run("a missing config is fine", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.Remove(f.config))
		assert.NoError(t, f.client.Untrust(filepath.Join(f.root, "x", "api"), true))
	})
	t.Run("fails on a config that isn't JSON", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.WriteFile(f.config, []byte("{"), 0o600))
		assert.Error(t, f.client.Untrust(filepath.Join(f.root, "x", "api"), true))
	})
}

func TestClient_Trust_refuses(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, f *trustFixture) string{
		"the root":                  func(_ *testing.T, f *trustFixture) string { return f.root },
		"the folder above the root": func(_ *testing.T, f *trustFixture) string { return filepath.Dir(f.root) },
		"a path that climbs out of the root": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			require.NoError(t, os.MkdirAll(filepath.Join(filepath.Dir(f.root), "x"), 0o700))
			return f.root + "/../x"
		},
		"a symlink out of the root": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			link := filepath.Join(f.root, "out")
			require.NoError(t, os.Symlink(t.TempDir(), link))
			return link
		},
		"a sibling sharing the root's prefix": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			require.NoError(t, os.MkdirAll(f.root+"-x", 0o700))
			return f.root + "-x"
		},
		"a relative path": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			wd, err := os.Getwd()
			require.NoError(t, err)
			rel, err := filepath.Rel(wd, filepath.Join(f.root, "x", "api"))
			require.NoError(t, err)
			return rel
		},
		"a directory that doesn't exist": func(_ *testing.T, f *trustFixture) string { return filepath.Join(f.root, "gone") },
		"a link to a sibling workspace": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			return linkDir(t, filepath.Join(f.root, "y"), filepath.Join(f.root, "x", "repo"))
		},
		"a link to a folder inside a sibling workspace": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			return linkDir(t, filepath.Join(f.root, "y", "evil"), filepath.Join(f.root, "x", "repo"))
		},
		"a link to a folder inside its own workspace": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			return linkDir(t, filepath.Join(f.root, "x", "api", "deep"), filepath.Join(f.root, "x", "repo"))
		},
		"a link into the trash": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			return linkDir(t, filepath.Join(f.root, ".trash"), filepath.Join(f.root, "x", "repo"))
		},
		"a workspace directory that is a link to a sibling": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			require.NoError(t, os.MkdirAll(filepath.Join(f.root, "y", "repo"), 0o700))
			require.NoError(t, os.Symlink(filepath.Join(f.root, "y"), filepath.Join(f.root, "z")))
			return filepath.Join(f.root, "z", "repo")
		},
		"a repo below a workspace directory that links to the root": func(t *testing.T, f *trustFixture) string {
			t.Helper()
			require.NoError(t, os.MkdirAll(filepath.Join(f.root, "y"), 0o700))
			require.NoError(t, os.Symlink(f.root, filepath.Join(f.root, "z")))
			return filepath.Join(f.root, "z", "y")
		},
	}
	for name, dir := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTrustFixture(t, true)
			path := dir(t, f)
			before, err := os.ReadFile(f.config)
			require.NoError(t, err)
			called := false
			err = f.client.Trust(t.Context(), path, f.root, func(string, bool) error { called = true; return nil })
			require.ErrorIs(t, err, ErrNotWorkspace)
			assert.False(t, called)
			after, err := os.ReadFile(f.config)
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})
	}
	t.Run("a relative path below a relative root", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		wd, err := os.Getwd()
		require.NoError(t, err)
		root, err := filepath.Rel(wd, f.root)
		require.NoError(t, err)
		require.ErrorIs(t, f.client.Trust(t.Context(), filepath.Join(root, "x", "api"), root, noRecord), ErrNotWorkspace)
		assert.Nil(t, f.project(t, filepath.Join(f.root, "x", "api")))
	})
}

// linkDir makes target, and link a symlink to it, and returns link.
func linkDir(t *testing.T, target, link string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(target, 0o700))
	require.NoError(t, os.Symlink(target, link))
	return link
}

func TestClient_Trusted(t *testing.T) {
	t.Parallel()
	t.Run("true only for the directory's own entry", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		dir := filepath.Join(f.root, "x", "api")
		got, err := f.client.Trusted(dir)
		require.NoError(t, err)
		assert.False(t, got, "a trusted folder above doesn't count")
		require.NoError(t, f.client.Trust(t.Context(), dir, f.root, noRecord))
		got, err = f.client.Trusted(dir)
		require.NoError(t, err)
		assert.True(t, got)
	})
	t.Run("resolves symlinks", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		link := filepath.Join(filepath.Dir(f.root), "link")
		require.NoError(t, os.Symlink(f.root, link))
		got, err := f.client.Trusted(link)
		require.NoError(t, err)
		assert.True(t, got)
	})
	t.Run("false without a config", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.Remove(f.config))
		got, err := f.client.Trusted(f.root)
		require.NoError(t, err)
		assert.False(t, got)
	})
	t.Run("doesn't wait for the lock", func(t *testing.T) {
		t.Parallel()
		f := newTrustFixture(t, true)
		require.NoError(t, os.Mkdir(f.config+".lock", 0o700))
		got, err := f.client.Trusted(f.root)
		require.NoError(t, err)
		assert.True(t, got)
	})
}

func TestLockConfig(t *testing.T) {
	t.Parallel()
	t.Run("waits for the holder to let go", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), ".claude.json")
		require.NoError(t, os.Mkdir(path+".lock", 0o700))
		go func() {
			time.Sleep(100 * time.Millisecond)
			_ = os.Remove(path + ".lock")
		}()
		start := time.Now()
		unlock, err := lockConfig(t.Context(), path)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, time.Since(start), 100*time.Millisecond)
		assert.DirExists(t, path+".lock")
		unlock()
		assert.NoDirExists(t, path+".lock")
	})
	t.Run("takes over a stale lock, leaving nothing behind", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, ".claude.json")
		require.NoError(t, os.Mkdir(path+".lock", 0o700))
		old := time.Now().Add(-time.Minute)
		require.NoError(t, os.Chtimes(path+".lock", old, old))
		unlock, err := lockConfig(t.Context(), path)
		require.NoError(t, err)
		unlock()
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
	t.Run("gives up when ctx ends", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), ".claude.json")
		require.NoError(t, os.Mkdir(path+".lock", 0o700))
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		_, err := lockConfig(ctx, path)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	})
}
