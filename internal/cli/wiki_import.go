package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/bobcob7/workspaces/internal/wiki"
	"github.com/bobcob7/workspaces/internal/wiki/hub"
	"github.com/bobcob7/workspaces/internal/wiki/outline"
)

// wikiImportOptions are import-outline's flags.
type wikiImportOptions struct {
	scope   string
	prefix  string
	mapFile string
	dryRun  bool
}

// wikiImportJSON is an import: the pages made, the entries skipped, the links
// rewritten, and the warnings.
type wikiImportJSON struct {
	Imported []wikiImportedJSON   `json:"imported"`
	Skipped  []wikiImportSkipJSON `json:"skipped"`
	Links    wikiImportLinksJSON  `json:"links"`
	DryRun   bool                 `json:"dry_run"`
	Warnings []string             `json:"warnings"`
}

// wikiImportedJSON is a page the import made, or would make in a dry run.
type wikiImportedJSON struct {
	Source string            `json:"source"`
	Path   string            `json:"path"`
	Ref    string            `json:"ref"`
	Page   *wikiFullPageJSON `json:"page"`
}

// wikiImportSkipJSON is an entry the import left out, and why.
type wikiImportSkipJSON struct {
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// wikiImportLinksJSON counts the rewritten links and lists the unresolved ones.
type wikiImportLinksJSON struct {
	Rewritten  int                        `json:"rewritten"`
	Unresolved []wikiImportUnresolvedJSON `json:"unresolved"`
}

// wikiImportUnresolvedJSON is a link that names no imported page.
type wikiImportUnresolvedJSON struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}

// newMachineWikiImportOutlineCmd is ws machine wiki import-outline.
func (a *App) newMachineWikiImportOutlineCmd() *cobra.Command {
	var opts wikiImportOptions
	cmd := &cobra.Command{
		Use:   "import-outline <PATH> --scope <s> [--prefix <path>] [--map <json>] [--dry-run]",
		Short: "Import an Outline Markdown export, a .zip or a directory, as pages in a scope",
		Args:  artifactArgs(1, "the export's path"),
		RunE: a.withAgentWiki(func(ctx context.Context, m *agentWiki, args []string) error {
			out, err := a.importOutline(ctx, a.agentWriter(m), args[0], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		}),
	}
	addImportFlags(cmd, &opts)
	return cmd
}

// newWikiImportOutlineCmd is ws wiki import-outline, for people.
func (a *App) newWikiImportOutlineCmd() *cobra.Command {
	var opts wikiImportOptions
	cmd := &cobra.Command{
		Use:   "import-outline <PATH> --scope <s> [--prefix <p>] [--map <json>] [--dry-run]",
		Short: "Import an Outline Markdown export as pages in a scope",
		Args:  artifactArgs(1, "the export's path"),
		RunE: runE(a.withConfig(func(cmd *cobra.Command, args []string) error {
			h, _, err := a.personWiki("")
			if err != nil {
				return err
			}
			out, err := a.importOutline(cmd.Context(), a.personWriter(h), args[0], &opts)
			if err != nil {
				return err
			}
			return a.writeJSON(out)
		})),
	}
	addImportFlags(cmd, &opts)
	return cmd
}

// addImportFlags adds import-outline's flags to cmd.
func addImportFlags(cmd *cobra.Command, opts *wikiImportOptions) {
	cmd.Flags().StringVar(&opts.scope, "scope", "", "the scope to import into (required)")
	cmd.Flags().StringVar(&opts.prefix, "prefix", "", "a path to put every page under")
	cmd.Flags().StringVar(&opts.mapFile, "map", "", "a JSON file of the Outline API's documents, [{id, urlId, title}], for exact links")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "list what would be imported and write nothing")
}

// importOutline imports the export at path into the scope in opts (W23).
func (a *App) importOutline(ctx context.Context, w wikiWriter, path string, opts *wikiImportOptions) (wikiImportJSON, error) {
	if opts.scope == "" {
		return wikiImportJSON{}, usageErrorf("import-outline needs --scope")
	}
	scope, err := parseWriteScope(opts.scope, wiki.Scope{})
	if err != nil {
		return wikiImportJSON{}, err
	}
	mapped, err := a.readImportMap(opts.mapFile)
	if err != nil {
		return wikiImportJSON{}, err
	}
	plan, err := convertExport(path, outline.Options{Prefix: opts.prefix, Map: mapped})
	if err != nil {
		return wikiImportJSON{}, err
	}
	b, err := w.hub.Backend(ctx, scope)
	if err != nil {
		return wikiImportJSON{}, wikiError(err)
	}
	return w.importPlan(ctx, b, scope, plan, opts.dryRun)
}

