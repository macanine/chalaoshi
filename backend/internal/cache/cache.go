package cache

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

const numShards = 64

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

// GetOrLoad checks L1 -> L2 Redis -> singleflight loader, storing serialized JSON.
func GetOrLoad[T any](ctx context.Context, c *MultiCache, key string, l1TTL, l2TTL time.Duration, load func(context.Context) (T, error)) (T, error) {
	var zero T
	if raw, ok := c.getL1(key); ok {
		var val T
		if err := json.Unmarshal(raw, &val); err == nil {
			return val, nil
		}
	}

	if c.redis != nil && l2TTL > 0 {
		if raw, err := c.redis.Get(ctx, "cl:"+key).Bytes(); err == nil {
			var val T
			if uErr := json.Unmarshal(raw, &val); uErr == nil {
				c.setL1(key, raw, jitterTTL(l1TTL))
				return val, nil
			}
		}
	}

	v, err, _ := c.sf.Do(key, func() (any, error) {
		val, err := load(ctx)
		if err != nil {
			return nil, err
		}
		raw, mErr := json.Marshal(val)
		if mErr == nil {
			c.setL1(key, raw, jitterTTL(l1TTL))
			if c.redis != nil && l2TTL > 0 {
				_ = c.redis.Set(ctx, "cl:"+key, raw, jitterTTL(l2TTL)).Err()
			}
		}
		return val, nil
	})
	if err != nil {
		return zero, err
	}
	return v.(T), nil
}

// Delete removes exact keys from L1 and L2.
func (c *MultiCache) Delete(ctx context.Context, keys ...string) {
	for _, key := range keys {
		s := c.shardFor(key)
		s.mu.Lock()
		delete(s.items, key)
		s.mu.Unlock()
		if c.redis != nil {
			_ = c.redis.Del(ctx, "cl:"+key).Err()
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
		iter := c.redis.Scan(ctx, 0, "cl:"+prefix+"*", 100).Iterator()
		var batch []string
		for iter.Next(ctx) {
			batch = append(batch, iter.Val())
			if len(batch) >= 50 {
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
