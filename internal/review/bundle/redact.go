package bundle

import (
	"regexp"
	"strings"
)

// The secret patterns from design.md section 4. Each match becomes
// [redacted:<kind>], so a reader can see that something was removed.
var (
	githubToken     = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{36,}`)
	githubPAT       = regexp.MustCompile(`github_pat_[A-Za-z0-9_]{22,}`)
	awsKey          = regexp.MustCompile(`(AKIA|ASIA|A3T[A-Z0-9])[A-Z0-9]{16}`)
	privateKeyBegin = regexp.MustCompile(`-{5}BEGIN [A-Z0-9 ]*PRIVATE KEY-{5}`)
	privateKeyEnd   = regexp.MustCompile(`-{5}END [A-Z0-9 ]*PRIVATE KEY-{5}`)
	httpHeader      = regexp.MustCompile(`(?im)^[ \t>+-]*(authorization|proxy-authorization|cookie|set-cookie)[ \t]*:.*$`)
)

// Redact replaces each secret it finds and returns how many it replaced.
func Redact(s string) (string, int) {
	s, n1 := replaceMatches(s, githubToken, "github-token")
	s, n2 := replaceMatches(s, githubPAT, "github-pat")
	s, n3 := replaceMatches(s, awsKey, "aws-key")
	s, n4 := redactPrivateKeys(s)
	s, n5 := redactHeaders(s)
	return s, n1 + n2 + n3 + n4 + n5
}

// replaceMatches replaces every match of re with a marker for kind.
func replaceMatches(s string, re *regexp.Regexp, kind string) (string, int) {
	n := len(re.FindAllStringIndex(s, -1))
	return re.ReplaceAllLiteralString(s, "[redacted:"+kind+"]"), n
}

// redactPrivateKeys replaces each private key block, from its BEGIN line to
// its END line, or to the end of the text when there is no END line.
func redactPrivateKeys(s string) (string, int) {
	var b strings.Builder
	n := 0
	for {
		begin := privateKeyBegin.FindStringIndex(s)
		if begin == nil {
			break
		}
		b.WriteString(s[:begin[0]] + "[redacted:private-key]")
		end := len(s)
		if stop := privateKeyEnd.FindStringIndex(s[begin[1]:]); stop != nil {
			end = begin[1] + stop[1]
		}
		s = s[end:]
		n++
	}
	b.WriteString(s)
	return b.String(), n
}

// redactHeaders replaces the value of each authorization or cookie header
// line, keeping the header name.
func redactHeaders(s string) (string, int) {
	n := len(httpHeader.FindAllStringIndex(s, -1))
	return httpHeader.ReplaceAllString(s, "${1}: [redacted]"), n
}
