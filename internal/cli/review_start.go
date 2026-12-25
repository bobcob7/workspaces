package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/cache"
	"github.com/bobcob7/workspaces/internal/gh"
	"github.com/bobcob7/workspaces/internal/prurl"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review"
	"github.com/bobcob7/workspaces/internal/review/guide"
	"github.com/bobcob7/workspaces/internal/review/profile"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/review/start"
	"github.com/bobcob7/workspaces/internal/review/store"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// requesterNone is --requester's value for a review nobody asked for.
const requesterNone = "none"

type reviewStartOptions struct {
	name       string
	offline    bool
	pr         int
	profiles   []string
	auto       []string
	requester  string
	spec       string
	claudeArgs []string
	focus      string
	env        string
	// ref is the pull request URL spec held, set by applyPRURL.
	ref      *prurl.Ref
	isolated bool
	base     string
	// reuse, when set, finds a review already started for the target, which
	// beginReview returns instead of starting another (ws machine review).
	reuse func(*reviewTarget) (string, *record.Record, error)
}

func (a *App) newReviewStartCmd() *cobra.Command {
	var opts reviewStartOptions
	cmd := &cobra.Command{
		Use:   "start [OPTIONS] <SPEC|PR-URL> [-- <CLAUDE ARGS>... [<FOCUS>]]",
		Short: "Start a review of a pull request or commit",
		Args:  allArgs(oneSpecBeforeDash, noSettingsAfterDash),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			specs, after := splitAtDash(cmd, args)
			opts.spec = specs[0]
			opts.claudeArgs, opts.focus = splitFocus(after)
			if err := a.applyPRURL(&opts); err != nil {
				return err
			}
			env, err := a.reviewEnv(opts.env, opts.requester)
			if err != nil {
				return err
			}
			if env != "" {
				return a.runRemoteReviewStart(cmd.Context(), env, &opts)
			}
			return a.runReviewStart(cmd.Context(), &opts)
		})),
	}
	addCreateFlags(cmd, &opts.name, &opts.offline)
	cmd.Flags().IntVar(&opts.pr, "pr", 0, "review this pull request's head; the spec has no @ref")
	cmd.Flags().StringArrayVar(&opts.profiles, "profile", nil, "review with this profile, NAME or NAME:MODEL; repeatable")
	cmd.Flags().StringArrayVar(&opts.auto, "auto", nil, "review with this profile if the changed files match it, NAME or NAME:MODEL; repeatable")
	cmd.Flags().StringVar(&opts.requester, "requester", "", "the workspace asking for the review, or none; default: the one ws runs in")
	cmd.Flags().BoolVar(&opts.isolated, "isolated", false, "keep the repo's settings and hooks out of the reviewers' claude; always set for a pull request URL")
	cmd.Flags().StringVar(&opts.base, "base", "", "the base branch of a Forgejo pull request URL; default: the default branch")
	cmd.Flags().StringVar(&opts.env, "env", "", "start the review on this environment (ws env list); for people and the desktop app; default: local")
	return cmd
}

// oneSpecBeforeDash requires exactly one repo spec before "--".
func oneSpecBeforeDash(cmd *cobra.Command, args []string) error {
	specs, _ := splitAtDash(cmd, args)
	return oneSpec(cmd, specs)
}

// splitFocus separates the requester's focus, the last argument after
// "--" when it isn't an option, from the options for claude.
func splitFocus(after []string) (claudeArgs []string, focus string) {
	if len(after) == 0 || strings.HasPrefix(after[len(after)-1], "-") {
		return after, ""
	}
	return after[:len(after)-1], after[len(after)-1]
}

// reviewStartJSON is ws review start's output: ws claude's, plus the
// record and the command that waits for the report (ADR 0039).
type reviewStartJSON struct {
	claudeResult

	Review      record.Record `json:"review"`
	WaitCommand string        `json:"wait_command"`
	Isolated    bool          `json:"isolated"`
}

// reviewTarget is what a review covers, resolved before anything is
// created.
type reviewTarget struct {
	id     repo.ID
	commit string
	// base is the pull request's base branch, or empty for a commit.
	base string
	pr   *gh.PR
}

// startedReview is a review whose agent has started.
type startedReview struct {
	ws      workspace.Workspace
	session string
	rec     record.Record
	// already is set when the review was found by opts.reuse, not started.
	already bool
}

// runReviewStart starts a review and prints it.
func (a *App) runReviewStart(ctx context.Context, opts *reviewStartOptions) error {
	started, err := a.beginReview(ctx, opts)
	if err != nil {
		return err
	}
	return a.printReviewStart(&started, opts.isolated)
}

