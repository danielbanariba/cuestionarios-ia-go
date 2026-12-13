// Package ratelimit implements app.RateLimiter with fixed windows: at most
// `limit` actions per key per `window`, counted from the key's first action.
package ratelimit

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Memory is a process-local limiter, used when no Redis is configured.
type Memory struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu        sync.Mutex
	entries   map[string]*entry
	nextSweep time.Time
}

type entry struct {
	count   int
	expires time.Time
}

// NewMemory returns an in-memory limiter allowing limit actions per key per window.
func NewMemory(limit int, window time.Duration) *Memory {
	return &Memory{limit: limit, window: window, now: time.Now, entries: map[string]*entry{}}
}

// Allow implements app.RateLimiter.
func (m *Memory) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.sweep(now)

	e, ok := m.entries[key]
	if !ok || !now.Before(e.expires) {
		e = &entry{expires: now.Add(m.window)}
		m.entries[key] = e
	}
	e.count++
	if e.count > m.limit {
		return false, e.expires.Sub(now), nil
	}
	return true, 0, nil
}

// sweep drops expired entries at most once per window so the map cannot grow without bound.
func (m *Memory) sweep(now time.Time) {
	if now.Before(m.nextSweep) {
		return
	}
	for k, e := range m.entries {
		if !now.Before(e.expires) {
			delete(m.entries, k)
		}
	}
	m.nextSweep = now.Add(m.window)
}

// incrScript increments the counter and makes sure the key always has a TTL, so a
// crash between INCR and PEXPIRE can never leave a key that blocks forever.
// It returns {count, ttl in ms}.
var incrScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
local ttl = redis.call('PTTL', KEYS[1])
if count == 1 or ttl < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  ttl = tonumber(ARGV[1])
end
return {count, ttl}
`)

// Redis is a limiter shared by every process that uses the same Redis.
type Redis struct {
	client redis.Scripter
	limit  int
	window time.Duration
	prefix string
}

// NewRedis returns a Redis-backed limiter. Keys are stored under prefix.
func NewRedis(client redis.Scripter, prefix string, limit int, window time.Duration) *Redis {
	return &Redis{client: client, prefix: prefix, limit: limit, window: window}
}

// Allow implements app.RateLimiter.
func (r *Redis) Allow(ctx context.Context, key string) (bool, time.Duration, error) {
	res, err := incrScript.Run(ctx, r.client, []string{r.prefix + key}, r.window.Milliseconds()).Int64Slice()
	if err != nil {
		return false, 0, fmt.Errorf("redis rate limit script: %w", err)
	}
	if len(res) != 2 {
		return false, 0, fmt.Errorf("redis rate limit script returned %d values, want 2", len(res))
	}
	count, ttlMs := res[0], res[1]
	if count > int64(r.limit) {
		return false, max(time.Duration(ttlMs)*time.Millisecond, time.Millisecond), nil
	}
	return true, 0, nil
}
