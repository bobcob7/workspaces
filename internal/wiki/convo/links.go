// Package convo keeps the conversation records of the wiki (ADR 0088): which
// workspaces read or cited each page, and the desktop's transcript scan
// state. It runs no programs; callers pass directories and clocks in.
package convo

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/wiki"
)

// Limits and names of the link records (W21, C11).
const (
	// ActionRead is a workspace reading a page with ws machine wiki get.
	ActionRead = "read"
	// ActionCited is a workspace naming a page in a prompt or a reply.
	ActionCited = "cited"
	// MaxLinks is how many entries one page's record keeps; past it the
	// entry with the oldest last_at is dropped.
	MaxLinks = 500
	// LockWait bounds the wait for a links directory's lock, so a busy
	// record never holds up the command that wrote it.
	LockWait = 2 * time.Second
	// MaxLinkFiles is how many record files ForWorkspace reads.
	MaxLinkFiles = 20_000
	// FormatVersion is the version of the link and scan files.
	FormatVersion = 1

	lockName      = ".lock"
	fileSuffix    = ".json"
	corruptSuffix = ".corrupt.json"
	dirMode       = 0o700
	fileMode      = 0o600
)

// ErrNewer is a record or state file written by a newer ws.
var ErrNewer = errors.New("conversation record is from a newer ws")

// actionOrder is the order actions are listed in.
func actionOrder() []string {
	return []string{ActionRead, ActionCited}
}

// PageInfo is the page a record is about.
type PageInfo struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	Path  string `json:"path"`
	Title string `json:"title"`
}

// Link is one entry of a page's record: a workspace's reads or citations.
// Name, Root and Environment are null when unknown or not applicable.
type Link struct {
	Workspace   string    `json:"workspace"`
	Name        *string   `json:"name"`
	Root        *string   `json:"root"`
	Environment *string   `json:"environment"`
	Action      string    `json:"action"`
	FirstAt     time.Time `json:"first_at"`
	LastAt      time.Time `json:"last_at"`
	Count       int       `json:"count"`
}

// NewLink is one read or citation to record. A zero At is now, and an At
// after now is now.
type NewLink struct {
	Workspace   string
	Name        string
	Root        string
	Environment string
	Action      string
	At          time.Time
}

// PageLinks is one page and the links of one workspace on it.
type PageLinks struct {
	Page  PageInfo
	Links []Link
}

// Conversation is one workspace's part in the page it was read from or
// cited in, merged over the links of that page.
type Conversation struct {
	Workspace   string
	Name        *string
	Environment *string
	Actions     []string
	FirstAt     time.Time
	LastAt      time.Time
}

// pageDocument is <id>.json in the links directory.
type pageDocument struct {
	Version int      `json:"version"`
	Page    PageInfo `json:"page"`
	Links   []Link   `json:"links"`
}

// Record adds links to the record of page in dir, under dir's lock, waiting at
// most LockWait. Each link updates the entry for its workspace and action, or
// adds one; the page's details are refreshed. A corrupt record is moved aside.
func Record(ctx context.Context, dir string, page PageInfo, links ...NewLink) error {
	if err := checkRecord(page, links); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	ctx, cancel := context.WithTimeout(ctx, LockWait)
	defer cancel()
	unlock, err := lockfile.Exclusive(ctx, filepath.Join(dir, lockName))
	if err != nil {
		return fmt.Errorf("recording links on %s: %w", page.ID, err)
	}
	defer unlock()
	stored, err := usableLinks(dir, page.ID)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	for i := range links {
		stored = addLink(stored, &links[i], now)
	}
	return writeDocument(dir, &pageDocument{Version: FormatVersion, Page: page, Links: capLinks(stored)})
}

// checkRecord is ErrInvalid unless page has a valid id and every link names a
// workspace and an action read or cited.
func checkRecord(page PageInfo, links []NewLink) error {
	if !wiki.ValidID(page.ID) {
		return fmt.Errorf("%w: %q is not a page id", wiki.ErrInvalid, page.ID)
	}
	for _, l := range links {
		if l.Workspace == "" || !slices.Contains([]string{ActionRead, ActionCited}, l.Action) {
			return fmt.Errorf("%w: a link needs a workspace and the action read or cited", wiki.ErrInvalid)
		}
	}
	return nil
}

// usableLinks is the links of page id in dir to add to. A record that can't
// be decoded is moved to <id>.corrupt.json and a fresh one starts; a newer
// record is an error, so an older ws never overwrites it.
func usableLinks(dir, id string) ([]Link, error) {
	doc, err := readDocument(dir, id)
	if errors.Is(err, wiki.ErrInvalid) {
		return nil, moveAside(dir, id)
	}
	if err != nil {
		return nil, err
	}
	return doc.Links, nil
}

