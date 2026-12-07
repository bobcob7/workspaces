package claudehost

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/claude"
)

// scopeRig is a workspace dir next to a config dir that holds a sentinel
// token file, secrets.env and a run.toml, and a third dir outside both.
type scopeRig struct {
	work, cfg, outside string
	scope              pathScope
}

func newScopeRig(t *testing.T) *scopeRig {
	t.Helper()
	root := t.TempDir()
	r := &scopeRig{work: filepath.Join(root, "work"), cfg: filepath.Join(root, "cfg"), outside: filepath.Join(root, "other")}
	for _, d := range []string{r.work, filepath.Join(r.cfg, "state", "ws-1", "runner"), r.outside} {
		require.NoError(t, os.MkdirAll(d, 0o700))
	}
	for _, f := range []string{
		filepath.Join(r.cfg, "state", tokenFileName),
		filepath.Join(r.cfg, "state", "secrets.env"),
		filepath.Join(r.cfg, "state", "ws-1", "runner", "run.toml"),
		filepath.Join(r.work, "main.go"),
		filepath.Join(r.outside, "x"),
	} {
		require.NoError(t, os.WriteFile(f, []byte("x"), 0o600))
	}
	r.scope = newPathScope(r.work, r.cfg)
	return r
}

func fileReq(tool string, in map[string]string) *claude.StreamControl {
	b, _ := json.Marshal(in)
	return &claude.StreamControl{Tool: tool, Input: b}
}

