package prurl

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/repo"
)

// testHosts are the configured hosts the tests parse against: GitHub, a
// Forgejo host, a GitHub Enterprise host with a port, and an auto host.
func testHosts() []config.Host {
	return []config.Host{
		{Name: "github.com", Kind: config.KindAuto},
		{Name: "git.example.org", Kind: config.KindForgejo},
		{Name: "ghe.example.com:3000", Kind: config.KindGithub},
		{Name: "auto.example.net", Kind: config.KindAuto},
	}
}

func TestParse(t *testing.T) {
	t.Run("accepts the forms ADR 0098 lists", func(t *testing.T) {
		tests := []struct {
			name      string
			raw       string
			wantURL   string
			wantForge Forge
		}{
			{"plain GitHub", "https://github.com/bobcob7/buff-bear/pull/42", "https://github.com/bobcob7/buff-bear/pull/42", GitHub},
			{"upper-case scheme and host", "HTTPS://GitHub.COM/O/R/pull/5", "https://github.com/o/r/pull/5", GitHub},
			{"default port 443 is dropped", "https://github.com:443/o/r/pull/5", "https://github.com/o/r/pull/5", GitHub},
			{"a host with a port", "https://ghe.example.com:3000/o/r/pull/5", "https://ghe.example.com:3000/o/r/pull/5", GitHub},
			{"trailing slash", "https://github.com/o/r/pull/5/", "https://github.com/o/r/pull/5", GitHub},
			{"files tail", "https://github.com/o/r/pull/5/files", "https://github.com/o/r/pull/5", GitHub},
			{"commit tail", "https://github.com/o/r/pull/5/commits/3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90", "https://github.com/o/r/pull/5", GitHub},
			{"query is thrown away", "https://github.com/o/r/pull/5?a=b", "https://github.com/o/r/pull/5", GitHub},
			{"fragment is thrown away", "https://github.com/o/r/pull/5#discussion_r1", "https://github.com/o/r/pull/5", GitHub},
			{"outer whitespace", " \t https://github.com/o/r/pull/5\n", "https://github.com/o/r/pull/5", GitHub},
			{"auto host with pull is GitHub", "https://auto.example.net/o/r/pull/5", "https://auto.example.net/o/r/pull/5", GitHub},
			{"auto host with pulls is Forgejo", "https://auto.example.net/o/r/pulls/5", "https://auto.example.net/o/r/pulls/5", Forgejo},
			{"forgejo host with pulls", "https://git.example.org/o/r/pulls/5", "https://git.example.org/o/r/pulls/5", Forgejo},
			{"PULL is any case", "https://github.com/o/r/PULL/5", "https://github.com/o/r/pull/5", GitHub},
			{"largest number", "https://github.com/o/r/pull/2147483647", "https://github.com/o/r/pull/2147483647", GitHub},
			{"exactly 2048 bytes", longQuery(maxLength), "https://github.com/o/r/pull/5", GitHub},
			{"eight path segments", "https://github.com/o/r/pull/1/a/b/c/d", "https://github.com/o/r/pull/1", GitHub},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				ref, err := Parse(tc.raw, testHosts())
				require.NoError(t, err)
				assert.Equal(t, tc.wantURL, ref.URL())
				assert.Equal(t, tc.wantForge, ref.Forge)
			})
		}
	})
	t.Run("refuses hostile and malformed input", func(t *testing.T) {
		tests := []struct {
			name string
			raw  string
			want error
		}{
			{"user before host", "https://github.com@evil.example/o/r/pull/1", ErrInvalid},
			{"user and password", "https://user:hunter2@github.com/o/r/pull/1", ErrInvalid},
			{"backslash", "https://github.com\\@evil.example/o/r/pull/1", ErrInvalid},
			{"fragment makes the host", "https://evil.example#github.com/o/r/pull/1", ErrHostNotConfigured},
			{"host with a configured prefix", "https://github.com.evil.example/o/r/pull/1", ErrHostNotConfigured},
			{"trailing dot on the host", "https://github.com./o/r/pull/1", ErrInvalid},
			{"empty port", "https://github.com:/o/r/pull/1", ErrInvalid},
			{"unlisted port", "https://github.com:8443/o/r/pull/1", ErrHostNotConfigured},
			{"IPv6 literal", "https://[::1]/o/r/pull/1", ErrInvalid},
			{"Cyrillic letter in the host", "https://g\u0456thub.com/o/r/pull/1", ErrInvalid},
			{"percent-encoded number", "https://github.com/o/r/pull/%31", ErrInvalid},
			{"dot-dot segment", "https://github.com/o/../r/pull/1", ErrInvalid},
			{"empty segment", "https://github.com/o//r/pull/1", ErrInvalid},
			{"repo name ends in .git", "https://github.com/o/r.git/pull/1", ErrInvalid},
			{"nested groups", "https://github.com/g/s/r/pull/1", ErrInvalid},
			{"number zero", "https://github.com/o/r/pull/0", ErrInvalid},
			{"number with a leading zero", "https://github.com/o/r/pull/01", ErrInvalid},
			{"negative number", "https://github.com/o/r/pull/-1", ErrInvalid},
			{"number past int32", "https://github.com/o/r/pull/2147483648", ErrInvalid},
			{"number with a suffix", "https://github.com/o/r/pull/1.diff", ErrInvalid},
			{"pulls on github.com in upper case", "https://GitHub.COM/o/r/pulls/1", ErrInvalid},
			{"pulls on a GitHub host with a port", "https://ghe.example.com:3000/o/r/pulls/1", ErrInvalid},
			{"repo name ends in .GIT", "https://github.com/o/r.GIT/pull/1", ErrInvalid},
			{"semicolon in a tail segment", "https://github.com/o/r/pull/1/a;b", ErrInvalid},
			{"dot segment in the tail", "https://github.com/o/r/pull/1/./x", ErrInvalid},
			{"pulls on GitHub", "https://github.com/o/r/pulls/1", ErrInvalid},
			{"pull on a Forgejo host", "https://git.example.org/o/r/pull/1", ErrInvalid},
			{"issue URL", "https://github.com/o/r/issues/1", ErrInvalid},
			{"newline inside", "https://github.com/o/r/pull/1\nx", ErrInvalid},
			{"NUL inside", "https://github.com/o/r/pull/1\x00", ErrInvalid},
			{"2049 bytes", "https://github.com/" + strings.Repeat("a", 2049), ErrInvalid},
			{"2049 bytes with a query", longQuery(maxLength + 1), ErrInvalid},
			{"no number", "https://github.com/o/r/pull", ErrInvalid},
			{"backslash only in the query", "https://github.com/o/r/pull/1?\\", ErrInvalid},
			{"five tail segments", "https://github.com/o/r/pull/1/a/b/c/d/e", ErrInvalid},
			{"empty", "", ErrInvalid},
			{"http", "http://github.com/o/r/pull/1", ErrInvalid},
			{"unlisted host", "https://unlisted.example/o/r/pull/1", ErrHostNotConfigured},
			{"unlisted host with a bad path is not a path error", "https://unlisted.example/o/r/issues/1", ErrHostNotConfigured},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Parse(tc.raw, testHosts())
				require.ErrorIs(t, err, tc.want)
				if tc.raw != "" {
					assert.NotContains(t, err.Error(), tc.raw, "an error must not repeat the input")
				}
				assert.NotContains(t, err.Error(), "hunter2", "an error must not repeat a password")
			})
		}
	})
	t.Run("each refusal names the rule it failed", func(t *testing.T) {
		tests := []struct {
			raw  string
			rule string
		}{
			{"https://github.com/o/r/pull/1\x00", "control character"},
			{"https://github.com/o/r/pull/1\nx", "control character"},
			{"https://github.com/o/r/pull/1 x", "a space"},
			{"https://github.com/o/r/pull/1?\\", "backslash"},
			{"https://github.com\\@evil.example/o/r/pull/1", "backslash"},
			{"https://gi\u0456hub.com/o/r/pull/1", "non-ASCII"},
			{"https://github.com/o/r/pull/1\x7f", "control character"},
			{"https://user:hunter2@github.com/o/r/pull/1", "user name or password"},
			{"https://github.com@evil.example/o/r/pull/1", "user name or password"},
			{"https://[::1]/o/r/pull/1", "IPv6 address"},
			{"https://github.com./o/r/pull/1", "ends in a dot"},
			{"https://github.com:/o/r/pull/1", "valid host name"},
			{"https://github.com/o/r/pull/%31", "percent sign"},
			{"https://github.com/o/r/pull/0", "1 to 2147483647"},
			{"https://github.com/o/r/pull/01", "1 to 2147483647"},
			{"https://github.com/o/r/pull/2147483648", "1 to 2147483647"},
			{"https://github.com/o/r/pull/1.diff", "1 to 2147483647"},
			{"https://github.com/o/r.git/pull/1", ".git"},
			{"https://a.b:443:443/o/r/pull/1", "more than one port"},
			{"https://github.com/o/r/pulls/1", "this host uses"},
			{"https://github.com/o/r/pull/1/a/b/c/d/e", "path of a pull request"},
			{"https://github.com/o/r/pull", "path of a pull request"},
			{"https://github.com/o/../r/pull/1", "'..'"},
			{"http://github.com/o/r/pull/1", "use https://"},
			{"ftp://github.com/o/r/pull/1", "start with https://"},
		}
		for _, tc := range tests {
			t.Run(tc.rule, func(t *testing.T) {
				_, err := Parse(tc.raw, testHosts())
				require.ErrorIs(t, err, ErrInvalid)
				assert.Contains(t, err.Error(), tc.rule)
			})
		}
	})
	t.Run("the host error names the host", func(t *testing.T) {
		_, err := Parse("https://git.example.org.evil/o/r/pull/1", testHosts())
		require.ErrorIs(t, err, ErrHostNotConfigured)
		assert.Contains(t, err.Error(), "host git.example.org.evil isn't configured")
	})
	t.Run("an unlisted host with a port is refused before the path", func(t *testing.T) {
		_, err := Parse("https://ghe.example.com:3001/o/r/issues/1", testHosts())
		require.ErrorIs(t, err, ErrHostNotConfigured)
	})
	t.Run("a configured host matches in any case", func(t *testing.T) {
		hosts := []config.Host{{Name: "Git.Example.ORG", Kind: config.KindForgejo}}
		ref, err := Parse("https://git.example.org/o/r/pulls/5", hosts)
		require.NoError(t, err)
		assert.Equal(t, "https://git.example.org/o/r/pulls/5", ref.URL())
		assert.Equal(t, Forgejo, ref.Forge)
	})
	t.Run("a second port is refused even on a configured host", func(t *testing.T) {
		hosts := []config.Host{{Name: "a.b:443", Kind: config.KindAuto}}
		_, err := Parse("https://a.b:443:443/o/r/pull/1", hosts)
		require.ErrorIs(t, err, ErrInvalid)
	})
}