// moveAside renames a page's record to its corrupt name, and returns no links.
func moveAside(dir, id string) error {
	from := filepath.Join(dir, id+fileSuffix)
	if err := os.Rename(from, filepath.Join(dir, id+corruptSuffix)); err != nil {
		return fmt.Errorf("moving a corrupt %s aside: %w", from, err)
	}
	return nil
}

// ForPage is the links recorded for page id in dir. A record that can't be
// read is no links and a warning; an invalid id is ErrInvalid.
func ForPage(dir, id string) ([]Link, []string, error) {
	if !wiki.ValidID(id) {
		return nil, nil, fmt.Errorf("%w: %q is not a page id", wiki.ErrInvalid, id)
	}
	doc, err := readDocument(dir, id)
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: links ignored: %v", id, err)}, nil
	}
	return doc.Links, nil, nil
}

// ForWorkspace is every page in dir that workspace read or cited, with its
// links for that workspace, latest first. Past MaxLinkFiles files the rest
// are not read, and that is a warning.
func ForWorkspace(dir, workspace string) ([]PageLinks, []string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	var out []PageLinks
	var warnings []string
	read := 0
	for _, e := range entries {
		id, ok := pageIDOf(e)
		if !ok {
			continue
		}
		if read == MaxLinkFiles {
			warnings = append(warnings, fmt.Sprintf("more than %d link files; the rest are not read", MaxLinkFiles))
			break
		}
		read++
		pl, err := pageLinksOf(dir, id, workspace)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: links ignored: %v", id, err))
			continue
		}
		if len(pl.Links) > 0 {
			out = append(out, pl)
		}
	}
	slices.SortFunc(out, comparePageLinks)
	return out, warnings, nil
}

// pageIDOf is the page id a directory entry of the links directory names.
func pageIDOf(e fs.DirEntry) (string, bool) {
	name := e.Name()
	if e.IsDir() || !strings.HasSuffix(name, fileSuffix) || strings.HasSuffix(name, corruptSuffix) {
		return "", false
	}
	id := strings.TrimSuffix(name, fileSuffix)
	return id, wiki.ValidID(id)
}

// pageLinksOf is page id's record, with the links of workspace only.
func pageLinksOf(dir, id, workspace string) (PageLinks, error) {
	doc, err := readDocument(dir, id)
	if err != nil {
		return PageLinks{}, err
	}
	var mine []Link
	for _, l := range doc.Links {
		if l.Workspace == workspace {
			mine = append(mine, l)
		}
	}
	return PageLinks{Page: doc.Page, Links: mine}, nil
}

// comparePageLinks orders by the latest last_at, newest first, then by page id.
//
//nolint:gocritic // hugeParam: a sort comparator takes values, as slices.SortFunc does.
func comparePageLinks(a, b PageLinks) int {
	if c := lastAtOf(b.Links).Compare(lastAtOf(a.Links)); c != 0 {
		return c
	}
	return strings.Compare(a.Page.ID, b.Page.ID)
}

// lastAtOf is the latest last_at of links; zero when there are none.
func lastAtOf(links []Link) time.Time {
	var latest time.Time
	for _, l := range links {
		latest = laterOf(latest, l.LastAt)
	}
	return latest
}

// Conversations merges links, which are one page's or several, into one row
// per workspace, latest first. Actions are listed read, then cited.
func Conversations(links []Link) []Conversation {
	var rows []Conversation
	for _, l := range links {
		i := rowOf(rows, l.Workspace)
		if i < 0 {
			rows = append(rows, Conversation{Workspace: l.Workspace, FirstAt: l.FirstAt, LastAt: l.LastAt})
			i = len(rows) - 1
		}
		foldConversation(&rows[i], &l)
	}
	for i := range rows {
		rows[i].Actions = ordered(rows[i].Actions)
	}
	slices.SortFunc(rows, func(a, b Conversation) int {
		if c := b.LastAt.Compare(a.LastAt); c != 0 {
			return c
		}
		return strings.Compare(a.Workspace, b.Workspace)
	})
	return rows
}

// rowOf is the index of workspace's row in rows, or -1.
func rowOf(rows []Conversation, workspace string) int {
	for i := range rows {
		if rows[i].Workspace == workspace {
			return i
		}
	}
	return -1
}

