package cli

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/convo"
)

const (
	// wikiScanInputVersion is the version of ws wiki scan record's input.
	wikiScanInputVersion = 1
	// maxWikiScanInput is the most stdin ws wiki scan record reads.
	maxWikiScanInput = 1 << 20
	// wikiScanLockWait bounds the wait for a workspace's scan lock.
	wikiScanLockWait = 10 * time.Second
)

// newWikiScanCmd is ws wiki scan, the store of the desktop's wiki transcript
// scan (ADR 0088). Hidden, like ws wiki.
func (a *App) newWikiScanCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scan <OP>",
		Short: "Read and record the desktop's wiki transcript scan",
		Args:  knownOperation,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		}),
	}
	cmd.AddCommand(a.newWikiScanCursorsCmd(), a.newWikiScanRecordCmd())
	return cmd
}

// wikiCursorJSON is one workspace's stored scan cursor.
type wikiCursorJSON struct {
	Workspace  string `json:"workspace"`
	Transcript string `json:"transcript"`
	Offset     int64  `json:"offset"`
	UpdatedAt  string `json:"updated_at"`
}

// wikiCursorsJSON is ws wiki scan cursors' output.
type wikiCursorsJSON struct {
	Cursors  []wikiCursorJSON `json:"cursors"`
	Warnings []string         `json:"warnings"`
}

func (a *App) newWikiScanCursorsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cursors",
		Short: "Print where the scan of each workspace's transcript stopped",
		Args:  noArgs,
		RunE: runE(a.withConfig(func(_ *cobra.Command, _ []string) error {
			cursors, warnings, err := convo.Cursors(a.paths.State)
			if err != nil {
				return err
			}
			out := wikiCursorsJSON{Cursors: make([]wikiCursorJSON, 0, len(cursors)), Warnings: emptySlice(slices.Concat(warnings, a.warnings()))}
			for _, c := range cursors {
				out.Cursors = append(out.Cursors, wikiCursorJSON{Workspace: c.Workspace, Transcript: c.Transcript, Offset: c.Offset, UpdatedAt: wikiTime(c.UpdatedAt)})
			}
			return a.writeJSON(out)
		})),
	}
}

// wikiScanInputJSON is ws wiki scan record's input.
type wikiScanInputJSON struct {
	Version    int                    `json:"version"`
	Workspace  string                 `json:"workspace"`
	Transcript string                 `json:"transcript"`
	Offset     int64                  `json:"offset"`
	Citations  []wikiScanCitationJSON `json:"citations"`
}

// wikiScanCitationJSON is one citing message in the input.
type wikiScanCitationJSON struct {
	Key  string     `json:"key"`
	At   *time.Time `json:"at"`
	Refs []string   `json:"refs"`
}

// wikiScanRecordJSON is ws wiki scan record's output.
type wikiScanRecordJSON struct {
	Offset   int64    `json:"offset"`
	Recorded int      `json:"recorded"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Warnings []string `json:"warnings"`
}

func (a *App) newWikiScanRecordCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "record -",
		Short: "Record the wiki pages a transcript scan found, read from stdin",
		Args:  artifactArgs(1, "- to read the scan from stdin"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			if args[0] != "-" {
				return usageErrorf("ws wiki scan record reads only stdin: give -")
			}
			return a.recordWikiScan(cmd.Context())
		})),
	}
}

// recordWikiScan reads a scan from stdin and records it.
func (a *App) recordWikiScan(ctx context.Context) error {
	scan, err := a.readWikiScanInput()
	if err != nil {
		return err
	}
	w, err := a.citingLocal(scan.Workspace)
	if err != nil {
		return err
	}
	scan.Name, scan.Root = w.name, w.root
	h, _, err := a.personWiki(scan.Workspace)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wikiScanLockWait)
	defer cancel()
	resolve := func(ref wiki.Ref) (convo.PageInfo, bool) {
		if ref.Scope != nil && ref.Scope.Kind == wiki.KindGlobal {
			return convo.PageInfo{}, false
		}
		_, page, _, resolveErr := h.Resolve(ctx, ref)
		if resolveErr != nil {
			return convo.PageInfo{}, false
		}
		return pageInfoOf(page), true
	}
	res, err := convo.RecordScan(ctx, a.paths.State, a.wikiLinksDir(), scan, resolve)
	if err != nil {
		return wikiScanError(err)
	}
	return a.writeJSON(wikiScanRecordJSON{
		Offset: res.Offset, Recorded: res.Recorded, Skipped: res.Skipped, Failed: res.Failed,
		Warnings: emptySlice(slices.Concat(res.Warnings, a.warnings())),
	})
}

// wikiScanError maps RecordScan's errors: bad input or a newer state is usage,
// and a workspace whose record is gone is workspace_not_found.
func wikiScanError(err error) error {
	switch {
	case errors.Is(err, wiki.ErrInvalid), errors.Is(err, convo.ErrNewer):
		return newError(codeUsage, err)
	case errors.Is(err, convo.ErrNoWorkspace):
		return newError(codeWorkspaceNotFound, err)
	}
	return err
}

// readWikiScanInput reads and checks stdin's scan: usage for anything that
// isn't a valid version 1 scan of at most 1 MiB.
func (a *App) readWikiScanInput() (*convo.Scan, error) {
	data, err := io.ReadAll(io.LimitReader(a.stdin, maxWikiScanInput+1))
	if err != nil {
		return nil, fmt.Errorf("reading stdin: %w", err)
	}
	if len(data) > maxWikiScanInput {
		return nil, usageErrorf("the scan on stdin is over %d bytes", maxWikiScanInput)
	}
	var in wikiScanInputJSON
	if err = json.Unmarshal(data, &in); err != nil {
		return nil, usageErrorf("reading the scan on stdin: %v", err)
	}
	if in.Version != wikiScanInputVersion {
		return nil, usageErrorf("the scan's version must be %d, not %d", wikiScanInputVersion, in.Version)
	}
	scan, err := wikiScanOf(&in)
	if err != nil {
		return nil, err
	}
	return scan, wikiScanError(convo.CheckScan(scan))
}

// wikiScanOf converts the input, parsing each reference; one that doesn't
// parse is usage.
func wikiScanOf(in *wikiScanInputJSON) (*convo.Scan, error) {
	scan := &convo.Scan{Workspace: in.Workspace, Transcript: in.Transcript, Offset: in.Offset}
	for i := range in.Citations {
		c := &in.Citations[i]
		citation := convo.Citation{Key: c.Key}
		if c.At != nil {
			citation.At = *c.At
		}
		for _, text := range c.Refs {
			ref, err := wiki.ParseRef(text)
			if err != nil {
				return nil, newError(codeUsage, err)
			}
			citation.Refs = append(citation.Refs, ref)
		}
		scan.Citations = append(scan.Citations, citation)
	}
	return scan, nil
}
