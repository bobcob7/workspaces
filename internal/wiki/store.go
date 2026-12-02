package wiki

// PageRef names a page by its ID, or by Path (or an alias) when Path is set.
type PageRef struct {
	ID   string
	Path string
}

// ListOptions filters and pages a list. Limit is 1 to 1000; 0 means 1000.
type ListOptions struct {
	Prefix string // path prefix, "" for all
	Tag    string
	Limit  int
	Cursor string // opaque, from ListResult.Next
}

// ListResult is one page of a list. Next is "" at the end.
type ListResult struct {
	Pages    []Summary
	Next     string
	Warnings []string
}

// PutRequest creates a page when ID is "" and updates the page with ID otherwise.
type PutRequest struct {
	ID         string // "" to create: the backend draws the id
	Path       string // required on create; on update it must equal the page's path
	Title      string
	Tags       []string
	Extra      map[string]any
	Body       string
	BaseETag   string // "" means no check
	CreateOnly bool   // on create, the path must be free
	By         string // recorded nowhere in the file; for logs
}

// PutResult is the page as written.
type PutResult struct {
	Page     *Page
	Created  bool
	Warnings []string
}

// MoveRequest renames a page to NewPath, rewriting links to it when Rewrite is set.
type MoveRequest struct {
	ID       string
	NewPath  string
	BaseETag string
	Rewrite  bool
}

// MoveResult is the moved page, its old path and the pages whose links changed.
type MoveResult struct {
	Page      *Page
	OldPath   string
	Rewritten []Summary
	Warnings  []string
}

// DeleteResult is the removed page, the name of its trash file ("" for global)
// and any warnings.
type DeleteResult struct {
	Removed  Summary
	Trash    string
	Warnings []string
}
