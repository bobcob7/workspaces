package fakeanthropic

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestControl(t *testing.T) {
	t.Run("lists the active faults with their remaining counts", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectStatus, Status: 401, Count: 2}}})
		url := serveTest(t, s.Control())
		res, body := call(t, http.MethodGet, url+"/faults", "", nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.JSONEq(t, `[{"model":"","count":2,"effect":"status","status":401,"type":"","message":"","headers":{},"delay_ms":0,"events":0}]`, body)
	})
	t.Run("replaces the faults with a fault object", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{})
		url := serveTest(t, s.Control())
		res, _ := call(t, http.MethodPut, url+"/faults", `{"effect":"status","status":529,"count":1}`, nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.Len(t, s.Faults(), 1)
		assert.Equal(t, 529, s.Faults()[0].Status)
	})
	t.Run("replaces the faults with an array of faults", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectHang}}})
		url := serveTest(t, s.Control())
		res, _ := call(t, http.MethodPut, url+"/faults", `[{"effect":"status","status":401},{"effect":"slow_first_token","delay_ms":5}]`, nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.Len(t, s.Faults(), 2)
	})
	t.Run("rejects an invalid fault with 400", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{})
		url := serveTest(t, s.Control())
		res, body := call(t, http.MethodPut, url+"/faults", `{"effect":"status","status":200}`, nil)
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		assert.Contains(t, body, "not an error status")
		assert.Empty(t, s.Faults())
	})
	t.Run("rejects unknown fields with 400", func(t *testing.T) {
		t.Parallel()
		url := serveTest(t, newTestServer(t, Config{}).Control())
		res, _ := call(t, http.MethodPut, url+"/faults", `{"effect":"hang","bogus":true}`, nil)
		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
	})
	t.Run("clears the faults with 204", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectHang}}})
		url := serveTest(t, s.Control())
		res, _ := call(t, http.MethodDelete, url+"/faults", "", nil)
		assert.Equal(t, http.StatusNoContent, res.StatusCode)
		assert.Empty(t, s.Faults())
	})
	t.Run("lists the recorded requests", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{})
		api := serveTest(t, s.API())
		ctl := serveTest(t, s.Control())
		_, _ = call(t, http.MethodPost, api+"/v1/messages", `{"model":"claude-haiku-5-5","messages":[]}`, map[string]string{"x-api-key": "k"})
		res, body := call(t, http.MethodGet, ctl+"/requests", "", nil)
		require.Equal(t, http.StatusOK, res.StatusCode)
		assert.Contains(t, body, `"path":"/v1/messages"`)
		assert.Contains(t, body, `"x_api_key":true`)
		assert.Contains(t, body, `"model":"claude-haiku-5-5"`)
	})
	t.Run("resets faults and requests with 204", func(t *testing.T) {
		t.Parallel()
		s := newTestServer(t, Config{Faults: []Fault{{Effect: effectStatus, Status: 500}}})
		api := serveTest(t, s.API())
		ctl := serveTest(t, s.Control())
		_, _ = call(t, http.MethodGet, api+"/v1/models", "", nil)
		res, _ := call(t, http.MethodPost, ctl+"/reset", "", nil)
		assert.Equal(t, http.StatusNoContent, res.StatusCode)
		assert.Empty(t, s.Faults())
		assert.Empty(t, s.Requests())
	})
}
