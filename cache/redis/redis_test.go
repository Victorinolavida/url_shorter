package redis

import (
	"net"
	"os"
	"testing"
	"time"

	"url_shorter/cache"
	"url_shorter/config"
	"url_shorter/internal/entity"

	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// newTestCache returns the cache, a plain client to inspect it, and an unused
// code whose key is deleted when the test ends. No other key is touched.
func newTestCache(t *testing.T) (cache.Cache, *goredis.Client, string) {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	host, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	linkCache, err := NewRedisClient(config.Redis{Host: host, Port: port})
	require.NoError(t, err)

	random, err := entity.RandomKey(20)
	require.NoError(t, err)
	code := "test-" + random
	client := goredis.NewClient(&goredis.Options{Addr: addr})
	t.Cleanup(func() {
		client.Del(t.Context(), code)
		client.Close()
	})
	return linkCache, client, code
}

func TestValidateConfig(t *testing.T) {
	for _, tt := range []struct {
		conf config.Redis
		want string
	}{
		{config.Redis{Host: "localhost", Port: "6379"}, "localhost:6379"},
		{config.Redis{Host: " localhost ", Port: " 6379 "}, "localhost:6379"},
		{config.Redis{Host: "::1", Port: "65535"}, "[::1]:65535"},
	} {
		got, err := validateConfig(tt.conf)
		require.NoError(t, err)
		require.Equal(t, tt.want, got)
	}
	for _, conf := range []config.Redis{
		{Host: "", Port: "6379"},
		{Host: " ", Port: "6379"},
		{Host: "localhost", Port: ""},
		{Host: "localhost", Port: "abc"},
		{Host: "localhost", Port: "0"},
		{Host: "localhost", Port: "65536"},
	} {
		_, err := NewRedisClient(conf)
		require.Error(t, err, "%+v", conf)
	}
}

func TestCacheSetAndGet(t *testing.T) {
	linkCache, client, code := newTestCache(t)
	now := time.Now()
	expiresAt := now.Add(10 * time.Minute)
	for _, tt := range []struct {
		name      string
		expiresAt *time.Time
		ttl       time.Duration
	}{
		{"never expires", nil, time.Hour},
		{"kept until the link expires", &expiresAt, 10 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			link := &entity.Link{ID: 7, Code: code, Status: entity.ActiveStatus, RawUrl: "https://example.com",
				HashUrl: []byte{1, 2}, CreatedAt: now, ExpiresAt: tt.expiresAt}
			require.NoError(t, linkCache.Set(t.Context(), link))

			got, err := linkCache.Get(t.Context(), code)
			require.NoError(t, err)
			require.WithinDuration(t, link.CreatedAt, got.CreatedAt, 0)
			if tt.expiresAt == nil {
				require.Nil(t, got.ExpiresAt)
			} else {
				require.WithinDuration(t, *tt.expiresAt, *got.ExpiresAt, 0)
			}
			got.CreatedAt, got.ExpiresAt = link.CreatedAt, link.ExpiresAt
			require.Equal(t, link, got)

			ttl, err := client.TTL(t.Context(), code).Result()
			require.NoError(t, err)
			require.InDelta(t, tt.ttl.Seconds(), ttl.Seconds(), 30)
		})
	}
}

func TestCacheSetExpiredLinkRemovesIt(t *testing.T) {
	linkCache, _, code := newTestCache(t)
	link := &entity.Link{Code: code, Status: entity.ActiveStatus}
	require.NoError(t, linkCache.Set(t.Context(), link))

	past := time.Now().Add(-time.Minute)
	link.ExpiresAt = &past
	require.NoError(t, linkCache.Set(t.Context(), link))
	_, err := linkCache.Get(t.Context(), code)
	require.ErrorIs(t, err, cache.ErrCacheMiss)
}

func TestCacheDelete(t *testing.T) {
	linkCache, _, code := newTestCache(t)
	require.NoError(t, linkCache.Set(t.Context(), &entity.Link{Code: code}))
	require.NoError(t, linkCache.Delete(t.Context(), code))
	_, err := linkCache.Get(t.Context(), code)
	require.ErrorIs(t, err, cache.ErrCacheMiss)
	require.NoError(t, linkCache.Delete(t.Context(), code), "deleting a missing link is not an error")
}

func TestCacheGetCorruptedValue(t *testing.T) {
	linkCache, client, code := newTestCache(t)
	require.NoError(t, client.Set(t.Context(), code, "not a link", time.Minute).Err())
	_, err := linkCache.Get(t.Context(), code)
	require.Error(t, err)
	require.NotErrorIs(t, err, cache.ErrCacheMiss)
}