// beginReview resolves what to review, chooses its profiles, and starts its
// agent in a new workspace whose review record is written before the
// workspace is moved into place (ADRs 0022, 0038, 0039). A pull request URL
// must have been through applyPRURL.
func (a *App) beginReview(ctx context.Context, opts *reviewStartOptions) (startedReview, error) {
	explicit, auto, err := parseChoices(opts.profiles, opts.auto)
	if err != nil {
		return startedReview{}, err
	}
	if opts.isolated {
		if err = checkIsolatedArgs(append(slices.Clone(opts.claudeArgs), opts.focus)); err != nil {
			return startedReview{}, err
		}
	}
	if err = a.claude.Check(ctx); err != nil {
		return startedReview{}, domainError(err)
	}
	requester, err := a.reviewRequester(opts.requester)
	if err != nil {
		return startedReview{}, err
	}
	target, err := a.reviewTarget(ctx, opts)
	if err != nil {
		return startedReview{}, err
	}
	if found, ok, reuseErr := reuseStarted(opts, &target); ok || reuseErr != nil {
		return found, reuseErr
	}
	rec, err := a.chooseProfiles(ctx, &target, explicit, auto)
	if err != nil {
		return startedReview{}, err
	}
	rec.Requester, rec.StartedAt, rec.Isolated = requester, a.now(), opts.isolated
	args, err := a.reviewAgentArgs(&rec, &target, opts)
	if err != nil {
		return startedReview{}, err
	}
	return a.startReview(ctx, &rec, &target, opts, args)
}

// reuseStarted is the review opts.reuse finds for target, if there is one:
// it starts nothing, and reports ok. Without a reuse hook, nothing is found.
func reuseStarted(opts *reviewStartOptions, target *reviewTarget) (startedReview, bool, error) {
	if opts.reuse == nil {
		return startedReview{}, false, nil
	}
	id, rec, err := opts.reuse(target)
	if err != nil || id == "" {
		return startedReview{}, false, err
	}
	return startedReview{ws: workspace.Workspace{ID: id}, rec: *rec, already: true}, true, nil
}

// parseChoices reads --profile's and --auto's values.
func parseChoices(profiles, auto []string) (explicit, autoChoices []start.Choice, err error) {
	parse := func(values []string) ([]start.Choice, error) {
		choices := make([]start.Choice, 0, len(values))
		for _, v := range values {
			c, parseErr := start.ParseChoice(v)
			if parseErr != nil {
				return nil, newError(codeUsage, parseErr)
			}
			choices = append(choices, c)
		}
		return choices, nil
	}
	if explicit, err = parse(profiles); err != nil {
		return nil, nil, err
	}
	if autoChoices, err = parse(auto); err != nil {
		return nil, nil, err
	}
	return explicit, autoChoices, nil
}

// reviewRequester is the workspace asking for the review (ADR 0039):
// --requester's, "" for none, or by default the workspace ws runs in, ""
// outside one. It is also the review's parent (ADR 0044).
func (a *App) reviewRequester(flag string) (string, error) {
	return a.enclosingOr(flag)
}

