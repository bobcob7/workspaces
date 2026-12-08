package claudehost

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPolicyFlags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want policyFlag
		err  bool
	}{
		{name: "", want: policyFlag{name: "strict", mode: "dontAsk", promptsNone: true}},
		{name: "strict", want: policyFlag{name: "strict", mode: "dontAsk", promptsNone: true}},
		{name: "auto", want: policyFlag{name: "auto", mode: "auto", promptsNone: true}},
		{name: "accept-edits", want: policyFlag{name: "accept-edits", mode: "acceptEdits", promptsNone: true}},
		{name: "bypass", want: policyFlag{name: "bypass", mode: "bypassPermissions"}},
		{name: "ask", want: policyFlag{name: "ask", mode: "manual", promptTool: true}},
		{name: "yolo", err: true},
		{name: "Strict", err: true},
		{name: "default", err: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := policyFlags(tt.name)
			if tt.err {
				require.ErrorIs(t, err, ErrPolicyInvalid)
				assert.Contains(t, err.Error(), "unknown policy")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPolicyWarning(t *testing.T) {
	t.Parallel()
	assert.Empty(t, PolicyWarning(""))
	assert.Empty(t, PolicyWarning("strict"))
	assert.Empty(t, PolicyWarning("ask"))
	assert.Contains(t, PolicyWarning("auto"), "does not enforce the allow list")
	assert.Contains(t, PolicyWarning("auto"), "claude_policy")
	assert.Contains(t, PolicyWarning("bypass"), "every tool")
	assert.Contains(t, PolicyWarning("accept-edits"), "edits")
}

func TestValidatePermissions(t *testing.T) {
	t.Parallel()
	ws := "/cfg/workspaces/ws-1"
	cfgDeny := []string{"Read(//cfg/state/**)"}
	tests := []struct {
		name string
		p    Permissions
		want string // substring of the error; "" is valid
	}{
		{"the defaults with their scoped file rules", Permissions{Allow: ScopeFileAllow(DefaultAllow, ws), Deny: slicesConcat(DefaultDeny, cfgDeny)}, ""},
		{"a bare Bash allows everything", Permissions{Allow: []string{"Bash"}, Deny: cfgDeny}, "allows every command"},
		{"Bash(*) allows everything", Permissions{Allow: []string{"Bash(*)"}, Deny: cfgDeny}, "allows every command"},
		{"Bash(**) allows everything", Permissions{Allow: []string{"Bash(**)"}, Deny: cfgDeny}, "allows every command"},
		{"an unbalanced parenthesis", Permissions{Allow: []string{"Bash(git status"}, Deny: cfgDeny}, "malformed"},
		{"an empty specifier", Permissions{Allow: []string{"Bash()"}, Deny: cfgDeny}, "malformed"},
		{"no tool name", Permissions{Allow: []string{"(git status)"}, Deny: cfgDeny}, "malformed"},
		{"nested unbalanced parentheses still ending in )", Permissions{Allow: []string{"Bash(echo (a)"}, Deny: cfgDeny}, "unbalanced"},
		{"a parenthesis closed before it is opened", Permissions{Allow: []string{"Bash(a))(b)"}, Deny: cfgDeny}, "unbalanced"},
		{"a closing parenthesis too many", Permissions{Allow: []string{"Bash(a))"}, Deny: cfgDeny}, "unbalanced"},
		{"a file allow whose .. returns into the workspace", Permissions{Allow: []string{"Read(//cfg/workspaces/ws-1/../ws-1/**)"}, Deny: cfgDeny}, "outside the workspace"},
		{"a deny with a star inside the path", Permissions{Deny: []string{"Read(//cfg/*secret*)"}}, "// form"},
		{"an empty rule", Permissions{Allow: []string{""}, Deny: cfgDeny}, "malformed"},
		{"a bare file tool allow would be unscoped", Permissions{Allow: []string{"Read"}, Deny: cfgDeny}, "must be scoped"},
		{"a file allow outside the workspace", Permissions{Allow: []string{"Read(//etc/**)"}, Deny: cfgDeny}, "outside the workspace"},
		{"a file allow in the single-slash form matches nothing", Permissions{Allow: []string{"Read(/cfg/workspaces/ws-1/**)"}, Deny: cfgDeny}, "// form"},
		{"a file allow with .. escapes", Permissions{Allow: []string{"Read(//cfg/workspaces/ws-1/../x/**)"}, Deny: cfgDeny}, "outside the workspace"},
		{"a deny path in the single-slash form does nothing", Permissions{Deny: []string{"Read(/cfg/state/**)"}}, "// form"},
		{"a relative deny path does nothing", Permissions{Deny: []string{"Read(../x/**)"}}, "// form"},
		{"a deny path with a star pattern does nothing", Permissions{Deny: []string{"Read(*secret*)", "Read(//cfg/**)"}}, "// form"},
		{"no file deny rule at all", Permissions{Allow: []string{"Bash(git status *)"}, Deny: []string{"Bash(ws restart*)"}}, "no Read deny rule"},
		{"a Bash deny is any text", Permissions{Deny: []string{"Bash(ws restart*)", "Read(//cfg/state/**)"}}, ""},
		{"mcp rule names are tool names", Permissions{Allow: []string{"mcp__x__y"}, Deny: cfgDeny}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := ValidatePermissions(tt.p, ws)
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, ErrPolicyInvalid)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func slicesConcat(a, b []string) []string { return append(append([]string{}, a...), b...) }

func TestWriteAndVerify(t *testing.T) {
	t.Parallel()
	s := Settings{Permissions: Permissions{Allow: []string{"Bash(git status *)"}, Deny: []string{"Read(//x/**)"}}}
	t.Run("a faithful write is kept", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "s.json")
		require.NoError(t, writeAndVerify(p, &s, WriteSettings))
		assert.FileExists(t, p)
	})
	t.Run("a write that drops the deny list is an error and leaves no file", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "s.json")
		lossy := func(path string, _ Settings) error {
			return WriteSettings(path, Settings{Permissions: Permissions{Allow: s.Permissions.Allow}})
		}
		err := writeAndVerify(p, &s, lossy)
		require.ErrorIs(t, err, ErrPolicyInvalid)
		assert.NoFileExists(t, p)
	})
	t.Run("a failed write is its error", func(t *testing.T) {
		t.Parallel()
		boom := func(string, Settings) error { return os.ErrPermission }
		err := writeAndVerify(filepath.Join(t.TempDir(), "s.json"), &s, boom)
		require.ErrorIs(t, err, os.ErrPermission)
		assert.NotErrorIs(t, err, ErrPolicyInvalid)
	})
}

func TestScopeFileAllow(t *testing.T) {
	t.Parallel()
	got := ScopeFileAllow([]string{"Bash(git status *)", "Read", "Write", "Edit", "Glob", "Grep", "Bash(ws machine *)", "Read(//keep/**)"}, "/cfg/workspaces/ws-1")
	assert.Equal(t, []string{
		"Bash(git status *)",
		"Read(//cfg/workspaces/ws-1/**)", "Write(//cfg/workspaces/ws-1/**)", "Edit(//cfg/workspaces/ws-1/**)",
		"Glob(//cfg/workspaces/ws-1/**)", "Grep(//cfg/workspaces/ws-1/**)",
		"Bash(ws machine *)", "Read(//keep/**)",
	}, got)
}

func TestScopeFileAllow_symlinkedWorkspace(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(target, link))
	resolved, err := filepath.EvalSymlinks(target)
	require.NoError(t, err)
	got := ScopeFileAllow([]string{"Read"}, link)
	assert.Contains(t, got, "Read(/"+filepath.ToSlash(link)+"/**)")
	assert.Contains(t, got, "Read(/"+filepath.ToSlash(resolved)+"/**)")
}

