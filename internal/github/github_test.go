package github

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReleasesRevalidatesTheCallersGrant(t *testing.T) {
	var revoked atomic.Bool
	var revalidated atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer first" {
			if r.Header.Get("If-None-Match") != "" {
				t.Error("another grant's validator was sent")
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if revoked.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		const etag = `"first-page"`
		if r.Header.Get("If-None-Match") == etag {
			revalidated.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = w.Write([]byte(`[{"tag_name":"helm/v1.0.0"}]`))
	}))
	defer server.Close()
	client := &Client{API: server.URL, HTTP: server.Client()}

	releases, err := client.Releases(t.Context(), "first", "owner/repository")
	require.NoError(t, err)
	require.Len(t, releases, 1)
	repeated, err := client.Releases(t.Context(), "first", "owner/repository")
	require.NoError(t, err)
	require.Equal(t, releases, repeated)
	require.EqualValues(t, 1, revalidated.Load())

	other, err := client.Releases(t.Context(), "second", "owner/repository")
	require.ErrorIs(t, err, ErrNotFound)
	require.Empty(t, other)
	revoked.Store(true)
	denied, err := client.Releases(t.Context(), "first", "owner/repository")
	require.ErrorIs(t, err, ErrRefused)
	require.Empty(t, denied)
}

func TestReleasePageDoesNotRetainValidatorAfterNoStore(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 2:
			if r.Header.Get("If-None-Match") != `"first"` {
				t.Error("release page was not revalidated")
			}
			w.Header().Set("Cache-Control", "private, no-store")
			w.WriteHeader(http.StatusNotModified)
		default:
			if r.Header.Get("If-None-Match") != "" {
				t.Error("release page kept a validator after no-store")
			}
			w.Header().Set("ETag", `"first"`)
			_, _ = w.Write([]byte(`[{"tag_name":"helm/v1.0.0"}]`))
		}
	}))
	defer server.Close()
	client := &Client{API: server.URL, HTTP: server.Client()}

	for range 3 {
		releases, err := client.Releases(t.Context(), "grant", "owner/repository")
		require.NoError(t, err)
		require.Len(t, releases, 1)
	}
}
