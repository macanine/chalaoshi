/**
 * Opaque encrypted client transport for internal write operations.
 * Uses Web Crypto AES-256-GCM with an IP+FP-bound server HMAC ticket,
 * per-request random 96-bit IV, authenticated ticket AAD, and one-time nonce.
 */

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

  bootInFlight = (async () => {
    const res = await fetch('/api/_i/boot', {
      headers: {
        Accept: 'application/json',
        'X-Client-FP': fp,
      },
    });
    if (!res.ok) {
      throw new Error('初始化安全通道失败');
    }
    const data = (await res.json()) as { t: string; exp: number };
    ticketCache = { t: data.t, exp: data.exp };
    return data.t;
  })().finally(() => {
    bootInFlight = null;
  });

  return bootInFlight;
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
