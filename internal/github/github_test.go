package github

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bartventer/httpcache/store/driver"
	"github.com/stretchr/testify/require"
)

func TestReleasesRevalidatesWithTheCallersOwnToken(t *testing.T) {
	var revoked atomic.Bool
	var revalidated atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer first" {
			if r.Header.Get("If-None-Match") != "" {
				t.Error("another credential's validator was sent")
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if revoked.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		const etag = `"first-page"`
		w.Header().Set("Cache-Control", "private, max-age=60")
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
	require.EqualValues(t, 1, revalidated.Load(), "a fresh response is still revalidated with the caller's token")

	other, err := client.Releases(t.Context(), "second", "owner/repository")
	require.ErrorIs(t, err, ErrNotFound)
	require.Empty(t, other)
	revoked.Store(true)
	denied, err := client.Releases(t.Context(), "first", "owner/repository")
	require.ErrorIs(t, err, ErrRefused, "a revoked token is refused although its response is cached")
	require.Empty(t, denied)
}

func TestReleasesKeepsNothingGitHubMarksNoStore(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") != "" {
			t.Error("a no-store response's validator was kept")
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("ETag", `"first"`)
		_, _ = w.Write([]byte(`[{"tag_name":"helm/v1.0.0"}]`))
	}))
	defer server.Close()
	client := &Client{API: server.URL, HTTP: server.Client()}

	for range 3 {
		releases, err := client.Releases(t.Context(), "grant", "owner/repository")
		require.NoError(t, err)
		require.Len(t, releases, 1)
	}
	require.EqualValues(t, 3, requests.Load())
}

func TestBoundedStoreEvictsTheLeastRecentlyUsedPastItsBudget(t *testing.T) {
	s := newBoundedStore(10)
	require.NoError(t, s.Set("a", []byte("1234")))
	require.NoError(t, s.Set("b", []byte("1234")))
	_, err := s.Get("a")
	require.NoError(t, err)
	require.NoError(t, s.Set("c", []byte("1234")))

	_, err = s.Get("b")
	require.ErrorIs(t, err, driver.ErrNotExist, "the least recently used entry went first")
	for _, key := range []string{"a", "c"} {
		_, err := s.Get(key)
		require.NoError(t, err, key)
	}
	require.LessOrEqual(t, s.used, 10)

	require.NoError(t, s.Set("big", []byte(strings.Repeat("x", 11))))
	_, err = s.Get("big")
	require.ErrorIs(t, err, driver.ErrNotExist, "an entry larger than the budget is not kept")
	require.NoError(t, s.Delete("a"))
	require.ErrorIs(t, s.Delete("a"), driver.ErrNotExist)
	require.Equal(t, 4, s.used)
}