// enclosingOr is the workspace flag names, "" for none, or without one
// the workspace ws runs in, "" outside one: --requester's and --parent's
// rule (ADRs 0039, 0044).
func (a *App) enclosingOr(flag string) (string, error) {
	if flag == requesterNone {
		return "", nil
	}
	if flag != "" {
		ws, err := a.workspaces.Find(flag)
		if err != nil {
			return "", domainError(err)
		}
		return ws.ID, nil
	}
	dir, err := a.getwd()
	if err != nil {
		return "", fmt.Errorf("finding the working directory: %w", err)
	}
	ws, err := a.workspaces.Containing(dir)
	if errors.Is(err, workspace.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return ws.ID, nil
}

// reviewTarget resolves the repo, brings its cache up to date unless
// --offline, and resolves the commit: the pull request's head with --pr or a
// pull request URL, else the spec's ref.
func (a *App) reviewTarget(ctx context.Context, opts *reviewStartOptions) (reviewTarget, error) {
	sp, err := repo.ParseSpec(opts.spec)
	if err != nil {
		return reviewTarget{}, newError(codeSpecInvalid, err)
	}
	if opts.pr != 0 && sp.Ref != "" {
		return reviewTarget{}, usageErrorf("--pr reviews the pull request's head; leave @%s off the spec", sp.Ref)
	}
	if opts.pr < 0 {
		return reviewTarget{}, usageErrorf("--pr needs a pull request number, got %d", opts.pr)
	}
	res, err := a.cachedRepo(ctx, &sp, opts.offline)
	if err != nil {
		return reviewTarget{}, err
	}
	target := reviewTarget{id: res.ID}
	ref := sp.Ref
	if target.pr, err = a.reviewPR(ctx, res.ID, opts); err != nil {
		return reviewTarget{}, err
	}
	if pr := target.pr; pr != nil {
		target.base, ref = pr.BaseRefName, pr.HeadRefOid
	}
	resolved, err := a.cache.ResolveRef(ctx, res.ID, ref)
	if err != nil {
		return reviewTarget{}, domainError(err)
	}
	target.commit = resolved.Commit
	return target, nil
}

// cachedRepo resolves sp, then clones it into the cache or fetches it,
// unless offline, which only looks it up.
func (a *App) cachedRepo(ctx context.Context, sp *repo.Spec, offline bool) (cache.Resolution, error) {
	if offline {
		res, err := a.cache.Lookup(ctx, sp)
		return res, domainErrorOrNil(err)
	}
	res, err := a.cache.Resolve(ctx, sp)
	if err != nil {
		return cache.Resolution{}, domainError(err)
	}
	if !res.Cached {
		_, err = a.cache.Add(ctx, res.ID, res.Upstream)
	} else {
		err = a.cache.Fetch(ctx, res.ID)
	}
	return res, domainErrorOrNil(err)
}

func domainErrorOrNil(err error) error {
	if err == nil {
		return nil
	}
	return domainError(err)
}

// chooseProfiles lists the files the review covers and chooses its
// profiles from them, the profiles' settings, and the flags (ADR 0038).
// The record it returns has everything but the requester and start time.
func (a *App) chooseProfiles(ctx context.Context, target *reviewTarget, explicit, auto []start.Choice) (record.Record, error) {
	files, err := a.cache.ChangedFiles(ctx, target.id, target.base, target.commit)
	if err != nil {
		return record.Record{}, domainError(err)
	}
	if pr := target.pr; pr != nil && len(files) == 0 {
		a.warned = append(a.warned, fmt.Sprintf("pull request #%d has no changes against %s; it may be merged already", pr.Number, target.base))
	}
	profiles, err := a.reviewProfiles()
	if err != nil {
		return record.Record{}, err
	}
	chosen, err := start.Choose(&start.Request{Profiles: profiles, Config: a.config.Review.Profiles, Explicit: explicit, Auto: auto, Files: files})
	if errors.Is(err, start.ErrUnknownProfile) {
		return record.Record{}, newError(codeProfileUnknown, err)
	}
	if err != nil {
		return record.Record{}, newError(codeUsage, err)
	}
	rec := record.Record{Repo: target.id.String(), Ref: target.commit, Profiles: chosen}
	if pr := target.pr; pr != nil {
		rec.PR = &record.PR{Number: pr.Number, URL: pr.URL, Base: pr.BaseRefName, HeadBranch: pr.HeadRefName, CrossRepository: pr.IsCrossRepository}
	}
	return rec, nil
}

// reviewProfiles lists every profile, warning about the user's files that
// couldn't be read.
func (a *App) reviewProfiles() ([]profile.Profile, error) {
	profiles, broken, err := profile.NewSet(a.paths.ReviewProfiles).List()
	if err != nil {
		return nil, err
	}
	for _, file := range broken {
		a.warned = append(a.warned, fmt.Sprintf("skipped review profile %s: it couldn't be read or parsed", file))
	}
	return profiles, nil
}

// reviewAgentArgs are the review agent's arguments for claude: --agents
// with a subagent per profile, the caller's options, and the prompt last
// (ADR 0038).
func (a *App) reviewAgentArgs(rec *record.Record, target *reviewTarget, opts *reviewStartOptions) ([]string, error) {
	if slices.ContainsFunc(opts.claudeArgs, func(arg string) bool { return arg == "--agents" || strings.HasPrefix(arg, "--agents=") }) {
		return nil, usageErrorf("--agents can't be passed to claude through ws review start; ws defines the review's subagents")
	}
	prompt := &review.Prompt{
		Repo: rec.Repo, Ref: rec.Ref, Focus: opts.focus, Isolated: opts.isolated,
		Dir: workspace.PromptPath(workspace.RepoFolder(target.id)),
	}
	if pr := target.pr; pr != nil {
		prompt.PR = &review.PromptPR{Number: pr.Number, Title: pr.Title, URL: pr.URL, Base: pr.BaseRefName, HeadBranch: pr.HeadRefName}
	}
	loaded := make([]profile.Profile, 0, len(rec.Profiles))
	for _, p := range rec.Profiles {
		lp, err := a.loadReviewProfile(p.Name)
		if err != nil {
			return nil, err
		}
		loaded = append(loaded, lp)
		prompt.Subagents = append(prompt.Subagents, start.SubagentName(p.Name))
		prompt.Profiles = append(prompt.Profiles, review.PromptProfile{Name: lp.Name, Description: lp.Description})
	}
	subagents := make([]start.Subagent, 0, len(rec.Profiles))
	for i, p := range rec.Profiles {
		text, err := subagentPrompt(prompt, &loaded[i])
		if err != nil {
			return nil, err
		}
		subagents = append(subagents, start.Subagent{Profile: p, Prompt: text})
	}
	agents, err := start.Agents(subagents)
	if err != nil {
		return nil, err
	}
	agentPrompt, err := review.AgentPrompt(prompt)
	if err != nil {
		return nil, err
	}
	claudeArgs := isolatedClaudeArgs(opts.isolated, opts.claudeArgs)
	return slices.Concat([]string{"--agents", agents}, claudeArgs, []string{agentPrompt}), nil
}

// loadReviewProfile reads the profile named name, the user's or the
// built-in.
func (a *App) loadReviewProfile(name string) (profile.Profile, error) {
	p, ok, err := profile.NewSet(a.paths.ReviewProfiles).Load(name)
	if err != nil {
		return profile.Profile{}, newError(codeConfigInvalid, err)
	}
	if !ok {
		return profile.Profile{}, newError(codeProfileUnknown, fmt.Errorf("no profile named %q", name))
	}
	return p, nil
}

// subagentPrompt is what ws review prime --profile prints for p, followed
// by the subagent's task.
func subagentPrompt(prompt *review.Prompt, p *profile.Profile) (string, error) {
	task, err := review.SubagentTask(prompt, p.Name)
	if err != nil {
		return "", err
	}
	return guide.PrimeWithProfile(p) + "\n" + task, nil
}

// startReview creates the review workspace at the commit, writing rec
// before the workspace is moved into place, and hands it to the review
// agent as ws claude does. The cache is already up to date, so creating
// doesn't fetch again.
func (a *App) startReview(ctx context.Context, rec *record.Record, target *reviewTarget, opts *reviewStartOptions, args []string) (startedReview, error) {
	name := opts.name
	if name == "" {
		number := 0
		if target.pr != nil {
			number = target.pr.Number
		}
		name = start.Name(target.id.Name, number, target.commit)
	}
	// Spec is the URL form for a host with a port, which host/owner/name
	// would read as an scp-style URL.
	sp, err := repo.ParseSpec(prurl.Ref{ID: target.id}.Spec() + "@" + target.commit)
	if err != nil {
		return startedReview{}, err
	}
	runs := store.New(a.paths.Reviews)
	var saved string
	prepare := func(ws *workspace.Workspace) error {
		if writeErr := record.Write(record.Path(a.paths.State, ws.ID), rec); writeErr != nil {
			return writeErr
		}
		saved = ws.ID
		return runs.SaveRun(ws.ID, rec)
	}
	ws, lock, err := a.workspaces.Create(ctx, workspace.CreateOptions{Name: name, Specs: []repo.Spec{sp}, Offline: true, Parent: rec.Requester, Prepare: prepare, Environment: a.environment})
	if err != nil {
		a.dropRun(runs, saved, rec)
		a.printWarnings()
		return startedReview{}, domainError(err)
	}
	defer lock.Unlock()
	started, _, err := a.handOff(ctx, &ws, args, "", false)
	if err != nil {
		a.dropRun(runs, ws.ID, rec)
		return startedReview{}, err
	}
	lock.Unlock()
	if written, err := record.Read(record.Path(a.paths.State, ws.ID)); err == nil {
		rec = &written
	} else {
		a.warned = append(a.warned, fmt.Sprintf("couldn't read the review record back: %v", err))
	}
	return startedReview{ws: ws, session: started.ID, rec: *rec}, nil
}

// printReviewStart prints ws claude's line and the wait command, or with
// --json the result object.
func (a *App) printReviewStart(started *startedReview, isolated bool) error {
	ws := &started.ws
	if !a.global.json {
		if err := a.printClaudeResult(ws, started.session, nil); err != nil {
			return err
		}
		fmt.Fprintf(a.stdout, "wait for the report: ws review wait %s\n", ws.ID)
		return nil
	}
	return a.writeJSON(reviewStartJSON{
		claudeResult: a.claudeResultOf(ws, started.session),
		Review:       started.rec,
		WaitCommand:  "ws review wait --json " + ws.ID,
		Isolated:     isolated,
	})
}

// dropRun removes the run record of a review that didn't start, so the
// store doesn't list it (ADR 0045). A failure is a warning.
func (a *App) dropRun(runs *store.Store, id string, rec *record.Record) {
	if id == "" {
		return
	}
	if err := runs.DropRun(id, rec); err != nil {
		a.warned = append(a.warned, fmt.Sprintf("couldn't remove review run %s's record: %v", id, err))
	}
}
