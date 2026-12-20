import { use, type ComponentType } from 'react';

type PageModule<P> = { default: ComponentType<P> };

/**
 * Code-split page that can be preloaded ahead of navigation.
 * Once the chunk has resolved the real component renders synchronously, so a preloaded page
 * never flashes a Suspense fallback; before that it suspends on one cached promise.
 */
function preloadable<P extends object>(factory: () => Promise<PageModule<P>>) {
  let Loaded: ComponentType<P> | null = null;
  let pending: Promise<PageModule<P>> | null = null;

  function load(): Promise<PageModule<P>> {
    if (!pending) {
      pending = factory().then(
        (mod) => {
          Loaded = mod.default;
          return mod;
        },
        (err) => {
          pending = null; // allow a later retry
          throw err;
        }
      );
    }
    return pending;
  }

  function Page(props: P) {
    const Comp = Loaded ?? use(load()).default;
    return <Comp {...props} />;
  }

  return Object.assign(Page, {
    load,
    /** Fire-and-forget warmup; failures surface later through the route error boundary. */
    preload: () => {
      load().catch(() => {});
    },
    isLoaded: () => Loaded !== null,
  });
}

export const TeacherDetailPage = preloadable(() => import('../pages/TeacherDetailPage'));
export const DocsPage = preloadable(() => import('../pages/DocsPage'));
export const AdminPage = preloadable(() => import('../pages/AdminPage'));

export type RouteKey = 'home' | 'course' | 'teacher' | 'docs' | 'ops' | 'not-found';

export function getRouteKey(pathname: string): RouteKey {
  const p = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname;
  if (p === '/') return 'home';
  if (p === '/course' || p.startsWith('/course/')) return 'course';
  if (p.startsWith('/teacher/')) return 'teacher';
  if (p === '/docs') return 'docs';
  if (p === '/_ops') return 'ops';
  return 'not-found';
}

/** The lazily loaded page (if any) that the given path renders. */
export function lazyPageFor(pathname: string) {
  switch (getRouteKey(pathname)) {
    case 'teacher':
      return TeacherDetailPage;
    case 'docs':
      return DocsPage;
    case 'ops':
      return AdminPage;
    default:
      return null;
  }
}

/** Warm the most common secondary route once the browser is idle. */
export function preloadLikelyRoutes() {
  const run = () => TeacherDetailPage.preload();
  const w = window as Window & { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number };
  if (typeof w.requestIdleCallback === 'function') w.requestIdleCallback(run, { timeout: 3000 });
  else window.setTimeout(run, 1500);
}
