import type { ReactNode } from 'react';

/**
 * Highlights matched spans for exact substrings, multi-token queries ("微积分 甲"),
 * and compact ordered subsequences ("微甲" in "微积分（甲）Ⅰ").
 */
export default function HighlightText({ text, query }: { text: string; query: string }) {
  const q = query.trim();
  if (!q || !text) return <>{text}</>;

  const lower = text.toLowerCase();
  const qLower = q.toLowerCase();

  // 1. Direct contiguous match (fastest common case)
  const exactIdx = lower.indexOf(qLower);
  if (exactIdx !== -1) {
    return (
      <>
        {text.slice(0, exactIdx)}
        <mark className="search-hl">{text.slice(exactIdx, exactIdx + q.length)}</mark>
        {text.slice(exactIdx + q.length)}
      </>
    );
  }

  // Build boolean highlight mask over character indices
  const mask = new Uint8Array(text.length);
  let matchedAny = false;

  // 2. Multi-token direct matches (e.g. "微积分 甲")
  const tokens = qLower.split(/\s+/).filter(Boolean);
  for (const tok of tokens) {
    let pos = 0;
    while (pos < lower.length) {
      const idx = lower.indexOf(tok, pos);
      if (idx === -1) break;
      for (let i = idx; i < idx + tok.length; i++) mask[i] = 1;
      matchedAny = true;
      pos = idx + tok.length;
    }
  }

  // 3. Compact ordered subsequence fallback (e.g. "微甲" -> "微积分（甲）Ⅰ", "陈海" -> "陈建海")
  if (!matchedAny) {
    const compactQ = qLower.replace(/\s+/g, '');
    const chars = Array.from(compactQ);
    if (chars.length >= 2) {
      const positions: number[] = [];
      let searchFrom = 0;
      for (const ch of chars) {
        const idx = lower.indexOf(ch, searchFrom);
        if (idx === -1) {
          positions.length = 0;
          break;
        }
        positions.push(idx);
        searchFrom = idx + ch.length;
      }
      if (positions.length === chars.length) {
        for (let k = 0; k < positions.length; k++) {
          const p = positions[k];
          const len = chars[k].length;
          for (let j = p; j < p + len; j++) mask[j] = 1;
        }
        matchedAny = true;
      }
    }
  }

  if (!matchedAny) return <>{text}</>;

  const out: ReactNode[] = [];
  let i = 0;
  while (i < text.length) {
    const isHit = mask[i] === 1;
    let j = i + 1;
    while (j < text.length && (mask[j] === 1) === isHit) j++;
    const slice = text.slice(i, j);
    out.push(isHit ? <mark key={i} className="search-hl">{slice}</mark> : slice);
    i = j;
  }
  return <>{out}</>;
}
