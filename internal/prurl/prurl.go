// Package prurl parses pull request URLs (ADR 0098). It makes no requests.
package prurl

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/bobcob7/workspaces/internal/config"
	"github.com/bobcob7/workspaces/internal/repo"
)

// Forge is the kind of forge a pull request is on.
type Forge string

// The forges a pull request URL can name.
const (
	GitHub  Forge = "github"
	Forgejo Forge = "forgejo"
)

// ErrInvalid marks text that isn't a pull request URL in an accepted form.
var ErrInvalid = errors.New("not a pull request URL")

// ErrHostNotConfigured marks a pull request URL whose host isn't configured.
var ErrHostNotConfigured = errors.New("host not configured")

const (
	asciiSpace = " \t\r\n\f\v"
	maxLength  = 2048
	maxNumber  = 2147483647
	// The path has the owner, the repo, the pull request segment and the
	// number, then up to four more (files, commits/<sha>, checks).
	minSegments = 4
	maxSegments = 8
)

var (
	segmentPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	numberPattern  = regexp.MustCompile(`^[1-9]\d{0,9}$`)
)

// Ref is a pull request on a configured host.
type Ref struct {
	ID     repo.ID
	Number int
	Forge  Forge
}

// URL is the canonical URL, built only from the parsed parts.
func (r Ref) URL() string {
	return "https://" + r.ID.String() + "/" + r.form() + "/" + strconv.Itoa(r.Number)
}

// Spec is a repo spec for ID that repo.ParseSpec reads back to the same ID:
// ID.String() for a host with a dot and no port, or ID.UpstreamURL() when the
// host has a port or no dot (forge, localhost), which a host/owner/name spec
// can't name.
func (r Ref) Spec() string {
	if strings.Contains(r.ID.Host, ":") || !strings.Contains(r.ID.Host, ".") {
		return r.ID.UpstreamURL()
	}
	return r.ID.String()
}

// form is the path segment that names the forge's pull requests.
func (r Ref) form() string {
	if r.Forge == Forgejo {
		return "pulls"
	}
	return "pull"
}

// Is reports whether s should be parsed as a pull request URL, not a repo
// spec: http(s)://, the third path segment "pull" or "pulls" in any case, and
// the fourth starting with a digit. Neither of the first two segments may
// hold an "@", which marks a clone URL with a ref. It doesn't validate.
func Is(s string) bool {
	scheme, rest, ok := cutScheme(strings.Trim(s, asciiSpace))
	if !ok || (scheme != "https" && scheme != "http") {
		return false
	}
	segs := strings.Split(pathOf(rest), "/")
	return len(segs) >= minSegments && isPullSegment(segs[2]) && startsWithDigit(segs[3]) &&
		!strings.Contains(segs[0], "@") && !strings.Contains(segs[1], "@")
}

// Parse reads raw as a pull request URL on one of hosts (ADR 0098). It checks
// the text itself rather than using url.Parse, whose leniency is the risk.
// Errors never repeat raw, which may hold a password or token.
func Parse(raw string, hosts []config.Host) (Ref, error) {
	s := strings.Trim(raw, asciiSpace)
	if err := checkText(s); err != nil {
		return Ref{}, err
	}
	scheme, rest, ok := cutScheme(s)
	if err := checkScheme(scheme, ok); err != nil {
		return Ref{}, err
	}
	rest = cutQuery(rest)
	if strings.Contains(rest, "%") {
		return Ref{}, invalid("it has a percent sign")
	}
	authority, path, _ := strings.Cut(rest, "/")
	host, err := parseHost(authority, hosts)
	if err != nil {
		return Ref{}, err
	}
	segs, err := pathSegments(path)
	if err != nil {
		return Ref{}, err
	}
	return buildRef(host, segs)
}

// invalid is ErrInvalid with the rule that failed and the expected form. The
// rule is a constant, so the error never carries the input.
func invalid(rule string) error {
	return fmt.Errorf("%w: %s; expected https://HOST/OWNER/REPO/pull/NUMBER (GitHub) or .../pulls/NUMBER (Forgejo)", ErrInvalid, rule)
}

// hostError is ErrHostNotConfigured for one host. It names the host, which
// has passed validation, so the user knows what to add.
type hostError struct {
	host string
}

func (e hostError) Error() string {
	return "host " + e.host + " isn't configured; add it in Settings › Forges or with ws config set hosts"
}

func (hostError) Unwrap() error {
	return ErrHostNotConfigured
}

// checkText refuses an empty or long string, and any byte that isn't printable
// ASCII without a space, or is a backslash.
func checkText(s string) error {
	if s == "" || len(s) > maxLength {
		return invalid("it is empty or longer than 2048 bytes")
	}
	for i := range len(s) {
		if c := s[i]; c < 0x21 || c > 0x7e || c == '\\' {
			return invalid("it has a space, a control character, a backslash or a non-ASCII character")
		}
	}
	return nil
}