func TestDangerousAllow(t *testing.T) {
	t.Parallel()
	got := DangerousAllow([]string{
		"Bash(git status *)", "Bash(git *)", "Bash(go *)", "Bash(env *)", "Bash(xargs echo)", "Bash(python3 -c *)", "Bash(sh *)",
		"Bash(curl *)", "Bash(jq *)", "Bash(gh *)", "Bash(make *)", "Bash(go test *)", "Bash(make test)", "Read", "Bash(find *)",
	})
	assert.Equal(t, []string{
		"Bash(git *)", "Bash(go *)", "Bash(env *)", "Bash(xargs echo)", "Bash(python3 -c *)", "Bash(sh *)",
		"Bash(curl *)", "Bash(jq *)", "Bash(gh *)", "Bash(make *)", "Bash(find *)",
	}, got)
	assert.Empty(t, DangerousAllow(DefaultAllow))
}

func TestDefaultLists(t *testing.T) {
	t.Parallel()
	t.Run("the allow list names no dangerous command and no unscoped Bash", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, DangerousAllow(DefaultAllow))
		for _, r := range DefaultAllow {
			assert.NotEqual(t, "Bash", r)
			assert.NotContains(t, r, "git *")
		}
	})
	t.Run("the default lists validate", func(t *testing.T) {
		t.Parallel()
		ws := "/cfg/workspaces/ws-1"
		require.NoError(t, ValidatePermissions(Permissions{
			Allow: ScopeFileAllow(DefaultAllow, ws),
			Deny:  slicesConcat(DefaultDeny, ConfigDenyRules(ws, "/cfg", "/cfg/config.toml")),
		}, ws))
	})
	t.Run("the allow list is exactly this", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"Bash(git status *)", "Bash(git diff *)", "Bash(git log *)", "Bash(git add *)",
			"Bash(git commit -m *)", "Bash(git commit --allow-empty -m *)", "Bash(git commit -am *)",
			"Bash(git switch *)", "Bash(git checkout *)", "Bash(git fetch origin *)", "Bash(git push origin *)",
			"Bash(ws machine *)", "Bash(go test *)", "Bash(go vet *)", "Bash(go build *)", "Bash(make test)", "Bash(make lint)",
			"Read", "Edit", "Write", "Glob", "Grep",
		}, DefaultAllow)
	})
	t.Run("the deny list is exactly this", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"Bash(ws restart*)", "Bash(claude daemon*)", "Bash(pkill *)",
			"Bash(git push --force*)", "Bash(git push * --force*)", "Bash(git push * -f*)",
			"Bash(git push * +*)", "Bash(git push * -*f*)", "Bash(git push * --delete*)", "Bash(git push * -d *)",
			"Bash(git push * --mirror*)", "Bash(git push * --prune*)", "Bash(git push * :**)",
			"Bash(ws machine spawn * --permission-mode*)", "Bash(ws machine spawn * --dangerously*)",
			"Bash(ws machine spawn * --allow-dangerously*)", "Bash(ws machine spawn * --permission-prompt-tool*)",
			"Bash(ws machine spawn * --add-dir*)",
			"Bash(git * --output*)", "Bash(git * --upload-pack*)", "Bash(git * --receive-pack*)", "Bash(git * --exec*)",
			"Bash(git commit * -F*)", "Bash(git commit * --file*)", "Bash(git commit * --template*)", "Bash(git commit * -t *)",
			"Bash(go * -exec*)", "Bash(go * -toolexec*)", "Bash(go * -overlay*)", "Bash(go * -o*)", "Bash(go * --o=*)",
			"Bash(go * --exec*)", "Bash(go * --toolexec*)", "Bash(go * --overlay*)", "Bash(go * -vettool*)", "Bash(go * --vettool*)",
			"Bash(git push * --repo*)",
			"Bash(ws machine spawn * --plugin-dir*)", "Bash(ws machine spawn * --agents*)",
			"Bash(go * -C*)", "Bash(go * --C*)",
			"Bash(go * -coverprofile*)", "Bash(go * --coverprofile*)", "Bash(go * -cpuprofile*)", "Bash(go * --cpuprofile*)",
			"Bash(go * -memprofile*)", "Bash(go * --memprofile*)", "Bash(go * -blockprofile*)", "Bash(go * --blockprofile*)",
			"Bash(go * -mutexprofile*)", "Bash(go * --mutexprofile*)", "Bash(go * -trace*)", "Bash(go * --trace*)",
			"Bash(go * -modfile*)", "Bash(go * --modfile*)",
			"Bash(ws message *)",
		}, DefaultDeny)
	})
}