func TestIs(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"https pull request", "https://github.com/o/r/pull/1", true},
		{"http pull request", "http://github.com/o/r/pull/1", true},
		{"pulls in any case", "https://github.com/o/r/PULLS/5", true},
		{"with a tail", "https://github.com/o/r/pull/1/files", true},
		{"with a query", "https://github.com/o/r/pull/1?x=1", true},
		{"outer whitespace", "  https://github.com/o/r/pull/1  ", true},
		{"clone URL", "https://github.com/o/r.git", false},
		{"short name", "buff-bear", false},
		{"owner/name with a ref", "o/r@pull/5", false},
		{"clone URL with a ref", "https://github.com/o/r.git@refs/pull/5/head", false},
		{"repo name with a ref", "https://github.com/o/r@fix/pull/2-crash", false},
		{"fourth segment not a number", "https://github.com/o/r/pull/x", false},
		{"issue URL", "https://github.com/o/r/issues/1", false},
		{"empty", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Is(tc.in))
		})
	}
}

func TestRef_URL(t *testing.T) {
	t.Run("GitHub uses pull", func(t *testing.T) {
		ref := Ref{ID: mustID(t, "github.com", "bobcob7", "buff-bear"), Number: 42, Forge: GitHub}
		assert.Equal(t, "https://github.com/bobcob7/buff-bear/pull/42", ref.URL())
	})
	t.Run("Forgejo uses pulls, and keeps a port", func(t *testing.T) {
		ref := Ref{ID: mustID(t, "git.example.org:3000", "o", "r"), Number: 7, Forge: Forgejo}
		assert.Equal(t, "https://git.example.org:3000/o/r/pulls/7", ref.URL())
	})
}