// cutScheme splits s at "://" and lower-cases the scheme.
func cutScheme(s string) (scheme, rest string, ok bool) {
	scheme, rest, ok = strings.Cut(s, "://")
	return strings.ToLower(scheme), rest, ok
}

// checkScheme accepts https only, and says so for http.
func checkScheme(scheme string, ok bool) error {
	switch {
	case ok && scheme == "https":
		return nil
	case ok && scheme == "http":
		return invalid("it uses http://; use https:// instead")
	}
	return invalid("it doesn't start with https://")
}

// cutQuery drops a query and a fragment.
func cutQuery(s string) string {
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		return s[:i]
	}
	return s
}

// pathOf is the path after the authority, without a query or fragment.
func pathOf(rest string) string {
	_, path, _ := strings.Cut(cutQuery(rest), "/")
	return path
}

func isPullSegment(seg string) bool {
	lower := strings.ToLower(seg)
	return lower == "pull" || lower == "pulls"
}

func startsWithDigit(seg string) bool {
	return seg != "" && seg[0] >= '0' && seg[0] <= '9'
}

// parseHost checks the authority and returns the configured host it names,
// lower-cased, with the default port dropped. The host is checked before the
// path, so an unlisted host is always host_not_configured.
func parseHost(authority string, hosts []config.Host) (config.Host, error) {
	if strings.Contains(authority, "@") {
		return config.Host{}, invalid("it contains a user name or password")
	}
	if strings.ContainsAny(authority, "[]") {
		return config.Host{}, invalid("it has an IPv6 address")
	}
	if strings.Count(authority, ":") > 1 {
		return config.Host{}, invalid("it has more than one port")
	}
	name := strings.ToLower(strings.TrimSuffix(authority, ":443"))
	if strings.HasSuffix(name, ".") {
		return config.Host{}, invalid("the host ends in a dot")
	}
	if err := repo.ValidateHost(name); err != nil {
		return config.Host{}, invalid("the host isn't a valid host name, with an optional port")
	}
	for _, h := range hosts {
		if strings.EqualFold(h.Name, name) {
			return config.Host{Name: name, Kind: h.Kind}, nil
		}
	}
	return config.Host{}, hostError{host: name}
}

// pathSegments splits the path after one trailing "/" and checks each segment.
func pathSegments(path string) ([]string, error) {
	segs := strings.Split(strings.TrimSuffix(path, "/"), "/")
	if len(segs) < minSegments || len(segs) > maxSegments {
		return nil, invalid("it doesn't have the path of a pull request")
	}
	for _, seg := range segs {
		if seg == "." || seg == ".." || !segmentPattern.MatchString(seg) {
			return nil, invalid("a path segment is empty, '.', '..', or has a character a name can't have")
		}
	}
	return segs, nil
}

// buildRef checks the owner, repo, pull request segment and number, and builds
// the ref from them.
func buildRef(host config.Host, segs []string) (Ref, error) {
	forge, ok := forgeFor(host, segs[2])
	if !ok {
		return Ref{}, invalid("the pull request segment isn't the one this host uses: pull for GitHub, pulls for Forgejo")
	}
	number, err := parseNumber(segs[3])
	if err != nil {
		return Ref{}, err
	}
	if strings.HasSuffix(strings.ToLower(segs[1]), ".git") {
		return Ref{}, invalid("the repo name ends in .git")
	}
	id, err := repo.NewID(host.Name, segs[0], segs[1])
	if err != nil {
		return Ref{}, invalid("the owner or repo name isn't valid")
	}
	return Ref{ID: id, Number: number, Forge: forge}, nil
}

// forgeFor says which forge a pull request segment belongs to on this host.
// github.com is always GitHub (ADR 0098); another host follows its kind, and
// an auto host is GitHub for "pull" and Forgejo for "pulls".
func forgeFor(host config.Host, form string) (Forge, bool) {
	form = strings.ToLower(form)
	switch {
	case host.Name == "github.com":
		return GitHub, form == "pull"
	case host.Kind == config.KindGithub:
		return GitHub, form == "pull"
	case host.Kind == config.KindForgejo:
		return Forgejo, form == "pulls"
	case form == "pull":
		return GitHub, true
	case form == "pulls":
		return Forgejo, true
	}
	return "", false
}

// parseNumber accepts 1 to 2147483647 in plain digits, with no leading zero.
func parseNumber(s string) (int, error) {
	if !numberPattern.MatchString(s) {
		return 0, invalid("the number isn't 1 to 2147483647, in digits with no leading zero")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n > maxNumber {
		return 0, invalid("the number isn't 1 to 2147483647, in digits with no leading zero")
	}
	return n, nil
}
