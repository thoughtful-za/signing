package store

import (
	"context"
	"sync"
)

// Per-request read cache.
//
// One HTTP request often reads the same DynamoDB item more than once (for
// example the session in the renewal step and again in the handler, or the
// package by its link and again before saving). The cache remembers items read
// during one request and is cleared by every write in that request, so a read
// after a write always goes to DynamoDB. Compare-and-swap checks read fresh.
// Nothing is kept between requests, so revoked keys, disabled accounts and
// changed memberships are seen on the next request as before.

type requestCacheKey struct{}

type requestCache struct {
	mu    sync.Mutex
	items map[string]*item // nil value: the item does not exist
}

// WithRequestCache returns a context whose DynamoDB reads share a cache for
// the rest of the request.
func WithRequestCache(ctx context.Context) context.Context {
	if ctx.Value(requestCacheKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, requestCacheKey{}, &requestCache{items: map[string]*item{}})
}

// WithoutRequestCache returns a context whose reads skip the per-request
// cache. Reload-and-retry loops use it so a retry sees what is stored now.
func WithoutRequestCache(ctx context.Context) context.Context {
	if ctx.Value(requestCacheKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, requestCacheKey{}, (*requestCache)(nil))
}

func cacheOf(ctx context.Context) *requestCache {
	c, _ := ctx.Value(requestCacheKey{}).(*requestCache)
	return c
}

func cacheLookup(ctx context.Context, pk, sk string) (item, bool, bool) {
	c := cacheOf(ctx)
	if c == nil {
		return item{}, false, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[pk+"\x00"+sk]
	if !ok {
		return item{}, false, false
	}
	if it == nil {
		return item{}, false, true
	}
	return *it, true, true
}

func cacheStore(ctx context.Context, pk, sk string, it *item) {
	c := cacheOf(ctx)
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if it == nil {
		c.items[pk+"\x00"+sk] = nil
		return
	}
	cp := *it
	c.items[pk+"\x00"+sk] = &cp
}

func cacheDrop(ctx context.Context, pk, sk string) {
	cacheClear(ctx)
}

func cacheClear(ctx context.Context) {
	c := cacheOf(ctx)
	if c == nil {
		return
	}
	c.mu.Lock()
	c.items = map[string]*item{}
	c.mu.Unlock()
}
