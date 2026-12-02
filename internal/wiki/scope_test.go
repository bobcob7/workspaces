package wiki

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseScope(t *testing.T) {
	t.Run("accepts the four forms and round-trips them", func(t *testing.T) {
		cases := map[string]Scope{
			"local":                    {Kind: KindLocal},
			"global":                   {Kind: KindGlobal},
			"project:infra":            {Kind: KindProject, Name: "infra"},
			"repo:github.com/o/n":      {Kind: KindRepo, Name: "github.com/o/n"},
			"repo:github.com:8443/o/n": {Kind: KindRepo, Name: "github.com:8443/o/n"},
		}
		for text, want := range cases {
			got, err := ParseScope(text)
			require.NoError(t, err, text)
			assert.Equal(t, want, got, text)
			assert.Equal(t, text, got.String(), text)
		}
	})
	t.Run("rejects other shapes", func(t *testing.T) {
		for _, text := range []string{
			"", "Local", "wiki:local", "local/x", "project:", "project:Infra",
			"project:a/b", "repo:github.com/o", "repo:github.com/o/n/x",
			"repo:GitHub.com/o/n", "repo:github.com/./n", "repo:github.com/../n",
			"repo:github.com/o/n?", "repo:github.com:123456/o/n",
		} {
			_, err := ParseScope(text)
			assert.ErrorIs(t, err, ErrInvalid, text)
		}
	})
	t.Run("rejects a project name one byte too long", func(t *testing.T) {
		_, err := ParseScope("project:" + strings.Repeat("a", 64))
		assert.ErrorIs(t, err, ErrInvalid)
	})
}

func TestScope_String(t *testing.T) {
	t.Run("is the form ParseScope reads", func(t *testing.T) {
		assert.Equal(t, "project:infra", Scope{Kind: KindProject, Name: "infra"}.String())
		assert.Equal(t, "repo:github.com/o/n", Scope{Kind: KindRepo, Name: "github.com/o/n"}.String())
	})
}

func TestScope_DirName(t *testing.T) {
	cases := map[string]Scope{
		"local":                    {Kind: KindLocal},
		"global":                   {Kind: KindGlobal},
		"project-infra":            {Kind: KindProject, Name: "infra"},
		"repo-github.com-o-n":      {Kind: KindRepo, Name: "github.com/o/n"},
		"repo-github.com_8443-o-n": {Kind: KindRepo, Name: "github.com:8443/o/n"},
	}
	for want, scope := range cases {
		t.Run(want, func(t *testing.T) {
			assert.Equal(t, want, scope.DirName())
		})
	}
}

func TestValidProjectName(t *testing.T) {
	cases := map[string]bool{
		"infra":                 true,
		"a":                     true,
		"a-b-9":                 true,
		strings.Repeat("a", 63): true,
		strings.Repeat("a", 64): false,
		"-a":                    false,
		"A":                     false,
		"a_b":                   false,
		"":                      false,
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, want, ValidProjectName(name))
		})
	}
}

func TestValidRepoID(t *testing.T) {
	cases := map[string]bool{
		"github.com/o/n":                                true,
		"github.com:8443/o/n":                           true,
		"github.com/o/n.git":                            true,
		"github.com/" + strings.Repeat("o", 100) + "/n": true,
		"github.com/" + strings.Repeat("o", 101) + "/n": false,
		"github.com/o":                                  false,
		"github.com/o/n/x":                              false,
		"github.com/./n":                                false,
		"github.com/../n":                               false,
		"github.com/o/":                                 false,
		"GitHub.com/o/n":                                false,
	}
	for id, want := range cases {
		t.Run(id, func(t *testing.T) {
			assert.Equal(t, want, ValidRepoID(id))
		})
	}
}
