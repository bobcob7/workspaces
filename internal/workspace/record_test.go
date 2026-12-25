package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleRecord is a valid record for workspace id stored at root.
func sampleRecord(root, id string) Workspace {
	return Workspace{
		Version:   formatVersion,
		ID:        id,
		Name:      "Fix Login",
		Path:      filepath.Join(root, id),
		CreatedAt: time.Date(2026, 10, 18, 8, 12, 0, 0, time.UTC),
		Repos: []Repo{{
			ID: "example.test/o/n", Spec: "n@main", Path: "n", Upstream: "https://example.test/o/n.git",
			Ref: "main", RefKind: "branch", Commit: "3f2a9c1e4b",
		}},
	}
}

// writeFile writes content to path, creating its directory.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestReadRecord(t *testing.T) {
	t.Parallel()
	recordIn := func(t *testing.T, content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "fix-login", "workspace.toml")
		writeFile(t, path, content)
		return path
	}
	t.Run("reads what writeRecord wrote", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		ws := sampleRecord("/cfg/workspaces", "fix-login")
		path := filepath.Join(dir, "fix-login", "workspace.toml")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, writeRecord(path, &ws))
		got, err := readRecord(path)
		require.NoError(t, err)
		assert.Equal(t, ws, got)
	})
	t.Run("reads a hidden record", func(t *testing.T) {
		t.Parallel()
		got, err := readRecord(recordIn(t, "version = 2\nid = \"fix-login\"\npath = \"/w/fix-login\"\nhidden = true\n"))
		require.NoError(t, err)
		assert.True(t, got.Hidden)
	})
	t.Run("missing", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(filepath.Join(t.TempDir(), "x", "workspace.toml"))
		assert.ErrorIs(t, err, errNoRecord)
	})
	t.Run("unreadable", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "x", "workspace.toml")
		require.NoError(t, os.MkdirAll(path, 0o750))
		_, err := readRecord(path)
		require.Error(t, err)
		assert.NotErrorIs(t, err, errNoRecord)
	})
	t.Run("bad TOML", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "version = "))
		assert.ErrorContains(t, err, "parsing")
	})
	t.Run("unknown key", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "version = 1\nid = \"fix-login\"\npath = \"/w/fix-login\"\nextra = 1\n"))
		assert.ErrorContains(t, err, "unknown key extra")
	})
	t.Run("a newer version", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "version = 6\nid = \"fix-login\"\npath = \"/w/fix-login\"\n"))
		assert.ErrorContains(t, err, "written by a newer ws (version 6; this ws reads up to 5); upgrade ws")
	})
	t.Run("a newer version with keys this ws doesn't know", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "version = 6\nid = \"fix-login\"\npath = \"/w/fix-login\"\nextra = 1\n"))
		assert.ErrorContains(t, err, "newer ws")
	})
	t.Run("version 4 reads back its environment", func(t *testing.T) {
		t.Parallel()
		ws, err := readRecord(recordIn(t, "version = 4\nid = \"fix-login\"\npath = \"/w/fix-login\"\nenvironment = \"linux-server\"\n"))
		require.NoError(t, err)
		assert.Equal(t, "linux-server", ws.Environment)
	})
	t.Run("no version", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "id = \"fix-login\"\npath = \"/w/fix-login\"\n"))
		assert.ErrorContains(t, err, "unsupported version 0")
	})
	t.Run("id that doesn't match the directory", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "version = 1\nid = \"other\"\npath = \"/w/other\"\n"))
		assert.ErrorContains(t, err, "doesn't match")
	})
	t.Run("a session_dir other than the workspace directory", func(t *testing.T) {
		t.Parallel()
		for _, dir := range []string{"buff-bear", "./", "..", "/w/fix-login"} {
			_, err := readRecord(recordIn(t, "version = 5\nid = \"fix-login\"\npath = \"/w/fix-login\"\nsession_dir = \""+dir+"\"\n[[repos]]\npath = \"buff-bear\"\n"))
			assert.ErrorContains(t, err, "session_dir", dir)
		}
	})
	t.Run("a session_dir without exactly one repo in a subfolder", func(t *testing.T) {
		t.Parallel()
		for name, repos := range map[string]string{
			"no repos":         "",
			"a repo at root":   "[[repos]]\npath = \".\"\n",
			"a repo outside":   "[[repos]]\npath = \"../x\"\n",
			"an absolute repo": "[[repos]]\npath = \"/etc\"\n",
			"two repos":        "[[repos]]\npath = \"api\"\n[[repos]]\npath = \"web\"\n",
		} {
			_, err := readRecord(recordIn(t, "version = 5\nid = \"fix-login\"\npath = \"/w/fix-login\"\nsession_dir = \".\"\n"+repos))
			assert.ErrorContains(t, err, "session_dir", name)
		}
	})
	t.Run("relative path", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(recordIn(t, "version = 1\nid = \"fix-login\"\npath = \"fix-login\"\n"))
		assert.ErrorContains(t, err, "isn't absolute")
	})
}

