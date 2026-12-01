package wiki

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors. Callers match them with errors.Is; the typed errors below
// match their sentinel through an Is method.
var (
	// ErrInvalid is input that breaks a name, format or limit rule.
	ErrInvalid = errors.New("invalid wiki input")
	// ErrNotFound is a page that does not exist.
	ErrNotFound = errors.New("wiki page not found")
	// ErrExists is a create whose path or id is taken.
	ErrExists = errors.New("wiki page exists")
	// ErrConflict is a write against a page that changed since it was read.
	ErrConflict = errors.New("wiki write conflict")
	// ErrFull is a scope that holds MaxPages pages.
	ErrFull = errors.New("wiki scope is full")
	// ErrForbidden is a scope the caller may not use.
	ErrForbidden = errors.New("wiki access forbidden")
	// ErrUnreachable is a scope whose server or store cannot be reached.
	ErrUnreachable = errors.New("wiki unreachable")
)

// NotFoundError is an ErrNotFound that names the Ref asked for as the caller
// wrote it, and the Scopes that were searched for it.
type NotFoundError struct {
	Ref    string
	Scopes []string
}

// Error names the ref and, when known, the scopes searched.
func (e *NotFoundError) Error() string {
	msg := fmt.Sprintf("resolving %s: %s", e.Ref, ErrNotFound)
	if len(e.Scopes) > 0 {
		msg += " (searched " + strings.Join(e.Scopes, ", ") + ")"
	}
	return msg
}

// Is reports whether target is ErrNotFound.
func (*NotFoundError) Is(target error) bool {
	return target == ErrNotFound
}

// ExistsError is an ErrExists that names the id already in use.
type ExistsError struct {
	ID string
}

// Error describes the clash.
func (e *ExistsError) Error() string {
	return fmt.Sprintf("page %s already exists", e.ID)
}

// Is reports whether target is ErrExists.
func (*ExistsError) Is(target error) bool {
	return target == ErrExists
}

// ConflictError is an ErrConflict with the current ETag, or "" when unknown,
// and the Reason ("etag" or "busy").
type ConflictError struct {
	ETag   string
	Reason string
}

// Error describes the conflict.
func (e *ConflictError) Error() string {
	return "wiki write conflict: " + e.Reason
}

// Is reports whether target is ErrConflict.
func (*ConflictError) Is(target error) bool {
	return target == ErrConflict
}

// ForbiddenError is an ErrForbidden with the Reason it was refused.
type ForbiddenError struct {
	Reason string
}

// Error describes the refusal.
func (e *ForbiddenError) Error() string {
	return "wiki access forbidden: " + e.Reason
}

// Is reports whether target is ErrForbidden.
func (*ForbiddenError) Is(target error) bool {
	return target == ErrForbidden
}

// UnreachableError is an ErrUnreachable for the Endpoint that failed, with
// the Reason and the underlying Err.
type UnreachableError struct {
	Reason   string
	Endpoint string
	Err      error
}

// Error describes the failure.
func (e *UnreachableError) Error() string {
	return "wiki unreachable: " + e.Reason
}

// Is reports whether target is ErrUnreachable.
func (*UnreachableError) Is(target error) bool {
	return target == ErrUnreachable
}

// Unwrap returns the underlying error.
func (e *UnreachableError) Unwrap() error {
	return e.Err
}
