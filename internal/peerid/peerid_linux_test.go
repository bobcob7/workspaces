//go:build linux

package peerid

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statLine builds a /proc/<pid>/stat line: pid, (comm), then the 50 fields
// from state on, with ppid 7, pgrp 8, session 9 and starttime (field 22) 12345.
func statLine(comm string) string {
	fields := []string{"S", "7", "8", "9"} // fields 3 to 6
	for i := 7; i <= 21; i++ {
		fields = append(fields, "0")
	}
	fields = append(fields, "12345", "0", "0")
	out := "42 (" + comm + ")"
	for _, f := range fields {
		out += " " + f
	}
	return out + "\n"
}

func TestParseStat(t *testing.T) {
	want := Proc{PPID: 7, PGID: 8, SID: 9, Start: 12345}
	for name, comm := range map[string]string{
		"plain":                 "ws",
		"a space":               "a b",
		"parentheses":           "x) S 1 2 3 (y",
		"trailing paren":        "weird)",
		"empty":                 "",
		"digits that look like": "1 2 3 4",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := parseStat([]byte(statLine(comm)))
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
	t.Run("a line with too few fields is an error", func(t *testing.T) {
		_, err := parseStat([]byte("42 (ws) S 7 8 9 0 0\n"))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "fields")
	})
	t.Run("a line with no command name is an error", func(t *testing.T) {
		_, err := parseStat([]byte("42 ws S 7 8 9"))
		require.Error(t, err)
	})
	t.Run("a non-numeric field is an error", func(t *testing.T) {
		for _, bad := range []string{"7", "8", "9", "12345"} {
			line := strings.Replace(statLine("ws"), " "+bad+" ", " x ", 1)
			if bad == "12345" {
				line = strings.Replace(statLine("ws"), " 12345 ", " x ", 1)
			}
			_, err := parseStat([]byte(line))
			require.Error(t, err, bad)
			assert.Contains(t, err.Error(), "malformed", bad)
		}
	})
}