func TestWriteRecord(t *testing.T) {
	t.Parallel()
	t.Run("leaves only the record", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, writeRecord(filepath.Join(dir, "workspace.toml"), new(sampleRecord("/w", "x"))))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "workspace.toml", entries[0].Name())
	})
	t.Run("a visible workspace is version 1 without hidden", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "workspace.toml")
		ws := sampleRecord("/w", "x")
		ws.Version = 7
		require.NoError(t, writeRecord(path, &ws))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Contains(t, string(data), "version = 1\n")
		assert.NotContains(t, string(data), "hidden")
		assert.Equal(t, 1, ws.Version)
	})
	t.Run("a hidden workspace is version 2", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "x", "workspace.toml")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		ws := sampleRecord("/w", "x")
		ws.Hidden = true
		require.NoError(t, writeRecord(path, &ws))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Contains(t, string(data), "version = 2\n")
		assert.Contains(t, string(data), "hidden = true\n")
		got, err := readRecord(path)
		require.NoError(t, err)
		assert.Equal(t, ws, got)
	})
	t.Run("a workspace with a parent is version 3, hidden or not", func(t *testing.T) {
		t.Parallel()
		for _, hidden := range []bool{false, true} {
			dir := t.TempDir()
			path := filepath.Join(dir, "x", "workspace.toml")
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
			ws := sampleRecord("/w", "x")
			ws.Parent, ws.Hidden = "fix-login-d8efb24f", hidden
			require.NoError(t, writeRecord(path, &ws))
			got, err := readRecord(path)
			require.NoError(t, err)
			assert.Equal(t, parentVersion, got.Version)
			assert.Equal(t, ws, got)
		}
	})
	t.Run("a workspace with an environment is version 4", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "x", "workspace.toml")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		ws := sampleRecord("/w", "x")
		ws.Environment = "linux-server"
		require.NoError(t, writeRecord(path, &ws))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Contains(t, string(data), "version = 4\n")
		assert.Contains(t, string(data), "environment = \"linux-server\"\n")
		got, err := readRecord(path)
		require.NoError(t, err)
		assert.Equal(t, ws, got)
	})
	t.Run("an environment wins over a parent for the version", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "x", "workspace.toml")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		ws := sampleRecord("/w", "x")
		ws.Environment, ws.Parent, ws.Hidden = "linux-server", "fix-login-d8efb24f", true
		require.NoError(t, writeRecord(path, &ws))
		got, err := readRecord(path)
		require.NoError(t, err)
		assert.Equal(t, environmentVersion, got.Version)
	})
	t.Run("missing directory", func(t *testing.T) {
		t.Parallel()
		err := writeRecord(filepath.Join(t.TempDir(), "missing", "workspace.toml"), new(sampleRecord("/w", "x")))
		assert.Error(t, err)
	})
	t.Run("can't replace a directory", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "workspace.toml")
		require.NoError(t, os.MkdirAll(filepath.Join(path, "child"), 0o750))
		assert.Error(t, writeRecord(path, new(sampleRecord("/w", "x"))))
	})
}

