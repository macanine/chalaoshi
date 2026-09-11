/** 极简滑动窗口限流, 保护上游 chalaoshi.de */

type Window = { timestamps: number[]; lastSeen: number };

type RateLimitState = { windows: Map<string, Window>; nextPruneAt: number };

// 与 cache.ts 一样挂到 globalThis: Next.js 热重载会重新执行模块, 不挂的话计数器会被重置,
// 开发/预览时 limiter 形同虚设。
const state: RateLimitState =
  (globalThis as typeof globalThis & { __chalaoshiRateLimit?: RateLimitState }).__chalaoshiRateLimit ??= {
    windows: new Map(),
    nextPruneAt: 0,
  };

const windows = state.windows;
const MAX_CLIENTS = 5_000;

function pruneWindows(now: number, windowMs: number): void {
  for (const [key, win] of windows) {
    if (win.lastSeen > now - windowMs) continue;
    windows.delete(key);
  }
}

export function rateLimit(
  key: string,
  limit: number,
  windowMs: number
): { allowed: boolean; remaining: number; retryAfter: number } {
  if (!Number.isSafeInteger(limit) || limit <= 0) {
    throw new RangeError('limit must be a positive safe integer');
  }
  if (!Number.isFinite(windowMs) || windowMs <= 0) {
    throw new RangeError('windowMs must be a positive finite number');
  }
  const now = Date.now();
  if (now >= state.nextPruneAt) {
    pruneWindows(now, windowMs);
    state.nextPruneAt = now + Math.min(windowMs, 60_000);
  }
  let win = windows.get(key);
  if (!win) {
    while (windows.size >= MAX_CLIENTS) {
      const oldest = windows.keys().next().value;
      if (oldest === undefined) break;
      windows.delete(oldest);
    }
    win = { timestamps: [], lastSeen: now };
    windows.set(key, win);
  } else {
    // 刷新 Map 插入顺序，使容量淘汰近似 LRU，避免活跃客户端先于陈旧客户端被移除。
    windows.delete(key);
    windows.set(key, win);
  }
  win.lastSeen = now;
  while (win.timestamps.length && win.timestamps[0] <= now - windowMs) {
    win.timestamps.shift();
  }
  if (win.timestamps.length >= limit) {
    const retryAfter = Math.max(1, Math.ceil((win.timestamps[0] + windowMs - now) / 1000));
    return { allowed: false, remaining: 0, retryAfter };
  }
  win.timestamps.push(now);
  return { allowed: true, remaining: limit - win.timestamps.length, retryAfter: 0 };
}