func TestRef_Spec(t *testing.T) {
	t.Run("a host without a port is the spec", func(t *testing.T) {
		ref := Ref{ID: mustID(t, "github.com", "o", "r"), Number: 1, Forge: GitHub}
		assert.Equal(t, "github.com/o/r", ref.Spec())
	})
	t.Run("a host with a port is the clone URL", func(t *testing.T) {
		ref := Ref{ID: mustID(t, "ghe.example.com:3000", "o", "r"), Number: 1, Forge: GitHub}
		assert.Equal(t, "https://ghe.example.com:3000/o/r.git", ref.Spec())
	})
	t.Run("a host with no dot is a clone URL", func(t *testing.T) {
		for host, want := range map[string]string{
			"forge":     "https://forge/o/r.git",
			"localhost": "https://localhost/o/r.git",
		} {
			ref := Ref{ID: mustID(t, host, "o", "r"), Number: 1, Forge: GitHub}
			assert.Equal(t, want, ref.Spec())
		}
	})
	t.Run("repo.ParseSpec reads it back to the same id", func(t *testing.T) {
		ids := []repo.ID{
			mustID(t, "github.com", "o", "r"),
			mustID(t, "ghe.example.com:3000", "o", "r"),
			mustID(t, "forge", "o", "r"),
			mustID(t, "localhost", "o", "r"),
		}
		for _, id := range ids {
			ref := Ref{ID: id, Number: 1, Forge: GitHub}
			sp, err := repo.ParseSpec(ref.Spec())
			require.NoError(t, err)
			got, ok := sp.ID()
			require.True(t, ok, "spec %q has no id", ref.Spec())
			assert.Equal(t, id, got)
		}
	})
}

// longQuery is a pull request URL, padded with a query to n bytes.
func longQuery(n int) string {
	const prefix = "https://github.com/o/r/pull/5?"
	return prefix + strings.Repeat("a", n-len(prefix))
}

// mustID builds a repo id for a test.
func mustID(t *testing.T, host, owner, name string) repo.ID {
	t.Helper()
	id, err := repo.NewID(host, owner, name)
	require.NoError(t, err)
	return id
}
