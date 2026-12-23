package cache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bobcob7/workspaces/internal/repo"
)

// ErrPullNotFound means upstream has no head ref for a pull request.
var ErrPullNotFound = errors.New("no such pull request")

// PullHead is the head commit of pull request number: refs/pull/<n>/head of
// the cached repo's origin, from `git ls-remote -q origin refs/pull/<n>/head`.
// No such ref is ErrPullNotFound; any other git failure is ErrFetchFailed. It
// uses the user's own git credentials, so ws holds no forge token (ADR 0098).
func (c *Cache) PullHead(ctx context.Context, id repo.ID, number int) (string, error) {
	c.startOp()
	if !c.exists(id) {
		return "", fmt.Errorf("%w: %s isn't cached", ErrRepoNotFound, id)
	}
	ref := "refs/pull/" + strconv.Itoa(number) + "/head"
	out, err := c.git.Run(ctx, c.Path(id), "ls-remote", "-q", "origin", ref)
	if err != nil {
		return "", fmt.Errorf("%w: %s: reading %s: %w", ErrFetchFailed, id, ref, err)
	}
	return pullHash(string(out), id, ref)
}

// pullHash reads ref's hash from ls-remote's output. git matches the pattern
// against the end of a ref name, so only the line naming ref itself counts.
// The output is the server's, so anything but a full hash is refused.
func pullHash(out string, id repo.ID, ref string) (string, error) {
	for line := range strings.Lines(out) {
		hash, name, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
		if !ok || name != ref {
			continue
		}
		if len(hash) != fullHashLen || !isHex(hash) {
			return "", fmt.Errorf("%w: %s: %s isn't a commit hash", ErrFetchFailed, id, ref)
		}
		return hash, nil
	}
	return "", fmt.Errorf("%w: %s has no %s", ErrPullNotFound, id, ref)
}
