package github

import (
	"fmt"
	"net/url"
	"strconv"
	"sync"

	"github.com/bartventer/httpcache"
	"github.com/bartventer/httpcache/store"
	"github.com/bartventer/httpcache/store/driver"
	"k8s.io/utils/lru"

	"net/http"
)

// cacheScheme names the bounded in-memory store of the RFC 9111 cache, in
// httpcache's store registry.
const cacheScheme = "toolchain-manager-lru"

// defaultCacheBytes bounds the responses the cache keeps: a page of 100
// GitHub releases is 150 to 300 KiB.
const defaultCacheBytes = 32 << 20

func init() {
	store.Register(cacheScheme, driver.DriverFunc(func(u *url.URL) (driver.Conn, error) {
		budget := defaultCacheBytes
		if raw := u.Query().Get("maxBytes"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("%s: maxBytes %q is not a positive number", cacheScheme, raw)
			}
			budget = n
		}
		return newBoundedStore(budget), nil
	}))
}

// cachingTransport is an RFC 9111 private cache in front of upstream, its
// stored responses bounded by size.
func cachingTransport(upstream http.RoundTripper) http.RoundTripper {
	return httpcache.NewTransport(cacheScheme+"://", httpcache.WithUpstream(upstream))
}

// boundedStore keeps cached responses up to a total size, evicting the least
// recently used first.
type boundedStore struct {
	mu     sync.Mutex
	budget int
	used   int
	lru    *lru.Cache
}

func newBoundedStore(budget int) *boundedStore {
	s := &boundedStore{budget: budget}
	s.lru = lru.NewWithEvictionFunc(0, func(_ lru.Key, value any) {
		s.used -= len(value.([]byte))
	})
	return s
}

var _ driver.Conn = (*boundedStore)(nil)

func (s *boundedStore) Get(key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.lru.Get(key)
	if !ok {
		return nil, driver.ErrNotExist
	}
	return append([]byte(nil), value.([]byte)...), nil
}

// Set stores a copy of value; a value larger than the whole budget is not
// kept.
func (s *boundedStore) Set(key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lru.Remove(key)
	if len(value) > s.budget {
		return nil
	}
	s.lru.Add(key, append([]byte(nil), value...))
	s.used += len(value)
	for s.used > s.budget {
		s.lru.RemoveOldest()
	}
	return nil
}

func (s *boundedStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.lru.Get(key); !ok {
		return driver.ErrNotExist
	}
	s.lru.Remove(key)
	return nil
}
