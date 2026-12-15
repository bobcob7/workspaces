package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/gh"
	"github.com/bobcob7/workspaces/internal/git"
	"github.com/bobcob7/workspaces/internal/repo"
	"github.com/bobcob7/workspaces/internal/review/bundle"
	"github.com/bobcob7/workspaces/internal/review/collect"
	"github.com/bobcob7/workspaces/internal/review/store"
)

const (
	// contextForgeTimeout and contextDiffTimeout bound the two outside calls.
	contextForgeTimeout = 20 * time.Second
	contextDiffTimeout  = 10 * time.Second
	// maxForgeJSON is the most --forge-json reads; it matches gh's limit.
	maxForgeJSON = 8 << 20
	// maxDiffBytes is the most of git's diff held in memory; the bundle cuts it much shorter.
	maxDiffBytes = 4 << 20
	// forgeNoteMax is the longest reason kept in the trusted file's forge note.
	forgeNoteMax = 200
)

// Values of the forge field of ws review context's output.
const (
	forgeOK          = "ok"
	forgeUnavailable = "unavailable"
	forgeUnsupported = "unsupported"
)

type reviewContextOptions struct {
	repo, out, head, forgeJSON string
	pr                         int
	findings                   []string
}

// reviewContextJSON is ws review context's --json output (design.md section 4).
type reviewContextJSON struct {
	Dir           string             `json:"dir"`
	TrustedPath   string             `json:"trusted_path"`
	UntrustedPath string             `json:"untrusted_path"`
	Trusted       string             `json:"trusted"`
	Head          string             `json:"head"`
	Forge         string             `json:"forge"`
	Bytes         reviewContextBytes `json:"bytes"`
	LeftOut       []string           `json:"left_out"`
	Redactions    int                `json:"redactions"`
	Warnings      []string           `json:"warnings"`
}

type reviewContextBytes struct {
	Trusted   int `json:"trusted"`
	Untrusted int `json:"untrusted"`
}

func (a *App) newReviewContextCmd() *cobra.Command {
	var opts reviewContextOptions
	cmd := &cobra.Command{
		Use:   "context --repo <REPO> --pr <N> --out <DIR> [--head <SHA>] [--finding <ID>]...",
		Short: "Write a pull request's context bundle: what ws knows, and what others wrote",
		Args:  noArgs,
		RunE: runE(a.withConfigUnswept(func(cmd *cobra.Command, _ []string) error {
			return a.runReviewContext(cmd.Context(), &opts)
		})),
	}
	cmd.Flags().StringVar(&opts.repo, "repo", "", "the repo, host/owner/name")
	cmd.Flags().IntVar(&opts.pr, "pr", 0, "the pull request number")
	cmd.Flags().StringVar(&opts.out, "out", "", "the directory to write trusted.md and untrusted.md in")
	cmd.Flags().StringVar(&opts.head, "head", "", "the head commit, 40 hex digits; default: the pull request's")
	cmd.Flags().StringArrayVar(&opts.findings, "finding", nil, "a finding id the question is about; repeatable")
	cmd.Flags().StringVar(&opts.forgeJSON, "forge-json", "", "read the GraphQL answer from this file instead of running gh")
	_ = cmd.Flags().MarkHidden("forge-json") // for tests and the smoke gate
	return cmd
}

// contextTarget is a validated repo and pull request.
type contextTarget struct {
	id   repo.ID
	head string
}

func (o *reviewContextOptions) validate() (contextTarget, error) {
	id, err := repo.ParseID(o.repo)
	if err != nil {
		return contextTarget{}, usageErrorf("--repo needs a repo id, host/owner/name: %v", err)
	}
	if o.pr <= 0 {
		return contextTarget{}, usageErrorf("--pr needs a pull request number, got %d", o.pr)
	}
	if o.out == "" {
		return contextTarget{}, usageErrorf("--out is required")
	}
	if o.head != "" && !fullCommitPattern.MatchString(o.head) {
		return contextTarget{}, usageErrorf("--head needs a full commit, 40 hex digits, got %q", o.head)
	}
	return contextTarget{id: id, head: o.head}, nil
}

