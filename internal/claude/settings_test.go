package claude

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sameText fails unless got is exactly want: key order and number text matter.
func sameText(t *testing.T, want, got string) {
	t.Helper()
	require.Equal(t, want, got)
}

func TestMergeSettings(t *testing.T) {
	merge := func(t *testing.T, in string) string {
		t.Helper()
		caller, _, err := SplitSettings([]string{"--settings", in})
		require.NoError(t, err)
		got, err := MergeSettings(caller)
		require.NoError(t, err)
		return got
	}
	t.Run("nil caller", func(t *testing.T) {
		got, err := MergeSettings(nil)
		require.NoError(t, err)
		sameText(t, `{"worktree":{"bgIsolation":"none"}}`, got)
	})
	t.Run("adds a sibling key sorted", func(t *testing.T) {
		sameText(t, `{"permissions":{"denyInsteadOfPrompting":true},"worktree":{"bgIsolation":"none"}}`,
			merge(t, `{"permissions":{"denyInsteadOfPrompting":true}}`))
	})
	t.Run("ws wins and a sibling stays", func(t *testing.T) {
		assert.JSONEq(t, `{"worktree":{"bgIsolation":"none","x":1}}`, merge(t, `{"worktree":{"bgIsolation":"worktree","x":1}}`))
	})
	t.Run("a non-object worktree is replaced", func(t *testing.T) {
		assert.JSONEq(t, `{"worktree":{"bgIsolation":"none"}}`, merge(t, `{"worktree":"oops"}`))
	})
	t.Run("numbers keep their text", func(t *testing.T) {
		sameText(t, `{"n":1.50,"worktree":{"bgIsolation":"none"}}`, merge(t, `{"n":1.50}`))
	})
	t.Run("does not escape HTML", func(t *testing.T) {
		sameText(t, `{"a":"<&>","worktree":{"bgIsolation":"none"}}`, merge(t, `{"a":"<&>"}`))
	})
}

func TestSplitSettings(t *testing.T) {
	t.Run("none", func(t *testing.T) {
		caller, rest, err := SplitSettings([]string{"--model", "opus", "fix it"})
		require.NoError(t, err)
		assert.Nil(t, caller)
		assert.Equal(t, []string{"--model", "opus", "fix it"}, rest)
	})
	t.Run("separate form, order kept", func(t *testing.T) {
		caller, rest, err := SplitSettings([]string{"--model", "opus", "--settings", `{"a":1}`, "fix it"})
		require.NoError(t, err)
		assert.Contains(t, caller, "a")
		assert.Equal(t, []string{"--model", "opus", "fix it"}, rest)
	})
	t.Run("joined form", func(t *testing.T) {
		caller, rest, err := SplitSettings([]string{`--settings={"a":1}`, "x"})
		require.NoError(t, err)
		assert.Contains(t, caller, "a")
		assert.Equal(t, []string{"x"}, rest)
	})
	t.Run("after -- is left alone", func(t *testing.T) {
		caller, rest, err := SplitSettings([]string{"--", "--settings", "s.json"})
		require.NoError(t, err)
		assert.Nil(t, caller)
		assert.Equal(t, []string{"--", "--settings", "s.json"}, rest)
	})
	t.Run("a similar option", func(t *testing.T) {
		_, rest, err := SplitSettings([]string{"--settings-file", "x"})
		require.NoError(t, err)
		assert.Equal(t, []string{"--settings-file", "x"}, rest)
	})
	t.Run("a value exactly 64 KiB is accepted", func(t *testing.T) {
		value := `{"a":"` + strings.Repeat("x", maxSettingsBytes-len(`{"a":""}`)) + `"}`
		require.Len(t, value, maxSettingsBytes)
		caller, _, err := SplitSettings([]string{"--settings", value})
		require.NoError(t, err)
		assert.Contains(t, caller, "a")
	})
	t.Run("a value one byte over 64 KiB is refused", func(t *testing.T) {
		value := `{"a":"` + strings.Repeat("x", maxSettingsBytes-len(`{"a":""}`)+1) + `"}`
		require.Len(t, value, maxSettingsBytes+1)
		_, _, err := SplitSettings([]string{"--settings", value})
		assert.ErrorIs(t, err, ErrSettingsArg)
	})
	t.Run("the next argument is the value, whatever it is", func(t *testing.T) {
		_, rest, err := SplitSettings([]string{"--settings", "{}", "--", "x"})
		require.NoError(t, err)
		assert.Equal(t, []string{"--", "x"}, rest)
		_, _, err = SplitSettings([]string{"--settings", "--", "x"})
		require.ErrorIs(t, err, ErrSettingsArg)
		caller, rest, err := SplitSettings([]string{"--settings", "{}", "--model", "opus"})
		require.NoError(t, err)
		assert.NotNil(t, caller)
		assert.Equal(t, []string{"--model", "opus"}, rest)
		_, _, err = SplitSettings([]string{"--settings", "--model", "{}"})
		assert.ErrorIs(t, err, ErrSettingsArg)
	})
	t.Run("a prefix match is exact", func(t *testing.T) {
		for _, arg := range []string{"--settingsx", "--settings-x={}", "--setting", "-settings"} {
			caller, rest, err := SplitSettings([]string{arg, "{}"})
			require.NoError(t, err, arg)
			assert.Nil(t, caller, arg)
			assert.Equal(t, []string{arg, "{}"}, rest, arg)
		}
	})
	t.Run("the refusal names the cause", func(t *testing.T) {
		_, _, err := SplitSettings([]string{"--settings", `{"a":`})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Contains(t, err.Error(), "unexpected EOF")
		_, _, err = SplitSettings([]string{"--settings", `{} x`})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Contains(t, err.Error(), "after the JSON object")
		_, _, err = SplitSettings([]string{"--settings", "s.json"})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Contains(t, err.Error(), "not a JSON object")
		_, _, err = SplitSettings([]string{"--settings", `{"a":"` + strings.Repeat("x", maxSettingsBytes) + `"}`})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Contains(t, err.Error(), "over 65536 bytes")
		_, _, err = SplitSettings([]string{"--settings", "{}", "--settings", "{}"})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Contains(t, err.Error(), "more than once")
		_, _, err = SplitSettings([]string{"--settings"})
		require.ErrorIs(t, err, ErrSettingsArg)
		assert.Contains(t, err.Error(), "no value")
	})
	for name, args := range map[string][]string{
		"a path":          {"--settings", "s.json"},
		"an array":        {"--settings", "[1]"},
		"invalid JSON":    {"--settings", "{"},
		"two":             {"--settings", "{}", "--settings", "{}"},
		"empty joined":    {"--settings="},
		"no value":        {"--settings"},
		"trailing text":   {"--settings", `{} x`},
		"null":            {"--settings", "null"},
		"two mixed forms": {"--settings={}", "--settings", "{}"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			_, _, err := SplitSettings(args)
			assert.ErrorIs(t, err, ErrSettingsArg)
		})
	}
}
