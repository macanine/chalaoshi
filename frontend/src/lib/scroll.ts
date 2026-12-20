import { useEffect, useLayoutEffect, useRef } from 'react';
import { useLocation, useNavigationType } from 'react-router-dom';

const MAX_SAVED_POSITIONS = 50;
const MAX_RESTORE_FRAMES = 20;

/** Scroll position per history entry (location.key), bounded so a long session cannot grow it forever. */
const savedPositions = new Map<string, number>();

function rememberPosition(key: string, y: number) {
  savedPositions.delete(key); // re-insert so the Map stays ordered by recency
  savedPositions.set(key, y);
  if (savedPositions.size > MAX_SAVED_POSITIONS) {
    const oldest = savedPositions.keys().next();
    if (!oldest.done) savedPositions.delete(oldest.value);
  }
}

/**
 * Jump without animation. The stylesheet sets `html { scroll-behavior: smooth }`, which would turn a route-change
 * reset into a visible glide; overriding it inline for the duration of the call avoids that.
 */
export function instantScrollTo(y: number) {
  const root = document.documentElement;
  const previous = root.style.scrollBehavior;
  root.style.scrollBehavior = 'auto';
  try {
    window.scrollTo(0, y);
  } finally {
    root.style.scrollBehavior = previous;
  }
}

/**
 * Scroll to `y`, retrying for a few frames while the freshly mounted page is still too short to reach it
 * (lists and skeletons grow as data arrives). Returns a cancel function.
 */
function restoreScroll(y: number, onSettled: () => void): () => void {
  let frame = 0;
  let frames = 0;
  let stopped = false;
  const interactionEvents = ['wheel', 'touchstart', 'keydown', 'mousedown'] as const;

  function stop() {
    if (stopped) return;
    stopped = true;
    cancelAnimationFrame(frame);
    for (const name of interactionEvents) window.removeEventListener(name, stop);
    onSettled();
  }

  function step() {
    if (stopped) return;
    instantScrollTo(y);
    if (Math.abs(window.scrollY - y) <= 1 || ++frames >= MAX_RESTORE_FRAMES) {
      stop();
      return;
    }
    frame = requestAnimationFrame(step);
  }

  // The user taking over (wheel/touch/keys) wins over our retries.
  for (const name of interactionEvents) window.addEventListener(name, stop, { passive: true, once: true });
  step();
  return stop;
}

/**
 * Replaces the browser's own scroll handling for client-side navigation:
 * - back/forward restores the position the user left that entry at;
 * - a new navigation to a different path starts at the top (instantly, never smooth-scrolling);
 * - query-string-only changes (e.g. search `?q=`) keep the current position.
 */
export function useScrollRestoration() {
  const location = useLocation();
  const navigationType = useNavigationType();
  const current = useRef({ key: location.key, pathname: location.pathname });
  const restoring = useRef(false);

  useEffect(() => {
    const previous = history.scrollRestoration;
    history.scrollRestoration = 'manual';
    // Synchronous (no debounce) so the position is always current when a navigation happens.
    const onScroll = () => {
      if (restoring.current) return; // do not overwrite the target with a clamped intermediate value
      rememberPosition(current.current.key, window.scrollY);
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => {
      window.removeEventListener('scroll', onScroll);
      history.scrollRestoration = previous;
    };
  }, []);

  useLayoutEffect(() => {
    const last = current.current;
    if (last.key === location.key) return;
    current.current = { key: location.key, pathname: location.pathname };
    const pathChanged = last.pathname !== location.pathname;

    let target: number | null = null;
    if (navigationType === 'POP') {
      target = savedPositions.get(location.key) ?? (pathChanged ? 0 : null);
    } else if (pathChanged) {
      target = 0;
    }
    if (target === null) return;

    restoring.current = true;
    const cancel = restoreScroll(target, () => {
      restoring.current = false;
    });
    return cancel;
  }, [location.key, location.pathname, navigationType]);
}
