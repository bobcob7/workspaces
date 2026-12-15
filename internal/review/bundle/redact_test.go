package bundle

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedact(t *testing.T) {
	tests := []struct {
		name, in, want string
		n              int
	}{
		{"github token ghp_", "token ghp_" + strings.Repeat("A", 36), "token [redacted:github-token]", 1},
		{"github token gho_", "gho_" + strings.Repeat("b1", 18), "[redacted:github-token]", 1},
		{"fine-grained github_pat_", "github_pat_" + strings.Repeat("c", 22), "[redacted:github-pat]", 1},
		{"aws access key", "AKIAABCDEFGHIJKLMNOP", "[redacted:aws-key]", 1},
		{"aws temporary key ASIA", "ASIAABCDEFGHIJKLMNOP", "[redacted:aws-key]", 1},
		{"aws A3T key", "A3TABCDEFGHIJKLMNOPQ", "[redacted:aws-key]", 1},
		{"private key with END", "-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----\nafter", "[redacted:private-key]\nafter", 1},
		{"private key without END runs to the end", "-----BEGIN PRIVATE KEY-----\nabc\ndef", "[redacted:private-key]", 1},
		{"authorization header", "Authorization: Bearer x", "Authorization: [redacted]", 1},
		{"quoted cookie header", "> Cookie: a=b", "Cookie: [redacted]", 1},
		{"short github token is not a token", "ghp_short", "ghp_short", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, n := Redact(test.in)
			assert.Equal(t, test.want, got)
			assert.Equal(t, test.n, n)
		})
	}
}