func TestConfigDenyRules(t *testing.T) {
	t.Parallel()
	tools := []string{"Read", "Edit", "Write", "Glob", "Grep"}
	rulesFor := func(p string, glob bool) []string {
		s := "//" + p[1:]
		if glob {
			s += "/**"
		}
		out := make([]string, 0, len(tools))
		for _, tool := range tools {
			out = append(out, tool+"("+s+")")
		}
		return out
	}
	t.Run("a workspace under the config dir: every sibling is denied, the workspace is not", func(t *testing.T) {
		t.Parallel()
		root := resolved(t, t.TempDir())
		for _, d := range []string{"state/ws-1", "state/ws-2", "workspaces/ws-1/repo", "workspaces/ws-2", "cache", "reviews"} {
			require.NoError(t, os.MkdirAll(filepath.Join(root, d), 0o755))
		}
		require.NoError(t, os.WriteFile(filepath.Join(root, "config.toml"), []byte("x"), 0o600))
		ws := filepath.Join(root, "workspaces", "ws-1")
		got := ConfigDenyRules(ws, root, filepath.Join(root, "secrets.env"))
		for _, want := range []string{
			filepath.Join(root, "config.toml"), filepath.Join(root, "secrets.env"),
		} {
			assert.Subset(t, got, rulesFor(want, false), want)
		}
		for _, want := range []string{
			filepath.Join(root, "state"), filepath.Join(root, "cache"), filepath.Join(root, "reviews"),
			filepath.Join(root, "workspaces", "ws-2"),
		} {
			assert.Subset(t, got, rulesFor(want, true), want)
		}
		for _, rule := range got {
			assert.NotContains(t, rule, "workspaces/ws-1", "the workspace itself is never denied")
			assert.NotContains(t, rule, root+"/**", "the whole config dir cannot be one rule: it holds the workspace")
		}
	})
	t.Run("a workspace outside the config dir: the dir is one rule", func(t *testing.T) {
		t.Parallel()
		root, ws := resolved(t, t.TempDir()), resolved(t, t.TempDir())
		got := ConfigDenyRules(ws, root)
		assert.Equal(t, rulesFor(root, true), got)
	})
	t.Run("a protected file is denied exactly, a missing one too", func(t *testing.T) {
		t.Parallel()
		root, ws := resolved(t, t.TempDir()), resolved(t, t.TempDir())
		tok := filepath.Join(root, "tok")
		require.NoError(t, os.WriteFile(tok, []byte("x"), 0o600))
		got := ConfigDenyRules(ws, tok, filepath.Join(root, "missing.env"))
		missing := filepath.Join(root, "missing.env")
		assert.Subset(t, got, rulesFor(tok, false))
		assert.Subset(t, got, rulesFor(missing, false))
		assert.Subset(t, got, rulesFor(missing, true), "a path that is not there yet may become a dir")
		assert.NotSubset(t, got, rulesFor(tok, true), "an existing file is not a dir")
	})
	t.Run("both spellings of a symlinked config dir, no duplicates", func(t *testing.T) {
		t.Parallel()
		target := resolved(t, t.TempDir())
		link := filepath.Join(resolved(t, t.TempDir()), "cfg")
		require.NoError(t, os.Symlink(target, link))
		ws := resolved(t, t.TempDir())
		got := ConfigDenyRules(ws, link, link)
		assert.Equal(t, append(rulesFor(link, true), rulesFor(target, true)...), got)
	})
	t.Run("empty entries are ignored; no protected path gives no rules", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, ConfigDenyRules("/ws", "", ""))
	})
	t.Run("every rule validates", func(t *testing.T) {
		t.Parallel()
		root := resolved(t, t.TempDir())
		require.NoError(t, os.MkdirAll(filepath.Join(root, "workspaces", "ws-1"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(root, "state"), 0o755))
		ws := filepath.Join(root, "workspaces", "ws-1")
		require.NoError(t, ValidatePermissions(Permissions{Deny: ConfigDenyRules(ws, root)}, ws))
	})
}

