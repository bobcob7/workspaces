package git

import "context"

// Diff runs git's diff of the merge-base of base and head against head in
// dir (`base...head`), with rename detection and without colour, external
// diff drivers or textconv filters. base and head must already be checked by
// the caller; they are passed after no option, so a ref that looks like a
// flag is the caller's to refuse. Only the first maxBytes of the diff are
// returned.
func (r *Runner) Diff(ctx context.Context, dir, base, head string, maxBytes int) (string, error) {
	if dir == "" {
		return "", errNoDir
	}
	if err := r.ensureVersion(ctx); err != nil {
		return "", err
	}
	out, err := r.execLimit(ctx, dir, []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", base + "..." + head, "--"}, maxBytes)
	return string(out), err
}
