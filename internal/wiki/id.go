package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
)

const (
	idPrefix = "wp-"
	idBytes  = 6
)

var idPattern = regexp.MustCompile(`^wp-[0-9a-f]{12}$`)

// NewID draws a page id: "wp-" and 12 hex digits from six bytes of random.
func NewID(random io.Reader) (string, error) {
	buf := make([]byte, idBytes)
	if _, err := io.ReadFull(random, buf); err != nil {
		return "", fmt.Errorf("drawing a page id: %w", err)
	}
	return idPrefix + hex.EncodeToString(buf), nil
}

// ValidID reports whether id matches ^wp-[0-9a-f]{12}$.
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

// ProvisionalID is the id of a page that has none: "wp-" and the first 12 hex
// digits of SHA-256 over the scope, a newline and the path.
func ProvisionalID(scope Scope, path string) string {
	sum := sha256.Sum256([]byte(scope.String() + "\n" + path))
	return idPrefix + hex.EncodeToString(sum[:idBytes])
}