// readImportMap reads --map, or returns nil when it is not given.
func (a *App) readImportMap(file string) (map[string]outline.MapEntry, error) {
	if file == "" {
		return map[string]outline.MapEntry{}, nil
	}
	src, closeSrc, err := a.wikiInputSource(file)
	if err != nil {
		return nil, err
	}
	defer closeSrc()
	data, err := io.ReadAll(io.LimitReader(src, outline.MaxMapBytes+1))
	if err != nil {
		return nil, newError(codeUsage, fmt.Errorf("reading %s: %w", file, err))
	}
	mapped, err := outline.ParseMap(data)
	if err != nil {
		return nil, newError(codeUsage, err)
	}
	return mapped, nil
}

// convertExport opens the export at path and converts it under opts.
func convertExport(path string, opts outline.Options) (*outline.Plan, error) {
	src, err := outline.OpenSource(path)
	if err != nil {
		return nil, wikiError(err)
	}
	defer func() {
		// Read-only: a failed close loses no data.
		_ = src.Close()
	}()
	plan, err := outline.Convert(src, opts)
	if err != nil {
		return nil, wikiError(err)
	}
	return plan, nil
}

// importPlan creates the plan's pages in b, or only checks their paths in a
// dry run. A page whose path is taken is skipped with reason "exists".
func (w wikiWriter) importPlan(ctx context.Context, b hub.Backend, scope wiki.Scope, plan *outline.Plan, dryRun bool) (wikiImportJSON, error) {
	out := wikiImportJSON{
		Imported: []wikiImportedJSON{},
		Skipped:  skipsJSON(plan.Skipped),
		Links:    linksImportJSON(plan),
		DryRun:   dryRun,
		Warnings: emptySlice(plan.Warnings),
	}
	for _, p := range plan.Pages {
		imported, taken, err := w.importPage(ctx, b, scope, &p, dryRun)
		if err != nil {
			return wikiImportJSON{}, err
		}
		if taken {
			out.Skipped = append(out.Skipped, wikiImportSkipJSON{Source: p.Source, Reason: "exists"})
			continue
		}
		out.Imported = append(out.Imported, imported)
	}
	return out, nil
}

// importPage creates p in b, or checks its path in a dry run. It reports true
// when the path is taken.
func (w wikiWriter) importPage(ctx context.Context, b hub.Backend, scope wiki.Scope, p *outline.Page, dryRun bool) (wikiImportedJSON, bool, error) {
	ref := wiki.Summary{Scope: scope, Path: p.Path}.Ref()
	if dryRun {
		taken, err := pathTaken(ctx, b, p.Path)
		return wikiImportedJSON{Source: p.Source, Path: p.Path, Ref: ref}, taken, err
	}
	res, err := b.Put(ctx, &wiki.PutRequest{
		Path:       p.Path,
		Title:      p.Title,
		Tags:       p.Tags,
		Extra:      p.Extra,
		Body:       p.Body,
		CreateOnly: true,
		By:         w.by,
	})
	if errors.Is(err, wiki.ErrExists) {
		return wikiImportedJSON{}, true, nil
	}
	if err != nil {
		return wikiImportedJSON{}, false, wikiError(err)
	}
	page := pageJSON(res.Page, false)
	return wikiImportedJSON{Source: p.Source, Path: p.Path, Ref: ref, Page: &page}, false, nil
}

// pathTaken reports whether a page is at path in b.
func pathTaken(ctx context.Context, b hub.Backend, path string) (bool, error) {
	_, err := b.Get(ctx, wiki.PageRef{Path: path})
	if err == nil {
		return true, nil
	}
	if errors.Is(err, wiki.ErrNotFound) {
		return false, nil
	}
	return false, wikiError(err)
}

// skipsJSON is the skipped entries of an import, as JSON.
func skipsJSON(skipped []outline.Skip) []wikiImportSkipJSON {
	out := make([]wikiImportSkipJSON, 0, len(skipped))
	for _, s := range skipped {
		out = append(out, wikiImportSkipJSON{Source: s.Source, Reason: s.Reason})
	}
	return out
}

// linksImportJSON is the link counts and unresolved links of plan, as JSON.
func linksImportJSON(plan *outline.Plan) wikiImportLinksJSON {
	unresolved := make([]wikiImportUnresolvedJSON, 0, len(plan.Unresolved))
	for _, u := range plan.Unresolved {
		unresolved = append(unresolved, wikiImportUnresolvedJSON{Source: u.Source, Text: u.Text})
	}
	return wikiImportLinksJSON{Rewritten: plan.Rewritten, Unresolved: unresolved}
}
