package cli

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/lifetime"
	"github.com/bobcob7/workspaces/internal/machine"
	"github.com/bobcob7/workspaces/internal/runner"
	"github.com/bobcob7/workspaces/internal/workspace"
)

// Limits of ws machine search (design §3.5, §8.2).
const (
	searchDefaultLimit = 50
	searchMaxLimit     = 500
	// searchMaxLine is the longest transcript line a search reads; a longer one is skipped.
	searchMaxLine = 64 << 10
	// searchMaxBytes is how many transcript bytes one search reads at most.
	searchMaxBytes = 256 << 20
	// searchSnippetRunes is the length of a hit's snippet.
	searchSnippetRunes = 160
)

// errBudgetSpent is what a budgetReader returns once its bytes are spent
// while the file has more.
var errBudgetSpent = errors.New("search byte budget spent")

// machineSearchOptions is ws machine search's flags.
type machineSearchOptions struct {
	children []string
	kinds    string
	limit    int
}

// searchHead is the part of a transcript line a search needs for its hit.
type searchHead struct {
	Seq  int64     `json:"seq"`
	Time time.Time `json:"time"`
	Kind string    `json:"kind"`
}

// machineSearchJSON is ws machine search's output (design §8.2).
type machineSearchJSON struct {
	Hits     []searchHitJSON `json:"hits"`
	More     bool            `json:"more"`
	Warnings []string        `json:"warnings"`
}

// searchHitJSON is one event whose payload matches.
type searchHitJSON struct {
	ID      string    `json:"id"`
	Seq     int64     `json:"seq"`
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"`
	Snippet string    `json:"snippet"`
}

// searchChild is a workspace whose transcript a search reads.
type searchChild struct {
	id    string
	files runner.Files
}

// searchRun is the state of one search across its transcripts.
type searchRun struct {
	re    *regexp.Regexp
	kinds map[string]bool
	limit int
	hits  []searchHitJSON
	// left is how many bytes the search may still read.
	left int64
	// more is whether matches were left out: past the limit or the budget.
	more bool
	// done stops the search: the limit is passed or the budget is spent.
	done     bool
	warnings []string
	// long and undecodable count the lines of the current transcript skipped
	// for being longer than searchMaxLine, or not JSON.
	long, undecodable int
}

// budgetReader reads r until left bytes are spent. Then Read returns
// errBudgetSpent if r has more, and io.EOF if not.
type budgetReader struct {
	r    io.Reader
	left int64
}

func (b *budgetReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		var one [1]byte
		n, err := b.r.Read(one[:])
		if n > 0 {
			return 0, errBudgetSpent
		}
		return 0, err
	}
	p = p[:min(int64(len(p)), b.left)]
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}

func (a *App) newMachineSearchCmd() *cobra.Command {
	var opts machineSearchOptions
	cmd := &cobra.Command{
		Use:   "search [--child <WORKSPACE>]... [--kinds <k,k>] [--limit <n>] <REGEXP>",
		Short: "Search the transcripts of your workspace and its descendants",
		Args:  exactlyOneArg("a regular expression"),
		RunE: runE(a.withConfigUnswept(func(cmd *cobra.Command, args []string) error {
			return a.runMachineSearch(cmd.Context(), args[0], &opts)
		})),
	}
	cmd.Flags().StringArrayVar(&opts.children, "child", nil, "only this descendant's transcript; repeatable")
	cmd.Flags().StringVar(&opts.kinds, "kinds", "", "only events of these kinds, comma-separated")
	cmd.Flags().IntVar(&opts.limit, "limit", searchDefaultLimit, "at most this many hits, up to 500")
	return cmd
}

// runMachineSearch prints the events, in the transcripts of the caller and its
// descendants (removed ones included), whose payload strings match pattern.
func (a *App) runMachineSearch(ctx context.Context, pattern string, opts *machineSearchOptions) error {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return usageErrorf("invalid regular expression: %v", err)
	}
	if opts.limit < 1 || opts.limit > searchMaxLimit {
		return usageErrorf("--limit must be between 1 and %d, got %d", searchMaxLimit, opts.limit)
	}
	s := &searchRun{re: re, limit: opts.limit, hits: []searchHitJSON{}, left: a.searchBudget}
	if opts.kinds != "" {
		if s.kinds, err = parseKinds(opts.kinds); err != nil {
			return err
		}
	}
	caller, err := a.caller()
	if err != nil {
		return err
	}
	listing, err := a.lifetime.List(ctx)
	if err != nil {
		return err
	}
	children, err := a.searchChildren(caller, listing, opts.children)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := s.scanFile(child); err != nil {
			s.warnings = append(s.warnings, err.Error())
		}
		if s.done {
			break
		}
	}
	return a.writeJSON(machineSearchJSON{Hits: s.hits, More: s.more, Warnings: append(a.warnings(), s.warnings...)})
}