func TestWriteTOML(t *testing.T) {
	t.Parallel()
	t.Run("writes the value and leaves only the file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "x")
		require.NoError(t, writeTOML(path, map[string]string{"a": "b"}))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, "a = \"b\"\n", string(data))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Len(t, entries, 1)
	})
	t.Run("an unencodable value leaves nothing", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.Error(t, writeTOML(filepath.Join(dir, "x"), make(chan int)))
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
}

func TestCheckVersion(t *testing.T) {
	t.Parallel()
	t.Run("known", func(t *testing.T) {
		t.Parallel()
		assert.NoError(t, checkVersion(1, 1))
	})
	t.Run("newer", func(t *testing.T) {
		t.Parallel()
		assert.ErrorContains(t, checkVersion(3, 1), "written by a newer ws (version 3; this ws reads up to 1); upgrade ws")
	})
	t.Run("a record with a parent read by a ws from before trees", func(t *testing.T) {
		t.Parallel()
		assert.ErrorContains(t, checkVersion(parentVersion, hiddenVersion), "upgrade ws")
	})
	t.Run("a hidden record read by a ws from before hidden", func(t *testing.T) {
		t.Parallel()
		assert.ErrorContains(t, checkVersion(hiddenVersion, visibleVersion), "upgrade ws")
	})
	t.Run("not a version", func(t *testing.T) {
		t.Parallel()
		assert.ErrorContains(t, checkVersion(0, 1), "unsupported version 0")
	})
}

func repoAt(path string) Repo { return Repo{ID: "example.test/o/" + path, Path: path} }

var sessionCases = []struct {
	name  string
	repos []Repo
	want  string
}{
	{name: "no repos", want: ""},
	{name: "one repo at the root", repos: []Repo{repoAt(".")}, want: ""},
	{name: "one repo in a subdirectory", repos: []Repo{repoAt("buff-bear")}, want: "buff-bear"},
	{name: "a repo path leaving the workspace", repos: []Repo{repoAt("../x")}, want: ""},
	{name: "an absolute repo path", repos: []Repo{repoAt("/etc")}, want: ""},
	{name: "two repos", repos: []Repo{repoAt("api"), repoAt("web")}, want: ""},
}

func TestWorkspace_RootRepo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		repos []Repo
		want  bool
	}{
		{name: "no repos"},
		{name: "one repo at the root", repos: []Repo{repoAt(".")}, want: true},
		{name: "a cleaned root path", repos: []Repo{repoAt("./")}, want: true},
		{name: "one repo in a subdirectory", repos: []Repo{repoAt("api")}},
		{name: "two repos, one at the root", repos: []Repo{repoAt("."), repoAt("web")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ws := Workspace{Path: "/cfg/workspaces/x", Repos: tt.repos}
			assert.Equal(t, tt.want, ws.RootRepo())
		})
	}
	assert.Equal(t, ".", RootRepoPath)
}

func TestWorkspace_LegacySubdir(t *testing.T) {
	t.Parallel()
	for _, tt := range sessionCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ws := Workspace{Path: "/cfg/workspaces/x", Repos: tt.repos}
			assert.Equal(t, tt.want, ws.LegacySubdir())
		})
	}
}

func TestWorkspace_TrustDir(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		repos []Repo
		want  string
	}{
		{name: "a root workspace", repos: []Repo{repoAt(".")}, want: "/cfg/workspaces/x"},
		{name: "a legacy one-repo workspace", repos: []Repo{repoAt("buff-bear")}, want: "/cfg/workspaces/x/buff-bear"},
		{name: "two repos", repos: []Repo{repoAt("api"), repoAt("web")}, want: "/cfg/workspaces/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ws := Workspace{Path: "/cfg/workspaces/x", Repos: tt.repos}
			assert.Equal(t, tt.want, ws.TrustDir())
		})
	}
}

