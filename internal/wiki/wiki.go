// Package wiki holds the wiki's core types: scopes, page ids and paths, page
// front matter, reference syntax, errors and the store request types. It runs
// no programs and reads no files; callers pass paths and clocks in.
package wiki

// Limits on wiki input. Each is enforced where the input enters the package
// and is tested at the limit and one past it.
const (
	MaxPageBytes        = 1 << 20
	MaxFrontMatterBytes = 8 << 10
	MaxExtraKeys        = 32
	MaxExtraString      = 1024
	MaxListItems        = 64
	MaxTitleRunes       = 200
	MaxTags             = 32
	MaxAliases          = 32
	MaxPathBytes        = 200
	MaxPathSegments     = 8
	MaxSegmentBytes     = 64
	MaxPages            = 10_000
)
