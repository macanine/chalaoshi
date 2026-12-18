const HOP_BY_HOP = new Set([
  'connection',
  'keep-alive',
  'proxy-authenticate',
  'proxy-authorization',
  'te',
  'trailer',
  'transfer-encoding',
  'upgrade',
]);

const STRIP_REQUEST_HEADERS = new Set([
  ...HOP_BY_HOP,
  'accept-encoding',
  'authorization',
  'cookie',
  'host',
  'x-upstream-token',
  'x-forwarded-for',
  'x-forwarded-host',
  'x-forwarded-proto',
  'x-real-ip',
]);

const STRIP_RESPONSE_HEADERS = new Set([...HOP_BY_HOP, 'set-cookie', 'cookie']);

const BLOCK_MARKERS = [
  '今日访问额度已用完',
  'Attention Required! | Cloudflare',
  'Sorry, you have been blocked',
  'Just a moment...',
  'cf-browser-verification',
  'Enable JavaScript and cookies to continue',
];

const DOMAIN_LEVEL_STATUS = new Set([403, 408, 429]);
const BLOCK_SCAN_BYTES = 64 * 1024;

function isBadStatus(status) {
  return DOMAIN_LEVEL_STATUS.has(status) || status >= 500;
}

function looksBlocked(text) {
  return BLOCK_MARKERS.some((marker) => text.includes(marker));
}

function safeEqual(a, b) {
  if (typeof a !== 'string' || typeof b !== 'string') return false;
  const left = new TextEncoder().encode(a);
  const right = new TextEncoder().encode(b);
  if (left.length !== right.length) return false;
  let diff = 0;
  for (let i = 0; i < left.length; i += 1) diff |= left[i] ^ right[i];
  return diff === 0;
}

function parseOrigins(...raw) {
  const out = [];
  const seen = new Set();
  for (const item of raw) {
    for (const part of String(item ?? '').split(',')) {
      const trimmed = part.trim().replace(/\/+$/, '');
      if (!trimmed || seen.has(trimmed)) continue;
      let parsed;
      try {
        parsed = new URL(trimmed);
      } catch {
        continue;
      }
      if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') continue;
      seen.add(trimmed);
      out.push(trimmed);
    }
  }
  return out;
}

function classify(pathname) {
  if (pathname === '/gpa' || pathname.startsWith('/gpa/')) return 'api';
  if (pathname === '/comments' || pathname.startsWith('/comments/')) return 'api';
  if (pathname.startsWith('/api/')) return 'api';
  return 'web';
}

function jsonResponse(payload, status) {
  return new Response(JSON.stringify(payload), {
    status,
    headers: {
      'content-type': 'application/json; charset=utf-8',
      'cache-control': 'no-store',
    },
  });
}

function upstreamHeaders(request) {
  const headers = new Headers();
  for (const [key, value] of request.headers) {
    const lower = key.toLowerCase();
    if (STRIP_REQUEST_HEADERS.has(lower)) continue;
    if (lower.startsWith('cf-')) continue;
    headers.set(key, value);
  }
  if (!headers.has('user-agent')) {
    headers.set('user-agent', 'Mozilla/5.0 (compatible; chalaoshi-upstream-worker/1.0)');
  }
  if (!headers.has('accept')) {
    headers.set('accept', 'text/html,application/xhtml+xml,*/*;q=0.8');
  }
  return headers;
}

function sanitizeResponseHeaders(source, origin, attempts) {
  const headers = new Headers();
  for (const [key, value] of source) {
    if (STRIP_RESPONSE_HEADERS.has(key.toLowerCase())) continue;
    headers.set(key, value);
  }
  headers.set('x-upstream-origin', origin);
  headers.set('x-upstream-attempts', String(attempts));
  headers.set('cache-control', 'no-store');
  return headers;
}

async function attemptOrigin(request, origin, pathname, search, timeoutMs) {
  const target = new URL(pathname + search, origin);
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetch(target.toString(), {
      method: request.method,
      headers: upstreamHeaders(request),
      redirect: 'follow',
      signal: controller.signal,
    });

    if (request.method === 'HEAD') {
      await response.body?.cancel().catch(() => {});
      return { response, body: null, blocked: false, empty: false };
    }

    const buffer = await response.arrayBuffer();
    const head = new TextDecoder('utf-8', { fatal: false }).decode(
      buffer.slice(0, BLOCK_SCAN_BYTES),
    );
    return {
      response,
      body: buffer,
      blocked: looksBlocked(head),
      empty: buffer.byteLength === 0,
    };
  } finally {
    clearTimeout(timer);
  }
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const pathname = url.pathname;

    const webOrigins = parseOrigins(env.ORIGIN_WEB, env.ORIGIN_WEB_FALLBACKS);
    const apiOrigins = parseOrigins(env.ORIGIN_API, env.ORIGIN_API_FALLBACKS);
    const token = typeof env.PROXY_TOKEN === 'string' ? env.PROXY_TOKEN.trim() : '';
    const timeoutMs = Number.parseInt(env.ORIGIN_TIMEOUT_MS ?? '8000', 10) || 8000;
    const fallbackOn404 = String(env.FALLBACK_ON_404 ?? 'false').toLowerCase() === 'true';

    if (pathname === '/__health') {
      return jsonResponse(
        {
          ok: true,
          tokenRequired: token !== '',
          timeoutMs,
          fallbackOn404,
          webOrigins,
          apiOrigins,
        },
        200,
      );
    }

    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return jsonResponse({ error: 'method_not_allowed' }, 405);
    }

    if (pathname.startsWith('//') || pathname.includes('\\')) {
      return jsonResponse({ error: 'invalid_path' }, 400);
    }

    if (token !== '') {
      const provided = request.headers.get('x-upstream-token') ?? '';
      if (!safeEqual(provided, token)) {
        return jsonResponse({ error: 'unauthorized' }, 401);
      }
    }

    const kind = classify(pathname);
    const origins = kind === 'api' ? apiOrigins : webOrigins;
    if (origins.length === 0) {
      return jsonResponse({ error: 'no_origin_configured', kind }, 502);
    }

    const attempts = [];
    for (const origin of origins) {
      let result;
      try {
        result = await attemptOrigin(request, origin, pathname, url.search, timeoutMs);
      } catch (err) {
        attempts.push({
          origin,
          reason: err && err.name === 'AbortError' ? 'timeout' : 'network_error',
        });
        continue;
      }

      const status = result.response.status;
      const retryable =
        isBadStatus(status) ||
        result.blocked ||
        result.empty ||
        (fallbackOn404 && status === 404);

      if (retryable) {
        attempts.push({
          origin,
          status,
          reason: result.blocked ? 'blocked_page' : result.empty ? 'empty_body' : 'bad_status',
        });
        continue;
      }

      const headers = sanitizeResponseHeaders(result.response.headers, origin, attempts.length + 1);
      return new Response(result.body, {
        status,
        statusText: result.response.statusText,
        headers,
      });
    }

    return jsonResponse({ error: 'all_origins_failed', kind, attempts }, 502);
  },
};
