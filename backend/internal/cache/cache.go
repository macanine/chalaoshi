package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const numShards = 64

const (
	// loadTimeout bounds a single singleflight loader. The loader runs detached from the
	// first caller's context so that one client hanging up (or a short boot deadline) cannot
	// fail every request waiting on the same key.
	loadTimeout = 30 * time.Second
	// Redis is an optional accelerator: keep it off the critical path with tight timeouts and
	// a small circuit breaker so a dead/slow Redis never stalls every cache miss.
	redisGetTimeout = 250 * time.Millisecond
	redisSetTimeout = 500 * time.Millisecond
	redisDelTimeout = 2 * time.Second
	redisBackoff    = 10 * time.Second
)

type entry struct {
	data      []byte
	expiresAt int64
}

type shard struct {
	mu    sync.RWMutex
	items map[string]entry
	max   int
}

// MultiCache provides a 64-way sharded in-memory L1 cache, optional Redis L2 cache,
// and singleflight stampede protection.
type MultiCache struct {
	shards [numShards]shard
	redis  *redis.Client
	sf     singleflight.Group
	// redisDownUntil (unix nanos) disables Redis reads/writes after a transport failure.
	redisDownUntil atomic.Int64
}

func New(maxItems int, rdb *redis.Client) *MultiCache {
	perShard := maxItems / numShards
	if perShard < 32 {
		perShard = 32
	}
	mc := &MultiCache{redis: rdb}
	for i := range mc.shards {
		mc.shards[i] = shard{
			items: make(map[string]entry, perShard/2),
			max:   perShard,
		}
	}
	return mc
}

func (c *MultiCache) shardFor(key string) *shard {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return &c.shards[h.Sum32()%numShards]
}

func (c *MultiCache) getL1(key string) ([]byte, bool) {
	s := c.shardFor(key)
	now := time.Now().UnixNano()
	s.mu.RLock()
	e, ok := s.items[key]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if now > e.expiresAt {
		s.mu.Lock()
		delete(s.items, key)
		s.mu.Unlock()
		return nil, false
	}
	return e.data, true
}

func (c *MultiCache) setL1(key string, data []byte, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	s := c.shardFor(key)
	now := time.Now().UnixNano()
	exp := now + ttl.Nanoseconds()
	s.mu.Lock()
	if len(s.items) >= s.max {
		// Evict expired entries first, then a small random sample to stay bounded without O(N) locks.
		removed := 0
		for k, v := range s.items {
			if now > v.expiresAt {
				delete(s.items, k)
				removed++
			}
			if removed >= 16 {
				break
			}
		}
		if len(s.items) >= s.max {
			for k := range s.items {
				delete(s.items, k)
				removed++
				if removed >= 16 {
					break
				}
			}
		}
	}
	s.items[key] = entry{data: data, expiresAt: exp}
	s.mu.Unlock()
}

func jitterTTL(ttl time.Duration) time.Duration {
	if ttl < 5*time.Second {
		return ttl
	}
	// +/- 15% jitter to prevent thundering herd expiration
	delta := float64(ttl) * 0.15
	return ttl + time.Duration((rand.Float64()*2-1)*delta)
}

func (c *MultiCache) redisUsable() bool {
	return c.redis != nil && time.Now().UnixNano() >= c.redisDownUntil.Load()
}

// redisFailed trips the breaker on transport errors (not misses, not caller cancellations).
func (c *MultiCache) redisFailed(parent context.Context, err error) {
	if err == nil || errors.Is(err, redis.Nil) || parent.Err() != nil {
		return
	}
	if c.redisDownUntil.Swap(time.Now().Add(redisBackoff).UnixNano()) < time.Now().UnixNano() {
		log.Printf("[cache] Redis error, bypassing L2 for %s: %v", redisBackoff, err)
	}
}

func (c *MultiCache) getL2(ctx context.Context, key string) ([]byte, bool) {
	if !c.redisUsable() {
		return nil, false
	}
	rctx, cancel := context.WithTimeout(ctx, redisGetTimeout)
	defer cancel()
	raw, err := c.redis.Get(rctx, "cl:"+key).Bytes()
	if err != nil {
		c.redisFailed(ctx, err)
		return nil, false
	}
	return raw, true
}

func (c *MultiCache) setL2(ctx context.Context, key string, raw []byte, ttl time.Duration) {
	if !c.redisUsable() {
		return
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), redisSetTimeout)
	defer cancel()
	c.redisFailed(ctx, c.redis.Set(rctx, "cl:"+key, raw, ttl).Err())
}

