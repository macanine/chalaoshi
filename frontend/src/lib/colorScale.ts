export type Rgb = [number, number, number];

const LIGHT_STOPS: Rgb[] = [
  [211, 58, 44],   // red
  [217, 101, 15],  // orange
  [201, 138, 10],  // amber
  [15, 157, 143],  // teal
  [31, 157, 85],   // green
];

const DARK_STOPS: Rgb[] = [
  [224, 90, 75],
  [224, 122, 47],
  [217, 165, 36],
  [34, 184, 168],
  [52, 194, 107],
];

export function scoreNum(s: string | number | null | undefined): number | null {
  if (typeof s === 'number') return Number.isFinite(s) ? s : null;
  if (!s) return null;
  const n = Number.parseFloat(s);
  return Number.isFinite(n) ? n : null;
}

export function gpaNum(s: string | number | null | undefined): number {
  if (typeof s === 'number') return Number.isFinite(s) ? s : -1;
  if (!s) return -1;
  const m = s.match(/[\d.]+/);
  return m ? Number.parseFloat(m[0]) : -1;
}

export function scoreT(s: string | number | null | undefined): number | null {
  const n = scoreNum(s);
  if (n === null) return null;
  // Map 2.0..9.6 cleanly across full color spectrum
  return Math.max(0, Math.min(1, (n - 2) / 7.6));
}

export function gpaT(g: number): number | null {
  if (g < 0) return null;
  return Math.max(0, Math.min(1, (g - 2.4) / 2.0));
}

export function scaleColor(t: number, dark: boolean): string {
  const stops = dark ? DARK_STOPS : LIGHT_STOPS;
  const clamped = Math.max(0, Math.min(1, t));
  const scaled = clamped * (stops.length - 1);
  const lo = Math.floor(scaled);
  const hi = Math.min(stops.length - 1, lo + 1);
  const frac = scaled - lo;
  const r = Math.round(stops[lo][0] + (stops[hi][0] - stops[lo][0]) * frac);
  const g = Math.round(stops[lo][1] + (stops[hi][1] - stops[lo][1]) * frac);
  const b = Math.round(stops[lo][2] + (stops[hi][2] - stops[lo][2]) * frac);
  return `rgb(${r}, ${g}, ${b})`;
}

export function scoreColor(s: string | number | null | undefined, dark: boolean): string | undefined {
  const t = scoreT(s);
  return t === null ? undefined : scaleColor(t, dark);
}

export function gpaColor(g: string | number | null | undefined, dark: boolean): string | undefined {
  const n = gpaNum(g);
  const t = gpaT(n);
  return t === null ? undefined : scaleColor(t, dark);
}

/** Splits GPA strings like "4.10 ± 0.50" or "4.10±0.50" into main mean and ±std parts. */
export function splitGpaDisplay(raw: string | null | undefined): { main: string; std: string } {
  const text = (raw ?? '').trim();
  if (!text) return { main: '—', std: '' };
  const pmIdx = text.indexOf('±');
  if (pmIdx !== -1) {
    const main = text.slice(0, pmIdx).trim() || '—';
    const stdVal = text.slice(pmIdx + 1).trim();
    return { main, std: stdVal ? `±${stdVal}` : '' };
  }
  const parts = text.split(/\s+/);
  return { main: parts[0] || '—', std: parts.slice(1).join(' ') };
}