func (a *App) runReviewContext(ctx context.Context, opts *reviewContextOptions) error {
	target, err := opts.validate()
	if err != nil {
		return err
	}
	forge, status, note := a.contextForge(ctx, opts, target.id)
	if target.head == "" && forge != nil && fullCommitPattern.MatchString(forge.HeadRefOid) {
		target.head = forge.HeadRefOid
	}
	if target.head == "" {
		return usageErrorf("no head commit: pass --head")
	}
	base := ""
	if forge != nil {
		base = forge.BaseRefName
	}
	diff, diffNote := a.contextDiff(ctx, target.id, base, target.head)
	findings, err := a.contextFindings(ctx, target.id, target.head)
	if err != nil {
		return err
	}
	nonce, err := bundle.NewNonce()
	if err != nil {
		return err
	}
	out, err := bundle.Build(bundle.Input{
		Repo: target.id.String(), Number: opts.pr, Head: target.head, Forge: forge, ForgeNote: note,
		Diff: diff, DiffNote: diffNote, DiffRange: "refs/heads/" + base + "..." + target.head,
		Findings: findings, Focus: opts.findings, WsVersion: a.version, Now: a.now(), Nonce: nonce,
	})
	if err != nil {
		return fmt.Errorf("building the context: %w", err)
	}
	trustedPath, untrustedPath, err := writeContextFiles(opts.out, &out)
	if err != nil {
		return err
	}
	if !a.global.json {
		_, err = fmt.Fprintf(a.stdout, "%s\n%s\n", trustedPath, untrustedPath)
		a.printWarnings()
		return err
	}
	return a.writeJSON(reviewContextJSON{
		Dir: opts.out, TrustedPath: trustedPath, UntrustedPath: untrustedPath, Trusted: out.Trusted, Head: target.head,
		Forge: status, Bytes: reviewContextBytes{Trusted: len(out.Trusted), Untrusted: len(out.Untrusted)},
		LeftOut: nonNilStrings(out.LeftOut), Redactions: out.Redactions, Warnings: a.warnings(),
	})
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// writeContextFiles writes both files into dir (made 0700 if missing) as 0600
// files, refusing to write through anything that isn't a regular file.
func writeContextFiles(dir string, out *bundle.Output) (trustedPath, untrustedPath string, err error) {
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("creating %s: %w", dir, err)
	}
	trustedPath, untrustedPath = filepath.Join(dir, "trusted.md"), filepath.Join(dir, "untrusted.md")
	for _, f := range []struct{ path, text string }{{trustedPath, out.Trusted}, {untrustedPath, out.Untrusted}} {
		if err = writeContextFile(f.path, f.text); err != nil {
			return "", "", err
		}
	}
	return trustedPath, untrustedPath, nil
}

func writeContextFile(path, text string) error {
	f, err := openNoFollow(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := writeAndClose(f, text); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// openNoFollow opens path with flag, 0600 if it creates it, and refuses a
// symlink as the last element, or any other file that isn't a regular file.
// The refusal is made by the open itself (O_NOFOLLOW), so a link swapped in
// after a check can't be followed.
func openNoFollow(path string, flag int) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		// Also keeps a FIFO from blocking the open, and is the guard on Windows.
		return nil, errors.New("not a regular file")
	}
	f, err := os.OpenFile(path, flag|noFollow, 0o600)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, errors.New("not a regular file")
	}
	return f, nil
}

