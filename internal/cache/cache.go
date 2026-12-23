package cache

import (
	"context"
	"time"

	"github.com/viccon/sturdyc"

	"github.com/KubeRocketCI/gitfusion/internal/models"
)

const detachedFetchTimeout = 60 * time.Second

// Detached is for a fetch that every request for a cache key waits for: one canceled request must not fail
// the others.
func Detached[T any](fetch sturdyc.FetchFn[T]) sturdyc.FetchFn[T] {
	return func(ctx context.Context) (T, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), detachedFetchTimeout)
		defer cancel()

		return fetch(ctx)
	}
}

func NewRepositoryCache() *sturdyc.Client[[]models.Repository] {
	return newDiscoveryCache[[]models.Repository]()
}

func NewGitHubOrganizationCache(opts ...sturdyc.Option) *sturdyc.Client[[]models.Organization] {
	return newDiscoveryCache[[]models.Organization](opts...)
}

func NewOrganizationCache(opts ...sturdyc.Option) *sturdyc.Client[[]models.Organization] {
	// Maximum number of entries in the cache. Exceeding this number triggers eviction.
	capacity := 100
	// Number of shards to use. More shards reduce write lock contention.
	numShards := 8
	// Time-to-live for cache entries. Controls how long items stay in cache.
	ttl := 30 * time.Minute
	// Percentage of entries to evict when the cache reaches capacity.
	evictionPercentage := 10
	// Minimum delay before a background refresh is triggered for a frequently accessed key.
	minRefreshDelay := 2 * time.Minute
	// Maximum delay before a background refresh is triggered for a frequently accessed key.
	maxRefreshDelay := 5 * time.Minute
	// If a cache entry is older than this, a synchronous refresh is performed (user waits).
	synchronousRefreshDelay := ttl
	// Base delay for exponential backoff when background refreshes fail.
	retryBaseDelay := 30 * time.Second

	opts = append(
		[]sturdyc.Option{
			sturdyc.WithEarlyRefreshes(minRefreshDelay, maxRefreshDelay, synchronousRefreshDelay, retryBaseDelay),
		},
		opts...,
	)

	return sturdyc.New[[]models.Organization](capacity, numShards, ttl, evictionPercentage, opts...)
}

func newDiscoveryCache[T any](opts ...sturdyc.Option) *sturdyc.Client[T] {
	// Maximum number of entries in the cache. Exceeding this number triggers eviction.
	capacity := 100
	// Number of shards to use. More shards reduce write lock contention.
	numShards := 8
	// Time-to-live for cache entries. Controls how long items stay in cache.
	ttl := 2 * time.Minute
	// Percentage of entries to evict when the cache reaches capacity.
	evictionPercentage := 10
	// Minimum delay before a background refresh is triggered for a frequently accessed key.
	minRefreshDelay := 10 * time.Second
	// Maximum delay before a background refresh is triggered for a frequently accessed key.
	maxRefreshDelay := 30 * time.Second
	// If a cache entry is older than this, a synchronous refresh is performed (user waits).
	synchronousRefreshDelay := 60 * time.Second
	// Base delay for exponential backoff when background refreshes fail.
	retryBaseDelay := 2 * time.Second

	opts = append(
		[]sturdyc.Option{
			sturdyc.WithEarlyRefreshes(minRefreshDelay, maxRefreshDelay, synchronousRefreshDelay, retryBaseDelay),
		},
		opts...,
	)

	return sturdyc.New[T](capacity, numShards, ttl, evictionPercentage, opts...)
}
