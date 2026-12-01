package wiki

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidPath(t *testing.T) {
	t.Run("accepts well-formed paths", func(t *testing.T) {
		valid := map[string]string{
			"single":               "a",
			"nested":               "runbooks/deploy",
			"punctuation":          "a.b/c_d-e",
			"eight segments":       "a/a/a/a/a/a/a/a",
			"segment of 64 bytes":  strings.Repeat("a", 64),
			"path of 200 bytes":    strings.Repeat("a", 64) + "/" + strings.Repeat("a", 64) + "/" + strings.Repeat("a", 64) + "/" + strings.Repeat("a", 5),
			"dot inside a segment": "a.md.x",
		}
		for name, p := range valid {
			t.Run(name, func(t *testing.T) {
				assert.NoError(t, ValidPath(p))
			})
		}
	})
	t.Run("rejects malformed paths", func(t *testing.T) {
		invalid := map[string]string{
			"parent segment":                 "../x",
			"parent after a segment":         "a/../../x",
			"absolute":                       "/etc/passwd",
			"backslash":                      `a\b`,
			"drive letter":                   "C:x",
			"dot segment":                    "a/./b",
			"encoded parent segment":         "%2e%2e/x",
			"encoded parent after a segment": "a/%2e%2e",
			"ends in .md":                    "x.md",
			"directory ends in .md":          "x.md/y",
			"trailing slash":                 "a/",
			"empty":                          "",
			"upper case":                     "A",
			"space":                          "a b",
			"nine segments":                  "a/a/a/a/a/a/a/a/a",
			"segment of 65 bytes":            strings.Repeat("a", 65),
			"path of 201 bytes":              strings.Repeat("a", 64) + "/" + strings.Repeat("a", 64) + "/" + strings.Repeat("a", 64) + "/" + strings.Repeat("a", 6),
		}
		for name, p := range invalid {
			t.Run(name, func(t *testing.T) {
				assert.ErrorIs(t, ValidPath(p), ErrInvalid)
			})
		}
	})
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Deploy runbook":               "deploy-runbook",
		"Café Déjà vu":                 "cafe-deja-vu",
		"Ünïcode ÖK":                   "unicode-ok",
		"  --Hello!! World--  ":        "hello-world",
		"日本語":                          "page",
		"":                             "page",
		strings.Repeat("a", 100):       strings.Repeat("a", 64),
		strings.Repeat("a", 64):        strings.Repeat("a", 64),
		strings.Repeat("a", 65):        strings.Repeat("a", 64),
		strings.Repeat("a", 63) + "-b": strings.Repeat("a", 63),
		strings.Repeat("ab-", 30):      strings.Repeat("ab-", 21) + "a",
	}
	for title, want := range cases {
		t.Run(title, func(t *testing.T) {
			assert.Equal(t, want, Slugify(title))
		})
	}
}

func TestValidTag(t *testing.T) {
	cases := map[string]bool{
		"ops":                   true,
		"infra/x":               true,
		"a_b":                   true,
		strings.Repeat("a", 48): true,
		strings.Repeat("a", 49): false,
		"Ops":                   false,
		"-a":                    false,
		"a b":                   false,
		"":                      false,
	}
	for tag, want := range cases {
		t.Run(tag, func(t *testing.T) {
			assert.Equal(t, want, ValidTag(tag))
		})
	}
}