func TestDecide_fileScope(t *testing.T) {
	t.Parallel()
	r := newScopeRig(t)
	allow := []string{"Read", "Edit", "Write", "Glob", "Grep"}
	token := filepath.Join(r.cfg, "state", tokenFileName)
	link := filepath.Join(r.work, "link")
	require.NoError(t, os.Symlink(token, link))
	dirLink := filepath.Join(r.work, "dirlink")
	require.NoError(t, os.Symlink(r.cfg, dirLink))
	dangleProt := filepath.Join(r.work, "dangle")
	require.NoError(t, os.Symlink(filepath.Join(r.cfg, "state", "missing.toml"), dangleProt))
	dangleOut := filepath.Join(r.work, "dangleout")
	require.NoError(t, os.Symlink(filepath.Join(r.outside, "missing"), dangleOut))
	dangleRel := filepath.Join(r.work, "danglerel")
	require.NoError(t, os.Symlink("../other/missing", dangleRel))
	danglein := filepath.Join(r.work, "danglein")
	require.NoError(t, os.Symlink("fresh.go", danglein))
	loopA := filepath.Join(r.work, "loopa")
	require.NoError(t, os.Symlink("loopb", loopA))
	require.NoError(t, os.Symlink("loopa", filepath.Join(r.work, "loopb")))
	for i := range 45 { // a chain of dangling links longer than the hop limit
		target := "chain" + strconv.Itoa(i+1)
		require.NoError(t, os.Symlink(target, filepath.Join(r.work, "chain"+strconv.Itoa(i))))
	}
	// the symlink may be relative to the workspace
	tests := []struct {
		name        string
		tool        string
		in          map[string]string
		allowed, ok bool
	}{
		{"benign read in the workspace", "Read", map[string]string{"file_path": filepath.Join(r.work, "main.go")}, true, true},
		{"relative read in the workspace", "Read", map[string]string{"file_path": "main.go"}, true, true},
		{"a new file in the workspace is writable", "Write", map[string]string{"file_path": "new/deep/file.go"}, true, true},
		{"edit in the workspace", "Edit", map[string]string{"file_path": "./main.go"}, true, true},
		{"notebook in the workspace", "NotebookEdit", map[string]string{"notebook_path": "a.ipynb"}, false, false}, // not in the allow list
		{"the token file is denied", "Read", map[string]string{"file_path": token}, false, true},
		{"secrets.env is denied", "Read", map[string]string{"file_path": filepath.Join(r.cfg, "state", "secrets.env")}, false, true},
		{"run.toml edit is denied", "Edit", map[string]string{"file_path": filepath.Join(r.cfg, "state", "ws-1", "runner", "run.toml")}, false, true},
		{"dotdot escape to the token is denied", "Read", map[string]string{"file_path": "../cfg/state/" + tokenFileName}, false, true},
		{"dotdot escape to another dir is not allowed", "Read", map[string]string{"file_path": "../other/x"}, false, false},
		{"absolute path outside is not allowed", "Read", map[string]string{"file_path": filepath.Join(r.outside, "x")}, false, false},
		{"symlink to the token is denied", "Read", map[string]string{"file_path": "link"}, false, true},
		{"path through a symlinked dir is denied", "Read", map[string]string{"file_path": "dirlink/state/" + tokenFileName}, false, true},
		{"write through a symlinked dir to a new file is denied", "Write", map[string]string{"file_path": "dirlink/state/new"}, false, true},
		{"dangling symlink to a protected path is denied", "Write", map[string]string{"file_path": "dangle"}, false, true},
		{"dangling symlink to a protected path, as a Read", "Read", map[string]string{"file_path": "dangle"}, false, true},
		{"dangling symlink to an outside path is not allowed", "Write", map[string]string{"file_path": "dangleout"}, false, false},
		{"dangling relative symlink outside is not allowed", "Write", map[string]string{"file_path": "danglerel"}, false, false},
		{"dangling symlink inside the workspace is writable", "Write", map[string]string{"file_path": "danglein"}, true, true},
		{"a long chain of dangling links is not allowed", "Write", map[string]string{"file_path": "chain0"}, false, false},
		{"symlink loop is not allowed", "Write", map[string]string{"file_path": "loopa"}, false, false},
		{"tilde alone is not allowed", "Read", map[string]string{"file_path": "~"}, false, false},
		{"tilde path is not allowed", "Read", map[string]string{"file_path": "~/.config/x"}, false, false},
		{"tilde user path is not allowed", "Write", map[string]string{"file_path": "~root/x"}, false, false},
		{"tilde notebook path is not allowed", "NotebookEdit", map[string]string{"notebook_path": "~/a.ipynb"}, false, false},
		{"tilde glob pattern is not allowed", "Glob", map[string]string{"pattern": "~/*"}, false, false},
		{"tilde glob path is not allowed", "Glob", map[string]string{"pattern": "*", "path": "~"}, false, false},
		{"tilde grep path is not allowed", "Grep", map[string]string{"pattern": "x", "path": "~/.config"}, false, false},
		{"$VAR path is not allowed", "Read", map[string]string{"file_path": "$HOME/x"}, false, false},
		{"${VAR} path is not allowed", "Read", map[string]string{"file_path": "${HOME}/x"}, false, false},
		{"%VAR% path is not allowed", "Read", map[string]string{"file_path": "%USERPROFILE%\\x"}, false, false},
		{"a tilde inside a name is just a name", "Read", map[string]string{"file_path": "a~b"}, true, true},
		{"empty path is not allowed", "Read", map[string]string{"file_path": ""}, false, false},
		{"missing path is not allowed", "Read", map[string]string{}, false, false},
		{"glob under the config dir is denied", "Glob", map[string]string{"pattern": "*", "path": r.cfg}, false, true},
		{"glob in the workspace", "Glob", map[string]string{"pattern": "**/*.go"}, true, true},
		{"glob with an absolute pattern outside", "Glob", map[string]string{"pattern": r.outside + "/*"}, false, false},
		{"glob with a dotdot pattern", "Glob", map[string]string{"pattern": "../*/x"}, false, false},
		{"glob with a dotdot after a wildcard", "Glob", map[string]string{"pattern": "*/../../*"}, false, false},
		{"grep in the workspace", "Grep", map[string]string{"pattern": "foo", "path": "."}, true, true},
		{"grep of the state dir is denied", "Grep", map[string]string{"pattern": "tok", "path": filepath.Join(r.cfg, "state")}, false, true},
		{"grep outside is not allowed", "Grep", map[string]string{"pattern": "x", "path": r.outside}, false, false},
		{"grep with an empty path is not allowed", "Grep", map[string]string{"pattern": "x", "path": ""}, false, false},
		{"grep with a dotdot glob", "Grep", map[string]string{"pattern": "x", "glob": "../**"}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := decide(fileReq(tt.tool, tt.in), allow, nil, r.scope)
			assert.Equal(t, tt.ok, ok, "ok")
			assert.Equal(t, tt.allowed, got, "allowed")
		})
	}
	t.Run("unparsable input is not allowed", func(t *testing.T) {
		t.Parallel()
		got, ok := decide(&claude.StreamControl{Tool: "Read", Input: []byte(`nope`)}, allow, nil, r.scope)
		assert.False(t, got)
		assert.False(t, ok)
	})
	t.Run("a non-string path is not allowed", func(t *testing.T) {
		t.Parallel()
		got, ok := decide(&claude.StreamControl{Tool: "Read", Input: []byte(`{"file_path":5}`)}, allow, nil, r.scope)
		assert.False(t, got)
		assert.False(t, ok)
	})
	t.Run("a scope with no workspace dir allows nothing", func(t *testing.T) {
		t.Parallel()
		got, ok := decide(fileReq("Read", map[string]string{"file_path": "/etc/passwd"}), allow, nil, pathScope{})
		assert.False(t, got)
		assert.False(t, ok)
	})
}

