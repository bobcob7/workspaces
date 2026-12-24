package cli

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/gh"
	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/bundle"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/store"
)

const contextRepo = "github.com/bobcob7/buff-bear"

// contextApp is a mocked App for ws review context, with an empty review
// store and gh missing.
func contextApp(t *testing.T) *contextEnv {
	t.Helper()
	e := &contextEnv{mockedApp: newMockedApp()}
	e.app.paths = config.NewPaths(t.TempDir())
	e.app.environ = os.Environ()
	e.ghMock = &ghClientMock{
		PRViewFunc: func(context.Context, string, int) (gh.PR, error) { return gh.PR{}, gh.ErrNotInstalled },
		PRContextFunc: func(context.Context, string, int) ([]byte, error) {
			return nil, gh.ErrNotInstalled
		},
	}
	e.app.gh = e.ghMock
	return e
}

// contextEnv is a mockedApp with its gh mock at hand.
type contextEnv struct {
	*mockedApp

	ghMock *ghClientMock
}

type contextOut struct {
	Dir           string `json:"dir"`
	TrustedPath   string `json:"trusted_path"`
	UntrustedPath string `json:"untrusted_path"`
	Trusted       string `json:"trusted"`
	Head          string `json:"head"`
	Forge         string `json:"forge"`
	Bytes         struct {
		Trusted   int `json:"trusted"`
		Untrusted int `json:"untrusted"`
	} `json:"bytes"`
	LeftOut    []string `json:"left_out"`
	Redactions int      `json:"redactions"`
	Warnings   []string `json:"warnings"`
}

