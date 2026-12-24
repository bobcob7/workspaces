package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/prurl"
)

// reviewResolveJSON is the result of ws review resolve (ADR 0098).
type reviewResolveJSON struct {
	URL      string   `json:"url"`
	Host     string   `json:"host"`
	Forge    string   `json:"forge"`
	Repo     string   `json:"repo"`
	Number   int      `json:"number"`
	Warnings []string `json:"warnings"`
}

// newReviewResolveCmd is ws review resolve. It reads a pull request URL without
// any request, so the desktop app and agents read it the same way (ADR 0098).
func (a *App) newReviewResolveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "resolve <PR-URL>",
		Short: "Read a pull request URL: its repo, number, and forge",
		Args:  exactArgs(1, "pull request URL"),
		RunE: runE(a.withConfigUnswept(func(_ *cobra.Command, args []string) error {
			return a.runReviewResolve(args[0])
		})),
	}
}

// runReviewResolve prints the canonical URL, or with --json the parts of it.
// It reads only the configured hosts, never the cache, git, or gh.
func (a *App) runReviewResolve(raw string) error {
	ref, err := prurl.Parse(raw, a.config.EffectiveHosts())
	if err != nil {
		return prURLError(err)
	}
	if a.global.json {
		return a.writeJSON(reviewResolveJSON{
			URL:      ref.URL(),
			Host:     ref.ID.Host,
			Forge:    string(ref.Forge),
			Repo:     ref.ID.String(),
			Number:   ref.Number,
			Warnings: []string{},
		})
	}
	if _, err = fmt.Fprintln(a.stdout, ref.URL()); err != nil {
		return fmt.Errorf("writing the pull request URL: %w", err)
	}
	return nil
}

// prURLError gives a failure to read a pull request URL its error code (ADR
// 0098). Every command that reads one uses it, so the codes agree.
func prURLError(err error) error {
	switch {
	case errors.Is(err, prurl.ErrHostNotConfigured):
		return newError(codeHostNotConfigured, err)
	case errors.Is(err, prurl.ErrInvalid):
		return newError(codePRURLInvalid, err)
	}
	return asCLIError(err)
}
