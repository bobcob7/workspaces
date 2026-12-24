package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/prurl"
	"github.com/bobcob7/workspaces/internal/review/record"
	"github.com/bobcob7/workspaces/internal/review/store"
)

// machineModelPattern is the --model names ws machine review takes.
var machineModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\[\]-]{0,127}$`)

// errMachineReviewURL is the refusal of a spec that isn't a pull request URL.
// It doesn't repeat the spec, which may hold a password or token.
var errMachineReviewURL = errors.New("ws machine review start takes a pull request URL, such as https://HOST/OWNER/REPO/pull/N, on a host in your config")

// machineReviewWaitName is the command that waits, as the timeout names it.
const machineReviewWaitName = "ws machine review wait"

// machineReviewOptions are ws machine review start's flags and its URL.
type machineReviewOptions struct {
	url, model, focus, base string
	profiles, auto          []string
	again                   bool
}

// machineReviewJSON is ws machine review start's output (ADR 0098).
type machineReviewJSON struct {
	ID          string                 `json:"id"`
	Already     bool                   `json:"already"`
	URL         string                 `json:"url"`
	Repo        string                 `json:"repo"`
	Number      int                    `json:"number"`
	Head        string                 `json:"head"`
	Base        string                 `json:"base"`
	Profiles    []machineReviewProfile `json:"profiles"`
	WaitCommand string                 `json:"wait_command"`
	Warnings    []string               `json:"warnings"`
}

// machineReviewProfile is one profile of a machine review's output.
type machineReviewProfile struct {
	Name  string `json:"name"`
	Model string `json:"model"`
	Auto  bool   `json:"auto"`
}

// newMachineReviewCmd is ws machine review: an agent's own review of a pull
// request URL, and the wait for its report (ADR 0098).
func (a *App) newMachineReviewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "review <OP>",
		Short: "Start a review of a pull request URL, and wait for its report",
		Args:  knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(a.newMachineReviewStartCmd(), a.newMachineReviewWaitCmd())
	return cmd
}

func (a *App) newMachineReviewStartCmd() *cobra.Command {
	var opts machineReviewOptions
	cmd := &cobra.Command{
		Use:   "start [--profile P]... [--auto P]... [--model M] [--focus TEXT] [--base B] [--again] <PR-URL>",
		Short: "Start an isolated review of a pull request URL, owned by your workspace",
		Args:  machineReviewArgs("a pull request URL"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			opts.url = args[0]
			return a.runMachineReviewStart(cmd.Context(), &opts)
		})),
	}
	cmd.Flags().StringArrayVar(&opts.profiles, "profile", nil, "review with this profile, NAME or NAME:MODEL; repeatable")
	cmd.Flags().StringArrayVar(&opts.auto, "auto", nil, "review with this profile if the changed files match it, NAME or NAME:MODEL; repeatable")
	cmd.Flags().StringVar(&opts.model, "model", "", "the model the review's claude runs with")
	cmd.Flags().StringVar(&opts.focus, "focus", "", "what the reviewers should look at most, 1 to 64 KiB, not starting with -")
	cmd.Flags().StringVar(&opts.base, "base", "", "the base branch of a Forgejo pull request URL; default: the default branch")
	cmd.Flags().BoolVar(&opts.again, "again", false, "start another review even if this head is already being reviewed")
	return cmd
}

func (a *App) newMachineReviewWaitCmd() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "wait [--timeout <DURATION>] <ID>",
		Short: "Wait for a review you asked for, then print its report",
		Args:  machineReviewArgs("a review ID"),
		RunE: runE(a.withConfigUnswept(func(cmd *cobra.Command, args []string) error {
			return a.runMachineReviewWait(cmd.Context(), args[0], timeout)
		})),
	}
	cmd.Flags().DurationVar(&timeout, "timeout", defaultMachineWaitTimeout, "give up after this long, such as 90m")
	return cmd
}

// machineReviewArgs takes exactly one argument, and refuses anything after
// "--", which ws machine review doesn't pass on to claude.
func machineReviewArgs(what string) cobra.PositionalArgs {
	exact := exactArgs(1, what)
	return func(cmd *cobra.Command, args []string) error {
		if cmd.ArgsLenAtDash() >= 0 {
			return usageErrorf("%s takes no arguments after --", commandName(cmd))
		}
		return exact(cmd, args)
	}
}

// runMachineReviewStart starts the review of the pull request URL for the
// caller, or returns the review already started for its head (ADR 0098).
func (a *App) runMachineReviewStart(ctx context.Context, opts *machineReviewOptions) error {
	caller, err := a.caller()
	if err != nil {
		return err
	}
	if err = a.checkNotReviewer(caller); err != nil {
		return err
	}
	if !prurl.Is(opts.url) {
		return newError(codePRURLInvalid, errMachineReviewURL)
	}
	start := machineReviewStartOptions(opts, caller, a.reuseReview(ctx, caller, opts.again))
	if err = a.applyPRURL(&start); err != nil {
		return err
	}
	if err = checkMachineReviewFlags(opts); err != nil {
		return err
	}
	started, err := a.beginReview(ctx, &start)
	if err != nil {
		return err
	}
	if started.already {
		a.warnIgnoredOptions(opts)
	}
	return a.printMachineReview(&started)
}

// machineReviewStartOptions are the review options for the caller's review
// of the URL: the flags, the caller as requester, and --model as claude's.
func machineReviewStartOptions(opts *machineReviewOptions, requester string, reuse func(*reviewTarget) (string, *record.Record, error)) reviewStartOptions {
	start := reviewStartOptions{
		spec:      opts.url,
		profiles:  opts.profiles,
		auto:      opts.auto,
		requester: requester,
		focus:     opts.focus,
		base:      opts.base,
		reuse:     reuse,
	}
	if opts.model != "" {
		start.claudeArgs = []string{"--model", opts.model}
	}
	return start
}

// checkMachineReviewFlags refuses a --model or --focus the review can't take.
func checkMachineReviewFlags(opts *machineReviewOptions) error {
	if opts.model != "" && !machineModelPattern.MatchString(opts.model) {
		return usageErrorf("--model takes a model name of letters, digits, and ._:/[]- up to 128 bytes")
	}
	if err := checkProfileModels("--profile", opts.profiles); err != nil {
		return err
	}
	if err := checkProfileModels("--auto", opts.auto); err != nil {
		return err
	}
	if opts.focus != "" && (len(opts.focus) > envproto.MaxFocusBytes || strings.HasPrefix(opts.focus, "-")) {
		return usageErrorf("--focus must be 1 to %d bytes and not start with -", envproto.MaxFocusBytes)
	}
	return nil
}

// checkProfileModels refuses a NAME:MODEL value of flag whose model --model
// wouldn't take.
func checkProfileModels(flag string, values []string) error {
	for _, v := range values {
		if _, model, ok := strings.Cut(v, ":"); ok && !machineModelPattern.MatchString(model) {
			return usageErrorf("%s's model takes letters, digits, and ._:/[]- up to 128 bytes", flag)
		}
	}
	return nil
}

// checkNotReviewer refuses a caller that is itself a review: a reviewer
// can't start one (ADR 0098).
func (a *App) checkNotReviewer(caller string) error {
	_, err := record.Read(record.Path(a.paths.State, caller))
	if err == nil {
		return usageErrorf("a reviewer can't start a review")
	}
	if errors.Is(err, record.ErrNotFound) {
		return nil
	}
	return fmt.Errorf("reading the review record: %w", err)
}

// warnIgnoredOptions warns that the options given to a call that returned an
// earlier review changed nothing.
func (a *App) warnIgnoredOptions(opts *machineReviewOptions) {
	var given []string
	for _, option := range []struct {
		flag string
		set  bool
	}{
		{"--profile", len(opts.profiles) > 0},
		{"--auto", len(opts.auto) > 0},
		{"--model", opts.model != ""},
		{"--focus", opts.focus != ""},
		{"--base", opts.base != ""},
	} {
		if option.set {
			given = append(given, option.flag)
		}
	}
	if len(given) > 0 {
		a.warned = append(a.warned, fmt.Sprintf("returned the review already started for this head, so %s was ignored; --again starts a new review with it", strings.Join(given, ", ")))
	}
}

// reuseReview finds the newest review the requester already started for a
// target's repo, pull request and head that can still give its report,
// unless again asks for another one.
func (a *App) reuseReview(ctx context.Context, requester string, again bool) func(*reviewTarget) (string, *record.Record, error) {
	if again {
		return nil
	}
	return func(target *reviewTarget) (string, *record.Record, error) {
		runs, err := store.New(a.paths.Reviews).Runs(nil)
		if err != nil {
			return "", nil, err
		}
		for i := range runs {
			if !sameReview(&runs[i].Record, requester, target) {
				continue
			}
			usable, err := a.reviewUsable(ctx, target, &runs[i])
			if err != nil {
				return "", nil, err
			}
			if usable {
				return runs[i].ID, &runs[i].Record, nil
			}
		}
		return "", nil, nil
	}
}

// reviewUsable reports whether run's report is coming or complete: its agent
// is still working, as ws review wait judges it, or every one of its
// profiles has submitted at the commit.
func (a *App) reviewUsable(ctx context.Context, target *reviewTarget, run *store.Run) (bool, error) {
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return false, err
	}
	if !reviewFinished(agentOf(run.ID, &listing)) {
		return true, nil
	}
	profiles := make([]string, 0, len(run.Record.Profiles))
	for _, p := range run.Record.Profiles {
		profiles = append(profiles, p.Name)
	}
	return store.New(a.paths.Reviews).Complete(ctx, target.id, target.commit, profiles)
}

// sameReview reports whether rec is an isolated review of target's pull
// request head for requester. One that isn't isolated is never reused: ws
// machine review promises an isolated one (ADR 0098).
func sameReview(rec *record.Record, requester string, target *reviewTarget) bool {
	return rec.Isolated && target.pr != nil && rec.PR != nil && rec.Requester == requester &&
		rec.Repo == target.id.String() && rec.PR.Number == target.pr.Number && rec.Ref == target.commit
}

// printMachineReview prints the review as JSON: its id, its pull request,
// its profiles, and the command that waits for its report.
func (a *App) printMachineReview(started *startedReview) error {
	rec := started.rec
	out := machineReviewJSON{
		ID:          started.ws.ID,
		Already:     started.already,
		Repo:        rec.Repo,
		Head:        rec.Ref,
		Profiles:    make([]machineReviewProfile, 0, len(rec.Profiles)),
		WaitCommand: machineReviewWaitName + " " + started.ws.ID,
		Warnings:    a.warnings(),
	}
	if pr := rec.PR; pr != nil {
		out.URL, out.Number, out.Base = pr.URL, pr.Number, pr.Base
	}
	for _, p := range rec.Profiles {
		out.Profiles = append(out.Profiles, machineReviewProfile{Name: p.Name, Model: p.Model, Auto: p.Auto})
	}
	return a.writeJSON(out)
}

// runMachineReviewWait waits for the review id, which the caller asked for
// or whose requester is one of the caller's descendants, and prints its
// report as JSON (ADR 0098).
func (a *App) runMachineReviewWait(ctx context.Context, id string, timeout time.Duration) error {
	caller, err := a.caller()
	if err != nil {
		return err
	}
	ws, rec, err := a.findReviewByID(id)
	if err != nil {
		return err
	}
	list, err := a.workspaces.List()
	if err != nil {
		return fmt.Errorf("listing workspaces: %w", err)
	}
	if rec.Requester != caller && !descendants(list, caller)[rec.Requester] {
		return newError(codeNotDescendant, fmt.Errorf("%s is not a review this one asked for", ws.ID))
	}
	return a.runReviewWaitAs(ctx, machineReviewWaitName, formatJSON, id, timeout)
}
