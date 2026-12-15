package bundle

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSanitize(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"U+202E right-to-left override", "a\u202eb", `a\u{202E}b`},
		{"U+2066 isolate", "a\u2066b", `a\u{2066}b`},
		{"U+200B zero-width space", "a\u200bb", `a\u{200B}b`},
		{"U+00AD soft hyphen", "a\u00adb", `a\u{00AD}b`},
		{"U+180E mongolian vowel separator", "a\u180eb", `a\u{180E}b`},
		{"U+2060 word joiner", "a\u2060b", `a\u{2060}b`},
		{"U+2064 invisible plus", "a\u2064b", `a\u{2064}b`},
		{"U+061C arabic letter mark", "a\u061cb", `a\u{061C}b`},
		{"U+FEFF byte order mark", "\ufeffa", `\u{FEFF}a`},
		{"U+E0041 tag character", "\U000e0041", `\u{E0041}`},
		{"U+2028 line separator", "a\u2028b", `a\u{2028}b`},
		{"U+2029 paragraph separator", "a\u2029b", `a\u{2029}b`},
		{"U+FFF9 interlinear annotation anchor", "a\ufff9b", `a\u{FFF9}b`},
		{"U+034F combining grapheme joiner", "a\u034fb", `a\u{034F}b`},
		{"U+115F hangul choseong filler", "a\u115fb", `a\u{115F}b`},
		{"U+1160 hangul jungseong filler", "a\u1160b", `a\u{1160}b`},
		{"U+3164 hangul filler", "a\u3164b", `a\u{3164}b`},
		{"U+FFA0 halfwidth hangul filler", "a\uffa0b", `a\u{FFA0}b`},
		{"U+FE0F variation selector 16", "a\ufe0fb", `a\u{FE0F}b`},
		{"U+E0100 variation selector supplement", "\U000e0100", `\u{E0100}`},
		{"NUL byte", "\x00", `\u{0000}`},
		{"ESC byte", "\x1b", `\u{001B}`},
		{"U+0085 next line", "\u0085", `\u{0085}`},
		{"CRLF line ending", "a\r\nb", "a\nb"},
		{"lone CR", "a\rb", "a\nb"},
		{"invalid UTF-8", "\xff", "�"},
		{"tab and LF are kept", "a\tb\nc", "a\tb\nc"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, Sanitize(test.in))
		})
	}
}

func TestCap(t *testing.T) {
	t.Run("returns short text unchanged", func(t *testing.T) {
		assert.Equal(t, "abc", Cap("abc", 3))
	})
	t.Run("cuts a multi-byte rune on a boundary and says how much was cut", func(t *testing.T) {
		assert.Equal(t, "é\n[… truncated: 4 more bytes]", Cap("ééé", 3))
	})
}

func TestHeaderFields(t *testing.T) {
	t.Run("cleanAuthor filters a hostile login and caps its length", func(t *testing.T) {
		assert.Equal(t, "evilkindtitle", cleanAuthor("evil>>> kind=title"))
		assert.Equal(t, "dependabot[bot]", cleanAuthor("dependabot[bot]"))
		assert.Equal(t, "unknown", cleanAuthor(""))
	})
	t.Run("cleanID filters spaces and caps at 100 characters", func(t *testing.T) {
		assert.Equal(t, "IC12", cleanID("IC 1 2"))
		assert.Equal(t, "unknown", cleanID(strings.Repeat("a", 101)))
		assert.Len(t, cleanID(strings.Repeat("a", 100)), 100)
	})
	t.Run("cleanLabel keeps path:line and drops quotes, brackets and equals signs", func(t *testing.T) {
		assert.Equal(t, "internal/x.go:10 (resolved)", cleanLabel("internal/x.go:10 (resolved)"))
		assert.Equal(t, "bad1", cleanLabel(`"bad=1" >`))
	})
	t.Run("cleanKind maps anything outside the fixed set to unknown", func(t *testing.T) {
		assert.Equal(t, "thread-comment", cleanKind("thread-comment"))
		assert.Equal(t, "unknown", cleanKind("comment>>>"))
	})
}