func TestApp_reviewContext(t *testing.T) {
	const head = "3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90"
	t.Run("a forge fixture gives both files, the JSON shape and a redaction", func(t *testing.T) {
		e := contextApp(t)
		out := filepath.Join(t.TempDir(), "ctx")
		code := e.app.Run(t.Context(), []string{"--json", "review", "context", "--repo", contextRepo, "--pr", "42", "--out", out, "--forge-json", "testdata/pr_context.json"})
		require.Equal(t, exitOK, code, e.stderr.String())
		var got contextOut
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Equal(t, "ok", got.Forge)
		assert.Equal(t, head, got.Head)
		assert.Equal(t, out, got.Dir)
		assert.Equal(t, filepath.Join(out, "trusted.md"), got.TrustedPath)
		assert.GreaterOrEqual(t, got.Redactions, 1)
		assert.Positive(t, got.Bytes.Untrusted)
		assert.NotNil(t, got.LeftOut)
		assert.NotNil(t, got.Warnings)
		trusted, err := os.ReadFile(got.TrustedPath)
		require.NoError(t, err)
		assert.Equal(t, got.Trusted, string(trusted))
		assert.Contains(t, got.Trusted, "https://github.com/bobcob7/buff-bear/pull/42")
		assert.NotContains(t, got.Trusted, "evil.example")
		untrusted, err := os.ReadFile(got.UntrustedPath)
		require.NoError(t, err)
		text := string(untrusted)
		assert.NotContains(t, text, "ghp_")
		assert.Contains(t, text, "[redacted:github-token]")
		assert.NotContains(t, text, "\n<<<end ws-item 0000000000000000")
		assert.Contains(t, text, "\\<<<end ws-item 0000000000000000")
		assert.Contains(t, text, "Add thing")
		assert.Contains(t, text, "diff unavailable")
		for _, p := range []string{got.TrustedPath, got.UntrustedPath} {
			info, statErr := os.Stat(p)
			require.NoError(t, statErr)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		}
		info, err := os.Stat(out)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	})
	t.Run("gh missing is forge unavailable and exit 0", func(t *testing.T) {
		e := contextApp(t)
		out := t.TempDir()
		code := e.app.Run(t.Context(), []string{"--json", "review", "context", "--repo", contextRepo, "--pr", "42", "--head", head, "--out", out})
		require.Equal(t, exitOK, code, e.stderr.String())
		var got contextOut
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Equal(t, "unavailable", got.Forge)
		assert.Equal(t, head, got.Head)
		assert.NotEmpty(t, got.Warnings)
		assert.Contains(t, got.Trusted, "forge data: unavailable: gh not found")
		assert.FileExists(t, got.UntrustedPath)
	})
	t.Run("a non-github host is unsupported", func(t *testing.T) {
		e := contextApp(t)
		code := e.app.Run(t.Context(), []string{"--json", "review", "context", "--repo", "git.example.com/o/n", "--pr", "1", "--head", head, "--out", t.TempDir()})
		require.Equal(t, exitOK, code, e.stderr.String())
		var got contextOut
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		assert.Equal(t, "unsupported", got.Forge)
		assert.Empty(t, e.ghMock.PRContextCalls())
	})
	t.Run("a gh answer is read through gh", func(t *testing.T) {
		e := contextApp(t)
		raw, readErr := os.ReadFile("testdata/pr_context.json")
		require.NoError(t, readErr)
		e.ghMock.PRContextFunc = func(context.Context, string, int) ([]byte, error) { return raw, nil }
		code := e.app.Run(t.Context(), []string{"--json", "review", "context", "--repo", contextRepo, "--pr", "42", "--out", t.TempDir()})
		require.Equal(t, exitOK, code, e.stderr.String())
		calls := e.ghMock.PRContextCalls()
		require.Len(t, calls, 1)
		assert.Equal(t, contextRepo, calls[0].RepoMoqParam)
		assert.Equal(t, 42, calls[0].Number)
		assert.Contains(t, e.stdout.String(), `"forge":"ok"`)
	})
	t.Run("a too-large answer is unavailable, not fatal", func(t *testing.T) {
		e := contextApp(t)
		e.ghMock.PRContextFunc = func(context.Context, string, int) ([]byte, error) { return nil, gh.ErrTooLarge }
		code := e.app.Run(t.Context(), []string{"--json", "review", "context", "--repo", contextRepo, "--pr", "42", "--head", head, "--out", t.TempDir()})
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Contains(t, e.stdout.String(), `"forge":"unavailable"`)
	})
	t.Run("text mode prints the two paths", func(t *testing.T) {
		e := contextApp(t)
		out := t.TempDir()
		code := e.app.Run(t.Context(), []string{"review", "context", "--repo", contextRepo, "--pr", "42", "--head", head, "--out", out})
		require.Equal(t, exitOK, code, e.stderr.String())
		assert.Equal(t, filepath.Join(out, "trusted.md")+"\n"+filepath.Join(out, "untrusted.md")+"\n", e.stdout.String())
	})
	t.Run("a bad flag is usage", func(t *testing.T) {
		for name, args := range map[string][]string{
			"short head":    {"--repo", contextRepo, "--pr", "1", "--head", "abc123", "--out", t.TempDir()},
			"uppercase":     {"--repo", contextRepo, "--pr", "1", "--head", strings.Repeat("A", 40), "--out", t.TempDir()},
			"injected head": {"--repo", contextRepo, "--pr", "1", "--head", head[:39] + "\n", "--out", t.TempDir()},
			"bad repo":      {"--repo", "nope", "--pr", "1", "--head", head, "--out", t.TempDir()},
			"no pr":         {"--repo", contextRepo, "--head", head, "--out", t.TempDir()},
			"no out":        {"--repo", contextRepo, "--pr", "1", "--head", head},
			"no head":       {"--repo", contextRepo, "--pr", "1", "--out", t.TempDir()},
		} {
			e := contextApp(t)
			assert.Equal(t, exitUsage, e.app.Run(t.Context(), append([]string{"review", "context"}, args...)), name)
		}
	})
	t.Run("the diff comes from the cache", func(t *testing.T) {
		e := contextApp(t)
		dir := t.TempDir()
		runner := git.NewRunner(slog.New(slog.DiscardHandler), "git", os.Environ())
		gitRun := func(args ...string) string {
			out, err := runner.Run(t.Context(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
			require.NoError(t, err)
			return strings.TrimSpace(string(out))
		}
		gitRun("init", "-q", "-b", "main")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"), 0o600))
		gitRun("add", ".")
		gitRun("commit", "-q", "-m", "one")
		gitRun("checkout", "-q", "-b", "feat")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\ntwo-added\n"), 0o600))
		gitRun("commit", "-qam", "two")
		gitRun("mv", "a.txt", "b.txt")
		gitRun("commit", "-qm", "three")
		sha := gitRun("rev-parse", "HEAD")
		e.cache.PathFunc = func(repo.ID) string { return dir }
		code := e.app.Run(t.Context(), []string{"--json", "review", "context", "--repo", contextRepo, "--pr", "42", "--head", sha, "--out", t.TempDir(), "--forge-json", "testdata/pr_context.json"})
		require.Equal(t, exitOK, code, e.stderr.String())
		var got contextOut
		require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
		untrusted, err := os.ReadFile(got.UntrustedPath)
		require.NoError(t, err)
		assert.Contains(t, string(untrusted), "two-added")
		assert.Contains(t, string(untrusted), "rename from a.txt")
		assert.NotContains(t, string(untrusted), "diff unavailable")
	})
	t.Run("a base branch that isn't a plain name never reaches git", func(t *testing.T) {
		e := contextApp(t)
		diff, note := e.app.contextDiff(t.Context(), testID(), "--output=/tmp/x", head)
		assert.Empty(t, diff)
		assert.Equal(t, "diff unavailable: base branch unknown", note)
		_, note = e.app.contextDiff(t.Context(), testID(), "a..b", head)
		assert.Equal(t, "diff unavailable: base branch unknown", note)
		_, note = e.app.contextDiff(t.Context(), testID(), "main", "--output=/tmp/x")
		assert.Equal(t, "diff unavailable: base branch unknown", note)
	})
}

func TestApp_reviewContext_findings(t *testing.T) {
	e := contextApp(t)
	id, err := repo.ParseID(contextRepo)
	require.NoError(t, err)
	st := store.New(e.app.paths.Reviews)
	_, err = st.Submit(t.Context(), id, testCommit, &store.Submission{Profile: "security", Doc: []byte(reviewDoc("security"))})
	require.NoError(t, err)
	_, err = st.Submit(t.Context(), id, testCommit, &store.Submission{Profile: "security", Doc: []byte(reviewDoc("security", `"dropped-context-1"`, `"dropped-context-2"`))})
	require.NoError(t, err)
	require.NoError(t, st.Decide(t.Context(), id, testCommit, func(_ *collect.Result, d store.Decisions) error {
		d["security:dropped-context-2"] = store.Decision{Decision: store.DecisionFix, Done: &store.Done{FixSent: "ws-abc"}}
		return nil
	}))
	e.app.global.json = true
	require.NoError(t, e.app.runReviewContext(t.Context(), &reviewContextOptions{
		repo: contextRepo, pr: 42, head: testCommit, out: t.TempDir(), findings: []string{"security:dropped-context-2"},
	}))
	var got contextOut
	require.NoError(t, json.Unmarshal(e.stdout.Bytes(), &got))
	assert.Contains(t, got.Trusted, "The question is about these findings")
	assert.Contains(t, got.Trusted, "security:dropped-context-2")
	assert.Contains(t, got.Trusted, "decision: fix")
	assert.Contains(t, got.Trusted, "fix sent to ws-abc")
	assert.NotContains(t, got.Trusted, "dropped-context-1", "a superseded finding isn't current")
}

func TestApp_reviewContext_forgeHead(t *testing.T) {
	t.Run("a head from the forge that isn't 40 hex is ignored", func(t *testing.T) {
		raw, err := os.ReadFile("testdata/pr_context.json")
		require.NoError(t, err)
		bad := filepath.Join(t.TempDir(), "bad.json")
		require.NoError(t, os.WriteFile(bad, []byte(strings.ReplaceAll(string(raw), "3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90\"", "not-a-sha\"")), 0o600))
		e := contextApp(t)
		code := e.app.Run(t.Context(), []string{"review", "context", "--repo", contextRepo, "--pr", "1", "--out", t.TempDir(), "--forge-json", bad})
		assert.Equal(t, exitUsage, code)
	})
}

func TestDecodeForge(t *testing.T) {
	id := testID()
	t.Run("a null pull request is an error", func(t *testing.T) {
		_, err := decodeForge([]byte(`{"data":{"repository":{"pullRequest":null}},"errors":[{"message":"nope"}]}`), id, 1)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "nope")
	})
	t.Run("garbage is an error", func(t *testing.T) {
		_, err := decodeForge([]byte(`<html>`), id, 1)
		require.Error(t, err)
	})
	t.Run("maps the items", func(t *testing.T) {
		raw, err := os.ReadFile("testdata/pr_context.json")
		require.NoError(t, err)
		f, err := decodeForge(raw, id, 42)
		require.NoError(t, err)
		require.Len(t, f.Comments, 2)
		assert.Equal(t, "comment", f.Comments[0].Kind)
		assert.Equal(t, "mallory", f.Comments[0].Author)
		assert.Empty(t, f.Comments[1].Author)
		require.Len(t, f.Reviews, 1)
		assert.Equal(t, "review", f.Reviews[0].Kind)
		assert.Equal(t, "APPROVED", f.Reviews[0].Label)
		require.Len(t, f.Threads, 1)
		assert.Equal(t, 10, f.Threads[0].Line)
		assert.Equal(t, "thread-comment", f.Threads[0].Comments[0].Kind)
		require.Len(t, f.Commits, 1)
		assert.Equal(t, "Octo Cat", f.Commits[0].Author)
		assert.Equal(t, "Add thing\n\nBody text", f.Commits[0].Body)
		assert.Equal(t, 2, f.CommentsTotal)
	})
}

func TestWriteContextFiles_order(t *testing.T) {
	// trusted.md is written first, so when it fails untrusted.md never exists.
	for range 30 {
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "trusted.md"), 0o700))
		_, _, err := writeContextFiles(dir, &bundle.Output{Trusted: "t", Untrusted: "u"})
		require.Error(t, err)
		assert.NoFileExists(t, filepath.Join(dir, "untrusted.md"))
	}
}

func TestOpenNoFollow(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o600))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(victim, link))
	_, err := openNoFollow(link, os.O_WRONLY|os.O_TRUNC)
	require.Error(t, err)
	got, err := os.ReadFile(victim)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(got))
	dangling := filepath.Join(dir, "dangling")
	require.NoError(t, os.Symlink(filepath.Join(dir, "created-through-link"), dangling))
	_, err = openNoFollow(dangling, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	require.Error(t, err)
	assert.NoFileExists(t, filepath.Join(dir, "created-through-link"))
}
