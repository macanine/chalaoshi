/**
 * Opaque encrypted client transport for internal write operations.
 * Uses Web Crypto AES-256-GCM with an IP+FP-bound server HMAC ticket,
 * per-request random 96-bit IV, authenticated ticket AAD, and one-time nonce.
 */

import { ApiError } from './errors';

const P_SEG = [
  'zju',
  'cl2',
  'qizhen',
  '9f4a7c2e1b8d',
];

function getPepper(): string {
  return P_SEG.join('::');
}

interface CachedTicket {
  t: string;
  exp: number; // unix seconds
}

let ticketCache: CachedTicket | null = null;
let bootInFlight: Promise<string> | null = null;

function bytesToBase64(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i++) {
    bin += String.fromCharCode(bytes[i]);
  }
  return btoa(bin);
}

function randomHex(byteLen: number): string {
  const arr = new Uint8Array(byteLen);
  crypto.getRandomValues(arr);
  return Array.from(arr, (b) => b.toString(16).padStart(2, '0')).join('');
}

async function fetchTicket(fp: string, forceRefresh = false): Promise<string> {
  const nowSec = Math.floor(Date.now() / 1000);
  if (!forceRefresh && ticketCache && ticketCache.exp - nowSec > 30) {
    return ticketCache.t;
  }
  if (!forceRefresh && bootInFlight) {
    return bootInFlight;
  }

  const inFlight = (async () => {
    let res: Response;
    try {
      res = await fetch('/api/_i/boot', {
        headers: {
          Accept: 'application/json',
          'X-Client-FP': fp,
        },
        cache: 'no-store',
      });
    } catch {
      throw new ApiError('网络连接异常，请检查网络后重试', 0, 'network_error');
    }
    let data: { t?: unknown; exp?: unknown; error?: unknown; code?: unknown } = {};
    try {
      data = await res.json();
    } catch {
      data = {};
    }
    if (!res.ok || typeof data.t !== 'string' || typeof data.exp !== 'number') {
      const msg = typeof data.error === 'string' && data.error ? data.error : '初始化安全通道失败，请稍后重试';
      throw new ApiError(msg, res.status, typeof data.code === 'string' ? data.code : 'channel_boot_failed');
    }
    ticketCache = { t: data.t, exp: data.exp };
    return data.t;
  })();
  bootInFlight = inFlight;
  // Only clear the slot if a newer (force-refresh) request has not replaced it meanwhile.
  void inFlight.then(
    () => {
      if (bootInFlight === inFlight) bootInFlight = null;
    },
    () => {
      if (bootInFlight === inFlight) bootInFlight = null;
    }
  );
  return inFlight;
}

export function clearChannelTicket(): void {
  ticketCache = null;
}

export async function sealEnvelope(
  op: string,
  data: unknown,
  fp: string,
  forceRefresh = false
): Promise<{ t: string; v: string }> {
  if (typeof crypto === 'undefined' || !crypto.subtle) {
    throw new ApiError('当前浏览器环境不支持安全提交，请使用 HTTPS 访问或更新浏览器', 0, 'insecure_context');
  }
  const ticket = await fetchTicket(fp, forceRefresh);
  const enc = new TextEncoder();

  const keyMaterial = enc.encode(`${ticket}|${fp}|${getPepper()}`);
  const keyHash = await crypto.subtle.digest('SHA-256', keyMaterial);
  const cryptoKey = await crypto.subtle.importKey('raw', keyHash, { name: 'AES-GCM' }, false, ['encrypt']);

  const iv = new Uint8Array(12);
  crypto.getRandomValues(iv);

  const payload = JSON.stringify({
    op,
    ts: Date.now(),
    n: randomHex(12),
    d: data,
  });

  const cipherBuf = await crypto.subtle.encrypt(
    {
      name: 'AES-GCM',
      iv,
      additionalData: enc.encode(ticket),
    },
    cryptoKey,
    enc.encode(payload)
  );

  const ct = new Uint8Array(cipherBuf);
  const combined = new Uint8Array(iv.length + ct.length);
  combined.set(iv, 0);
  combined.set(ct, iv.length);

  return {
    t: ticket,
    v: bytesToBase64(combined),
  };
}