// writeAndClose writes text to f, sets it 0600 and closes it.
func writeAndClose(f *os.File, text string) error {
	_, err := f.WriteString(text)
	if err == nil {
		err = f.Chmod(0o600)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// contextForge reads the pull request from the forge: --forge-json's file, or
// gh. It returns the forge data (nil when there is none), the forge status
// for the output and the note for trusted.md. A failure is a warning, never an
// error.
func (a *App) contextForge(ctx context.Context, opts *reviewContextOptions, id repo.ID) (forge *bundle.Forge, status, note string) {
	if id.Host != "github.com" {
		return nil, forgeUnsupported, forgeUnsupported
	}
	unavailable := func(err error) (*bundle.Forge, string, string) {
		a.warned = append(a.warned, fmt.Sprintf("forge data unavailable: %v", err))
		return nil, forgeUnavailable, "unavailable: " + briefLine(err.Error())
	}
	var raw []byte
	var err error
	if opts.forgeJSON != "" {
		raw, err = readForgeFile(opts.forgeJSON)
	} else {
		forgeCtx, cancel := context.WithTimeout(ctx, contextForgeTimeout)
		defer cancel()
		raw, err = a.gh.PRContext(forgeCtx, id.String(), opts.pr)
	}
	if err != nil {
		return unavailable(err)
	}
	forge, err = decodeForge(raw, id, opts.pr)
	if err != nil {
		return unavailable(err)
	}
	return forge, forgeOK, forgeOK
}

func readForgeFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("reading --forge-json: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxForgeJSON+1))
	if err != nil {
		return nil, fmt.Errorf("reading --forge-json: %w", err)
	}
	if len(data) > maxForgeJSON {
		return nil, fmt.Errorf("reading --forge-json: %w", gh.ErrTooLarge)
	}
	return data, nil
}

// briefLine is the first line of s, cut to limit bytes.
func briefLine(s string) string {
	const limit = forgeNoteMax
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if len(line) > limit {
		line = strings.ToValidUTF8(line[:limit], "") + "..."
	}
	return line
}

// forgeLogin is a GraphQL actor; null for a deleted account.
type forgeLogin struct {
	Login string `json:"login"`
}

//nolint:tagliatelle // GitHub's GraphQL field names.
type forgeNode struct {
	ID          string      `json:"id"`
	Author      *forgeLogin `json:"author"`
	Body        string      `json:"body"`
	CreatedAt   string      `json:"createdAt"`
	SubmittedAt string      `json:"submittedAt"`
	State       string      `json:"state"`
}

//nolint:tagliatelle // GitHub's GraphQL field names.
type forgeNodes struct {
	TotalCount int         `json:"totalCount"`
	Nodes      []forgeNode `json:"nodes"`
}

//nolint:tagliatelle // GitHub's GraphQL field names.
type forgeThread struct {
	ID         string     `json:"id"`
	Path       string     `json:"path"`
	Line       *int       `json:"line"`
	IsResolved bool       `json:"isResolved"`
	Comments   forgeNodes `json:"comments"`
}

//nolint:tagliatelle // GitHub's GraphQL field names.
type forgeCommit struct {
	Commit struct {
		Oid             string `json:"oid"`
		MessageHeadline string `json:"messageHeadline"`
		MessageBody     string `json:"messageBody"`
		Author          struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"commit"`
}

// forgePR mirrors the fields of the query in internal/gh.
//
//nolint:tagliatelle // GitHub's GraphQL field names.
type forgePR struct {
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	Body          string      `json:"body"`
	HeadRefOid    string      `json:"headRefOid"`
	HeadRefName   string      `json:"headRefName"`
	BaseRefName   string      `json:"baseRefName"`
	Author        *forgeLogin `json:"author"`
	Comments      forgeNodes  `json:"comments"`
	Reviews       forgeNodes  `json:"reviews"`
	ReviewThreads struct {
		TotalCount int           `json:"totalCount"`
		Nodes      []forgeThread `json:"nodes"`
	} `json:"reviewThreads"`
	Commits struct {
		TotalCount int           `json:"totalCount"`
		Nodes      []forgeCommit `json:"nodes"`
	} `json:"commits"`
}

//nolint:tagliatelle // GitHub's GraphQL field names.
type forgeAnswer struct {
	Data struct {
		Repository *struct {
			PullRequest *forgePR `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// decodeForge decodes gh's GraphQL answer into the bundle's Forge. The pull
// request's URL is built from the repo and number, not taken from the answer.
func decodeForge(raw []byte, id repo.ID, number int) (*bundle.Forge, error) {
	var ans forgeAnswer
	if err := json.Unmarshal(raw, &ans); err != nil {
		return nil, fmt.Errorf("reading the GraphQL answer: %w", err)
	}
	if ans.Data.Repository == nil || ans.Data.Repository.PullRequest == nil {
		if len(ans.Errors) > 0 {
			return nil, fmt.Errorf("GraphQL: %s", ans.Errors[0].Message)
		}
		return nil, errors.New("the GraphQL answer has no pull request")
	}
	pr := ans.Data.Repository.PullRequest
	f := &bundle.Forge{
		Title: pr.Title, Body: pr.Body, URL: fmt.Sprintf("https://%s/pull/%d", id.String(), number),
		HeadRefOid: pr.HeadRefOid, HeadRefName: pr.HeadRefName, BaseRefName: pr.BaseRefName, Author: loginOf(pr.Author), ID: pr.ID,
		CommentsTotal: pr.Comments.TotalCount, ReviewsTotal: pr.Reviews.TotalCount,
		ThreadsTotal: pr.ReviewThreads.TotalCount, CommitsTotal: pr.Commits.TotalCount,
	}
	for _, n := range pr.Comments.Nodes {
		f.Comments = append(f.Comments, forgeItem("comment", &n, n.CreatedAt, ""))
	}
	for _, n := range pr.Reviews.Nodes {
		f.Reviews = append(f.Reviews, forgeItem("review", &n, n.SubmittedAt, n.State))
	}
	for _, t := range pr.ReviewThreads.Nodes {
		th := bundle.Thread{Path: t.Path, Resolved: t.IsResolved, ID: t.ID, Total: t.Comments.TotalCount}
		if t.Line != nil {
			th.Line = *t.Line
		}
		for _, n := range t.Comments.Nodes {
			th.Comments = append(th.Comments, forgeItem("thread-comment", &n, n.CreatedAt, ""))
		}
		f.Threads = append(f.Threads, th)
	}
	for _, c := range pr.Commits.Nodes {
		f.Commits = append(f.Commits, bundle.Item{
			Kind: "commit", Author: c.Commit.Author.Name, ID: c.Commit.Oid,
			Body: c.Commit.MessageHeadline + "\n\n" + c.Commit.MessageBody,
		})
	}
	return f, nil
}

func loginOf(l *forgeLogin) string {
	if l == nil {
		return ""
	}
	return l.Login
}

func forgeItem(kind string, n *forgeNode, at, label string) bundle.Item {
	t, _ := time.Parse(time.RFC3339, at)
	return bundle.Item{Kind: kind, Author: loginOf(n.Author), ID: n.ID, At: t, Label: label, Body: n.Body}
}

// contextDiff is git's diff of base...head in the repo's cache, or a note
// saying why there is none. base and head are checked before they reach git.
func (a *App) contextDiff(ctx context.Context, id repo.ID, base, head string) (diff, note string) {
	if base == "" || !bundle.ValidBranch(base) || strings.Contains(base, "..") || !fullCommitPattern.MatchString(head) {
		return "", "diff unavailable: base branch unknown"
	}
	sp, err := repo.ParseSpec(id.String())
	if err != nil {
		return "", "diff unavailable: " + briefLine(err.Error())
	}
	res, err := a.cachedRepo(ctx, &sp, true)
	if err != nil || !res.Cached {
		return "", "diff unavailable: the repo isn't in the cache"
	}
	diffCtx, cancel := context.WithTimeout(ctx, contextDiffTimeout)
	defer cancel()
	out, err := git.NewRunner(a.log, "git", a.environ).Diff(diffCtx, a.cache.Path(id), "refs/heads/"+base, head, maxDiffBytes)
	if err != nil {
		reason := ""
		if ce := (*git.CommandError)(nil); errors.As(err, &ce) {
			reason = briefLine(ce.Stderr)
		}
		if reason == "" {
			reason = briefLine(err.Error())
		}
		return "", "diff unavailable: " + reason
	}
	return out, ""
}

// contextFindings are the current findings the review store holds for id at
// head, with their decisions. No review is no findings.
func (a *App) contextFindings(ctx context.Context, id repo.ID, head string) ([]bundle.Finding, error) {
	result, decisions, err := store.New(a.paths.Reviews).Report(ctx, id, head)
	if err != nil {
		return nil, fmt.Errorf("reading the review store: %w", err)
	}
	return findingsOf(result, decisions), nil
}

func findingsOf(result *collect.Result, decisions store.Decisions) []bundle.Finding {
	var out []bundle.Finding
	for i := range result.Comments {
		c := &result.Comments[i]
		if strings.HasPrefix(c.ID, "#") {
			continue
		}
		f := bundle.Finding{ID: c.ID, Category: c.Category, Body: c.Body, Priority: c.Priority}
		for _, an := range c.Anchors {
			f.Anchors = append(f.Anchors, bundle.Anchor{File: an.File, Line: an.Line, EndLine: an.EndLine})
		}
		if d, ok := decisions[c.ID]; ok {
			f.Decision = d.Decision
			if d.Done != nil && d.Done.Commented != "" {
				f.Done = "commented " + d.Done.Commented
			}
			if d.Done != nil && d.Done.FixSent != "" {
				f.Done = "fix sent to " + d.Done.FixSent
			}
		}
		out = append(out, f)
	}
	return out
}
