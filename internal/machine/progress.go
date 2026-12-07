package machine

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bobcob7/workspaces/internal/envscope"
	"github.com/bobcob7/workspaces/internal/workspace"
)

const (
	progressFile  = "progress.toml"
	forgottenFile = "forgotten.toml"
)

// Limits on a progress record, so a UI can lay it out.
const (
	MaxProgressName = 40
	MaxProgressNote = 200
	MaxProgressStep = 1_000_000
)

// Limits on removed workspaces (ADR 0092): how many are read under one root,
// and how many ancestors each keeps.
const (
	MaxRemoved   = 4096
	MaxAncestors = 64
)

// ErrProgressInvalid is a progress record that breaks the rules of Progress.Check.
var ErrProgressInvalid = errors.New("invalid progress")

// Progress is progress.toml: what one workspace says about its own task. Its
// steps are the ones it does itself; work it hands to children is theirs
// (ADR 0077).
type Progress struct {
	Version   int       `toml:"version"`
	Name      string    `toml:"name,omitempty"`
	Total     int       `toml:"total"`
	Done      int       `toml:"done"`
	Note      string    `toml:"note,omitempty"`
	UpdatedAt time.Time `toml:"updated_at"`
	// Ancestors is the workspace's parent, its parent, … up to its root,
	// written by set, step and reset (ADR 0092). Optional: old records lack it.
	Ancestors []string `toml:"ancestors,omitempty"`
}

func (p *Progress) fileVersion() int { return p.Version }

// Forgotten is forgotten.toml: a removed workspace that reset dropped (ADR 0092 D3).
type Forgotten struct {
	Version     int       `toml:"version"`
	ForgottenAt time.Time `toml:"forgotten_at"`
	By          string    `toml:"by"`
}

func (f *Forgotten) fileVersion() int { return f.Version }

// Check is nil when p's name and note are short single-line text, and its
// steps satisfy 0 <= Done <= Total <= MaxProgressStep.
func (p *Progress) Check() error {
	if err := checkLine("name", p.Name, MaxProgressName); err != nil {
		return err
	}
	if err := checkLine("note", p.Note, MaxProgressNote); err != nil {
		return err
	}
	switch {
	case p.Total < 0 || p.Total > MaxProgressStep:
		return fmt.Errorf("%w: total %d must be 0 to %d", ErrProgressInvalid, p.Total, MaxProgressStep)
	case p.Done < 0:
		return fmt.Errorf("%w: done %d is negative", ErrProgressInvalid, p.Done)
	case p.Done > p.Total:
		return fmt.Errorf("%w: done %d is more than total %d; raise total first", ErrProgressInvalid, p.Done, p.Total)
	}
	return nil
}

func checkLine(what, s string, limit int) error {
	if utf8.RuneCountInString(s) > limit {
		return fmt.Errorf("%w: %s is over %d characters", ErrProgressInvalid, what, limit)
	}
	if strings.ContainsFunc(s, unicode.IsControl) {
		return fmt.Errorf("%w: %s must be one line of plain text", ErrProgressInvalid, what)
	}
	return nil
}

// WriteProgress writes child's progress.toml with p.Version set to
// FormatVersion, creating the directory (0o700).
func (s *Store) WriteProgress(root, child string, p *Progress) error {
	dir, err := s.prepareDir(root, child)
	if err != nil {
		return err
	}
	p.Version = FormatVersion
	return writeTOML(filepath.Join(dir, progressFile), p)
}

// ReadProgress reads child's progress.toml; a missing file is nil. A version
// above FormatVersion is ErrNewer, a file that doesn't parse or breaks the
// rules of Progress.Check ErrInvalid, so a hand-edited record can't reach a
// rollup.
func (s *Store) ReadProgress(root, child string) (*Progress, error) {
	if err := checkComponents(root, child); err != nil {
		return nil, err
	}
	var p Progress
	path := filepath.Join(s.Dir(root, child), progressFile)
	found, err := readTOML(path, &p)
	if err != nil || !found {
		return nil, err
	}
	if err = p.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w: %w", path, ErrInvalid, err)
	}
	return &p, nil
}

// ReadProgressOf is ReadProgress for every id; an id with no record is
// absent from the map.
func (s *Store) ReadProgressOf(root string, ids []string) (map[string]*Progress, error) {
	out := make(map[string]*Progress, len(ids))
	for _, id := range ids {
		p, err := s.ReadProgress(root, id)
		if err != nil {
			return nil, err
		}
		if p != nil {
			out[id] = p
		}
	}
	return out, nil
}

// Rollup is the steps done and planned in a workspace and everything below it.
type Rollup struct {
	Total int
	Done  int
	// Retained is the part of Done that removed workspaces keep (ADR 0092).
	Retained int
}

// Removed is a workspace that is gone from the list but whose records remain
// under its root's machine directory.
type Removed struct {
	ID        string
	Ancestors []string // nearest first, at most MaxAncestors
	Progress  *Progress
	Outcome   Outcome // "" without result.toml
	Forgotten bool
}

// Steps is what r keeps in its ancestors' rollups: its done steps as both total
// and done, all of them retained; none once forgotten. Done is Progress.Done, or
// with no record 1 when the outcome passed and 0 otherwise (ADR 0077).
func (r *Removed) Steps() Rollup {
	if r.Forgotten {
		return Rollup{}
	}
	done := 0
	switch {
	case r.Progress != nil:
		done = r.Progress.Done
	case r.Outcome == OutcomePass:
		done = 1
	}
	return Rollup{Total: done, Done: done, Retained: done}
}

