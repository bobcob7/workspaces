package fakeanthropic

import (
	"context"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateFaults(t *testing.T) {
	models := []string{"m"}
	t.Run("accepts each effect", func(t *testing.T) {
		faults := []Fault{
			{Effect: effectStatus, Status: 401},
			{Effect: effectHang},
			{Effect: effectSlowFirstToken, DelayMS: 10},
			{Effect: effectDropAfterEvents, Events: 2},
		}
		require.NoError(t, validateFaults(faults, models))
	})
	t.Run("rejects an unknown effect", func(t *testing.T) {
		err := validateFaults([]Fault{{Effect: "explode"}}, models)
		require.ErrorIs(t, err, errInvalidFault)
	})
	t.Run("rejects a status that is not an error status", func(t *testing.T) {
		err := validateFaults([]Fault{{Effect: effectStatus, Status: 200}}, models)
		require.ErrorIs(t, err, errInvalidFault)
	})
	t.Run("rejects a status effect without a status", func(t *testing.T) {
		err := validateFaults([]Fault{{Effect: effectStatus}}, models)
		require.ErrorIs(t, err, errInvalidFault)
	})
	t.Run("rejects drop_after_events without events", func(t *testing.T) {
		err := validateFaults([]Fault{{Effect: effectDropAfterEvents}}, models)
		require.ErrorIs(t, err, errInvalidFault)
	})
	t.Run("rejects a negative count", func(t *testing.T) {
		err := validateFaults([]Fault{{Effect: effectHang, Count: -1}}, models)
		require.ErrorIs(t, err, errInvalidFault)
	})
	t.Run("rejects a model that is not served", func(t *testing.T) {
		err := validateFaults([]Fault{{Effect: effectHang, Model: "other"}}, models)
		require.ErrorIs(t, err, errInvalidFault)
	})
}

func TestFaultAffects(t *testing.T) {
	t.Run("scopes a fault to its model", func(t *testing.T) {
		f := Fault{Effect: effectHang, Model: "a"}
		assert.True(t, f.affects(target{model: "a"}))
		assert.False(t, f.affects(target{model: "b"}))
		assert.False(t, f.affects(target{}))
	})
	t.Run("applies a status to every request", func(t *testing.T) {
		f := Fault{Effect: effectStatus, Status: 500}
		assert.True(t, f.affects(target{}))
		assert.True(t, f.affects(target{model: "a", stream: true}))
	})
	t.Run("applies a drop only to streamed requests", func(t *testing.T) {
		f := Fault{Effect: effectDropAfterEvents, Events: 1}
		assert.False(t, f.affects(target{model: "a"}))
		assert.True(t, f.affects(target{model: "a", stream: true}))
	})
}

func TestTakeFault(t *testing.T) {
	t.Run("uses up a counted fault", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectStatus, Status: 500, Count: 2}}})
		_, ok := s.takeFault(target{})
		require.True(t, ok)
		_, ok = s.takeFault(target{})
		require.True(t, ok)
		_, ok = s.takeFault(target{})
		assert.False(t, ok)
		assert.Empty(t, s.Faults())
	})
	t.Run("keeps an uncounted fault", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectStatus, Status: 500}}})
		for range 5 {
			_, ok := s.takeFault(target{})
			require.True(t, ok)
		}
		assert.Len(t, s.Faults(), 1)
	})
	t.Run("skips faults that do not affect the request without using them up", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectStatus, Status: 500, Model: "claude-sonnet-5-5", Count: 1}}})
		_, ok := s.takeFault(target{model: "claude-haiku-5-5"})
		assert.False(t, ok)
		assert.Equal(t, 1, s.Faults()[0].Count)
	})
	t.Run("returns the first matching fault", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{
			{Effect: effectStatus, Status: 401},
			{Effect: effectStatus, Status: 529},
		}})
		f, ok := s.takeFault(target{})
		require.True(t, ok)
		assert.Equal(t, 401, f.Status)
	})
}

func TestInject(t *testing.T) {
	t.Run("writes an injected status with its headers and error body", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{{
			Effect:  effectStatus,
			Status:  429,
			Type:    "rate_limit_error",
			Message: "slow down",
			Headers: map[string]string{"retry-after": "3"},
		}}})
		rec := httptest.NewRecorder()
		f, done := s.inject(t.Context(), rec, target{model: "m"})
		require.True(t, done)
		assert.Equal(t, effectStatus, f.Effect)
		assert.Equal(t, 429, rec.Code)
		assert.Equal(t, "3", rec.Header().Get("retry-after"))
		assert.JSONEq(t, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`, rec.Body.String())
	})
	t.Run("leaves the reply alone when no fault applies", func(t *testing.T) {
		s := newTestServer(t, Config{})
		rec := httptest.NewRecorder()
		_, done := s.inject(t.Context(), rec, target{model: "m"})
		assert.False(t, done)
		assert.Equal(t, 200, rec.Code)
	})
	t.Run("delays the reply for slow_first_token", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectSlowFirstToken, DelayMS: 30}}})
		start := time.Now()
		_, done := s.inject(t.Context(), httptest.NewRecorder(), target{})
		assert.False(t, done)
		assert.GreaterOrEqual(t, time.Since(start), 30*time.Millisecond)
	})
	t.Run("hangs until the request ends", func(t *testing.T) {
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectHang}}})
		ctx, cancel := context.WithCancel(t.Context())
		var cancelledAt atomic.Int64
		time.AfterFunc(20*time.Millisecond, func() {
			cancelledAt.Store(time.Now().UnixNano())
			cancel()
		})
		_, done := s.inject(ctx, httptest.NewRecorder(), target{})
		returnedAt := time.Now().UnixNano()
		assert.True(t, done)
		require.NotZero(t, cancelledAt.Load(), "inject returned before the context was cancelled")
		assert.GreaterOrEqual(t, returnedAt, cancelledAt.Load())
		assert.ErrorIs(t, ctx.Err(), context.Canceled)
	})
}

func TestErrorTypeFor(t *testing.T) {
	cases := map[int]string{
		400: "invalid_request_error",
		401: "authentication_error",
		403: "permission_error",
		404: "not_found_error",
		429: "rate_limit_error",
		500: "api_error",
		529: "overloaded_error",
	}
	for status, want := range cases {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			assert.Equal(t, want, errorTypeFor(status))
		})
	}
	t.Run("falls back to api_error", func(t *testing.T) {
		assert.Equal(t, "api_error", errorTypeFor(418))
	})
}

func TestDecodeFaults(t *testing.T) {
	t.Run("reads a single fault object", func(t *testing.T) {
		faults, err := decodeFaults([]byte(`{"effect":"hang"}`))
		require.NoError(t, err)
		assert.Equal(t, []Fault{{Effect: effectHang}}, faults)
	})
	t.Run("reads an array of faults", func(t *testing.T) {
		faults, err := decodeFaults([]byte(`[{"effect":"hang"},{"effect":"status","status":401}]`))
		require.NoError(t, err)
		assert.Len(t, faults, 2)
	})
	t.Run("rejects an empty body", func(t *testing.T) {
		_, err := decodeFaults([]byte("  "))
		require.ErrorIs(t, err, errInvalidFault)
	})
	t.Run("rejects unknown members", func(t *testing.T) {
		_, err := decodeFaults([]byte(`{"effect":"hang","bogus":1}`))
		require.ErrorIs(t, err, errInvalidFault)
	})
}