func resolved(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	require.NoError(t, err)
	return r
}

func TestVerifySettings(t *testing.T) {
	t.Parallel()
	want := Settings{Permissions: Permissions{Allow: []string{"Bash(git status *)"}, Deny: []string{"Read(//x/**)"}}, EnabledPlugins: DisabledBuiltinPlugins()}
	write := func(t *testing.T, content string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "settings.json")
		require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
		return p
	}
	t.Run("what WriteSettings wrote verifies", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "s.json")
		require.NoError(t, WriteSettings(p, want))
		require.NoError(t, VerifySettings(p, &want))
	})
	tests := []struct{ name, content, want string }{
		{"a missing file", "", "reading"},
		{"malformed JSON", "{", "not valid JSON"},
		{"a misspelt permissions key", `{"permis` + `ions":{"allow":[],"deny":["Read(//x/**)"]}}`, "permissions"},
		{"a deny list that differs", `{"permissions":{"allow":["Bash(git status *)"],"deny":[]}}`, "deny"},
		{"an allow list that differs", `{"permissions":{"allow":["Bash(*)"],"deny":["Read(//x/**)"]}}`, "allow"},
		{"a deny of the wrong type", `{"permissions":{"allow":["Bash(git status *)"],"deny":"Read"}}`, "deny"},
		{"an unknown key under permissions", `{"permissions":{"allow":["Bash(git status *)"],"deny":["Read(//x/**)"],"additionalDirectories":["/"]}}`, "additionalDirectories"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "absent.json")
			if tt.content != "" {
				p = write(t, tt.content)
			}
			err := VerifySettings(p, &want)
			require.ErrorIs(t, err, ErrPolicyInvalid)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestSettingsNeverAddDirectories(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "s.json")
	require.NoError(t, WriteSettings(p, Settings{Permissions: Permissions{Allow: ScopeFileAllow(DefaultAllow, "/w"), Deny: DefaultDeny}}))
	raw, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "additionalDirectories")
	for _, rule := range DefaultAllow { // a deny rule may name --add-dir (spawn); an allow rule never
		assert.NotContains(t, rule, "--add-dir")
	}
}