// Fraction is Done/Total, and false when no step is planned.
func (r Rollup) Fraction() (float64, bool) {
	if r.Total == 0 {
		return 0, false
	}
	return float64(r.Done) / float64(r.Total), true
}

// ProgressNode is one workspace in a progress tree.
type ProgressNode struct {
	ID       string
	Progress *Progress
	Rollup   Rollup
	Children []*ProgressNode
	Removed  bool
}

// ProgressTree is id and everything below it in list, in list order, with each
// node's Rollup the sum of its own steps and its children's rollups. A
// workspace with no record has no steps of its own, except that one with a
// result in outcomes counts as a single step, done when it passed (ADR 0077).
// Either way it passes its children's steps up. Removed workspaces are nodes
// too, under their nearest ancestor that is a node (ADR 0092). Ids already
// placed are skipped, so a cycle in hand-edited parents ends the tree rather
// than looping.
func ProgressTree(list []workspace.Workspace, id string, progress map[string]*Progress, outcomes map[string]Outcome, removed []Removed) *ProgressNode {
	kids := map[string][]string{}
	isNode := map[string]bool{}
	for i := range list {
		kids[list[i].Parent] = append(kids[list[i].Parent], list[i].ID)
		isNode[list[i].ID] = true
	}
	gone := placeRemoved(removed, isNode, kids)
	seen := map[string]bool{}
	var build func(string) *ProgressNode
	build = func(cur string) *ProgressNode {
		seen[cur] = true
		n := &ProgressNode{ID: cur, Progress: progress[cur], Rollup: ownSteps(progress[cur], outcomes, cur)}
		if r := gone[cur]; r != nil {
			n.Removed, n.Progress, n.Rollup = true, r.Progress, r.Steps()
		}
		for _, k := range kids[cur] {
			if seen[k] {
				continue
			}
			c := build(k)
			n.Children = append(n.Children, c)
			n.Rollup = n.Rollup.Add(c.Rollup)
		}
		return n
	}
	return build(id)
}

// ownSteps is the steps a workspace does itself: its record's, or with no
// record one step, done when its result passed (ADR 0077). None otherwise.
func ownSteps(p *Progress, outcomes map[string]Outcome, id string) Rollup {
	outcome, finished := outcomes[id]
	switch {
	case p != nil:
		return Rollup{Total: p.Total, Done: p.Done}
	case finished && outcome == OutcomePass:
		return Rollup{Total: 1, Done: 1}
	case finished:
		return Rollup{Total: 1}
	default:
		return Rollup{}
	}
}

// placeRemoved adds each removed workspace to kids under its nearest ancestor
// that is a node, and marks it in isNode. A live id wins over a removed one,
// an id counts once, and one with no such ancestor is left out. It returns the
// removed nodes by id.
func placeRemoved(removed []Removed, isNode map[string]bool, kids map[string][]string) map[string]*Removed {
	var kept []*Removed
	for i := range removed {
		if !isNode[removed[i].ID] {
			isNode[removed[i].ID] = true
			kept = append(kept, &removed[i])
		}
	}
	byID := make(map[string]*Removed, len(kept))
	for _, r := range kept {
		byID[r.ID] = r
		if parent, ok := nearestNode(r.Ancestors, r.ID, isNode); ok {
			kids[parent] = append(kids[parent], r.ID)
		}
	}
	return byID
}

// nearestNode is the first of ancestors that is a node other than self.
func nearestNode(ancestors []string, self string, isNode map[string]bool) (string, bool) {
	for _, a := range ancestors {
		if a != self && isNode[a] {
			return a, true
		}
	}
	return "", false
}

// Add is r plus o, saturating like the merged rollups of ADR 0083. Retained
// adds up too, and stays within Done.
func (r Rollup) Add(o Rollup) Rollup {
	sum := envscope.Steps{Total: r.Total, Done: r.Done}.Add(envscope.Steps{Total: o.Total, Done: o.Done})
	return Rollup{Total: sum.Total, Done: sum.Done, Retained: min(r.Retained+o.Retained, sum.Done)}
}

// AddRemote adds steps to the node with id parent and to each of its ancestors
// in n, as a child on another environment (ADR 0083). It reports whether it
// found parent.
func (n *ProgressNode) AddRemote(parent string, steps Rollup) bool {
	if n.ID == parent {
		n.Rollup = n.Rollup.Add(steps)
		return true
	}
	for _, c := range n.Children {
		if c.AddRemote(parent, steps) {
			n.Rollup = n.Rollup.Add(steps)
			return true
		}
	}
	return false
}

// IDs is every id in the tree, the root first.
func (n *ProgressNode) IDs() []string {
	ids := []string{n.ID}
	for _, c := range n.Children {
		ids = append(ids, c.IDs()...)
	}
	return ids
}

// Complete is p with every step done, after a pass. It reports whether p
// changed: a record with no steps planned, or all done, is left alone.
func (p *Progress) Complete() bool {
	if p.Total == 0 || p.Done == p.Total {
		return false
	}
	p.Done = p.Total
	return true
}
