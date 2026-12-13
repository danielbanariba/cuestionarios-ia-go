package ratelimit

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestMemoryAllowsLimitThenDenies(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m := NewMemory(3, time.Hour)
	m.now = func() time.Time { return now }
	ctx := context.Background()

	for i := 1; i <= 3; i++ {
		if ok, _, err := m.Allow(ctx, "ip"); !ok || err != nil {
			t.Fatalf("call %d: allowed=%v err=%v, want allowed", i, ok, err)
		}
	}
	now = now.Add(10 * time.Minute)
	ok, retry, _ := m.Allow(ctx, "ip")
	if ok {
		t.Fatal("4th call must be denied")
	}
	if retry != 50*time.Minute {
		t.Fatalf("retryAfter = %v, want the remaining 50m of the window", retry)
	}
	// Denied calls must not push the window forward.
	now = now.Add(time.Minute)
	if _, retry, _ = m.Allow(ctx, "ip"); retry != 49*time.Minute {
		t.Fatalf("retryAfter after another denial = %v, want 49m", retry)
	}
}

func TestMemoryKeysAreIndependentAndWindowResets(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m := NewMemory(1, time.Hour)
	m.now = func() time.Time { return now }
	ctx := context.Background()

	if ok, _, _ := m.Allow(ctx, "a"); !ok {
		t.Fatal("a first call")
	}
	if ok, _, _ := m.Allow(ctx, "a"); ok {
		t.Fatal("a second call must be denied")
	}
	if ok, _, _ := m.Allow(ctx, "b"); !ok {
		t.Fatal("another key must have its own budget")
	}
	now = now.Add(time.Hour)
	if ok, _, _ := m.Allow(ctx, "a"); !ok {
		t.Fatal("a must be allowed again once the window has passed")
	}
}

func TestMemorySweepsExpiredEntries(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m := NewMemory(1, time.Minute)
	m.now = func() time.Time { return now }
	for i := 0; i < 100; i++ {
		_, _, _ = m.Allow(context.Background(), uuid.NewString())
	}
	now = now.Add(2 * time.Minute)
	_, _, _ = m.Allow(context.Background(), "fresh")
	if n := len(m.entries); n != 1 {
		t.Fatalf("entries = %d after expiry, want 1: the map would leak memory under many client IPs", n)
	}
}

func TestMemoryIsExactUnderConcurrency(t *testing.T) {
	m := NewMemory(50, time.Hour)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _, _ := m.Allow(context.Background(), "same"); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 50 {
		t.Fatalf("allowed = %d, want exactly 50", got)
	}
}

func redisClient(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL not set: skipping Redis rate limiter test")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatalf("TEST_REDIS_URL: %v", err)
	}
	c := redis.NewClient(opts)
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("redis ping: %v", err)
	}
	return c
}

func TestRedisAllowsLimitThenDenies(t *testing.T) {
	c := redisClient(t)
	l := NewRedis(c, "test:"+uuid.NewString()+":", 3, time.Hour)
	ctx := context.Background()

	for i := 1; i <= 3; i++ {
		if ok, _, err := l.Allow(ctx, "ip"); !ok || err != nil {
			t.Fatalf("call %d: allowed=%v err=%v", i, ok, err)
		}
	}
	ok, retry, err := l.Allow(ctx, "ip")
	if err != nil || ok {
		t.Fatalf("4th call: allowed=%v err=%v, want denied", ok, err)
	}
	if retry <= 0 || retry > time.Hour {
		t.Fatalf("retryAfter = %v, want within (0, 1h]", retry)
	}
	if ok, _, _ := l.Allow(ctx, "other"); !ok {
		t.Fatal("another key must have its own budget")
	}
}

func TestRedisWindowExpires(t *testing.T) {
	c := redisClient(t)
	l := NewRedis(c, "test:"+uuid.NewString()+":", 1, 300*time.Millisecond)
	ctx := context.Background()
	if ok, _, _ := l.Allow(ctx, "k"); !ok {
		t.Fatal("first call")
	}
	if ok, _, _ := l.Allow(ctx, "k"); ok {
		t.Fatal("second call must be denied")
	}
	time.Sleep(450 * time.Millisecond)
	if ok, _, _ := l.Allow(ctx, "k"); !ok {
		t.Fatal("allowed again after the window")
	}
}

func TestRedisKeyAlwaysHasTTL(t *testing.T) {
	// A key without TTL would block a client forever; the script must repair it.
	c := redisClient(t)
	prefix := "test:" + uuid.NewString() + ":"
	ctx := context.Background()
	if err := c.Set(ctx, prefix+"k", 7, 0).Err(); err != nil { // simulates a crash between INCR and PEXPIRE
		t.Fatal(err)
	}
	l := NewRedis(c, prefix, 100, time.Hour)
	if _, _, err := l.Allow(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if ttl := c.PTTL(ctx, prefix+"k").Val(); ttl <= 0 {
		t.Fatalf("PTTL = %v, want a positive TTL", ttl)
	}
}

func TestRedisExactUnderConcurrency(t *testing.T) {
	c := redisClient(t)
	l := NewRedis(c, "test:"+uuid.NewString()+":", 20, time.Hour)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _, err := l.Allow(context.Background(), "same"); err == nil && ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 20 {
		t.Fatalf("allowed = %d, want exactly 20", got)
	}
}

func TestRedisErrorIsReported(t *testing.T) {
	c := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 100 * time.Millisecond})
	defer c.Close()
	ok, _, err := NewRedis(c, "x:", 1, time.Hour).Allow(context.Background(), "k")
	if err == nil || ok {
		t.Fatalf("allowed=%v err=%v; an unreachable Redis must surface as an error, never as 'allowed'", ok, err)
	}
}