// foldConversation adds link l to the row c.
func foldConversation(c *Conversation, l *Link) {
	c.Name = keepPointer(c.Name, l.Name)
	c.Environment = keepPointer(c.Environment, l.Environment)
	c.FirstAt = earlierOf(c.FirstAt, l.FirstAt)
	c.LastAt = laterOf(c.LastAt, l.LastAt)
	if !slices.Contains(c.Actions, l.Action) {
		c.Actions = append(c.Actions, l.Action)
	}
}

// ordered is actions in actionOrder.
func ordered(actions []string) []string {
	out := make([]string, 0, len(actions))
	for _, a := range actionOrder() {
		if slices.Contains(actions, a) {
			out = append(out, a)
		}
	}
	return out
}

// addLink folds n into links: the matching entry's count and times, or a new
// entry. Names are kept unless a later link gives one.
func addLink(links []Link, n *NewLink, now time.Time) []Link {
	at := n.At.UTC().Truncate(time.Second)
	if at.IsZero() || at.After(now) {
		at = now
	}
	for i := range links {
		if links[i].Workspace == n.Workspace && links[i].Action == n.Action {
			foldLink(&links[i], n, at)
			return links
		}
	}
	return append(links, Link{
		Workspace: n.Workspace, Name: optionalString(n.Name), Root: optionalString(n.Root),
		Environment: optionalString(n.Environment), Action: n.Action,
		FirstAt: at, LastAt: at, Count: 1,
	})
}

// foldLink adds one link to the entry l: its count, times and names.
func foldLink(l *Link, n *NewLink, at time.Time) {
	l.Count++
	l.LastAt = laterOf(l.LastAt, at)
	l.FirstAt = earlierOf(l.FirstAt, at)
	l.Name = keepOr(l.Name, n.Name)
	l.Root = keepOr(l.Root, n.Root)
	l.Environment = keepOr(l.Environment, n.Environment)
}

// capLinks keeps the MaxLinks entries with the latest last_at.
func capLinks(links []Link) []Link {
	if len(links) <= MaxLinks {
		return links
	}
	sorted := slices.Clone(links)
	slices.SortStableFunc(sorted, func(a, b Link) int { return b.LastAt.Compare(a.LastAt) })
	return sorted[:MaxLinks]
}

// readDocument reads <id>.json in dir. A missing file is an empty document;
// bad JSON is wiki.ErrInvalid and a newer version ErrNewer, both with the path.
func readDocument(dir, id string) (pageDocument, error) {
	name := id + fileSuffix
	data, err := readFile(dir, name)
	if errors.Is(err, fs.ErrNotExist) {
		return pageDocument{}, nil
	}
	if err != nil {
		return pageDocument{}, fmt.Errorf("reading %s: %w", filepath.Join(dir, name), err)
	}
	var doc pageDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return pageDocument{}, fmt.Errorf("reading %s: %w: %w", filepath.Join(dir, name), wiki.ErrInvalid, err)
	}
	if doc.Version > FormatVersion {
		return pageDocument{}, fmt.Errorf("reading %s: %w", filepath.Join(dir, name), ErrNewer)
	}
	return doc, nil
}

// readFile reads name under dir through an os.Root, so nothing outside dir is
// opened.
func readFile(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer closeRoot(root)
	return root.ReadFile(name)
}

// writeDocument writes doc to <id>.json in dir.
func writeDocument(dir string, doc *pageDocument) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", doc.Page.ID, err)
	}
	return writeFileAtomic(dir, doc.Page.ID+fileSuffix, data)
}

// writeFileAtomic writes data to name under dir through a temporary file that
// is renamed over name. The caller holds the directory's lock.
func writeFileAtomic(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening %s: %w", dir, err)
	}
	defer closeRoot(root)
	temp := "." + name + ".tmp"
	if err := writeTemp(root, temp, data); err != nil {
		return err
	}
	if err := root.Rename(temp, name); err != nil {
		_ = root.Remove(temp)
		return fmt.Errorf("renaming %s to %s: %w", temp, name, err)
	}
	return nil
}

// writeTemp writes data to name under root, and removes it when that fails.
func writeTemp(root *os.Root, name string, data []byte) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fileMode)
	if err != nil {
		return fmt.Errorf("creating %s: %w", name, err)
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
		return fmt.Errorf("writing %s: %w", name, err)
	}
	return nil
}

func closeRoot(root *os.Root) {
	_ = root.Close()
}

// optionalString is s, or nil when it is empty.
func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// keepOr is s when it is set, else current.
func keepOr(current *string, s string) *string {
	if s == "" {
		return current
	}
	return &s
}

// keepPointer is next when current is nil and next is set, else current.
func keepPointer(current, next *string) *string {
	if current == nil && next != nil {
		return next
	}
	return current
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func earlierOf(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}