func TestSessionDirectoryLayouts(t *testing.T) {
	t.Parallel()
	const dir = "/cfg/workspaces/x"
	tests := []struct {
		name       string
		sessionDir string
		repos      []Repo
		version    int
		trust      string
		legacy     string
		oneRepo    string
	}{
		{name: "one repo at the root", repos: []Repo{repoAt(".")}, version: visibleVersion, trust: dir},
		{name: "one repo in a subfolder without session_dir", repos: []Repo{repoAt("x")}, version: visibleVersion, trust: dir + "/x", legacy: "x"},
		{name: "one repo in a subfolder with session_dir", sessionDir: ".", repos: []Repo{repoAt("x")}, version: layoutVersion, trust: dir, oneRepo: dir + "/x"},
		{name: "no repo", version: visibleVersion, trust: dir},
		{name: "several repos", repos: []Repo{repoAt("api"), repoAt("web")}, version: visibleVersion, trust: dir},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ws := sampleRecord("/cfg/workspaces", "x")
			ws.SessionDir, ws.Repos = tt.sessionDir, tt.repos
			path := filepath.Join(t.TempDir(), "x", "workspace.toml")
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
			require.NoError(t, writeRecord(path, &ws))
			got, err := readRecord(path)
			require.NoError(t, err)
			assert.Equal(t, ws, got)
			assert.Equal(t, tt.version, got.Version)
			assert.Equal(t, tt.trust, got.TrustDir())
			assert.Equal(t, tt.legacy, got.LegacySubdir())
			assert.Equal(t, tt.oneRepo, got.OneRepoDir())
		})
	}
}

func TestWriteRecord_sessionDirOutranksOtherVersions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x", "workspace.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	ws := sampleRecord("/w", "x")
	ws.SessionDir, ws.Environment, ws.Parent, ws.Hidden = ".", "linux-server", "fix-login-d8efb24f", true
	require.NoError(t, writeRecord(path, &ws))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "version = 5\n")
	assert.Contains(t, string(data), "session_dir = \".\"\n")
	got, err := readRecord(path)
	require.NoError(t, err)
	assert.Equal(t, ws, got)
}

// Records as ws wrote them before session_dir existed.
func TestRecord_oldVersionsAreUnchanged(t *testing.T) {
	t.Parallel()
	const head = "id = \"x\"\nname = \"Fix Login\"\npath = \"/w/x\"\ncreated_at = 2026-10-18T08:12:00Z\n"
	repoIn := func(path string) string {
		return "\n[[repos]]\n  id = \"example.test/o/n\"\n  spec = \"n\"\n  path = \"" + path + "\"\n  upstream = \"https://example.test/o/n.git\"\n  ref = \"main\"\n  ref_kind = \"branch\"\n  commit = \"3f2a9c1e4b\"\n"
	}
	for name, fixture := range map[string]string{
		"version 1":      "version = 1\n" + head + repoIn("."),
		"version 2":      "version = 2\n" + head + "hidden = true\n" + repoIn("."),
		"version 3":      "version = 3\n" + head + "parent = \"p-1f0c33d8\"\n" + repoIn("n"),
		"version 4":      "version = 4\n" + head + "environment = \"linux-server\"\n" + repoIn("n"),
		"0028 version 1": "version = 1\n" + head + repoIn("n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "x", "workspace.toml")
			writeFile(t, path, fixture)
			ws, err := readRecord(path)
			require.NoError(t, err)
			assert.Empty(t, ws.SessionDir)
			assert.Empty(t, ws.OneRepoDir())
			require.NoError(t, writeRecord(path, &ws))
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, fixture, string(data))
		})
	}
}
