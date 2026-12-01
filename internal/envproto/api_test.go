package envproto

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheckEndpoint(t *testing.T) {
	t.Run("accepts host:port with a host and a port from 1 to 65535", func(t *testing.T) {
		for _, endpoint := range []string{"ws.example.com:8885", "127.0.0.1:1", "[::1]:65535"} {
			assert.NoError(t, CheckEndpoint(endpoint), endpoint)
		}
	})
	t.Run("refuses an endpoint that is not host:port with a usable port", func(t *testing.T) {
		bad := []string{"", "ws.example.com", "ws.example.com:0", "ws.example.com:65536", "ws.example.com:+80", ":8885"}
		for _, endpoint := range bad {
			assert.Error(t, CheckEndpoint(endpoint), endpoint)
		}
	})
	t.Run("refuses an endpoint longer than MaxEndpointBytes", func(t *testing.T) {
		long := strings.Repeat("h", MaxEndpointBytes-4) + ":8885"
		assert.Len(t, long, MaxEndpointBytes+1)
		assert.Error(t, CheckEndpoint(long))
	})
}

func TestIsArtifactContentGet(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/artifacts/abc/content", true},
		{http.MethodPost, "/v1/artifacts/abc/content", false},
		{http.MethodGet, "/v1/artifacts/content", false}, // the show route of an artifact called "content".
		{http.MethodGet, "/v1/artifacts//content", false},
		{http.MethodGet, "/v1/artifacts/abc/threads/content", false},
		{http.MethodGet, "/v1/artifacts/abc/x/content", false},
		{http.MethodGet, "/v1/artifacts/abc/content/", false},
		{http.MethodGet, "/v1/artifacts", false},
		{http.MethodGet, "/other/abc/content", false},
	} {
		assert.Equal(t, tc.want, IsArtifactContentGet(tc.method, tc.path), "%s %s", tc.method, tc.path)
	}
}

// The gate and the router must agree on what the content route is.
func TestIsArtifactContentGet_matchesPattern(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	matched := false
	mux.HandleFunc(ArtifactContentPattern, func(http.ResponseWriter, *http.Request) { matched = true })
	for _, path := range []string{"/v1/artifacts/abc/content", "/v1/artifacts/content", "/v1/artifacts/a/b/content", "/v1/artifacts/abc/content/"} {
		matched = false
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		assert.Equal(t, matched, IsArtifactContentGet(http.MethodGet, path), path)
	}
}
