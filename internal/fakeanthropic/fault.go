package fakeanthropic

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// The fault effects.
const (
	effectStatus          = "status"
	effectHang            = "hang"
	effectSlowFirstToken  = "slow_first_token"
	effectDropAfterEvents = "drop_after_events"
)

var errInvalidFault = errors.New("invalid fault")

// target describes a request for fault matching.
type target struct {
	model  string
	stream bool
}

func validateFaults(faults []Fault, models []string) error {
	for i, f := range faults {
		if err := f.validate(models); err != nil {
			return fmt.Errorf("fault %d: %w", i+1, err)
		}
	}
	return nil
}

func (f Fault) validate(models []string) error {
	switch f.Effect {
	case effectStatus:
		if f.Status < 400 || f.Status > 599 {
			return fmt.Errorf("%w: status %d is not an error status", errInvalidFault, f.Status)
		}
	case effectHang, effectSlowFirstToken:
	case effectDropAfterEvents:
		if f.Events < 1 {
			return fmt.Errorf("%w: events must be at least 1", errInvalidFault)
		}
	default:
		return fmt.Errorf("%w: unknown effect %q", errInvalidFault, f.Effect)
	}
	if f.Count < 0 || f.DelayMS < 0 || f.Events < 0 {
		return fmt.Errorf("%w: values must not be negative", errInvalidFault)
	}
	if f.Model != "" && !slices.Contains(models, f.Model) {
		return fmt.Errorf("%w: unknown model %q", errInvalidFault, f.Model)
	}
	return nil
}

// affects reports whether the fault changes the response to t. A request the
// fault can't affect doesn't use up its count.
func (f Fault) affects(t target) bool {
	if f.Model != "" && f.Model != t.model {
		return false
	}
	if f.Effect == effectDropAfterEvents {
		return t.stream
	}
	return true
}

// takeFault returns the first fault that affects t and uses up one of its
// count.
func (s *Server) takeFault(t target) (Fault, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.faults {
		if !f.affects(t) {
			continue
		}
		switch {
		case f.Count == 1:
			s.faults = slices.Delete(s.faults, i, i+1)
		case f.Count > 1:
			s.faults[i].Count--
		}
		return f, true
	}
	return Fault{}, false
}

// inject applies the first fault that affects t to the part of the response
// before the reply: a status, a hang or a delay. It returns the fault and
// whether the response is complete, in which case the caller must return.
func (s *Server) inject(ctx context.Context, w http.ResponseWriter, t target) (Fault, bool) {
	f, ok := s.takeFault(t)
	if !ok {
		return Fault{}, false
	}
	s.logger.InfoContext(ctx, "injecting fault", "effect", f.Effect, "model", t.model)
	switch f.Effect {
	case effectStatus:
		writeFaultStatus(w, f)
		return f, true
	case effectHang:
		<-ctx.Done()
		return f, true
	case effectSlowFirstToken:
		return f, !sleep(ctx, time.Duration(f.DelayMS)*time.Millisecond)
	}
	return f, false
}

func writeFaultStatus(w http.ResponseWriter, f Fault) {
	for k, v := range f.Headers {
		w.Header().Set(k, v)
	}
	typ := cmp.Or(f.Type, errorTypeFor(f.Status))
	msg := cmp.Or(f.Message, "fake-anthropic: injected fault")
	writeError(w, f.Status, typ, msg)
}

// errorTypeFor is the error.type Anthropic uses for a status.
func errorTypeFor(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusUnauthorized:
		return "authentication_error"
	case http.StatusForbidden:
		return "permission_error"
	case http.StatusNotFound:
		return "not_found_error"
	case http.StatusRequestEntityTooLarge:
		return "request_too_large"
	case http.StatusTooManyRequests:
		return "rate_limit_error"
	case 529:
		return "overloaded_error"
	}
	return "api_error"
}

// sleep waits for d and reports false if the request ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
