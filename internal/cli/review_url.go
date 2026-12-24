package cli

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/claude"
	"github.com/bobcob7/workspaces/internal/gh"
	"github.com/bobcob7/workspaces/internal/prurl"
	"github.com/bobcob7/workspaces/internal/repo"
)

// isolationFlag keeps the reviewed repo's own settings, hooks, and permission
// rules out of an isolated review's claude (ADR 0098). Claude Code records it
// with a background session's other flags, so respawning one keeps it.
const isolationFlag = "--setting-sources=user"

// bypassMode is the permission mode an isolated review never runs with.
const bypassMode = "bypassPermissions"

// isolatedBranchPattern is the branch names an isolated review puts in its
// prompts, which hold shell commands (ADR 0098).
var isolatedBranchPattern = regexp.MustCompile(`^[A-Za-z0-9._/+@#-]{1,255}$`)

// applyPRURL fills ref, spec, pr and isolated when opts.spec is a pull request
// URL, and refuses --base without a Forgejo one. It makes no requests, so an
// unconfigured host stops the command before anything is read or created.
func (a *App) applyPRURL(opts *reviewStartOptions) error {
	if !prurl.Is(opts.spec) {
		if opts.base != "" {
			return usageErrorf("--base goes with a Forgejo pull request URL")
		}
		return nil
	}
	if opts.pr != 0 {
		return usageErrorf("a pull request URL names the pull request; leave --pr off")
	}
	ref, err := prurl.Parse(opts.spec, a.config.EffectiveHosts())
	if err != nil {
		return prURLError(err)
	}
	if opts.base != "" && ref.Forge != prurl.Forgejo {
		return usageErrorf("--base goes with a Forgejo pull request URL; a GitHub pull request's base is read with gh")
	}
	opts.ref, opts.spec, opts.pr, opts.isolated = &ref, ref.Spec(), ref.Number, true
	return nil
}

// checkIsolatedArgs refuses the arguments for claude that would undo an
// isolated review: another --setting-sources, bypassPermissions by flag or by
// --settings, and the --dangerously flags. args include the focus, since
// splitFocus takes the value of a trailing "--permission-mode VALUE" for it.
func checkIsolatedArgs(args []string) error {
	for i, arg := range args {
		name, value, joined := strings.Cut(arg, "=")
		if !joined && i+1 < len(args) {
			value = args[i+1]
		}
		switch {
		case name == "--setting-sources", strings.HasPrefix(name, "--dangerously-"), strings.HasPrefix(name, "--allow-dangerously-"):
			return usageErrorf("%s can't be passed to claude in an isolated review", name)
		case name == "--permission-mode" && value == bypassMode:
			return usageErrorf("an isolated review never runs with %s", bypassMode)
		}
	}
	return checkIsolatedSettings(args)
}

// checkIsolatedSettings refuses a --settings that sets bypassPermissions as
// the default permission mode.
func checkIsolatedSettings(args []string) error {
	settings, _, err := claude.SplitSettings(args)
	if err != nil {
		return domainError(err)
	}
	permissions, _ := settings["permissions"].(map[string]any)
	if permissions["defaultMode"] == bypassMode {
		return usageErrorf("an isolated review never runs with %s, which --settings sets", bypassMode)
	}
	return nil
}

// reviewPR is the pull request a review covers, or nil for a commit: read
// with git for a Forgejo URL, else with gh for --pr or a GitHub URL.
func (a *App) reviewPR(ctx context.Context, id repo.ID, opts *reviewStartOptions) (*gh.PR, error) {
	var pr gh.PR
	var err error
	switch {
	case opts.ref != nil && opts.ref.Forge == prurl.Forgejo:
		pr, err = a.forgejoPR(ctx, id, opts)
	case opts.pr != 0:
		if pr, err = a.gh.PRView(ctx, id.String(), opts.pr); err != nil {
			err = domainError(err)
		}
	default:
		return nil, nil //nolint:nilnil // a review of a commit has no pull request.
	}
	if err != nil {
		return nil, err
	}
	if opts.ref != nil {
		pr.URL = opts.ref.URL()
	}
	if opts.isolated {
		if err = isolatePR(&pr); err != nil {
			return nil, err
		}
	}
	return &pr, nil
}

// forgejoPR is what ws can learn about a Forgejo pull request with git alone:
// its head, and a base that is --base or else the default branch. ws holds no
// Forgejo token, so there is no title.
func (a *App) forgejoPR(ctx context.Context, id repo.ID, opts *reviewStartOptions) (gh.PR, error) {
	head, err := a.cache.PullHead(ctx, id, opts.ref.Number)
	if err != nil {
		return gh.PR{}, domainError(err)
	}
	base, err := a.forgejoBase(ctx, id, opts.base)
	if err != nil {
		return gh.PR{}, err
	}
	name := fmt.Sprintf("pull/%d/head", opts.ref.Number)
	return gh.PR{Number: opts.ref.Number, HeadRefOid: head, HeadRefName: name, BaseRefName: base}, nil
}

// forgejoBase is the branch a Forgejo pull request is compared with: the one
// named, or the default branch, with a warning that it was assumed.
func (a *App) forgejoBase(ctx context.Context, id repo.ID, named string) (string, error) {
	if named != "" && !isolatedBranchPattern.MatchString(named) {
		return "", usageErrorf("--base takes a branch of letters, digits, and ._/+@#-")
	}
	resolved, err := a.cache.ResolveRef(ctx, id, named)
	if err != nil {
		return "", domainError(err)
	}
	if resolved.Kind != cache.RefBranch {
		return "", newError(codeRefNotFound, fmt.Errorf("%s has no branch %q", id, resolved.Name))
	}
	if named == "" {
		a.warned = append(a.warned, fmt.Sprintf("ws can't read a Forgejo pull request's base; compared with the default branch %s. Name another with --base", resolved.Name))
	}
	return resolved.Name, nil
}

// isolatePR keeps a stranger's text out of the prompts. The title is
// dropped, since it would read as part of ws's own instructions. The branch
// names go into shell commands: a base with other characters is refused,
// and such a head branch is named pull/<n>/head.
func isolatePR(pr *gh.PR) error {
	if !isolatedBranchPattern.MatchString(pr.BaseRefName) {
		return usageErrorf("an isolated review needs a base branch of letters, digits, and ._/+@#-; pull request #%d's has other characters", pr.Number)
	}
	if !isolatedBranchPattern.MatchString(pr.HeadRefName) {
		pr.HeadRefName = fmt.Sprintf("pull/%d/head", pr.Number)
	}
	pr.Title = ""
	return nil
}

// isolatedClaudeArgs is args with the isolation flag first, where no option of
// the caller's can take it as a value.
func isolatedClaudeArgs(isolated bool, args []string) []string {
	if !isolated {
		return args
	}
	return slices.Concat([]string{isolationFlag}, args)
}
