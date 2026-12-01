package wiki

import "time"

// Page is one page: its metadata and body.
type Page struct {
	ID            string
	IDProvisional bool
	Scope         Scope
	Path          string
	Title         string
	Tags          []string
	Aliases       []string
	Extra         map[string]any // string, int64, float64, bool or []string only
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Body          string
	ETag          string
	Size          int64
	Stale         bool // served from the global cache; never stored in the file
}

// Summary is a page without its body, for lists and search results.
type Summary struct {
	ID            string
	Path          string
	Title         string
	ETag          string
	IDProvisional bool
	Scope         Scope
	Tags          []string
	UpdatedAt     time.Time
	Size          int64
	Stale         bool // served from the global cache
}

// Summary is p without its body, Extra and times.
func (p *Page) Summary() Summary {
	return Summary{
		ID:            p.ID,
		Path:          p.Path,
		Title:         p.Title,
		ETag:          p.ETag,
		IDProvisional: p.IDProvisional,
		Scope:         p.Scope,
		Tags:          p.Tags,
		UpdatedAt:     p.UpdatedAt,
		Size:          p.Size,
		Stale:         p.Stale,
	}
}

// Ref is the reference to the page in the "@wiki:<scope>/<path>" form.
func (s Summary) Ref() string { //nolint:gocritic // hugeParam: design fixes a value receiver so p.Summary().Ref() compiles.
	return refPrefix + s.Scope.String() + "/" + s.Path
}