// searchChildren are the workspaces whose transcripts a search reads: the
// named children, which must be the caller's descendants, else the caller and
// every descendant, removed ones included.
func (a *App) searchChildren(caller string, listing lifetime.Listing, named []string) ([]searchChild, error) {
	list := entryWorkspaces(listing.Workspaces)
	root := machine.Root(list, caller)
	var ids []string
	if len(named) == 0 {
		ids = append([]string{caller}, descendantIDs(list, caller)...)
		ids = append(ids, a.removedDescendants(root, caller, list)...)
	}
	for _, arg := range named {
		child, err := a.logChildOf(arg, listing.Workspaces, caller, root)
		if err != nil {
			return nil, err
		}
		ids = append(ids, child.id)
	}
	seen := map[string]bool{}
	children := make([]searchChild, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			children = append(children, searchChild{id: id, files: runner.FilesFor(a.paths.State, id)})
		}
	}
	return children, nil
}

// removedDescendants are the removed workspaces under root whose recorded
// ancestors include caller.
func (a *App) removedDescendants(root, caller string, list []workspace.Workspace) []string {
	var ids []string
	for _, r := range a.removedUnder(machine.NewStore(a.paths.State), root, list) {
		if slices.Contains(r.Ancestors, caller) {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// scanFile matches each line of child's transcript until the search is done.
// A transcript that doesn't exist yet has no lines.
func (s *searchRun) scanFile(child searchChild) error {
	f, err := os.Open(child.files.Transcript())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening %s's transcript: %w", child.id, err)
	}
	defer func() { _ = f.Close() }()
	budget := &budgetReader{r: f, left: s.left}
	s.long, s.undecodable = 0, 0
	err = s.scanLines(child.id, bufio.NewReaderSize(budget, searchMaxLine))
	s.left = budget.left
	if errors.Is(err, errBudgetSpent) {
		s.more, s.done = true, true
		s.warnings = append(s.warnings, fmt.Sprintf("search read %d MiB of transcripts and stopped; narrow it with --child or --kinds", searchMaxBytes>>20))
		err = nil
	}
	if s.long > 0 {
		s.warnings = append(s.warnings, fmt.Sprintf("skipped %d lines of %s's transcript longer than 64 KiB", s.long, child.id))
	}
	if s.undecodable > 0 {
		s.warnings = append(s.warnings, fmt.Sprintf("skipped %d lines of %s's transcript that aren't JSON", s.undecodable, child.id))
	}
	return err
}

// scanLines matches each line of one transcript until the search is done. A
// read that runs out of budget returns errBudgetSpent, wrapped.
func (s *searchRun) scanLines(id string, r *bufio.Reader) error {
	tooLong := false
	for !s.done {
		line, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("reading %s's transcript: %w", id, err)
		}
		switch {
		case tooLong:
			s.long++
		case len(line) > 0:
			s.line(id, line)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		tooLong = false
	}
	return nil
}

// line adds the event in raw as a hit when its kind is wanted and its payload
// matches the search. Past the limit, a match ends the search with more set.
func (s *searchRun) line(id string, raw []byte) {
	var head searchHead
	if err := json.Unmarshal(raw, &head); err != nil {
		s.undecodable++
		return
	}
	if s.kinds != nil && !s.kinds[head.Kind] {
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		s.undecodable++
		return
	}
	// The envelope keys every transcript line has beside its payload: a search
	// matches the payload only.
	for _, k := range [...]string{"v", "seq", "time", "step", "kind"} {
		delete(payload, k)
	}
	snippet, ok := matchPayload(s.re, payload)
	if !ok {
		return
	}
	if len(s.hits) == s.limit {
		s.more, s.done = true, true
		return
	}
	s.hits = append(s.hits, searchHitJSON{ID: id, Seq: head.Seq, Time: head.Time, Kind: head.Kind, Snippet: snippet})
}

// matchPayload is the snippet around the first string in v, walked in key
// order, that re matches; ok is false when none does.
func matchPayload(re *regexp.Regexp, v any) (snippet string, ok bool) {
	switch x := v.(type) {
	case string:
		if loc := re.FindStringIndex(x); loc != nil {
			return snippetAround(x, loc[0], loc[1]), true
		}
	case []any:
		for _, e := range x {
			if snippet, ok := matchPayload(re, e); ok {
				return snippet, true
			}
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if snippet, ok := matchPayload(re, x[k]); ok {
				return snippet, true
			}
		}
	}
	return "", false
}

// snippetAround is up to searchSnippetRunes characters of s around the match
// at the byte offsets [start, end), with the match centred where s allows.
func snippetAround(s string, start, end int) string {
	first := utf8.RuneCountInString(s[:start])
	width := utf8.RuneCountInString(s[start:end])
	runes := []rune(s)
	from := max(0, first-max(0, (searchSnippetRunes-width)/2))
	to := min(len(runes), from+searchSnippetRunes)
	from = max(0, to-searchSnippetRunes)
	return string(runes[from:to])
}