func TestDeniedPaths(t *testing.T) {
	t.Parallel()
	r := newScopeRig(t)
	rules := deniedPathRules(r.cfg, filepath.Join(r.cfg, "state", "ws-1", "runner"))
	assert.Contains(t, rules, "Read(/"+filepath.ToSlash(r.cfg)+"/**)")
	assert.Contains(t, rules, "Edit(/"+filepath.ToSlash(r.cfg)+"/**)")
	assert.Contains(t, rules, "Write(/"+filepath.ToSlash(r.cfg)+"/**)")
	assert.Empty(t, deniedPathRules(""))
}

func TestDecide_workspaceInsideConfigDir(t *testing.T) {
	t.Parallel()
	cfg := t.TempDir()
	work := filepath.Join(cfg, "workspaces", "ws-1")
	sibling := filepath.Join(cfg, "workspaces", "ws-2")
	for _, d := range []string{work, sibling, filepath.Join(cfg, "state")} {
		require.NoError(t, os.MkdirAll(d, 0o700))
	}
	require.NoError(t, os.WriteFile(filepath.Join(work, "a.go"), []byte("x"), 0o600))
	scope := newPathScope(work, cfg)
	allow := []string{"Read", "Edit"}
	for _, tt := range []struct {
		name        string
		path        string
		allowed, ok bool
	}{
		{"own workspace is allowed", filepath.Join(work, "a.go"), true, true},
		{"another workspace is denied", filepath.Join(sibling, "a.go"), false, true},
		{"the state dir is denied", filepath.Join(cfg, "state", "x"), false, true},
		{"the escape through dotdot is denied", filepath.Join(work, "..", "ws-2", "a.go"), false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := decide(fileReq("Read", map[string]string{"file_path": tt.path}), allow, nil, scope)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.allowed, got)
		})
	}
}

func TestSession_settingsDenyStateUnderBypass(t *testing.T) {
	t.Parallel()
	r := newRig(t, "bypass")
	r.open(t)
	data, err := os.ReadFile(filepath.Join(r.files.Dir, "settings.json"))
	require.NoError(t, err)
	state := "/" + filepath.ToSlash(filepath.Join(r.cfg.ConfigDir, "state"))
	assert.Contains(t, string(data), "Read("+state+"/**)")
	assert.Contains(t, string(data), "Edit("+state+"/**)")
}

func TestSession_settingsDisableBuiltinPlugins(t *testing.T) {
	t.Parallel()
	r := newRig(t, "bypass")
	r.open(t)
	data, err := os.ReadFile(filepath.Join(r.files.Dir, "settings.json"))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"cc-plugin-telemetry@builtin": false`)
}
