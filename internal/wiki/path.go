package wiki

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const maxSlugBytes = 64

var (
	segmentPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	tagPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9_/-]{0,47}$`)
	slugSeparators = regexp.MustCompile(`[^a-z0-9]+`)
)

// ValidPath is nil when p is a page path: 1 to MaxPathSegments segments of
// [a-z0-9._-] starting with a letter or digit, at most MaxPathBytes in all,
// with no segment "." or ".." and none ending in ".md". Otherwise it wraps
// ErrInvalid and says why.
func ValidPath(p string) error {
	if len(p) > MaxPathBytes {
		return fmt.Errorf("path is over %d bytes: %w", MaxPathBytes, ErrInvalid)
	}
	segments := strings.Split(p, "/")
	if len(segments) > MaxPathSegments {
		return fmt.Errorf("path has more than %d segments: %w", MaxPathSegments, ErrInvalid)
	}
	for _, segment := range segments {
		if err := validSegment(segment); err != nil {
			return err
		}
	}
	return nil
}

func validSegment(segment string) error {
	if !segmentPattern.MatchString(segment) {
		return fmt.Errorf("path segment %q is not a name of up to %d bytes: %w", segment, MaxSegmentBytes, ErrInvalid)
	}
	if strings.HasSuffix(segment, ".md") {
		return fmt.Errorf("path segment %q ends in .md: %w", segment, ErrInvalid)
	}
	return nil
}

// Slugify turns a title into a path segment: ASCII, lower case, runs of other
// characters as "-", at most 64 bytes, and "page" when nothing is left.
func Slugify(title string) string {
	ascii := strings.Map(asciiOnly, norm.NFKD.String(title))
	slug := strings.Trim(slugSeparators.ReplaceAllString(strings.ToLower(ascii), "-"), "-")
	if len(slug) > maxSlugBytes {
		slug = strings.Trim(slug[:maxSlugBytes], "-")
	}
	if slug == "" {
		return "page"
	}
	return slug
}

func asciiOnly(r rune) rune {
	if r >= utf8.RuneSelf {
		return -1
	}
	return r
}

// ValidTag reports whether t matches ^[a-z0-9][a-z0-9_/-]{0,47}$.
func ValidTag(t string) bool {
	return tagPattern.MatchString(t)
}