// GetOrLoad checks L1 -> L2 Redis -> singleflight loader, storing serialized JSON.
//
// The loader is shared by every concurrent caller of the same key and runs detached from any
// single caller's cancellation (bounded by loadTimeout); each caller still returns as soon as its
// own ctx is done, and a result that arrives late still warms the cache for the next request.
func GetOrLoad[T any](ctx context.Context, c *MultiCache, key string, l1TTL, l2TTL time.Duration, load func(context.Context) (T, error)) (T, error) {
	var zero T
	if raw, ok := c.getL1(key); ok {
		var val T
		if err := json.Unmarshal(raw, &val); err == nil {
			return val, nil
		}
	}

	if l2TTL > 0 {
		if raw, ok := c.getL2(ctx, key); ok {
			var val T
			if uErr := json.Unmarshal(raw, &val); uErr == nil {
				c.setL1(key, raw, jitterTTL(l1TTL))
				return val, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}

	// The same key may legitimately be read as different Go types (value vs pointer); keep their
	// in-flight loads apart so a waiter never receives a value of the wrong type.
	flightKey := fmt.Sprintf("%T|%s", zero, key)
	ch := c.sf.DoChan(flightKey, func() (v any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				err = fmt.Errorf("cache loader panic for %q: %v", key, rec)
			}
		}()
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
		defer cancel()
		val, lErr := load(lctx)
		if lErr != nil {
			return nil, lErr
		}
		if raw, mErr := json.Marshal(val); mErr == nil {
			c.setL1(key, raw, jitterTTL(l1TTL))
			if l2TTL > 0 {
				c.setL2(lctx, key, raw, jitterTTL(l2TTL))
			}
		}
		return val, nil
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return zero, res.Err
		}
		if v, ok := res.Val.(T); ok {
			return v, nil
		}
		return zero, fmt.Errorf("cache: unexpected %T for key %q", res.Val, key)
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

// Delete removes exact keys from L1 and L2.
func (c *MultiCache) Delete(ctx context.Context, keys ...string) {
	for _, key := range keys {
		s := c.shardFor(key)
		s.mu.Lock()
		delete(s.items, key)
		s.mu.Unlock()
		if c.redis != nil {
			dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), redisDelTimeout)
			_ = c.redis.Del(dctx, "cl:"+key).Err()
			cancel()
		}
	}
}

// DeletePrefix invalidates keys matching a prefix in L1 (and Redis via SCAN if configured).
func (c *MultiCache) DeletePrefix(ctx context.Context, prefix string) {
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		for k := range s.items {
			if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
				delete(s.items, k)
			}
		}
		s.mu.Unlock()
	}
	if c.redis != nil {
		// Invalidation must still reach Redis even if the triggering request has gone away.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		iter := c.redis.Scan(ctx, 0, "cl:"+prefix+"*", 1000).Iterator()
		var batch []string
		for iter.Next(ctx) {
			batch = append(batch, iter.Val())
			if len(batch) >= 200 {
				_ = c.redis.Del(ctx, batch...).Err()
				batch = batch[:0]
			}
		}
		if len(batch) > 0 {
			_ = c.redis.Del(ctx, batch...).Err()
		}
	}
}

// RateLimiter implements a bounded sharded sliding-window rate limiter.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]int64
	maxKeys int
	window  time.Duration
}

func NewRateLimiter(maxKeys int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string][]int64, 1024),
		maxKeys: maxKeys,
		window:  window,
	}
}

func (rl *RateLimiter) Allow(key string, limit int) (allowed bool, retryAfterSec int) {
	if limit <= 0 {
		return true, 0
	}
	now := time.Now().UnixMilli()
	cutoff := now - rl.window.Milliseconds()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if len(rl.buckets) > rl.maxKeys {
		// Evict stale entries
		for k, ts := range rl.buckets {
			if len(ts) == 0 || ts[len(ts)-1] <= cutoff {
				delete(rl.buckets, k)
			}
		}
		if len(rl.buckets) > rl.maxKeys {
			for k := range rl.buckets {
				delete(rl.buckets, k)
				if len(rl.buckets) <= rl.maxKeys*3/4 {
					break
				}
			}
		}
	}

	ts := rl.buckets[key]
	start := 0
	for start < len(ts) && ts[start] <= cutoff {
		start++
	}
	if start > 0 {
		ts = append(ts[:0], ts[start:]...)
	}

	if len(ts) >= limit {
		rl.buckets[key] = ts
		waitMs := (ts[0] + rl.window.Milliseconds()) - now
		sec := int((waitMs + 999) / 1000)
		if sec < 1 {
			sec = 1
		}
		return false, sec
	}

	ts = append(ts, now)
	rl.buckets[key] = ts
	return true, 0
}
