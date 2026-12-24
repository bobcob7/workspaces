package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/loop"
)

// resolveApp is a test app whose configured hosts are github.com and a Forgejo
// host.
func resolveApp(t *testing.T) (app *App, stdout, stderr *bytes.Buffer) {
	t.Helper()
	return resolveAppWithHosts(t, []config.Host{
		{Name: "github.com", Kind: config.KindAuto},
		{Name: "git.example.org", Kind: config.KindForgejo},
	})
}

// resolveAppWithHosts is a test app with the given [[hosts]]. Its cache, gh,
// and claude are mocks with no functions, so any call to them panics:
// ws review resolve must not touch the cache, GitHub, or Claude, and reads
// nothing but the URL and the config.
func resolveAppWithHosts(t *testing.T, hosts []config.Host) (app *App, stdout, stderr *bytes.Buffer) {
	t.Helper()
	app, stdout, stderr = newTestApp()
	cfg := testConfig()
	cfg.Hosts = hosts
	app.gh = &ghClientMock{}
	app.claude = &claudeClientMock{}
	app.configs = &configLoaderMock{
		LoadFunc: func(string) (config.Paths, config.Config, error) {
			return testPaths(), cfg, nil
		},
	}
	app.newStores = func(config.Paths, config.Config) stores {
		return stores{
			cache:      &repoCacheMock{},
			workspaces: stubWorkspaces(),
			lifetime:   stubLifetime(),
			loopData:   loop.NewDataStore(testPaths().State),
		}
	}
	return app, stdout, stderr
}

// resolveErrorCode reads the code of the --json error on stderr.
func resolveErrorCode(t *testing.T, stderr *bytes.Buffer) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(stderr.Bytes(), &body), "stderr: %s", stderr.String())
	return body.Error.Code
}

func TestApp_newReviewResolveCmd(t *testing.T) {
	t.Run("prints the canonical URL", func(t *testing.T) {
		app, stdout, _ := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "HTTPS://GitHub.com:443/bobcob7/buff-bear/pull/42/files"})
		require.Equal(t, exitOK, code)
		assert.Equal(t, "https://github.com/bobcob7/buff-bear/pull/42\n", stdout.String())
	})
	t.Run("--json reports the canonical parts, not the raw input", func(t *testing.T) {
		app, stdout, _ := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "--json", "HTTPS://GitHub.com:443/Bobcob7/Buff-Bear/pull/42/files?x=1"})
		require.Equal(t, exitOK, code)
		var got reviewResolveJSON
		require.NoError(t, json.Unmarshal(stdout.Bytes(), &got))
		assert.Equal(t, reviewResolveJSON{
			URL:      "https://github.com/bobcob7/buff-bear/pull/42",
			Host:     "github.com",
			Forge:    "github",
			Repo:     "github.com/bobcob7/buff-bear",
			Number:   42,
			Warnings: []string{},
		}, got)
	})
	t.Run("--json prints the parts and an empty warnings array", func(t *testing.T) {
		app, stdout, _ := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "--json", "https://github.com/bobcob7/buff-bear/pull/42"})
		require.Equal(t, exitOK, code)
		var got reviewResolveJSON
		require.NoError(t, json.Unmarshal(stdout.Bytes(), &got))
		assert.Equal(t, reviewResolveJSON{
			URL:      "https://github.com/bobcob7/buff-bear/pull/42",
			Host:     "github.com",
			Forge:    "github",
			Repo:     "github.com/bobcob7/buff-bear",
			Number:   42,
			Warnings: []string{},
		}, got)
		assert.Contains(t, stdout.String(), `"warnings":[]`)
	})
	t.Run("a Forgejo pull request reports forgejo", func(t *testing.T) {
		app, stdout, _ := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "--json", "https://git.example.org/o/r/pulls/7"})
		require.Equal(t, exitOK, code)
		var got reviewResolveJSON
		require.NoError(t, json.Unmarshal(stdout.Bytes(), &got))
		assert.Equal(t, "forgejo", got.Forge)
		assert.Equal(t, "https://git.example.org/o/r/pulls/7", got.URL)
		assert.Equal(t, "git.example.org", got.Host)
		assert.Equal(t, "git.example.org/o/r", got.Repo)
	})
	t.Run("with no [[hosts]] the default host github.com resolves", func(t *testing.T) {
		app, stdout, _ := resolveAppWithHosts(t, nil)
		code := app.Run(t.Context(), []string{"review", "resolve", "https://github.com/o/r/pull/3"})
		require.Equal(t, exitOK, code)
		assert.Equal(t, "https://github.com/o/r/pull/3\n", stdout.String())
	})
	t.Run("a mixed-case configured host is matched", func(t *testing.T) {
		app, stdout, _ := resolveAppWithHosts(t, []config.Host{{Name: "Git.Example.ORG", Kind: config.KindForgejo}})
		code := app.Run(t.Context(), []string{"review", "resolve", "https://git.example.org/o/r/pulls/7"})
		require.Equal(t, exitOK, code)
		assert.Equal(t, "https://git.example.org/o/r/pulls/7\n", stdout.String())
	})
	t.Run("an unconfigured host is host_not_configured with exit 3", func(t *testing.T) {
		app, stdout, stderr := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "--json", "https://evil.example/o/r/pull/1"})
		assert.Equal(t, exitNotFound, code)
		assert.Empty(t, stdout.String())
		assert.Equal(t, "host_not_configured", resolveErrorCode(t, stderr))
		assert.Contains(t, stderr.String(), "host evil.example isn't configured")
	})
	t.Run("a refused URL is pr_url_invalid with exit 2 and does not repeat it", func(t *testing.T) {
		app, stdout, stderr := resolveApp(t)
		const raw = "https://user:hunter2@github.com/o/r/pull/1"
		code := app.Run(t.Context(), []string{"review", "resolve", "--json", raw})
		assert.Equal(t, exitUsage, code)
		assert.Empty(t, stdout.String())
		assert.Equal(t, "pr_url_invalid", resolveErrorCode(t, stderr))
		assert.NotContains(t, stderr.String(), "hunter2")
	})
	t.Run("without --json a refused URL is an error on stderr", func(t *testing.T) {
		app, _, stderr := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "https://github.com/o/r/pulls/1"})
		assert.Equal(t, exitUsage, code)
		assert.Contains(t, stderr.String(), "ws: not a pull request URL")
	})
	t.Run("takes exactly one argument", func(t *testing.T) {
		app, stdout, _ := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve"})
		assert.Equal(t, exitUsage, code)
		assert.Empty(t, stdout.String())
	})
	t.Run("two arguments are a usage error", func(t *testing.T) {
		app, stdout, stderr := resolveApp(t)
		code := app.Run(t.Context(), []string{"review", "resolve", "https://github.com/o/r/pull/1", "https://github.com/o/r/pull/2"})
		assert.Equal(t, exitUsage, code)
		assert.Empty(t, stdout.String())
		assert.Contains(t, stderr.String(), "exactly 1 pull request URL")
	})
}
